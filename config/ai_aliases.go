package config

import (
	"reflect"

	aiconfig "github.com/kiali/kiali/config/ai"
	"github.com/kiali/kiali/log"
)

// AI configuration types and scalars live in config/ai so that package can hold
// the provider/model compatibility matrix without importing this package.
// These aliases keep existing config.X call sites working.
type (
	AIConfig            = aiconfig.AIConfig
	AIConsumptionConfig = aiconfig.AIConsumptionConfig
	AIModel             = aiconfig.AIModel
	AiStoreConfig       = aiconfig.AiStoreConfig
	BudgetInterval      = aiconfig.BudgetInterval
	ChatAIConfig        = aiconfig.ChatAIConfig
	Credential          = aiconfig.Credential
	DurationString      = aiconfig.DurationString
	ModelPricing        = aiconfig.ModelPricing
	ProviderConfig      = aiconfig.ProviderConfig
	ProviderConfigType  = aiconfig.ProviderConfigType
	ProviderType        = aiconfig.ProviderType
	TokenPrices         = aiconfig.TokenPrices
	ToolFilterConfig    = aiconfig.ToolFilterConfig
	UserBudgetConfig    = aiconfig.UserBudgetConfig
)

const (
	AnthropicProvider         = aiconfig.AnthropicProvider
	DefaultAIPricingFilePath  = aiconfig.DefaultAIPricingFilePath
	DefaultProviderConfigType = aiconfig.DefaultProviderConfigType
	DefaultProviderType       = aiconfig.DefaultProviderType
	GoogleProvider            = aiconfig.GoogleProvider
	LightSpeedProvider        = aiconfig.LightSpeedProvider
	MonthlyBudget             = aiconfig.MonthlyBudget
	OpenAIProvider            = aiconfig.OpenAIProvider
	OpenAIProviderConfigAzure = aiconfig.OpenAIProviderConfigAzure
	ProviderConfigGemini      = aiconfig.ProviderConfigGemini
	WeeklyBudget              = aiconfig.WeeklyBudget
)

// NewAIConfig returns the default AI configuration.
func NewAIConfig() AIConfig {
	return aiconfig.NewAIConfig()
}

// MatchModelPattern reports whether value matches a model id or name pattern.
// "*" matches everything. Other '*' characters are wildcard segments.
func MatchModelPattern(pattern, value string) bool {
	return aiconfig.MatchModelPattern(pattern, value)
}

func chatAIProviderSecretFileName(providerName string) string {
	return aiconfig.ChatAIProviderSecretFileName(providerName)
}

func chatAIModelSecretFileName(providerName, modelName string) string {
	return aiconfig.ChatAIModelSecretFileName(providerName, modelName)
}

// credentialOverride maps a config Credential field to a mounted secret file name.
type credentialOverride struct {
	configValue *Credential
	fileName    string
}

func (conf *Config) ValidateAI() error {
	if conf.AI.Enabled {
		if err := conf.AI.ChatAI.ValidateChatAI(); err != nil {
			return err
		}
		if err := conf.AI.Consumption.ValidateConsumption(&conf.AI.ChatAI); err != nil {
			return err
		}
	}
	return nil
}

// migrateDeprecatedChatAI moves settings from the deprecated top-level "chat_ai" yaml
// setting into the new "ai.chat" location. "defaultChatAI" is the zero-config default
// for "ai.chat" (i.e. what it looked like before the yaml was parsed) so we can tell
// whether the yaml itself set "ai.chat" or if it is still just sitting at the default.
//
// TODO: Remove this migration once the deprecated "chat_ai" top-level setting is no longer supported.
func (conf *Config) migrateDeprecatedChatAI(defaultChatAI ChatAIConfig) {
	if reflect.DeepEqual(conf.ChatAI, ChatAIConfig{}) {
		// The deprecated "chat_ai" setting was not present in the yaml - nothing to migrate.
		return
	}

	if !reflect.DeepEqual(conf.AI.ChatAI, defaultChatAI) {
		// The new "ai.chat" setting was also explicitly configured - it wins, and the
		// deprecated setting is discarded so there is only ever one source of truth.
		log.Warning("Both the deprecated 'chat_ai' setting and the new 'ai.chat' setting are configured - 'ai.chat' will be used. Remove 'chat_ai' from your configuration.")
		conf.ChatAI = ChatAIConfig{}
		return
	}

	log.Info("DEPRECATION NOTICE: 'chat_ai' has been deprecated - switch to 'ai.chat'")
	conf.AI.ChatAI = conf.ChatAI
	if conf.AI.ChatAI.MaxToolIterations == 0 {
		conf.AI.ChatAI.MaxToolIterations = defaultChatAI.MaxToolIterations
	}
	if conf.ChatAI.Enabled {
		conf.AI.Enabled = true
	}
	conf.ChatAI = ChatAIConfig{}
}

func (conf *Config) aiCredentialOverrides() []credentialOverride {
	var overrides []credentialOverride
	for i := range conf.AI.ChatAI.Providers {
		provider := &conf.AI.ChatAI.Providers[i]
		if provider.Enabled {
			overrides = append(overrides, credentialOverride{
				configValue: &provider.Key,
				fileName:    chatAIProviderSecretFileName(provider.Name),
			})
			for j := range provider.Models {
				if provider.Models[j].Enabled {
					overrides = append(overrides, credentialOverride{
						configValue: &provider.Models[j].Key,
						fileName:    chatAIModelSecretFileName(provider.Name, provider.Models[j].Name),
					})
				}
			}
		}
	}
	return overrides
}
