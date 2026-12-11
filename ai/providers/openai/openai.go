package openai_provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"

	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/ai/providers"
	"github.com/kiali/kiali/ai/types"
	"github.com/kiali/kiali/log"
)

func (p *OpenAIProvider) GetName() string {
	return "OpenAI"
}

func (p *OpenAIProvider) SendChat(onChunk func(chunk string), r *http.Request, req types.AIRequest, kialiInterface *mcputil.KialiInterface, aiStore types.AIStore) types.TokenUsage {
	if req.Query == "" {
		providers.StreamError(onChunk, "query is required")
		return types.TokenUsage{}
	}

	ctx := kialiInterface.Request.Context()
	ptr, sessionID := providers.GetStoreConversation(kialiInterface.Request, &req, aiStore, p.InitializeConversation)
	// Index before the user message added for this request; used to roll back the
	// turn when the model stops with finish_reason=length so the next query does not continue it.
	turnBaseLen := len(ptr.Conversation) - 1
	providers.SendStreamEvent(onChunk, providers.LLM_START_EVENT, types.StreamStartData{ConversationID: req.ConversationID})
	providers.Log(p, providers.LogLevelDebug, "Conversation", "OpenAI provider conversation ID: %s with model: %s and session ID: %s", req.ConversationID, p.model, sessionID)

	for i, msg := range ptr.Conversation {
		contentPreview := msg.Content
		if len(contentPreview) > 100 {
			contentPreview = contentPreview[:100] + "..."
		}
		providers.Log(p, providers.LogLevelDebug, "Conversation", " Message =>[%d] [Role %s] Content=%q", i, msg.Role, contentPreview)
	}

	// We keep OpenAI-native messages for the iterative tool loop.
	// The persisted conversation will include only the user prompts and final assistant answer.
	usage := types.TokenUsage{}
	responseTruncated := false
	checkStreamTruncated := func(finishReason string, streamedText string) {
		if finishReason != "length" {
			return
		}
		if strings.TrimSpace(streamedText) == "" {
			providers.Log(p, providers.LogLevelWarn, "Content", "OpenAI response hit length limit with no streamed text")
		}
		responseTruncated = true
	}
	params := openai.ChatCompletionNewParams{
		Model:    p.model,
		Messages: p.ConversationToProvider(ptr.Conversation).([]openai.ChatCompletionMessageParamUnion),
		Tools:    p.GetToolDefinitions().([]openai.ChatCompletionToolUnionParam),
		// Disable parallel tool calls: when the model issues multiple calls in a
		// single turn the openai-go streaming accumulator concatenates their names
		// and arguments at index 0, producing invalid JSON that fails to parse.
		ParallelToolCalls: openai.Bool(false),
		StreamOptions:     openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)},
	}
	if p.needsNoReasoningEffort() {
		params.ReasoningEffort = shared.ReasoningEffortNone
	}

	// streamTurn executes one OpenAI streaming request.
	// Uses a manual ID-keyed accumulator to handle providers that return parallel
	// tool calls at the same stream Index (which the SDK accumulator merges incorrectly).
	streamTurn := func(ctx context.Context, onChunk func(string)) (string, []types.StreamToolCallData, error) {
		stream := p.client.Chat.Completions.NewStreaming(ctx, params)
		// Some reasoning models reject function tools unless reasoning_effort is "none". The
		// request fails before anything is streamed, so retry once with it and remember the
		// model for later requests. It is not sent by default because other models reject it.
		retriedWithoutReasoning := false
		if err := stream.Err(); err != nil && params.ReasoningEffort == "" && isToolsWithReasoningEffortError(err) {
			providers.Log(p, providers.LogLevelInfo, "Content", "Model %s rejects function tools with reasoning, retrying with reasoning_effort=none", p.model)
			_ = stream.Close()
			params.ReasoningEffort = shared.ReasoningEffortNone
			stream = p.client.Chat.Completions.NewStreaming(ctx, params)
			retriedWithoutReasoning = true
		}

		accumulator := newToolCallAccumulator()
		text := ""
		tokenID := 0
		turnUsage := types.TokenUsage{}
		sawTurnUsage := false
		lastFinishReason := ""

		for stream.Next() {
			chunk := stream.Current()
			if chunk.Usage.TotalTokens > 0 || chunk.Usage.PromptTokens > 0 || chunk.Usage.CompletionTokens > 0 {
				turnUsage = types.NewTokenUsage(chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens, chunk.Usage.TotalTokens)
				sawTurnUsage = turnUsage.HasTokens()
			}
			if len(chunk.Choices) == 0 {
				continue
			}
			if chunk.Choices[0].FinishReason != "" {
				lastFinishReason = chunk.Choices[0].FinishReason
			}
			delta := chunk.Choices[0].Delta
			if delta.Content != "" {
				providers.SendStreamEvent(onChunk, providers.LLM_TOKEN_EVENT, types.StreamTokenData{ID: tokenID, Token: delta.Content})
				text += delta.Content
				tokenID++
			}
			for _, tc := range delta.ToolCalls {
				accumulator.add(tc)
			}
		}
		if err := stream.Err(); err != nil {
			// Benign SDK-internal context cleanup — treat as successful completion.
			if ctx.Err() == nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				providers.Log(p, providers.LogLevelDebug, "Content", "OpenAI stream completed with internal SDK context cleanup — not an error")
			} else {
				// Keep tokens already reported for this turn so a later abort still
				// records them on the session.
				if sawTurnUsage {
					usage.Add(turnUsage)
				}
				return text, nil, enrichAPIError(err)
			}
		} else if retriedWithoutReasoning {
			p.rememberNoReasoningEffort()
		}
		checkStreamTruncated(lastFinishReason, text)
		if text != "" {
			textPreview := text
			if len(textPreview) > 400 {
				textPreview = textPreview[:400] + "..."
			}
			providers.Log(p, providers.LogLevelDebug, "Content", "Response content (%d chars): %s", len(text), textPreview)
		}
		if sawTurnUsage {
			usage.Add(turnUsage)
		}

		// Build sorted tool-call slice and append the assistant message to params.
		rawCallsOrdered := accumulator.calls()
		var rawCalls []openai.ChatCompletionMessageToolCallUnion
		for _, rc := range rawCallsOrdered {
			if strings.TrimSpace(rc.name) == "" {
				// Keep the failure visible instead of silently dropping the call,
				// which would leave the tool-call ID without a matching response.
				providers.Log(p, providers.LogLevelWarn, "ToolCalls", "Dropping tool call %q with empty function name (accumulated arguments: %d bytes)", rc.id, len(rc.arguments))
				continue
			}
			_, toolCallUnion, err := mergeToolCallResponsePart(rc)
			if err != nil {
				return text, nil, fmt.Errorf("merge tool call %q: %w", rc.id, err)
			}
			rawCalls = append(rawCalls, toolCallUnion)
		}
		if len(rawCalls) > 0 {
			rawNames := make([]string, len(rawCalls))
			for i, tc := range rawCalls {
				rawNames[i] = fmt.Sprintf("%s(args=%d bytes)", tc.Function.Name, len(tc.Function.Arguments))
			}
			providers.Log(p, providers.LogLevelDebug, "ToolCalls", "Raw tool calls from model (count=%d): [%s]", len(rawCalls), strings.Join(rawNames, " | "))

			assistant := openai.ChatCompletionAssistantMessageParam{
				ToolCalls: make([]openai.ChatCompletionMessageToolCallUnionParam, 0, len(rawCalls)),
			}
			for _, tc := range rawCalls {
				assistant.ToolCalls = append(assistant.ToolCalls, tc.ToParam())
			}
			params.Messages = append(params.Messages, openai.ChatCompletionMessageParamUnion{OfAssistant: &assistant})
		}

		toolCalls, _, err := p.TransformToolCallToToolsProcessor(rawCalls)
		if err != nil {
			providers.Log(p, providers.LogLevelError, "ToolCalls", "Failed to parse tool call arguments: %v", err)
			return text, nil, err
		}
		return text, toolCalls, nil
	}

	// prepareNextTurn appends successful tool results to params for the next iteration.
	prepareNextTurn := func(_ context.Context, _ []types.StreamToolCallData, toolResults []types.StreamToolResultData, _ bool, _ func(string)) (bool, string) {
		// Even excluded tools must produce a tool response for OpenAI; otherwise the
		// next model call fails with "missing tool responses".
		for _, tr := range toolResults {
			if strings.TrimSpace(tr.Content) != "" {
				providers.Log(p, providers.LogLevelDebug, "ToolResult", "Tool result added (ID:%s)", tr.ID)
				params.Messages = append(params.Messages, openai.ToolMessage(tr.Content, tr.ID))
			}
		}
		// Always continue: Gemini via the OpenAI-compatible endpoint emits its
		// closing text (and sometimes further tool calls) only after receiving the
		// response of an excluded helper like get_action_ui. Stopping here would
		// lose the final answer. The loop ends naturally when the model stops
		// issuing tool calls, capped by MaxToolIterations.
		return true, ""
	}

	responseContent, actions, referencedDocs, aborted := providers.RunChatLoop(p, ctx, kialiInterface, onChunk, streamTurn, prepareNextTurn, p.conf.AI.ChatAI.MaxToolIterations)
	if aborted {
		// Tool-limit and stream failures still consumed tokens. Return them so the
		// handler can store session usage the same way a completed chat does.
		return usage
	}

	if responseTruncated {
		ptr.Mu.Lock()
		ptr.Conversation = ptr.Conversation[:turnBaseLen]
		ptr.Mu.Unlock()
	} else if responseContent != "" {
		ptr.Mu.Lock()
		ptr.Conversation = append(ptr.Conversation, types.ConversationMessage{
			Content: responseContent, Name: "", Param: nil, Role: "assistant",
		})
		ptr.Mu.Unlock()
	}

	providers.StoreConversation(p, ctx, aiStore, ptr, sessionID, req)
	providers.Log(p, providers.LogLevelDebug, "Response", "Response for conversation ID: %s", req.ConversationID)
	providers.SendStreamEvent(onChunk, providers.LLM_END_EVENT, types.StreamEndData{
		Actions:             actions,
		ReferencedDocuments: referencedDocs,
		Truncated:           responseTruncated,
	})
	return usage
}

func (p *OpenAIProvider) InitializeConversation(ptr *types.Conversation, req types.AIRequest) {
	if ptr == nil {
		return
	}
	systemInstruction := types.GetSystemInstruction(req.InteractionMode)
	if len(ptr.Conversation) == 0 {
		ptr.Conversation = []types.ConversationMessage{{
			Content: systemInstruction,
			Name:    "",
			Param:   openai.SystemMessage(systemInstruction).GetContent().AsAny(),
			Role:    "system",
		}}
	} else if ptr.Conversation[0].Role == "system" {
		// Keep system message in sync with the current interaction mode so that
		// mid-conversation mode switches take effect without losing history.
		ptr.Conversation[0].Content = systemInstruction
		ptr.Conversation[0].Param = openai.SystemMessage(systemInstruction).GetContent().AsAny()
	}
	ptr.Conversation = append(ptr.Conversation, types.ConversationMessage{
		Content: req.Query,
		Name:    "",
		Param:   nil,
		Role:    "user",
	})
}

func (p *OpenAIProvider) ReduceConversation(ctx context.Context, ptr *types.Conversation, reduceThreshold int) {
	instructions, toSummarize, recentMessages, ok := providers.SplitConversationForReduction(ptr.Conversation, reduceThreshold, 4)
	if !ok {
		return
	}

	resp, err := p.client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model: openai.ChatModel(p.model),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage("You are a technical assistant for Kiali (Istio Service Mesh). Summarize the preceding troubleshooting steps, tool outputs, and user intents into a concise technical summary. Preserve key findings like pod names, error codes, or metrics."),
			openai.UserMessage(fmt.Sprintf("Summarize the following chat history: %+v", toSummarize)),
		},
	})
	if err != nil {
		log.Warningf("[Chat AI] Failed to reduce conversation: %v", err)
		return // Return original if summary fails
	}

	if len(resp.Choices) == 0 {
		log.Warningf("[Chat AI] OpenAI returned no choices during conversation reduction")
		return
	}

	summary := resp.Choices[0].Message.Content

	var reduced []types.ConversationMessage
	reduced = append(reduced, instructions...)
	summaryContent := fmt.Sprintf("Summary of previous interactions: %s", summary)
	reduced = append(reduced, types.ConversationMessage{
		Content: summaryContent,
		Name:    "",
		Param:   nil,
		Role:    "system",
	})
	reduced = append(reduced, recentMessages...)
	ptr.Mu.Lock()
	ptr.Conversation = reduced
	ptr.Mu.Unlock()
}

func (p *OpenAIProvider) ProviderToConversation(providerMessage interface{}) types.ConversationMessage {
	chatCompletionMessage, ok := providerMessage.(openai.ChatCompletion)
	if !ok {
		return types.ConversationMessage{}
	}
	msg := chatCompletionMessage.Choices[0].Message
	var param interface{} = msg.ToParam()
	return types.ConversationMessage{
		Content: msg.Content,
		Role:    string(msg.Role),
		Name:    chatCompletionMessage.ID,
		Param:   param,
	}
}
func (p *OpenAIProvider) ConversationToProvider(conversation []types.ConversationMessage) interface{} {
	params := make([]openai.ChatCompletionMessageParamUnion, 0, len(conversation))
	for _, msg := range conversation {
		switch msg.Role {
		case "system":
			params = append(params, openai.SystemMessage(msg.Content))
		case "user":
			params = append(params, openai.UserMessage(msg.Content))
		case "tool":
			params = append(params, openai.AssistantMessage(msg.Content))
		default:
			params = append(params, openai.AssistantMessage(msg.Content))
		}
	}
	return params
}

// modelsWithoutReasoningEffort holds the provider/model keys that need reasoning_effort "none"
// to accept function tools. A provider is created per request, so it can't hold this itself.
var modelsWithoutReasoningEffort sync.Map

func (p *OpenAIProvider) reasoningEffortKey() string {
	return p.providerName + "/" + p.model
}

func (p *OpenAIProvider) needsNoReasoningEffort() bool {
	_, ok := modelsWithoutReasoningEffort.Load(p.reasoningEffortKey())
	return ok
}

func (p *OpenAIProvider) rememberNoReasoningEffort() {
	modelsWithoutReasoningEffort.Store(p.reasoningEffortKey(), struct{}{})
}

// isToolsWithReasoningEffortError reports whether err is the API rejecting function tools
// because of the model's reasoning effort, such as gpt-6-luna on /v1/chat/completions:
// "Function tools with reasoning_effort are not supported for gpt-6-luna in /v1/chat/completions.
// To use function tools, use /v1/responses or set reasoning_effort to 'none'."
func isToolsWithReasoningEffortError(err error) bool {
	var aerr *openai.Error
	if !errors.As(err, &aerr) || aerr.StatusCode != http.StatusBadRequest {
		return false
	}
	msg := strings.ToLower(aerr.Message)
	return strings.Contains(msg, "function tools") && strings.Contains(msg, "reasoning_effort") && strings.Contains(msg, "not supported")
}

// enrichAPIError extracts a human-readable reason from an *openai.Error so
// the user sees the actual API message rather than the opaque HTTP status line.
//
// Resolution order:
//  1. aerr.Message — structured field parsed by the SDK from "error.message".
//  2. aerr.Response.Body — the SDK repopulates the response body with the raw
//     bytes after reading it, so we can read it here as a fallback when the
//     SDK could not parse the structured Message field (e.g. when the provider
//     uses a non-OpenAI error envelope).
//  3. The original err — unchanged fallback.
func enrichAPIError(err error) error {
	var aerr *openai.Error
	if !errors.As(err, &aerr) {
		return err
	}
	if aerr.Message != "" {
		return fmt.Errorf("API error %d (%s): %s", aerr.StatusCode, http.StatusText(aerr.StatusCode), aerr.Message)
	}
	if aerr.Response != nil && aerr.Response.Body != nil {
		body, readErr := io.ReadAll(aerr.Response.Body)
		if readErr == nil && len(body) > 0 {
			return fmt.Errorf("API error %d (%s): %s", aerr.StatusCode, http.StatusText(aerr.StatusCode), strings.TrimSpace(string(body)))
		}
	}
	return err
}
