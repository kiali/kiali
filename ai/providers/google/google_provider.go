package google_provider

import (
	"fmt"

	google "google.golang.org/genai"

	"github.com/kiali/kiali/ai/providers"
	"github.com/kiali/kiali/config"
)

// GoogleGenAIProvider implements AIProvider using google-go.
type GoogleAIProvider struct {
	client          *google.Client
	conf            *config.Config
	config          google.ClientConfig
	model           string
	providerName    string
	reasoningEffort string
}

func (p *GoogleAIProvider) GetName() string {
	return "Google"
}

func NewGoogleAIProvider(conf *config.Config, provider *config.ProviderConfig, model *config.AIModel) (*GoogleAIProvider, error) {
	opts, err := getProviderOptions(conf, provider, model)
	if err != nil {
		return nil, fmt.Errorf("get provider config: %w", err)
	}
	p := &GoogleAIProvider{
		client:          nil,
		conf:            conf,
		config:          opts,
		model:           model.Model,
		providerName:    provider.Name,
		reasoningEffort: model.ReasoningEffort,
	}
	providers.LogFilteredDefaultTools(p.GetName(), conf, provider.Name)
	return p, nil
}

func getProviderOptions(conf *config.Config, provider *config.ProviderConfig, model *config.AIModel) (google.ClientConfig, error) {
	resolvedKey, err := providers.ResolveProviderKey(conf, provider, model)
	if err != nil {
		return google.ClientConfig{}, err
	}

	// Defaults to BackendGeminiAPI if no baseURL is provided
	switch provider.Config {
	case config.ProviderConfigGemini:
		return google.ClientConfig{
			APIKey:  resolvedKey,
			Backend: google.BackendGeminiAPI,
		}, nil
	case config.DefaultProviderConfigType:
		return google.ClientConfig{
			APIKey:  resolvedKey,
			Backend: google.BackendGeminiAPI,
		}, nil
	default:
		return google.ClientConfig{}, fmt.Errorf("unsupported provider config type %q", provider.Config)
	}
}

func (p *GoogleAIProvider) applyReasoningEffort(cfg *google.GenerateContentConfig) {
	if p == nil || cfg == nil || p.reasoningEffort == "" {
		return
	}
	level, ok := googleThinkingLevel(p.reasoningEffort)
	if !ok {
		return
	}
	cfg.ThinkingConfig = &google.ThinkingConfig{ThinkingLevel: level}
}

func googleThinkingLevel(effort string) (google.ThinkingLevel, bool) {
	switch effort {
	case "minimal":
		return google.ThinkingLevelMinimal, true
	case "low":
		return google.ThinkingLevelLow, true
	case "medium":
		return google.ThinkingLevelMedium, true
	case "high":
		return google.ThinkingLevelHigh, true
	case "xhigh":
		return google.ThinkingLevel("XHIGH"), true
	default:
		return "", false
	}
}
