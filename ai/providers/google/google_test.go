package google_provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/kiali/kiali/ai/mcp"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/ai/types"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/handlers/authentication"
)

func TestApplyReasoningEffort(t *testing.T) {
	cfg := &genai.GenerateContentConfig{}
	(&GoogleAIProvider{}).applyReasoningEffort(cfg)
	assert.Nil(t, cfg.ThinkingConfig)

	cfg = &genai.GenerateContentConfig{}
	(&GoogleAIProvider{reasoningEffort: "high"}).applyReasoningEffort(cfg)
	require.NotNil(t, cfg.ThinkingConfig)
	assert.Equal(t, genai.ThinkingLevelHigh, cfg.ThinkingConfig.ThinkingLevel)

	cfg = &genai.GenerateContentConfig{}
	(&GoogleAIProvider{reasoningEffort: "xhigh"}).applyReasoningEffort(cfg)
	require.NotNil(t, cfg.ThinkingConfig)
	assert.Equal(t, genai.ThinkingLevel("XHIGH"), cfg.ThinkingConfig.ThinkingLevel)
}

// --- test store ---

type googleTestStore struct {
	enabled       bool
	conversations map[string]*types.Conversation
}

func (s *googleTestStore) GenerateConversationID() string                 { return "test-conv-id" }
func (s *googleTestStore) DeleteConversations(_ string, _ []string) error { return nil }
func (s *googleTestStore) Enabled() bool                                  { return s.enabled }
func (s *googleTestStore) ReduceWithAI() bool                             { return false }
func (s *googleTestStore) ReduceThreshold() int                           { return 0 }

func (s *googleTestStore) GetConversation(sessionID, conversationID string) (*types.Conversation, bool) {
	if s.conversations == nil {
		return nil, false
	}
	c, ok := s.conversations[sessionID+":"+conversationID]
	return c, ok
}

func (s *googleTestStore) SetConversation(sessionID, conversationID string, c *types.Conversation) error {
	if s.conversations == nil {
		s.conversations = map[string]*types.Conversation{}
	}
	s.conversations[sessionID+":"+conversationID] = c
	return nil
}

func (s *googleTestStore) RecordUsage(_ string, _ string, _ string, _ string, _ types.TokenUsage) error {
	return nil
}
func (s *googleTestStore) GetUsageMetrics(_ string) []types.UsageMetric { return nil }

func newGoogleTestKialiInterface(sessionID string) *mcputil.KialiInterface {
	req := httptest.NewRequest(http.MethodPost, "/api/chat/google/gemini-pro/ai", nil)
	req = req.WithContext(authentication.SetSessionIDContext(req.Context(), sessionID))
	return &mcputil.KialiInterface{
		Request: req,
		Conf:    config.NewConfig(),
	}
}

// --- GetName ---

func TestGoogle_GetName(t *testing.T) {
	p := &GoogleAIProvider{}
	assert.Equal(t, "Google", p.GetName())
}

// --- InitializeConversation ---

func TestGoogle_InitializeConversation_NilPointer(t *testing.T) {
	p := &GoogleAIProvider{}
	// Must not panic
	p.InitializeConversation(nil, types.AIRequest{Query: "query"})
}

func TestGoogle_InitializeConversation_NewConversation(t *testing.T) {
	p := &GoogleAIProvider{}
	ptr := &types.Conversation{}
	p.InitializeConversation(ptr, types.AIRequest{Query: "hello"})

	require.Len(t, ptr.Conversation, 2)
	assert.Equal(t, "system", ptr.Conversation[0].Role)
	assert.Equal(t, types.SystemInstruction, ptr.Conversation[0].Content)
	assert.Equal(t, "user", ptr.Conversation[1].Role)
	assert.Equal(t, "hello", ptr.Conversation[1].Content)
}

func TestGoogle_InitializeConversation_NewConversation_TroubleshootMode(t *testing.T) {
	p := &GoogleAIProvider{}
	ptr := &types.Conversation{}
	p.InitializeConversation(ptr, types.AIRequest{Query: "diagnose my mesh", InteractionMode: types.ChatInteractionModeTroubleshoot})

	require.Len(t, ptr.Conversation, 2)
	assert.Equal(t, "system", ptr.Conversation[0].Role)
	assert.Equal(t, types.TroubleshootSystemInstruction, ptr.Conversation[0].Content)
	assert.Equal(t, "user", ptr.Conversation[1].Role)
	assert.Equal(t, "diagnose my mesh", ptr.Conversation[1].Content)
}

func TestGoogle_InitializeConversation_ExistingConversation(t *testing.T) {
	p := &GoogleAIProvider{}
	ptr := &types.Conversation{
		Conversation: []types.ConversationMessage{
			{Role: "system", Content: types.SystemInstruction},
			{Role: "user", Content: "previous question"},
		},
	}
	p.InitializeConversation(ptr, types.AIRequest{Query: "follow-up"})

	require.Len(t, ptr.Conversation, 3)
	assert.Equal(t, types.SystemInstruction, ptr.Conversation[0].Content)
	assert.Equal(t, "follow-up", ptr.Conversation[2].Content)
	assert.Equal(t, "user", ptr.Conversation[2].Role)
}

func TestGoogle_InitializeConversation_ModeSwitchUpdatesSystemMessage(t *testing.T) {
	p := &GoogleAIProvider{}
	ptr := &types.Conversation{
		Conversation: []types.ConversationMessage{
			{Role: "system", Content: types.SystemInstruction},
			{Role: "user", Content: "first question"},
			{Role: "assistant", Content: "first answer"},
		},
	}
	p.InitializeConversation(ptr, types.AIRequest{Query: "diagnose now", InteractionMode: types.ChatInteractionModeTroubleshoot})

	require.Len(t, ptr.Conversation, 4)
	assert.Equal(t, types.TroubleshootSystemInstruction, ptr.Conversation[0].Content, "system message must be updated to troubleshoot")
	assert.Equal(t, "first question", ptr.Conversation[1].Content, "history preserved")
	assert.Equal(t, "diagnose now", ptr.Conversation[3].Content)
}

// --- ConversationToProvider ---

func TestGoogle_ConversationToProvider_MapsAllRoles(t *testing.T) {
	p := &GoogleAIProvider{}
	conversation := []types.ConversationMessage{
		{Role: "system", Content: "system message"},
		{Role: "user", Content: "user message"},
		{Role: "tool", Content: "tool result"},
		{Role: "assistant", Content: "assistant response"},
	}
	result := p.ConversationToProvider(conversation)
	contents, ok := result.([]*genai.Content)
	require.True(t, ok)
	require.Len(t, contents, 4)

	// system → model
	assert.Equal(t, genai.RoleModel, contents[0].Role)
	assert.Equal(t, "system message", contents[0].Parts[0].Text)

	// user → user
	assert.Equal(t, genai.RoleUser, contents[1].Role)
	assert.Equal(t, "user message", contents[1].Parts[0].Text)

	// tool → model
	assert.Equal(t, genai.RoleModel, contents[2].Role)

	// assistant (default) → model
	assert.Equal(t, genai.RoleModel, contents[3].Role)
}

func TestGoogle_ConversationToProvider_EmptyConversation(t *testing.T) {
	p := &GoogleAIProvider{}
	result := p.ConversationToProvider([]types.ConversationMessage{})
	contents, ok := result.([]*genai.Content)
	require.True(t, ok)
	assert.Len(t, contents, 0)
}

// --- ProviderToConversation ---

func TestGoogle_ProviderToConversation_InvalidType(t *testing.T) {
	p := &GoogleAIProvider{}
	result := p.ProviderToConversation("not a genai response")
	assert.Equal(t, types.ConversationMessage{}, result)
}

// --- TransformToolCallToToolsProcessor ---

func TestGoogle_TransformToolCallToToolsProcessor_ValidInput(t *testing.T) {
	p := &GoogleAIProvider{}
	calls := []*genai.FunctionCall{
		{
			Name: "get_logs",
			ID:   "fc-1",
			Args: map[string]any{"namespace": "bookinfo"},
		},
		{
			Name: "list_services",
			ID:   "fc-2",
			Args: map[string]any{"cluster": "local"},
		},
	}
	tools, names, err := p.TransformToolCallToToolsProcessor(calls)

	require.NoError(t, err)
	require.Len(t, tools, 2)
	require.Len(t, names, 2)

	assert.Equal(t, "get_logs", tools[0].Name)
	assert.Equal(t, "fc-1", tools[0].ID)
	assert.Equal(t, "tool_call", tools[0].Type)
	assert.Equal(t, map[string]any{"namespace": "bookinfo"}, tools[0].Args)

	assert.Equal(t, "list_services", names[1])
}

func TestGoogle_TransformToolCallToToolsProcessor_InvalidType(t *testing.T) {
	p := &GoogleAIProvider{}
	// Non-[]*genai.FunctionCall type → returns empty slices, no error
	tools, names, err := p.TransformToolCallToToolsProcessor("not function calls")

	require.NoError(t, err)
	assert.Empty(t, tools)
	assert.Empty(t, names)
}

func TestGoogle_TransformToolCallToToolsProcessor_EmptySlice(t *testing.T) {
	p := &GoogleAIProvider{}
	calls := []*genai.FunctionCall{}
	tools, names, err := p.TransformToolCallToToolsProcessor(calls)

	require.NoError(t, err)
	assert.Empty(t, tools)
	assert.Empty(t, names)
}

// --- GetToolDefinitions ---

func TestGoogle_GetToolDefinitions_ReturnsToolList(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	p := &GoogleAIProvider{conf: config.NewConfig()}
	result := p.GetToolDefinitions()

	toolList, ok := result.([]*genai.Tool)
	require.True(t, ok)
	require.Len(t, toolList, 1)
	assert.NotEmpty(t, toolList[0].FunctionDeclarations)
}

func TestGoogle_GetToolDefinitions_FiltersTraceToolsWhenDisabled(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	confWithTracing := config.NewConfig()
	confWithTracing.ExternalServices.Tracing.Enabled = true
	confWithoutTracing := config.NewConfig()
	confWithoutTracing.ExternalServices.Tracing.Enabled = false

	pWithTracing := &GoogleAIProvider{conf: confWithTracing}
	pWithoutTracing := &GoogleAIProvider{conf: confWithoutTracing}

	withTracing := pWithTracing.GetToolDefinitions().([]*genai.Tool)[0].FunctionDeclarations
	withoutTracing := pWithoutTracing.GetToolDefinitions().([]*genai.Tool)[0].FunctionDeclarations

	// With tracing disabled, trace tools should be filtered out
	assert.Less(t, len(withoutTracing), len(withTracing))
}

// --- getProviderOptions ---

func TestGoogle_GetProviderOptions_GeminiConfig(t *testing.T) {
	conf := config.NewConfig()
	provider := &config.ProviderConfig{
		Name:   "test-google",
		Type:   config.GoogleProvider,
		Config: config.ProviderConfigGemini,
		Key:    "test-api-key",
	}
	model := &config.AIModel{
		Name:  "gemini-pro",
		Model: "gemini-1.5-pro",
	}

	opts, err := getProviderOptions(conf, provider, model)
	require.NoError(t, err)
	assert.Equal(t, "test-api-key", opts.APIKey)
	assert.Equal(t, genai.BackendGeminiAPI, opts.Backend)
}

func TestGoogle_GetProviderOptions_DefaultConfig(t *testing.T) {
	conf := config.NewConfig()
	provider := &config.ProviderConfig{
		Name:   "test-google",
		Type:   config.GoogleProvider,
		Config: config.DefaultProviderConfigType,
		Key:    "test-api-key",
	}
	model := &config.AIModel{
		Name:  "gemini-pro",
		Model: "gemini-1.5-pro",
	}

	opts, err := getProviderOptions(conf, provider, model)
	require.NoError(t, err)
	assert.Equal(t, "test-api-key", opts.APIKey)
	assert.Equal(t, genai.BackendGeminiAPI, opts.Backend)
}

func TestGoogle_GetProviderOptions_UnsupportedConfig(t *testing.T) {
	conf := config.NewConfig()
	provider := &config.ProviderConfig{
		Name:   "test-google",
		Config: "unsupported-type",
		Key:    "test-api-key",
	}
	model := &config.AIModel{
		Name:  "some-model",
		Model: "some-model",
	}

	_, err := getProviderOptions(conf, provider, model)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported provider config type")
}

// --- shared test-server helpers ---

func googleTestUsageMetadata() *genai.GenerateContentResponseUsageMetadata {
	return &genai.GenerateContentResponseUsageMetadata{
		CandidatesTokenCount: 1,
		PromptTokenCount:     5,
		TotalTokenCount:      6,
	}
}

func googleMarshalGenerateContentResponse(resp *genai.GenerateContentResponse) string {
	body, err := json.Marshal(resp)
	if err != nil {
		panic(err)
	}
	return string(body)
}

func googleSSEEvent(resp *genai.GenerateContentResponse) string {
	return "data: " + googleMarshalGenerateContentResponse(resp) + "\n\n"
}

func googleTextGenerateContentResponse(text, finishReason string) *genai.GenerateContentResponse {
	return &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content: &genai.Content{
				Role:  genai.RoleModel,
				Parts: []*genai.Part{{Text: text}},
			},
			FinishReason: genai.FinishReason(finishReason),
			Index:        0,
		}},
		UsageMetadata: googleTestUsageMetadata(),
	}
}

// googleSSEResponse returns one Gemini SSE event (data: {...}\n\n) containing text.
func googleSSEResponse(text string) string {
	return googleSSEResponseWithFinishReason(text, "STOP")
}

func googleSSEResponseWithFinishReason(text, finishReason string) string {
	return googleSSEEvent(googleTextGenerateContentResponse(text, finishReason))
}

func googleSSEFunctionCallResponse(name string, args map[string]any) string {
	return googleSSEFunctionCallResponseWithThoughtSignature(name, args, "")
}

func googleSSEFunctionCallResponseWithThoughtSignature(name string, args map[string]any, thoughtSignature string) string {
	part := &genai.Part{
		FunctionCall: &genai.FunctionCall{
			Name: name,
			Args: args,
		},
	}
	if thoughtSignature != "" {
		part.ThoughtSignature = []byte(thoughtSignature)
	}
	return googleSSEEvent(&genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content: &genai.Content{
				Role:  genai.RoleModel,
				Parts: []*genai.Part{part},
			},
			FinishReason: genai.FinishReasonStop,
			Index:        0,
		}},
		UsageMetadata: googleTestUsageMetadata(),
	})
}

// googleJSONResponse returns a non-streaming Gemini API response body.
func googleJSONResponse(text string) string {
	return googleMarshalGenerateContentResponse(googleTextGenerateContentResponse(text, "STOP"))
}

// newGoogleFakeServer creates a test HTTP server that dispatches on path:
//   - paths containing "streamGenerateContent" → SSE (text/event-stream)
//   - everything else (generateContent) → JSON
func newGoogleFakeServer(t *testing.T, sseBody, jsonBody string) *httptest.Server {
	t.Helper()
	return newGoogleSequenceFakeServer(t, []string{sseBody}, jsonBody)
}

// newGoogleSequenceFakeServer returns different SSE bodies on successive streamGenerateContent calls.
func newGoogleSequenceFakeServer(t *testing.T, sseBodies []string, jsonBody string) *httptest.Server {
	t.Helper()
	server, _ := newGoogleSequenceFakeServerCapturing(t, sseBodies, jsonBody)
	return server
}

// newGoogleSequenceFakeServerCapturing is like newGoogleSequenceFakeServer but also
// returns the decoded JSON bodies of each streamGenerateContent request.
func newGoogleSequenceFakeServerCapturing(t *testing.T, sseBodies []string, jsonBody string) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	streamCall := 0
	captured := make([]map[string]any, 0, len(sseBodies))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "streamGenerateContent") {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decoding streamGenerateContent body: %v", err)
			} else {
				captured = append(captured, body)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if streamCall >= len(sseBodies) {
				t.Errorf("unexpected streamGenerateContent call #%d", streamCall+1)
				fmt.Fprint(w, googleSSEResponse("unexpected stream response"))
			} else {
				fmt.Fprint(w, sseBodies[streamCall])
				streamCall++
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, jsonBody)
	}))
	return server, &captured
}

// newGoogleTestClientForServer creates a genai.Client pointed at serverURL.
func newGoogleTestClientForServer(t *testing.T, serverURL string) *genai.Client {
	t.Helper()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:  "test-key",
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL: serverURL,
		},
	})
	require.NoError(t, err)
	return client
}

// --- SendChat early return (empty query) ---

func TestGoogle_SendChat_EmptyQuery(t *testing.T) {
	// client is nil — lazy init only happens after query check,
	// so empty query returns before touching the client
	p := &GoogleAIProvider{}
	store := &googleTestStore{enabled: true}
	kialiInterface := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		kialiInterface.Request,
		types.AIRequest{ConversationID: "conv-1", Query: ""},
		kialiInterface, store,
	)

	require.Len(t, chunks, 1)
	assert.Contains(t, chunks[0], "error")
	assert.Contains(t, chunks[0], "query is required")
}

func TestGoogle_SendChat_LazyClientCreationError(t *testing.T) {
	// p.client is nil; config has no API key so genai.NewClient returns an error
	p := &GoogleAIProvider{
		config: genai.ClientConfig{
			Backend: genai.BackendGeminiAPI,
			// APIKey intentionally empty → NewClient fails
		},
		model: "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-1", Query: "hello"},
		ki, store,
	)

	require.NotEmpty(t, chunks)
	allChunks := strings.Join(chunks, "")
	assert.Contains(t, allChunks, "error")
}

func TestGoogle_SendChat_TextResponse(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	server := newGoogleFakeServer(t,
		googleSSEResponse("Hello from Gemini"),
		"",
	)
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	usage := p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-1", Query: "hello"},
		ki, store,
	)

	allChunks := strings.Join(chunks, "")
	assert.Contains(t, allChunks, `"event":"start"`)
	assert.Contains(t, allChunks, "Hello from Gemini")
	assert.Contains(t, allChunks, `"event":"end"`)
	assert.Equal(t, types.NewTokenUsage(5, 1, 6), usage)
}

func TestGoogle_SendChat_StoresConversation(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	server := newGoogleFakeServer(t, googleSSEResponse("Response text"), "")
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	p.SendChat(
		func(_ string) {},
		ki.Request,
		types.AIRequest{ConversationID: "conv-store", Query: "hello"},
		ki, store,
	)

	stored := store.conversations["session-1:conv-store"]
	require.NotNil(t, stored)
	// system + user + assistant
	require.GreaterOrEqual(t, len(stored.Conversation), 2)
	assert.Equal(t, "user", stored.Conversation[1].Role)
	assert.Equal(t, "hello", stored.Conversation[1].Content)
}

func TestGoogle_SendChat_MaxTokens_SetsTruncatedEndEvent(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	server := newGoogleFakeServer(t, googleSSEResponseWithFinishReason("Partial answer", "MAX_TOKENS"), "")
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-trunc", Query: "hello"},
		ki, store,
	)

	allChunks := strings.Join(chunks, "")
	assert.Contains(t, allChunks, `"truncated":true`)
	assert.Contains(t, allChunks, "Partial answer")

	stored := store.conversations["session-1:conv-trunc"]
	require.NotNil(t, stored)
	// Truncated turns are not persisted so Gemini cannot continue them on the next query.
	require.Len(t, stored.Conversation, 1)
	assert.Equal(t, "system", stored.Conversation[0].Role)
}

func TestGoogle_SendChat_MaxTokensWithoutText_SetsTruncatedEndEvent(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	server := newGoogleFakeServer(t, googleSSEResponseWithFinishReason("", "MAX_TOKENS"), "")
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-trunc-empty", Query: "hello"},
		ki, store,
	)

	allChunks := strings.Join(chunks, "")
	assert.Contains(t, allChunks, `"truncated":true`)
}

func TestGoogle_SendChat_ToolCallThenMaxTokens_RollsBackConversation(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	server := newGoogleSequenceFakeServer(t, []string{
		googleSSEFunctionCallResponse("get_referenced_docs", map[string]any{"keywords": "istio"}),
		googleSSEResponseWithFinishReason("Partial answer after tools", "MAX_TOKENS"),
	}, "")
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-1.5-pro",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-tools-trunc", Query: "show me istio docs"},
		ki, store,
	)

	allChunks := strings.Join(chunks, "")
	assert.Contains(t, allChunks, `"truncated":true`)
	assert.Contains(t, allChunks, "Partial answer after tools")

	stored := store.conversations["session-1:conv-tools-trunc"]
	require.NotNil(t, stored)
	require.Len(t, stored.Conversation, 1)
	assert.Equal(t, "system", stored.Conversation[0].Role)
}

func TestGoogle_mergeStreamedModelParts_preservesThoughtSignature(t *testing.T) {
	sig := []byte("opaque-thought-sig")
	chunks := []*genai.GenerateContentResponse{
		{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{{
						FunctionCall: &genai.FunctionCall{
							Name: "get_mesh_status",
							ID:   "call_1",
						},
					}},
				},
				FinishReason: genai.FinishReasonStop,
			}},
		},
		{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{{
						ThoughtSignature: sig,
						FunctionCall: &genai.FunctionCall{
							Name: "get_mesh_status",
							ID:   "call_1",
						},
					}},
				},
				FinishReason: genai.FinishReasonStop,
			}},
		},
	}

	merged := googleMergeStreamedModelParts(chunks)
	require.NotNil(t, merged)
	require.Len(t, merged.Parts, 1)
	require.NotNil(t, merged.Parts[0].FunctionCall)
	assert.Equal(t, "get_mesh_status", merged.Parts[0].FunctionCall.Name)
	assert.Equal(t, sig, merged.Parts[0].ThoughtSignature)
}

// TestGoogle_mergeStreamedModelParts_dropsDataLessParts reproduces the 400
// "required oneof field 'data' must have one initialized field": Gemini can
// stream parts that carry only a ThoughtSignature (or empty text). They must
// not be replayed, and the signature must move to the FunctionCall part.
func TestGoogle_mergeStreamedModelParts_dropsDataLessParts(t *testing.T) {
	sig := []byte("stray-thought-sig")
	chunks := []*genai.GenerateContentResponse{
		{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{
						{Text: "Let me check."},
						{ThoughtSignature: sig},
						{Text: ""},
						{
							FunctionCall: &genai.FunctionCall{
								Name: "get_mesh_status",
								ID:   "call_1",
							},
						},
					},
				},
				FinishReason: genai.FinishReasonStop,
			}},
		},
	}

	merged := googleMergeStreamedModelParts(chunks)
	require.NotNil(t, merged)
	require.Len(t, merged.Parts, 2)
	assert.Equal(t, "Let me check.", merged.Parts[0].Text)
	require.NotNil(t, merged.Parts[1].FunctionCall)
	assert.Equal(t, sig, merged.Parts[1].ThoughtSignature)
	for _, p := range merged.Parts {
		assert.True(t, googlePartHasData(p), "no data-less parts may be replayed")
	}
}

func TestGoogle_mergeStreamedModelParts_emptyTurnReturnsNil(t *testing.T) {
	chunks := []*genai.GenerateContentResponse{
		{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Role:  genai.RoleModel,
					Parts: []*genai.Part{{Text: ""}, {ThoughtSignature: []byte("sig")}},
				},
				FinishReason: genai.FinishReasonStop,
			}},
		},
	}
	assert.Nil(t, googleMergeStreamedModelParts(chunks))
	assert.Nil(t, googleModelContentFromText("  "))
}

// TestGoogle_SendChat_ToolFollowUpSendsOnlyFunctionResponse ensures the turn after a
// model FunctionCall contains FunctionResponse parts only, while the prior model turn
// (with FunctionCall + ThoughtSignature) is present in the request history.
func TestGoogle_SendChat_ToolFollowUpSendsOnlyFunctionResponse(t *testing.T) {
	require.NoError(t, mcp.LoadTools())

	const thoughtSig = "opaque-thought-sig"
	server, captured := newGoogleSequenceFakeServerCapturing(t, []string{
		googleSSEFunctionCallResponseWithThoughtSignature("get_referenced_docs", map[string]any{"keywords": "istio"}, thoughtSig),
		googleSSEResponse("Docs summarized."),
	}, "")
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		conf:   config.NewConfig(),
		model:  "gemini-2.5-flash",
	}
	store := &googleTestStore{enabled: true}
	ki := newGoogleTestKialiInterface("session-1")

	var chunks []string
	p.SendChat(
		func(chunk string) { chunks = append(chunks, chunk) },
		ki.Request,
		types.AIRequest{ConversationID: "conv-fc-order", Query: "show me istio docs"},
		ki, store,
	)

	allChunks := strings.Join(chunks, "")
	assert.NotContains(t, allChunks, `"event":"error"`)
	assert.Contains(t, allChunks, "Docs summarized.")
	require.Len(t, *captured, 2, "expected user query turn then function-response turn")

	contents, ok := (*captured)[1]["contents"].([]any)
	require.True(t, ok, "second request must include contents")
	require.GreaterOrEqual(t, len(contents), 3, "user query, model functionCall, user functionResponse")

	modelTurn, ok := contents[len(contents)-2].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "model", modelTurn["role"])
	modelParts, ok := modelTurn["parts"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, modelParts)
	foundCallWithSig := false
	for i, raw := range modelParts {
		part, ok := raw.(map[string]any)
		require.True(t, ok, "model part %d", i)
		if _, hasCall := part["functionCall"]; !hasCall {
			continue
		}
		sig, hasSig := part["thoughtSignature"]
		assert.True(t, hasSig, "model functionCall must replay thoughtSignature")
		assert.NotEmpty(t, sig)
		foundCallWithSig = true
	}
	assert.True(t, foundCallWithSig, "second request must include prior model functionCall")

	last, ok := contents[len(contents)-1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "user", last["role"])
	parts, ok := last["parts"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, parts)

	for i, raw := range parts {
		part, ok := raw.(map[string]any)
		require.True(t, ok, "part %d", i)
		_, hasCall := part["functionCall"]
		_, hasResp := part["functionResponse"]
		assert.False(t, hasCall, "part %d must not echo functionCall in the user turn", i)
		assert.True(t, hasResp, "part %d must be a functionResponse", i)
	}
}

// --- ProviderToConversation positive case ---

func TestGoogle_ProviderToConversation_ValidResponse(t *testing.T) {
	p := &GoogleAIProvider{}

	// Build a minimal GenerateContentResponse via the server path
	server := newGoogleFakeServer(t, "", googleJSONResponse("summary text"))
	defer server.Close()

	client := newGoogleTestClientForServer(t, server.URL)
	chat, err := client.Chats.Create(context.Background(), "gemini-1.5-pro", nil, nil)
	require.NoError(t, err)

	resp, err := chat.SendMessage(context.Background(), genai.Part{Text: "summarize"})
	require.NoError(t, err)
	require.NotNil(t, resp)

	result := p.ProviderToConversation(resp)
	assert.Equal(t, "summary text", result.Content)
	assert.Equal(t, genai.RoleModel, result.Role)
}

// --- ReduceConversation ---

func TestGoogle_ReduceConversation_BelowThreshold(t *testing.T) {
	p := &GoogleAIProvider{}
	ptr := &types.Conversation{
		Conversation: []types.ConversationMessage{
			{Role: "system", Content: "system"},
			{Role: "user", Content: "q1"},
		},
	}
	originalLen := len(ptr.Conversation)
	p.ReduceConversation(context.Background(), ptr, 10)
	assert.Len(t, ptr.Conversation, originalLen)
}

func TestGoogle_ReduceConversation_SummarizesLongConversation(t *testing.T) {
	server := newGoogleFakeServer(t, "", googleJSONResponse("This is the summary."))
	defer server.Close()

	p := &GoogleAIProvider{
		client: newGoogleTestClientForServer(t, server.URL),
		model:  "gemini-1.5-pro",
	}
	messages := []types.ConversationMessage{{Role: "system", Content: types.SystemInstruction}}
	for i := 0; i < 5; i++ {
		messages = append(messages,
			types.ConversationMessage{Role: "user", Content: fmt.Sprintf("q%d", i)},
			types.ConversationMessage{Role: "assistant", Content: fmt.Sprintf("a%d", i)},
		)
	}
	ptr := &types.Conversation{Conversation: messages}

	p.ReduceConversation(context.Background(), ptr, 5)

	summaryFound := false
	for _, msg := range ptr.Conversation {
		if msg.Role == "system" && msg.Content != types.SystemInstruction && len(msg.Content) > 10 {
			assert.Contains(t, msg.Content, "Summary")
			summaryFound = true
		}
	}
	assert.True(t, summaryFound, "expected a summary system message to be injected")
}
