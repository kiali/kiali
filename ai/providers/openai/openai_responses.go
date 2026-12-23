package openai_provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/kiali/kiali/ai/mcp"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/ai/providers"
	"github.com/kiali/kiali/ai/types"
)

// requiresOpenAIResponsesAPI reports whether model must use /v1/responses for
// function tools. GPT-6.* families reject tools on Chat Completions.
func requiresOpenAIResponsesAPI(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "gpt-6")
}

func (p *OpenAIProvider) usesResponsesAPI() bool {
	return p != nil && requiresOpenAIResponsesAPI(p.model)
}

func (p *OpenAIProvider) sendChatResponses(onChunk func(chunk string), req types.AIRequest, kialiInterface *mcputil.KialiInterface, aiStore types.AIStore) types.TokenUsage {
	ctx := kialiInterface.Request.Context()
	ptr, sessionID := providers.GetStoreConversation(kialiInterface.Request, &req, aiStore, p.InitializeConversation)
	turnBaseLen := len(ptr.Conversation) - 1
	providers.SendStreamEvent(onChunk, providers.LLM_START_EVENT, types.StreamStartData{ConversationID: req.ConversationID})
	providers.Log(p, providers.LogLevelDebug, "Conversation", "OpenAI Responses API conversation ID: %s with model: %s and session ID: %s", req.ConversationID, p.model, sessionID)

	for i, msg := range ptr.Conversation {
		contentPreview := msg.Content
		if len(contentPreview) > 100 {
			contentPreview = contentPreview[:100] + "..."
		}
		providers.Log(p, providers.LogLevelDebug, "Conversation", " Message =>[%d] [Role %s] Content=%q", i, msg.Role, contentPreview)
	}

	usage := types.TokenUsage{}
	responseTruncated := false

	instructions, inputItems := conversationToResponsesInput(ptr.Conversation)
	params := responses.ResponseNewParams{
		Model:             p.model,
		Tools:             p.getResponsesTools(),
		ParallelToolCalls: openai.Bool(false),
		Input: responses.ResponseNewParamsInputUnion{
			OfInputItemList: inputItems,
		},
	}
	if instructions != "" {
		params.Instructions = openai.String(instructions)
	}
	p.applyResponsesReasoning(&params)

	var previousResponseID string
	var pendingToolOutputs []responses.ResponseInputItemUnionParam

	streamTurn := func(ctx context.Context, onChunk func(string)) (string, []types.StreamToolCallData, error) {
		turnParams := params
		if previousResponseID != "" {
			turnParams.PreviousResponseID = openai.String(previousResponseID)
			turnParams.Input = responses.ResponseNewParamsInputUnion{
				OfInputItemList: pendingToolOutputs,
			}
			// Instructions are not carried across previous_response_id turns.
			if instructions != "" {
				turnParams.Instructions = openai.String(instructions)
			}
		}

		stream := p.client.Responses.NewStreaming(ctx, turnParams)
		defer func() { _ = stream.Close() }()

		text := ""
		tokenID := 0
		turnUsage := types.TokenUsage{}
		sawTurnUsage := false
		var toolCalls []types.StreamToolCallData
		incompleteReason := ""

		for stream.Next() {
			event := stream.Current()
			switch event.Type {
			case "response.output_text.delta":
				delta := event.AsResponseOutputTextDelta().Delta
				if delta == "" {
					continue
				}
				providers.SendStreamEvent(onChunk, providers.LLM_TOKEN_EVENT, types.StreamTokenData{ID: tokenID, Token: delta})
				text += delta
				tokenID++
			case "response.output_item.done":
				item := event.AsResponseOutputItemDone().Item
				if item.Type != "function_call" {
					continue
				}
				call := item.AsFunctionCall()
				tc, err := responsesFunctionCallToToolData(call)
				if err != nil {
					return text, nil, err
				}
				toolCalls = append(toolCalls, tc)
			case "response.completed":
				completed := event.AsResponseCompleted()
				previousResponseID = completed.Response.ID
				if u := completed.Response.Usage; u.TotalTokens > 0 || u.InputTokens > 0 || u.OutputTokens > 0 {
					turnUsage = types.NewTokenUsage(u.InputTokens, u.OutputTokens, u.TotalTokens)
					sawTurnUsage = turnUsage.HasTokens()
				}
			case "response.incomplete":
				incomplete := event.AsResponseIncomplete()
				previousResponseID = incomplete.Response.ID
				incompleteReason = incomplete.Response.IncompleteDetails.Reason
				if u := incomplete.Response.Usage; u.TotalTokens > 0 || u.InputTokens > 0 || u.OutputTokens > 0 {
					turnUsage = types.NewTokenUsage(u.InputTokens, u.OutputTokens, u.TotalTokens)
					sawTurnUsage = turnUsage.HasTokens()
				}
			case "response.failed":
				failed := event.AsResponseFailed()
				msg := failed.Response.Error.Message
				if msg == "" {
					msg = "OpenAI Responses request failed"
				}
				return text, nil, fmt.Errorf("API error: %s", msg)
			}
		}
		if err := stream.Err(); err != nil {
			if ctx.Err() == nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				providers.Log(p, providers.LogLevelDebug, "Content", "OpenAI Responses stream completed with internal SDK context cleanup — not an error")
			} else {
				if sawTurnUsage {
					usage.Add(turnUsage)
				}
				return text, nil, enrichAPIError(err)
			}
		}

		if incompleteReason != "" {
			if strings.TrimSpace(text) == "" {
				providers.Log(p, providers.LogLevelWarn, "Content", "OpenAI Responses incomplete (%s) with no streamed text", incompleteReason)
			} else {
				providers.Log(p, providers.LogLevelWarn, "Content", "OpenAI Responses incomplete (%s)", incompleteReason)
			}
			responseTruncated = true
		}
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
		if len(toolCalls) > 0 {
			names := make([]string, len(toolCalls))
			for i, tc := range toolCalls {
				names[i] = fmt.Sprintf("%s(args=%d keys)", tc.Name, len(tc.Args))
			}
			providers.Log(p, providers.LogLevelDebug, "ToolCalls", "Raw tool calls from model (count=%d): [%s]", len(toolCalls), strings.Join(names, " | "))
		}
		pendingToolOutputs = nil
		return text, toolCalls, nil
	}

	prepareNextTurn := func(_ context.Context, _ []types.StreamToolCallData, toolResults []types.StreamToolResultData, _ bool, _ func(string)) (bool, string) {
		pendingToolOutputs = pendingToolOutputs[:0]
		for _, tr := range toolResults {
			content := tr.Content
			if strings.TrimSpace(content) == "" {
				content = "{}"
			}
			providers.Log(p, providers.LogLevelDebug, "ToolResult", "Tool result added (ID:%s)", tr.ID)
			pendingToolOutputs = append(pendingToolOutputs, responses.ResponseInputItemParamOfFunctionCallOutput(tr.ID, content))
		}
		return true, ""
	}

	responseContent, actions, referencedDocs, aborted := providers.RunChatLoop(p, ctx, kialiInterface, onChunk, streamTurn, prepareNextTurn, providers.MaxToolIterationsForMode(p.conf.AI.ChatAI.MaxToolIterations, req.InteractionMode))
	if aborted {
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
	providers.Log(p, providers.LogLevelDebug, "Response", "Responses API response for conversation ID: %s", req.ConversationID)
	providers.SendStreamEvent(onChunk, providers.LLM_END_EVENT, types.StreamEndData{
		Actions:             actions,
		ReferencedDocuments: referencedDocs,
		Truncated:           responseTruncated,
	})
	return usage
}

func (p *OpenAIProvider) getResponsesTools() []responses.ToolUnionParam {
	filtered := providers.FilteredDefaultTools(p.conf, p.providerName)
	tools := make([]responses.ToolUnionParam, 0, len(filtered))
	for _, handler := range filtered {
		tools = append(tools, convertToolToResponses(handler))
	}
	return tools
}

func convertToolToResponses(tool mcp.ToolDef) responses.ToolUnionParam {
	return responses.ToolUnionParam{
		OfFunction: &responses.FunctionToolParam{
			Name:        tool.GetName(),
			Description: openai.String(tool.GetDescription()),
			Parameters:  tool.GetDefinition(),
			// Kiali tool schemas are not guaranteed to satisfy strict JSON Schema.
			Strict: openai.Bool(false),
		},
	}
}

func conversationToResponsesInput(conversation []types.ConversationMessage) (instructions string, items []responses.ResponseInputItemUnionParam) {
	for _, msg := range conversation {
		switch msg.Role {
		case "system":
			if instructions == "" {
				instructions = msg.Content
				continue
			}
			items = append(items, responses.ResponseInputItemParamOfMessage(msg.Content, responses.EasyInputMessageRoleSystem))
		case "user":
			items = append(items, responses.ResponseInputItemParamOfMessage(msg.Content, responses.EasyInputMessageRoleUser))
		case "tool":
			items = append(items, responses.ResponseInputItemParamOfMessage(msg.Content, responses.EasyInputMessageRoleAssistant))
		default:
			items = append(items, responses.ResponseInputItemParamOfMessage(msg.Content, responses.EasyInputMessageRoleAssistant))
		}
	}
	return instructions, items
}

func (p *OpenAIProvider) applyResponsesReasoning(params *responses.ResponseNewParams) {
	if p == nil || params == nil || p.reasoningEffort == "" {
		return
	}
	params.Reasoning = shared.ReasoningParam{
		Effort: shared.ReasoningEffort(p.reasoningEffort),
	}
}

func responsesFunctionCallToToolData(call responses.ResponseFunctionToolCall) (types.StreamToolCallData, error) {
	if strings.TrimSpace(call.Name) == "" {
		return types.StreamToolCallData{}, fmt.Errorf("responses function call %q has empty name", call.CallID)
	}
	args := map[string]any{}
	if strings.TrimSpace(call.Arguments) != "" {
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			return types.StreamToolCallData{}, fmt.Errorf("invalid arguments for tool %q: %w", call.Name, err)
		}
	}
	return types.StreamToolCallData{
		Args: args,
		Name: call.Name,
		ID:   call.CallID,
		Type: "tool_call",
	}, nil
}
