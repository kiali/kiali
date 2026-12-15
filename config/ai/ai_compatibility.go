package ai

import (
	"fmt"
	"slices"
	"strings"
)

// ReasoningEffortCompatibility is one row of the provider and model matrix used
// to validate ai.chat.providers[].models[].reasoning_effort.
//
// ModelPattern uses the same '*' wildcards as MatchModelPattern and is matched
// against the model ID (AIModel.Model), not the display name. The most specific
// matching pattern wins. Pattern "*" is the provider fallback, used only when no
// more specific pattern matches (for example an Azure deployment name).
//
// Efforts is the set of reasoning_effort values that pattern accepts. An empty
// list means the parameter is rejected for that model. An empty config value is
// normalized to "medium" only when that value is accepted for the model;
// otherwise it stays empty and Kiali omits the parameter (models that do not
// accept thinking/effort, or models that support effort but not medium).
//
// The accepted values follow ai/providers-model-compatibility.md.
// Kiali sends one config value through the native client for that provider type:
//   - openai: Chat Completions reasoning_effort, or Responses reasoning.effort for gpt-6*.
//   - anthropic: Messages API output_config.effort (low, medium, high, xhigh, max).
//   - google: thinkingConfig.thinkingLevel (minimal, low, medium, high, xhigh).
//     Gemini 2.5 and earlier do not accept thinkingLevel (2.5 uses thinking_budget).
//   - lightspeed: no reasoning control.
//
// Unknown model ids (OpenAI "*", Anthropic "*", Google "*") omit the parameter.
// Azure / custom OpenAI deployments that need effort must use a model id that
// matches a known family (for example gpt-6.2-sol), not an opaque deployment name.
type ReasoningEffortCompatibility struct {
	Efforts      []string
	ModelPattern string
	Provider     ProviderType
}

// reasoningEffortCompatibility is the provider/model matrix. Specificity, not
// slice order, decides which row applies.
var reasoningEffortCompatibility = []ReasoningEffortCompatibility{
	// OpenAI: non-reasoning and shut-down gpt-5 / o-series → omit.
	{Provider: OpenAIProvider, ModelPattern: "gpt-3.5*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "gpt-4*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "davinci-*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "babbage-*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "chat-latest", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "gpt-5-search-api*", Efforts: nil},
	// Still available (gpt-5.1 deprecated until Apr 2027; gpt-5.2+ active).
	{Provider: OpenAIProvider, ModelPattern: "gpt-5.1*", Efforts: []string{"none", "low", "medium", "high"}},
	{Provider: OpenAIProvider, ModelPattern: "gpt-5.*", Efforts: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
	// Remaining gpt-5* (gpt-5, mini, nano, pro) shut down Dec 11, 2026 → omit.
	{Provider: OpenAIProvider, ModelPattern: "gpt-5*", Efforts: nil},
	// o1 / o3 / o4 families are shut down; omit effort rather than advertise support.
	{Provider: OpenAIProvider, ModelPattern: "o1*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "o3*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "o4*", Efforts: nil},
	{Provider: OpenAIProvider, ModelPattern: "gpt-6.3-astra*", Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
	{Provider: OpenAIProvider, ModelPattern: "gpt-6.1*", Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
	// GPT-6.2 rejects none. Tool calling for this family requires the Responses
	// API; Chat Completions cannot combine function tools with reasoning_effort.
	{Provider: OpenAIProvider, ModelPattern: "gpt-6.2*", Efforts: []string{"minimal", "low", "medium", "high", "xhigh", "max"}},
	{Provider: OpenAIProvider, ModelPattern: "gpt-6-astra*", Efforts: []string{"minimal", "low", "medium", "high", "xhigh", "max"}},
	{Provider: OpenAIProvider, ModelPattern: "gpt-6", Efforts: []string{"minimal", "low", "medium", "high", "xhigh", "max"}},
	{Provider: OpenAIProvider, ModelPattern: "gpt-6*", Efforts: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
	// Unknown OpenAI ids (Azure deployment names, Ollama/vLLM, Gemini-via-OpenAI): omit.
	{Provider: OpenAIProvider, ModelPattern: "*", Efforts: nil},

	{Provider: AnthropicProvider, ModelPattern: "claude-3*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-haiku-4*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-sonnet-4-5*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-sonnet-4-0*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-sonnet-4-20250514", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-opus-4-1*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-opus-4-0*", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-opus-4-20250514", Efforts: nil},
	{Provider: AnthropicProvider, ModelPattern: "claude-opus-4-5*", Efforts: []string{"low", "medium", "high"}},
	{Provider: AnthropicProvider, ModelPattern: "claude-opus-4-6*", Efforts: []string{"low", "medium", "high", "max"}},
	{Provider: AnthropicProvider, ModelPattern: "claude-sonnet-4-6*", Efforts: []string{"low", "medium", "high", "max"}},
	{Provider: AnthropicProvider, ModelPattern: "claude-mythos-preview*", Efforts: []string{"low", "medium", "high", "max"}},
	{Provider: AnthropicProvider, ModelPattern: "claude-*", Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
	{Provider: AnthropicProvider, ModelPattern: "*", Efforts: nil},

	// Gemini 2.5 and earlier reject thinkingLevel (2.5 uses thinking_budget).
	{Provider: GoogleProvider, ModelPattern: "gemini-1*", Efforts: nil},
	{Provider: GoogleProvider, ModelPattern: "gemini-2*", Efforts: nil},
	{Provider: GoogleProvider, ModelPattern: "gemini-embedding*", Efforts: nil},
	{Provider: GoogleProvider, ModelPattern: "gemini-3-pro-image*", Efforts: []string{"high"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-3.1-flash-lite-image*", Efforts: []string{"minimal", "high"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-3.1-flash-image*", Efforts: []string{"minimal", "high"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-3.1-pro*", Efforts: []string{"low", "medium", "high"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-4-neon*", Efforts: []string{"low", "medium", "high", "xhigh"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-4-hydrogen*", Efforts: []string{"low", "medium", "high", "xhigh"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-4*", Efforts: []string{"low", "medium", "high"}},
	{Provider: GoogleProvider, ModelPattern: "gemini-*", Efforts: []string{"minimal", "low", "medium", "high"}},
	{Provider: GoogleProvider, ModelPattern: "*", Efforts: nil},

	{Provider: LightSpeedProvider, ModelPattern: "*", Efforts: nil},
}

func patternSpecificity(pattern string) int {
	if !strings.Contains(pattern, "*") {
		return 10000 + len(pattern)
	}
	return len(strings.ReplaceAll(pattern, "*", ""))
}

// AcceptsReasoningEffort reports whether modelID for provider allows effort.
func AcceptsReasoningEffort(provider ProviderType, modelID, effort string) bool {
	allowed, known := acceptedReasoningEfforts(provider, modelID)
	return known && slices.Contains(allowed, effort)
}

// acceptedReasoningEfforts returns the values modelID accepts for provider.
// known is false when the provider has no matrix row.
func acceptedReasoningEfforts(provider ProviderType, modelID string) (efforts []string, known bool) {
	bestScore := -1
	var best []string
	found := false
	for _, rule := range reasoningEffortCompatibility {
		if rule.Provider != provider || rule.ModelPattern == "*" {
			continue
		}
		if !MatchModelPattern(rule.ModelPattern, modelID) {
			continue
		}
		score := patternSpecificity(rule.ModelPattern)
		if score > bestScore {
			bestScore = score
			best = rule.Efforts
			found = true
		}
	}
	if found {
		return append([]string(nil), best...), true
	}
	for _, rule := range reasoningEffortCompatibility {
		if rule.Provider == provider && rule.ModelPattern == "*" {
			return append([]string(nil), rule.Efforts...), true
		}
	}
	return nil, false
}

func validateModelsReasoningEffort(path string, p *ProviderConfig) error {
	for i := range p.Models {
		if err := normalizeAndValidateReasoningEffort(path, p.Type, &p.Models[i]); err != nil {
			return err
		}
	}
	return nil
}

const defaultReasoningEffort = "medium"

func normalizeAndValidateReasoningEffort(path string, provider ProviderType, model *AIModel) error {
	effort := strings.ToLower(strings.TrimSpace(model.ReasoningEffort))
	allowed, known := acceptedReasoningEfforts(provider, model.Model)

	if effort == "" {
		// Only default when the model actually accepts the param (and medium).
		// Unsupported models (gemini-2.5*, gpt-4o, unknown Azure names) stay empty
		// so providers omit the field.
		if known && slices.Contains(allowed, defaultReasoningEffort) {
			model.ReasoningEffort = defaultReasoningEffort
		} else {
			model.ReasoningEffort = ""
		}
		return nil
	}

	model.ReasoningEffort = effort
	if !known || len(allowed) == 0 {
		return fmt.Errorf("%s.models[%q].reasoning_effort is not supported for %s model %q", path, model.Name, provider, model.Model)
	}
	if slices.Contains(allowed, effort) {
		return nil
	}
	return fmt.Errorf("%s.models[%q].reasoning_effort %q is not supported for %s model %q; accepted values: %s", path, model.Name, effort, provider, model.Model, strings.Join(allowed, ", "))
}
