package openai_provider

import (
	"encoding/json"
	"strings"
	"testing"

	openai "github.com/openai/openai-go/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/config"
)

func TestMergeToolCallResponsePart_PreservesExtraContent(t *testing.T) {
	rc := &accumulatedToolCall{
		id:        "call-1",
		name:      "list_clusters",
		arguments: `{}`,
		rawJSON: `{
			"id":"call-1",
			"type":"function",
			"extra_content":{"google":{"thought_signature":"sig-abc"}},
			"function":{"name":"list_clusters","arguments":"{}"}
		}`,
	}

	_, union, err := mergeToolCallResponsePart(rc)
	require.NoError(t, err)
	assert.Contains(t, union.RawJSON(), "extra_content")
	assert.Contains(t, union.RawJSON(), "thought_signature")
	assert.Contains(t, union.RawJSON(), "sig-abc")
}

func TestMergeToolCallResponsePart_ToParamRoundTrip(t *testing.T) {
	rc := &accumulatedToolCall{
		id:        "call-1",
		name:      "list_clusters",
		arguments: `{}`,
		rawJSON: `{
			"extra_content":{"google":{"thought_signature":"sig-xyz"}},
			"function":{"name":"list_clusters","arguments":"{}"},
			"id":"call-1",
			"type":"function"
		}`,
	}

	param, union, err := mergeToolCallResponsePart(rc)
	require.NoError(t, err)
	require.NotEmpty(t, union.RawJSON())
	assert.Contains(t, union.RawJSON(), "extra_content")

	override, ok := param.Overrides()
	require.True(t, ok)
	raw, err := json.Marshal(override)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "thought_signature")
}

func TestCaptureToolCallDeltaRaw_PrefersExtraContentChunk(t *testing.T) {
	rc := &accumulatedToolCall{id: "call-1"}
	delta := openai.ChatCompletionChunkChoiceDeltaToolCall{}
	require.NoError(t, delta.UnmarshalJSON([]byte(`{"id":"call-1","type":"function","function":{"name":"list_clusters","arguments":"{}"}}`)))
	captureToolCallDeltaRaw(rc, delta)
	assert.NotContains(t, rc.rawJSON, "extra_content")

	withExtra := openai.ChatCompletionChunkChoiceDeltaToolCall{}
	require.NoError(t, withExtra.UnmarshalJSON([]byte(`{
		"extra_content":{"google":{"thought_signature":"sig-keep"}},
		"function":{"arguments":"{}","name":"list_clusters"},
		"id":"call-1",
		"type":"function"
	}`)))
	captureToolCallDeltaRaw(rc, withExtra)
	assert.Contains(t, rc.rawJSON, "thought_signature")
	assert.True(t, strings.Contains(rc.rawJSON, "sig-keep"))
}

func TestOpenAIProvider_PreserveToolCallExtras_OnlyForGeminiConfig(t *testing.T) {
	assert.True(t, (&OpenAIProvider{providerConfig: config.ProviderConfigGemini}).preserveToolCallExtras())
	assert.False(t, (&OpenAIProvider{providerConfig: config.DefaultProviderConfigType}).preserveToolCallExtras())
}
