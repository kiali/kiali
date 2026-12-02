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

func TestAccumulator_OnlyStoresRawJSONWithExtraContent(t *testing.T) {
	acc := newToolCallAccumulator()

	noExtra := openai.ChatCompletionChunkChoiceDeltaToolCall{}
	require.NoError(t, noExtra.UnmarshalJSON([]byte(`{"id":"call-1","index":0,"type":"function","function":{"name":"list_clusters","arguments":"{}"}}`)))
	acc.add(noExtra, true)

	withExtra := openai.ChatCompletionChunkChoiceDeltaToolCall{}
	require.NoError(t, withExtra.UnmarshalJSON([]byte(`{
		"extra_content":{"google":{"thought_signature":"sig-keep"}},
		"function":{"arguments":"{}","name":"list_clusters"},
		"id":"call-1",
		"index":0,
		"type":"function"
	}`)))
	acc.add(withExtra, true)

	calls := acc.calls()
	require.Len(t, calls, 1)
	assert.Contains(t, calls[0].rawJSON, "thought_signature")
	assert.True(t, strings.Contains(calls[0].rawJSON, "sig-keep"))

	// Without preserveExtras the raw JSON is never captured.
	accNoExtra := newToolCallAccumulator()
	accNoExtra.add(withExtra, false)
	require.Len(t, accNoExtra.calls(), 1)
	assert.Empty(t, accNoExtra.calls()[0].rawJSON)
}

func TestOpenAIProvider_PreserveToolCallExtras_OnlyForGeminiConfig(t *testing.T) {
	assert.True(t, (&OpenAIProvider{providerConfig: config.ProviderConfigGemini}).preserveToolCallExtras())
	assert.False(t, (&OpenAIProvider{providerConfig: config.DefaultProviderConfigType}).preserveToolCallExtras())
}

func TestAccumulateToolCalls_DoesNotDuplicateSameID(t *testing.T) {
	deltas := []string{
		`{"id":"call-1","index":0,"type":"function","function":{"name":"list_","arguments":""}}`,
		`{"id":"call-1","index":0,"type":"function","function":{"name":"clusters","arguments":"{"}}`,
		`{"index":0,"type":"function","function":{"name":"","arguments":"}"}}`,
		`{"id":"call-1","index":0,"type":"function","extra_content":{"google":{"thought_signature":"sig"}},"function":{"name":"list_clusters","arguments":"{}"}}`,
	}

	acc := newToolCallAccumulator()
	for _, raw := range deltas {
		var tc openai.ChatCompletionChunkChoiceDeltaToolCall
		require.NoError(t, tc.UnmarshalJSON([]byte(raw)))
		acc.add(tc, true)
	}

	calls := acc.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "list_clusters", calls[0].name)
	assert.Equal(t, "{}", calls[0].arguments)
	assert.Contains(t, calls[0].rawJSON, "thought_signature")
}

func TestAccumulateToolCalls_GeminiReplacesOnExtraContentWithEmptyName(t *testing.T) {
	// A Gemini continuation delta carrying extra_content but no resent name must
	// still replace the arguments (not append), otherwise the cumulative
	// arguments get duplicated into invalid JSON.
	deltas := []string{
		`{"id":"call-1","index":0,"type":"function","extra_content":{"google":{"thought_signature":"sig"}},"function":{"name":"inspect","arguments":"{\"a\":1}"}}`,
		`{"id":"call-1","index":0,"type":"function","extra_content":{"google":{"thought_signature":"sig"}},"function":{"name":"","arguments":"{\"a\":1}"}}`,
	}

	acc := newToolCallAccumulator()
	for _, raw := range deltas {
		var tc openai.ChatCompletionChunkChoiceDeltaToolCall
		require.NoError(t, tc.UnmarshalJSON([]byte(raw)))
		acc.add(tc, true)
	}

	calls := acc.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "inspect", calls[0].name)
	assert.Equal(t, `{"a":1}`, calls[0].arguments)
	assert.Contains(t, calls[0].rawJSON, "thought_signature")
}

func TestAccumulateToolCalls_AppendSemanticsWithoutPreserveExtras(t *testing.T) {
	// A non-Gemini provider that repeats the function name on each delta while
	// streaming argument fragments: accumulation must append, not replace, even
	// when a fragment's arguments mention the literal "extra_content".
	deltas := []string{
		`{"id":"call-1","index":0,"type":"function","function":{"name":"inspect","arguments":"{\"field\":\""}}`,
		`{"index":0,"type":"function","function":{"name":"inspect","arguments":"extra_content\"}"}}`,
	}

	acc := newToolCallAccumulator()
	for _, raw := range deltas {
		var tc openai.ChatCompletionChunkChoiceDeltaToolCall
		require.NoError(t, tc.UnmarshalJSON([]byte(raw)))
		acc.add(tc, false)
	}

	calls := acc.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "inspectinspect", calls[0].name)
	assert.Equal(t, `{"field":"extra_content"}`, calls[0].arguments)
	assert.Empty(t, calls[0].rawJSON)
}

func TestAccumulateToolCalls_GeminiDoesNotReplaceOnFalseSubstringMatch(t *testing.T) {
	// Gemini path: "extra_content" appears inside the streamed argument value,
	// not as an actual JSON key — the replace heuristic must not fire.
	deltas := []string{
		`{"id":"call-1","index":0,"type":"function","function":{"name":"inspect","arguments":"{\"field\":\""}}`,
		`{"index":0,"type":"function","function":{"name":"","arguments":"extra_content\"}"}}`,
	}

	acc := newToolCallAccumulator()
	for _, raw := range deltas {
		var tc openai.ChatCompletionChunkChoiceDeltaToolCall
		require.NoError(t, tc.UnmarshalJSON([]byte(raw)))
		acc.add(tc, true)
	}

	calls := acc.calls()
	require.Len(t, calls, 1)
	assert.Equal(t, "inspect", calls[0].name)
	assert.Equal(t, `{"field":"extra_content"}`, calls[0].arguments)
}
