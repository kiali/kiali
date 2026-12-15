package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func chatWithEffort(provider ProviderType, configType ProviderConfigType, modelID, effort string) ChatAIConfig {
	chat := ChatAIConfig{
		Enabled:           true,
		DefaultProvider:   "provider",
		MaxToolIterations: 5,
		Providers: []ProviderConfig{{
			Name:         "provider",
			Type:         provider,
			Config:       configType,
			Enabled:      true,
			DefaultModel: "model",
			Key:          "key",
			Endpoint:     "https://example.com",
			Models: []AIModel{{
				Name:            "model",
				Model:           modelID,
				Enabled:         true,
				ReasoningEffort: effort,
			}},
		}},
	}
	return chat
}

func TestReasoningEffortMatrix(t *testing.T) {
	cases := []struct {
		name      string
		provider  ProviderType
		config    ProviderConfigType
		modelID   string
		effort    string
		wantErr   string
		canonical string
	}{
		{name: "empty stays empty for gpt-4o", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-4o", effort: "  ", canonical: ""},
		{name: "empty defaults to medium for gpt-6.2-sol", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6.2-sol", effort: "", canonical: "medium"},
		{name: "empty stays empty for shut-down gpt-5", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5", effort: "", canonical: ""},
		{name: "gpt-4o rejects effort", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-4o", effort: "medium", wantErr: "not supported"},
		{name: "shut-down gpt-5 rejects effort", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5", effort: "medium", wantErr: "not supported"},
		{name: "shut-down gpt-5-pro rejects effort", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5-pro", effort: "high", wantErr: "not supported"},
		{name: "gpt-5.1 accepts none", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5.1", effort: "none", canonical: "none"},
		{name: "gpt-5.1 rejects xhigh", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5.1", effort: "xhigh", wantErr: "accepted values: none, low, medium, high"},
		{name: "empty defaults to medium for gpt-5.1", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5.1", effort: "", canonical: "medium"},
		{name: "gpt-5.6 accepts xhigh", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-5.6-luna", effort: "xhigh", canonical: "xhigh"},
		{name: "gpt-6 rejects none", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6", effort: "none", wantErr: "accepted values: minimal, low, medium, high, xhigh, max"},
		{name: "gpt-6-luna accepts none", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6-luna", effort: "none", canonical: "none"},
		{name: "gpt-6.1-sol rejects minimal", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6.1-sol", effort: "minimal", wantErr: "accepted values: low, medium, high, xhigh, max"},
		{name: "gpt-6.2-sol rejects none", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6.2-sol", effort: "none", wantErr: "accepted values: minimal, low, medium, high, xhigh, max"},
		{name: "gpt-6.3-astra accepts max", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6.3-astra", effort: "max", canonical: "max"},
		{name: "gpt-6.3-astra rejects none", provider: OpenAIProvider, config: DefaultProviderConfigType, modelID: "gpt-6.3-astra", effort: "none", wantErr: "accepted values: low, medium, high, xhigh, max"},
		{name: "unknown openai deployment omits effort", provider: OpenAIProvider, config: OpenAIProviderConfigAzure, modelID: "my-deployment", effort: "", canonical: ""},
		{name: "unknown openai deployment rejects configured effort", provider: OpenAIProvider, config: OpenAIProviderConfigAzure, modelID: "my-deployment", effort: "minimal", wantErr: "not supported"},
		{name: "gemini via openai omits effort", provider: OpenAIProvider, config: ProviderConfigGemini, modelID: "gemini-2.5-pro", effort: "", canonical: ""},
		{name: "claude 3 rejects effort", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-3-5-haiku-20241022", effort: "medium", wantErr: "not supported"},
		{name: "empty defaults to medium for claude", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-opus-5", effort: "", canonical: "medium"},
		{name: "claude sonnet 4.6 accepts max", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-sonnet-4-6", effort: "max", canonical: "max"},
		{name: "claude sonnet 4.6 rejects xhigh", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-sonnet-4-6", effort: "xhigh", wantErr: "accepted values: low, medium, high, max"},
		{name: "claude haiku 4.5 rejects effort", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-haiku-4-5", effort: "medium", wantErr: "not supported"},
		{name: "claude opus 5 accepts xhigh", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-opus-5", effort: "xhigh", canonical: "xhigh"},
		{name: "claude rejects none", provider: AnthropicProvider, config: DefaultProviderConfigType, modelID: "claude-opus-4-6", effort: "none", wantErr: "accepted values: low, medium, high, max"},
		{name: "gemini 2.5 rejects thinking level", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-2.5-pro", effort: "medium", wantErr: "not supported"},
		{name: "empty stays empty for gemini 2.5 flash", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-2.5-flash", effort: "", canonical: ""},
		{name: "empty stays empty for gemini 2.0 flash", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-2.0-flash", effort: "", canonical: ""},
		{name: "gemini 2.0 rejects thinking level", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-2.0-flash", effort: "medium", wantErr: "not supported"},
		{name: "gemini 1.5 rejects thinking level", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-1.5-pro", effort: "medium", wantErr: "not supported"},
		{name: "empty defaults to medium for gemini 3", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-3-flash-preview", effort: "", canonical: "medium"},
		{name: "gemini 3 flash accepts minimal", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-3-flash-preview", effort: "MINIMAL", canonical: "minimal"},
		{name: "gemini 3.1 pro rejects minimal", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-3.1-pro-preview", effort: "minimal", wantErr: "accepted values: low, medium, high"},
		{name: "gemini 3 pro image only high", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-3-pro-image", effort: "low", wantErr: "accepted values: high"},
		{name: "empty stays empty for gemini 3 pro image", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-3-pro-image", effort: "", canonical: ""},
		{name: "gemini 4 neon accepts xhigh", provider: GoogleProvider, config: ProviderConfigGemini, modelID: "gemini-4-neon", effort: "xhigh", canonical: "xhigh"},
		{name: "lightspeed rejects effort", provider: LightSpeedProvider, config: DefaultProviderConfigType, modelID: "lightspeed", effort: "medium", wantErr: "not supported"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chat := chatWithEffort(tc.provider, tc.config, tc.modelID, tc.effort)
			err := chat.ValidateChatAI()
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.canonical, chat.Providers[0].Models[0].ReasoningEffort)
		})
	}
}
