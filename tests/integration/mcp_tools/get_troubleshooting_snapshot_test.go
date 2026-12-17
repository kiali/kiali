package mcp_tools

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetTroubleshootingSnapshot_MissingAll(t *testing.T) {
	resp, err := CallKialiUITool("get_troubleshooting_snapshot", map[string]interface{}{})
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestGetTroubleshootingSnapshot_MissingTarget(t *testing.T) {
	resp, err := CallKialiUITool("get_troubleshooting_snapshot", map[string]interface{}{
		"namespace": "bookinfo",
		"since":     "2026-01-01T10:00:00Z",
		"to":        "2026-01-01T11:00:00Z",
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestGetTroubleshootingSnapshot_InvalidWindow(t *testing.T) {
	resp, err := CallKialiUITool("get_troubleshooting_snapshot", map[string]interface{}{
		"namespace":   "bookinfo",
		"serviceName": "productpage",
		"since":       "2026-01-01T11:00:00Z",
		"to":          "2026-01-01T10:00:00Z",
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestGetTroubleshootingSnapshot_ObservabilityTarget(t *testing.T) {
	resp, err := CallKialiUITool("get_troubleshooting_snapshot", map[string]interface{}{
		"namespace":   "istio-system",
		"serviceName": "prometheus",
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NotNil(t, resp.Parsed)
	target, ok := resp.Parsed["target"].(map[string]interface{})
	require.True(t, ok, "expected target in response")
	assert.Equal(t, "service", target["kind"])
	observability, ok := resp.Parsed["observabilityStack"].(map[string]interface{})
	require.True(t, ok, "expected observabilityStack in response")
	assert.Equal(t, "prometheus", observability["configKey"])
	assert.Contains(t, []string{"Healthy", "Unreachable"}, observability["health"])
}
