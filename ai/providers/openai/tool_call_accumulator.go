package openai_provider

import (
	"encoding/json"
	"strings"

	openai "github.com/openai/openai-go/v3"

	"github.com/kiali/kiali/config"
)

type accumulatedToolCall struct {
	arguments string
	id        string
	name      string
	rawJSON   string
}

func (p *OpenAIProvider) preserveToolCallExtras() bool {
	return p.providerConfig == config.ProviderConfigGemini
}

// toolCallAccumulator merges streaming tool-call deltas into complete calls,
// keyed by tool-call ID. It exists because some providers return parallel
// tool calls at the same stream Index, which the SDK accumulator merges
// incorrectly (concatenating names and arguments of different calls).
// Limitation: a continuation delta without an ID is attributed to the call
// last seen at the same Index, so interleaved ID-less fragments of two calls
// sharing one Index can still be misattributed.
type toolCallAccumulator struct {
	callsByID map[string]*accumulatedToolCall
	indexToID map[int64]string
	ordered   []*accumulatedToolCall
}

func newToolCallAccumulator() *toolCallAccumulator {
	return &toolCallAccumulator{
		callsByID: map[string]*accumulatedToolCall{},
		indexToID: map[int64]string{},
	}
}

// add merges one streaming delta into the accumulator. Deltas without an ID
// are attributed to the call last seen at the same stream Index.
func (a *toolCallAccumulator) add(tc openai.ChatCompletionChunkChoiceDeltaToolCall, preserveExtras bool) {
	if tc.ID != "" {
		rc, exists := a.callsByID[tc.ID]
		if !exists {
			rc = &accumulatedToolCall{id: tc.ID}
			a.ordered = append(a.ordered, rc)
			a.callsByID[tc.ID] = rc
		}
		a.indexToID[tc.Index] = tc.ID
		a.mergeDelta(rc, tc, preserveExtras)
		return
	}
	callID, ok := a.indexToID[tc.Index]
	if !ok {
		return
	}
	rc, exists := a.callsByID[callID]
	if !exists {
		return
	}
	a.mergeDelta(rc, tc, preserveExtras)
}

func (a *toolCallAccumulator) calls() []*accumulatedToolCall {
	return a.ordered
}

func (a *toolCallAccumulator) mergeDelta(rc *accumulatedToolCall, tc openai.ChatCompletionChunkChoiceDeltaToolCall, preserveExtras bool) {
	// Gemini resends the full function name (and the arguments accumulated so
	// far) on every delta, so appending would duplicate them; replace instead.
	// Other providers stream fragments that must be appended. The presence of
	// extra_content marks a Gemini full-state delta even when the resent name
	// is empty, so it — not the name — decides the merge mode.
	raw := ""
	if preserveExtras {
		raw = tc.RawJSON()
	}
	if preserveExtras && hasExtraContent(raw) {
		if tc.Function.Name != "" {
			rc.name = tc.Function.Name
		}
		if strings.TrimSpace(tc.Function.Arguments) != "" {
			rc.arguments = tc.Function.Arguments
		}
		// Gemini's OpenAI-compatible endpoint requires thought_signature on the
		// next turn; it travels in extra_content on the deltas.
		rc.rawJSON = raw
	} else {
		rc.name += tc.Function.Name
		rc.arguments += tc.Function.Arguments
	}
}

// hasExtraContent reports whether the raw tool-call JSON carries a non-empty
// extra_content key. Parsing (rather than substring matching) avoids false
// positives when the field name appears inside streamed argument values.
func hasExtraContent(raw string) bool {
	if raw == "" {
		return false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return false
	}
	extra, ok := fields["extra_content"]
	return ok && len(extra) > 0
}

func mergeToolCallResponsePart(rc *accumulatedToolCall) (openai.ChatCompletionMessageToolCallUnionParam, openai.ChatCompletionMessageToolCallUnion, error) {
	arguments := rc.arguments
	if strings.TrimSpace(arguments) == "" {
		arguments = "{}"
	}

	payload := map[string]any{
		"id":   rc.id,
		"type": "function",
		"function": map[string]any{
			"name":      rc.name,
			"arguments": arguments,
		},
	}
	if rc.rawJSON != "" {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(rc.rawJSON), &fields); err == nil {
			if extra, ok := fields["extra_content"]; ok && len(extra) > 0 {
				var extraVal any
				if err := json.Unmarshal(extra, &extraVal); err == nil {
					payload["extra_content"] = extraVal
				}
			}
		}
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return openai.ChatCompletionMessageToolCallUnionParam{}, openai.ChatCompletionMessageToolCallUnion{}, err
	}

	var union openai.ChatCompletionMessageToolCallUnion
	if err := union.UnmarshalJSON(encoded); err != nil {
		return openai.ChatCompletionMessageToolCallUnionParam{}, openai.ChatCompletionMessageToolCallUnion{}, err
	}
	return union.ToParam(), union, nil
}
