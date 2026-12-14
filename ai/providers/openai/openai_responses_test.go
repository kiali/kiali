package openai_provider

import (
	"testing"

	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/ai/mcp"
	"github.com/kiali/kiali/ai/types"
)

func TestRequiresOpenAIResponsesAPI(t *testing.T) {
	assert.True(t, requiresOpenAIResponsesAPI("gpt-6.2-sol"))
	assert.True(t, requiresOpenAIResponsesAPI("GPT-6-luna"))
	assert.True(t, requiresOpenAIResponsesAPI("gpt-6.3-astra"))
	assert.False(t, requiresOpenAIResponsesAPI("gpt-4o"))
	assert.False(t, requiresOpenAIResponsesAPI("gpt-5.1"))
	assert.False(t, requiresOpenAIResponsesAPI("gemini-2.5-pro"))
}

func TestConversationToResponsesInput(t *testing.T) {
	instructions, items := conversationToResponsesInput([]types.ConversationMessage{
		{Role: "system", Content: "You are Kiali AI"},
		{Role: "user", Content: "Hi"},
		{Role: "assistant", Content: "Hello"},
	})
	assert.Equal(t, "You are Kiali AI", instructions)
	require.Len(t, items, 2)
	assert.NotNil(t, items[0].OfMessage)
	assert.Equal(t, responses.EasyInputMessageRoleUser, items[0].OfMessage.Role)
	assert.Equal(t, responses.EasyInputMessageRoleAssistant, items[1].OfMessage.Role)
}

func TestApplyResponsesReasoning(t *testing.T) {
	params := responses.ResponseNewParams{}
	(&OpenAIProvider{}).applyResponsesReasoning(&params)
	assert.Equal(t, shared.ReasoningEffort(""), params.Reasoning.Effort)

	params = responses.ResponseNewParams{}
	(&OpenAIProvider{reasoningEffort: "medium"}).applyResponsesReasoning(&params)
	assert.Equal(t, shared.ReasoningEffortMedium, params.Reasoning.Effort)
}

func TestResponsesFunctionCallToToolData(t *testing.T) {
	tc, err := responsesFunctionCallToToolData(responses.ResponseFunctionToolCall{
		CallID:    "call_1",
		Name:      "get_namespaces",
		Arguments: `{"cluster":"east"}`,
	})
	require.NoError(t, err)
	assert.Equal(t, "call_1", tc.ID)
	assert.Equal(t, "get_namespaces", tc.Name)
	assert.Equal(t, "east", tc.Args["cluster"])

	_, err = responsesFunctionCallToToolData(responses.ResponseFunctionToolCall{
		CallID:    "call_2",
		Name:      "bad",
		Arguments: `{`,
	})
	require.Error(t, err)
}

func TestConvertToolToResponsesStrictFalse(t *testing.T) {
	tool := convertToolToResponses(mcp.ToolDef{
		Name:        "demo_tool",
		Description: "demo",
		InputSchema: map[string]interface{}{"type": "object"},
	})
	require.NotNil(t, tool.OfFunction)
	assert.False(t, tool.OfFunction.Strict.Value)
	assert.Equal(t, "demo_tool", tool.OfFunction.Name)
}

func TestUsesResponsesAPI(t *testing.T) {
	assert.True(t, (&OpenAIProvider{model: "gpt-6.2-sol"}).usesResponsesAPI())
	assert.False(t, (&OpenAIProvider{model: "gpt-4o"}).usesResponsesAPI())
	var nilProvider *OpenAIProvider
	assert.False(t, nilProvider.usesResponsesAPI())
}
