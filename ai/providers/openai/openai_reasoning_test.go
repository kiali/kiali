package openai_provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	openai "github.com/openai/openai-go/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/ai/types"
)

const toolsWithReasoningEffortError = `{"error":{"message":"Function tools with reasoning_effort are not supported for gpt-6-luna in /v1/chat/completions. To use function tools, use /v1/responses or set reasoning_effort to 'none'.","type":"invalid_request_error","param":"reasoning_effort","code":null}}`

const reasoningEffortUnsupportedError = `{"error":{"message":"Unsupported parameter: 'reasoning_effort' is not supported with this model.","type":"invalid_request_error","param":"reasoning_effort","code":"unsupported_parameter"}}`

type fakeOpenAIResponse struct {
	status int
	body   string
}

// newRecordingOpenAIServer answers requests with the given responses in order and records
// each request's reasoning_effort ("" when it is not sent).
func newRecordingOpenAIServer(t *testing.T, responses []fakeOpenAIResponse) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var efforts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var req map[string]any
		require.NoError(t, json.Unmarshal(body, &req))
		effort, _ := req["reasoning_effort"].(string)

		mu.Lock()
		efforts = append(efforts, effort)
		n := len(efforts)
		mu.Unlock()
		if n > len(responses) {
			t.Errorf("unexpected OpenAI request #%d", n)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		resp := responses[n-1]
		if resp.status != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.status)
			fmt.Fprint(w, resp.body)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, resp.body)
	}))
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), efforts...)
	}
}

// sendReasoningTestChat sends one query with a provider named providerName, so each test has its
// own entry in the package-level reasoning_effort cache.
func sendReasoningTestChat(t *testing.T, serverURL, providerName string) (types.TokenUsage, string) {
	t.Helper()
	provider := newOpenAITestProvider(serverURL)
	provider.providerName = providerName
	kialiInterface := newOpenAITestKialiInterface("session-1")
	var chunks []string
	usage := provider.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		kialiInterface.Request,
		types.AIRequest{ConversationID: "conv-1", Query: "hello"},
		kialiInterface, &openaiTestStore{enabled: true},
	)
	return usage, strings.Join(chunks, "")
}

func TestOpenAI_SendChat_RetriesWithoutReasoningWhenToolsNeedIt(t *testing.T) {
	server, efforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusBadRequest, body: toolsWithReasoningEffortError},
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-1", "Hello")},
	})
	defer server.Close()

	usage, chunks := sendReasoningTestChat(t, server.URL, t.Name())

	assert.Equal(t, []string{"", "none"}, efforts())
	assert.Equal(t, types.NewTokenUsage(10, 5, 15), usage)
	assert.Contains(t, chunks, "Hello")
	assert.NotContains(t, chunks, "error")
}

func TestOpenAI_SendChat_ReturnsErrorWhenRetryWithoutReasoningFails(t *testing.T) {
	server, efforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusBadRequest, body: toolsWithReasoningEffortError},
		{status: http.StatusBadRequest, body: reasoningEffortUnsupportedError},
	})
	defer server.Close()

	_, chunks := sendReasoningTestChat(t, server.URL, t.Name())

	assert.Equal(t, []string{"", "none"}, efforts())
	assert.Contains(t, chunks, "Unsupported parameter: 'reasoning_effort'")

	// The failed retry is not remembered: the next request starts without the parameter again.
	server2, efforts2 := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-2", "Hello")},
	})
	defer server2.Close()
	sendReasoningTestChat(t, server2.URL, t.Name())
	assert.Equal(t, []string{""}, efforts2())
}

func TestOpenAI_SendChat_DoesNotSendReasoningEffortToModelsThatWork(t *testing.T) {
	server, efforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-1", "Hello")},
	})
	defer server.Close()

	usage, _ := sendReasoningTestChat(t, server.URL, t.Name())

	assert.Equal(t, []string{""}, efforts())
	assert.Equal(t, types.NewTokenUsage(10, 5, 15), usage)
}

func TestOpenAI_SendChat_RemembersModelsThatNeedNoReasoning(t *testing.T) {
	server, efforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusBadRequest, body: toolsWithReasoningEffortError},
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-1", "Hello")},
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-2", "Hello again")},
	})
	defer server.Close()

	sendReasoningTestChat(t, server.URL, t.Name())
	sendReasoningTestChat(t, server.URL, t.Name())

	assert.Equal(t, []string{"", "none", "none"}, efforts())

	// Another provider with the same model is not affected.
	other, otherEfforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusOK, body: openaiTextSSE("chatcmpl-3", "Hello")},
	})
	defer other.Close()
	sendReasoningTestChat(t, other.URL, t.Name()+"-other")
	assert.Equal(t, []string{""}, otherEfforts())
}

func TestOpenAI_SendChat_DoesNotRetryAfterTokensWereStreamed(t *testing.T) {
	chunk := `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"gpt-6-luna","choices":[{"index":0,"delta":{"role":"assistant","content":"Partial"},"finish_reason":null}]}`
	server, efforts := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusOK, body: "data: " + chunk + "\n\n" + "data: " + toolsWithReasoningEffortError + "\n\n"},
	})
	defer server.Close()

	_, chunks := sendReasoningTestChat(t, server.URL, t.Name())

	assert.Equal(t, []string{""}, efforts())
	assert.Contains(t, chunks, "Partial")
	assert.Contains(t, chunks, "error")
}

func TestIsToolsWithReasoningEffortError(t *testing.T) {
	server, _ := newRecordingOpenAIServer(t, []fakeOpenAIResponse{
		{status: http.StatusBadRequest, body: toolsWithReasoningEffortError},
		{status: http.StatusBadRequest, body: reasoningEffortUnsupportedError},
		{status: http.StatusInternalServerError, body: toolsWithReasoningEffortError},
	})
	defer server.Close()
	provider := newOpenAITestProvider(server.URL)
	errFor := func() error {
		stream := provider.client.Chat.Completions.NewStreaming(t.Context(), openai.ChatCompletionNewParams{Model: "gpt-6-luna"})
		return stream.Err()
	}

	assert.True(t, isToolsWithReasoningEffortError(errFor()), "tools rejected with reasoning_effort")
	assert.False(t, isToolsWithReasoningEffortError(errFor()), "reasoning_effort itself unsupported")
	assert.False(t, isToolsWithReasoningEffortError(errFor()), "not a 400")
	assert.False(t, isToolsWithReasoningEffortError(fmt.Errorf("Function tools with reasoning_effort are not supported")), "not an API error")
}
