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

// captureToolCallDeltaRaw retains delta JSON from streaming tool calls. Gemini's
// OpenAI-compatible endpoint returns thought_signature inside extra_content and
// requires the field to be replayed on the next request.
func captureToolCallDeltaRaw(rc *accumulatedToolCall, tc openai.ChatCompletionChunkChoiceDeltaToolCall) {
	raw := tc.RawJSON()
	if raw == "" {
		return
	}
	if strings.Contains(raw, "extra_content") {
		rc.rawJSON = raw
		return
	}
	if rc.rawJSON == "" {
		rc.rawJSON = raw
	}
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
