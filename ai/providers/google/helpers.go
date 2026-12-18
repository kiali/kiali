package google_provider

import (
	"encoding/json"
	"strings"

	"google.golang.org/genai"
)

func mapToGenAISchema(schemaMap map[string]any) *genai.Schema {
	if schemaMap == nil {
		return nil
	}

	// 1. Identify Type
	typeStr, _ := schemaMap["type"].(string)
	s := &genai.Schema{
		Type:        getGenAIType(typeStr),
		Description: getString(schemaMap, "description"),
		Nullable:    getBool(schemaMap, "nullable"),
	}

	// 2. Handle Objects (Properties)
	if props, ok := schemaMap["properties"].(map[string]any); ok {
		s.Properties = make(map[string]*genai.Schema)
		for k, v := range props {
			if vMap, ok := v.(map[string]any); ok {
				s.Properties[k] = mapToGenAISchema(vMap)
			}
		}
	}

	// 3. Handle Arrays (Items)
	if items, ok := schemaMap["items"].(map[string]any); ok {
		s.Items = mapToGenAISchema(items)
	}

	// 4. Handle Required Fields
	if req, ok := schemaMap["required"].([]any); ok {
		for _, r := range req {
			reqName, ok := r.(string)
			if !ok || reqName == "" {
				continue
			}
			if len(s.Properties) > 0 {
				if _, exists := s.Properties[reqName]; !exists {
					continue
				}
			}
			s.Required = append(s.Required, reqName)
		}
	}

	// 5. Handle Enums
	if enums, ok := schemaMap["enum"].([]any); ok {
		for _, e := range enums {
			if strVal, ok := e.(string); ok {
				if strVal == "" {
					continue
				}
				s.Enum = append(s.Enum, strVal)
			}
		}
	}

	return s
}

func getGenAIType(t string) genai.Type {
	switch t {
	case "string":
		return genai.TypeString
	case "number":
		return genai.TypeNumber
	case "integer":
		return genai.TypeInteger
	case "boolean":
		return genai.TypeBoolean
	case "array":
		return genai.TypeArray
	case "object":
		return genai.TypeObject
	default:
		return genai.TypeString // Default fallback
	}
}

func getString(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}
func getBool(m map[string]any, k string) *bool {
	if v, ok := m[k].(bool); ok {
		return &v
	}
	return nil
}

func googlePartsPtr(parts []genai.Part) []*genai.Part {
	out := make([]*genai.Part, len(parts))
	for i := range parts {
		out[i] = &parts[i]
	}
	return out
}

func googleClonePart(p *genai.Part) *genai.Part {
	if p == nil {
		return nil
	}
	clone := *p
	return &clone
}

// googlePartHasData reports whether a part would serialize with at least one
// initialized data field. Gemini streams parts that carry only a
// ThoughtSignature (or empty text); sending them back is rejected with
// "required oneof field 'data' must have one initialized field".
func googlePartHasData(p *genai.Part) bool {
	if p == nil {
		return false
	}
	if p.FunctionCall != nil || p.FunctionResponse != nil || p.InlineData != nil || p.FileData != nil {
		return true
	}
	return strings.TrimSpace(p.Text) != ""
}

// googleSanitizeContent drops data-less parts and returns nil when nothing
// remains, so empty model turns are not appended to the request history.
func googleSanitizeContent(c *genai.Content) *genai.Content {
	if c == nil {
		return nil
	}
	parts := make([]*genai.Part, 0, len(c.Parts))
	for _, p := range c.Parts {
		if googlePartHasData(p) {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	c.Parts = parts
	return c
}

func googleAppendTurn(contents []*genai.Content, turns ...*genai.Content) []*genai.Content {
	for _, c := range turns {
		if c = googleSanitizeContent(c); c != nil {
			contents = append(contents, c)
		}
	}
	return contents
}

func googleFunctionCallKey(call *genai.FunctionCall) string {
	if call == nil {
		return ""
	}
	if call.ID != "" {
		return call.ID
	}
	argsJSON, err := json.Marshal(call.Args)
	if err != nil {
		return call.Name
	}
	return call.Name + ":" + string(argsJSON)
}

func googleUpsertModelPart(parts []*genai.Part, part *genai.Part) []*genai.Part {
	if part == nil {
		return parts
	}
	if part.FunctionCall == nil {
		return append(parts, googleClonePart(part))
	}
	key := googleFunctionCallKey(part.FunctionCall)
	for i, existing := range parts {
		if existing == nil || existing.FunctionCall == nil {
			continue
		}
		if googleFunctionCallKey(existing.FunctionCall) != key {
			continue
		}
		// Prefer the streamed part that carries ThoughtSignature (required on replay).
		if len(part.ThoughtSignature) > 0 || len(existing.ThoughtSignature) == 0 {
			parts[i] = googleClonePart(part)
		}
		return parts
	}
	return append(parts, googleClonePart(part))
}

// googleMergeStreamedModelParts rebuilds the model turn from stream chunks so
// ThoughtSignature (required by Gemini 2.5+/3 for tool calling) is preserved.
// Data-less parts (thought-signature-only or empty-text) are dropped — the API
// rejects them — and their signature is transferred to the FunctionCall part.
func googleMergeStreamedModelParts(chunks []*genai.GenerateContentResponse) *genai.Content {
	if len(chunks) == 0 {
		return nil
	}
	role := genai.RoleModel
	var parts []*genai.Part
	var pendingSig []byte
	for _, chunk := range chunks {
		if chunk == nil || len(chunk.Candidates) == 0 {
			continue
		}
		content := chunk.Candidates[0].Content
		if content == nil {
			continue
		}
		if content.Role != "" {
			role = content.Role
		}
		for _, part := range content.Parts {
			if part == nil {
				continue
			}
			if !googlePartHasData(part) {
				if len(part.ThoughtSignature) > 0 {
					pendingSig = append([]byte(nil), part.ThoughtSignature...)
				}
				continue
			}
			kept := googleClonePart(part)
			if kept.FunctionCall != nil && len(kept.ThoughtSignature) == 0 && len(pendingSig) > 0 {
				kept.ThoughtSignature = pendingSig
			}
			if len(kept.ThoughtSignature) > 0 {
				pendingSig = nil
			}
			parts = googleUpsertModelPart(parts, kept)
		}
	}
	if len(pendingSig) > 0 && len(parts) > 0 {
		last := googleClonePart(parts[len(parts)-1])
		if len(last.ThoughtSignature) == 0 {
			last.ThoughtSignature = pendingSig
			parts[len(parts)-1] = last
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return &genai.Content{
		Role:  role,
		Parts: parts,
	}
}

func googleModelContentHasText(content *genai.Content) bool {
	if content == nil {
		return false
	}
	for _, part := range content.Parts {
		if part != nil && strings.TrimSpace(part.Text) != "" && !part.Thought {
			return true
		}
	}
	return false
}

func googleModelContentFromText(text string) *genai.Content {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return &genai.Content{
		Role:  genai.RoleModel,
		Parts: []*genai.Part{{Text: text}},
	}
}

func googleFunctionCallsFromParts(content *genai.Content) []*genai.FunctionCall {
	parts := []*genai.Part(nil)
	if content != nil {
		parts = content.Parts
	}
	calls := make([]*genai.FunctionCall, 0)
	for _, part := range parts {
		if part == nil || part.FunctionCall == nil {
			continue
		}
		calls = append(calls, part.FunctionCall)
	}
	return calls
}

func googleDedupeFunctionCalls(calls []*genai.FunctionCall) []*genai.FunctionCall {
	if len(calls) <= 1 {
		return calls
	}
	seen := make(map[string]struct{}, len(calls))
	out := make([]*genai.FunctionCall, 0, len(calls))
	for _, call := range calls {
		if call == nil {
			continue
		}
		key := googleFunctionCallKey(call)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, call)
	}
	return out
}

func googleFunctionResponseID(i int, lastFunctionCalls []*genai.FunctionCall) string {
	if i < len(lastFunctionCalls) && lastFunctionCalls[i] != nil {
		return lastFunctionCalls[i].ID
	}
	return ""
}
