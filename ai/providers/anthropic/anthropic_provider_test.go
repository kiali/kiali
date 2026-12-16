package anthropic_provider

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/config"
)

func TestApplyReasoningEffort(t *testing.T) {
	params := anthropic.MessageNewParams{}
	(&AnthropicProvider{}).applyReasoningEffort(&params)
	assert.Empty(t, params.OutputConfig.Effort)

	params = anthropic.MessageNewParams{}
	(&AnthropicProvider{reasoningEffort: "high"}).applyReasoningEffort(&params)
	assert.Equal(t, anthropic.OutputConfigEffortHigh, params.OutputConfig.Effort)
}

func TestGetProviderOptions_NilConfig(t *testing.T) {
	provider := &config.ProviderConfig{
		Name: "anthropic-provider",
		Key:  "some-key",
	}
	model := &config.AIModel{
		Name:  "claude-sonnet",
		Model: "claude-sonnet-4-5",
	}

	_, err := getProviderOptions(nil, provider, model)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config is required")
}

func TestGetProviderOptions_DefaultConfigWithEndpoint(t *testing.T) {
	conf := config.NewConfig()
	provider := &config.ProviderConfig{
		Name:   "anthropic-provider",
		Type:   config.AnthropicProvider,
		Config: config.DefaultProviderConfigType,
		Key:    "anthropic-key",
	}
	model := &config.AIModel{
		Name:     "claude-sonnet",
		Model:    "claude-sonnet-4-5",
		Endpoint: "https://example.com/anthropic",
	}

	opts, err := getProviderOptions(conf, provider, model)
	require.NoError(t, err)
	assert.Len(t, opts, 2)
}

func TestGetProviderOptions_UnsupportedProviderConfig(t *testing.T) {
	conf := config.NewConfig()
	provider := &config.ProviderConfig{
		Name:   "anthropic-provider",
		Type:   config.AnthropicProvider,
		Config: config.ProviderConfigType("unsupported-config-type"),
		Key:    "anthropic-key",
	}
	model := &config.AIModel{
		Name:  "claude-sonnet",
		Model: "claude-sonnet-4-5",
	}

	_, err := getProviderOptions(conf, provider, model)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported provider config type")
}

func TestMapToAnthropicToolInputSchema_SetsAdditionalPropertiesFalseRecursively(t *testing.T) {
	schema := mapToAnthropicToolInputSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"namespace": map[string]any{
				"type": "string",
			},
			"filters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"labels": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"key": map[string]any{
									"type": "string",
								},
							},
						},
					},
				},
			},
		},
		"required": []any{"namespace"},
	})

	assert.Equal(t, false, schema.ExtraFields["additionalProperties"])

	properties, ok := schema.Properties.(map[string]any)
	require.True(t, ok)

	filters, ok := properties["filters"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, filters["additionalProperties"])

	filterProperties, ok := filters["properties"].(map[string]any)
	require.True(t, ok)

	labels, ok := filterProperties["labels"].(map[string]any)
	require.True(t, ok)
	items, ok := labels["items"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, items["additionalProperties"])
}

func TestNormalizeAnthropicInputSchema_StripsTopLevelAnyOfAndPreservesConstraintNote(t *testing.T) {
	normalized, note := normalizeAnthropicInputSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"namespace": map[string]any{
				"type": "string",
			},
			"podName": map[string]any{
				"type":        "string",
				"description": "Pod name",
			},
			"workloadName": map[string]any{
				"type":        "string",
				"description": "Workload name",
			},
		},
		"required": []any{"namespace"},
		"anyOf": []any{
			map[string]any{"required": []any{"podName"}},
			map[string]any{"required": []any{"workloadName"}},
		},
	})

	_, hasAnyOf := normalized["anyOf"]
	assert.False(t, hasAnyOf)
	assert.Equal(t, "provide at least one of podName, workloadName", note)

	properties, ok := normalized["properties"].(map[string]any)
	require.True(t, ok)
	podName, ok := properties["podName"].(map[string]any)
	require.True(t, ok)
	workloadName, ok := properties["workloadName"].(map[string]any)
	require.True(t, ok)

	assert.Contains(t, podName["description"], "At least one of these fields is required")
	assert.Contains(t, workloadName["description"], "At least one of these fields is required")
}
