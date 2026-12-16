package google_provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/kiali/kiali/ai/mcp"
)

// TestAllMCPToolYAMLsConvertToGoogleGenAISchema ensures every file in ai/mcp/tools maps to a valid schema.
func TestAllMCPToolYAMLsConvertToGoogleGenAISchema(t *testing.T) {
	toolsDir := filepath.Join("..", "..", "mcp", "tools")
	entries, err := os.ReadDir(toolsDir)
	require.NoError(t, err)
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			tool, err := mcp.LoadToolDefinition(filepath.Join(toolsDir, name))
			require.NoError(t, err)
			converted := mapToGenAISchema(tool.GetDefinition())
			require.NotNil(t, converted, name)
			assert.Equal(t, genai.TypeObject, converted.Type)
		})
	}
}

func TestConvertToolToGoogle_FromToolDefinition_GetActionUI(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_action_ui.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional cluster name for navigation. Defaults to the cluster name in the Kiali configuration (KubeConfig).",
			},
			"namespaces": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of namespaces. Use the 'page_namespaces' context if the user doesn't specify one. If empty, uses all accessible namespaces.",
			},
			"resourceType": {
				Type:        genai.TypeString,
				Description: "The main category of the view to open. Use 'list' for multiple resources, 'details' for a specific resource, 'graph' for topology, or 'overview' for the main dashboard.",
				Enum:        []string{"service", "workload", "app", "istio", "graph", "overview", "namespaces"},
			},
			"resourceName": {
				Type:        genai.TypeString,
				Description: "The specific name of the resource (e.g., 'reviews-v1'). Leave empty if the user wants a list view.",
			},
			"graph": {
				Type:        genai.TypeString,
				Description: "REQUIRED ONLY IF resourceType is 'graph'. Specifies the graph visualization type.",
				Enum:        []string{"mesh", "traffic"},
			},
			"graphType": {
				Type:        genai.TypeString,
				Description: "Granularity of the graph. Default is 'versionedApp'.",
				Enum:        []string{"versionedApp", "app", "service", "workload"},
			},
			"tab": {
				Type:        genai.TypeString,
				Description: "The specific tab to open when viewing resource details. Default is 'info'.",
				Enum:        []string{"info", "logs", "metrics", "in_metrics", "out_metrics", "traffic", "traces", "envoy"},
			},
		},
		Required: []string{"resourceType"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetCitations(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_referenced_docs.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"keywords": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of core concepts or keywords extracted from the user's query.",
			},
			"domain": {
				Type:        genai.TypeString,
				Description: "Optional. The specific documentation domain to search. Default is 'all'.",
				Enum:        []string{"kiali", "istio", "all"},
			},
		},
		Required: []string{"keywords"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetLogs(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_logs.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"namespace": {
				Type:        genai.TypeString,
				Description: "Namespace to get the Pod logs from",
			},
			"name": {
				Type:        genai.TypeString,
				Description: "Name of the Pod to get the logs from. If it does not exist, it will be treated as a workload name and a running pod will be selected.",
			},
			"workload": {
				Type:        genai.TypeString,
				Description: "Optional workload name override (used when name lookup fails).",
			},
			"container": {
				Type:        genai.TypeString,
				Description: "Name of the Pod container to get the logs from (Optional)",
			},
			"tail": {
				Type:        genai.TypeInteger,
				Description: "Number of lines to retrieve from the end of the logs (Optional, default: 50). Cannot exceed 200 lines.",
			},
			"severity": {
				Type:        genai.TypeString,
				Description: "Optional severity filter applied client-side. Accepts 'ERROR', 'WARN' or combinations like 'ERROR,WARN'.",
			},
			"previous": {
				Type:        genai.TypeBoolean,
				Description: "Return previous terminated container logs (Optional)",
			},
			"since": {
				Type:        genai.TypeString,
				Description: "Only return logs from this time on: an RFC3339 timestamp (e.g., '2026-01-02T15:04:05Z') or a duration before 'to' or now (e.g., '30m', '2h', '1d'). Optional",
			},
			"to": {
				Type:        genai.TypeString,
				Description: "Only return logs up to this RFC3339 timestamp (e.g., '2026-01-02T16:04:05Z'). Optional. Without 'since', the range starts 30 minutes earlier. The last 'tail' lines of the range are returned, but at most 256 KiB of logs are read from the start of the range, so keep the range short for a busy pod.",
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional cluster name. Defaults to the cluster name in the Kiali configuration.",
			},
			"format": {
				Type:        genai.TypeString,
				Description: "Output formatting for chat. 'codeblock' wraps logs in ~~~ fences (recommended). 'plain' returns raw text like kubernetes-mcp-server pods_log.",
				Enum:        []string{"codeblock", "plain"},
			},
		},
		Required: []string{"namespace", "name"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetMeshStatus(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_mesh_status.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_ListClusters(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "list_clusters.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetMeshGraph(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_mesh_traffic_graph.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"ambientTraffic": {
				Type:        genai.TypeString,
				Description: "Optional. Filter Ambient Mesh traffic. 'none' excludes all ambient traffic, 'total' includes all (default), 'waypoint' shows only waypoint-reported traffic, 'ztunnel' shows only ztunnel-reported traffic. Only applicable when Ambient Mesh is enabled.",
				Enum:        []string{"none", "total", "waypoint", "ztunnel"},
			},
			"namespaces": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of namespaces to map",
			},
			"graphType": {
				Type:        genai.TypeString,
				Description: "Granularity of the graph. 'app' aggregates by app name, 'versionedApp' separates by versions, 'workload' maps specific pods/deployments. Default: versionedApp.",
				Enum:        []string{"versionedApp", "app", "service", "workload"},
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional cluster name to include in the graph. Default is the cluster name in the Kiali configuration (KubeConfig).",
			},
		},
		Required: []string{"namespaces"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetMetrics(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_metrics.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"resourceType": {
				Type:        genai.TypeString,
				Description: "Type of resource to get metrics",
				Enum:        []string{"service", "workload", "app"},
			},
			"namespace": {
				Type:        genai.TypeString,
				Description: "Namespace to get metrics from.",
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Cluster name to get metrics from. Optional, defaults to the cluster name in the Kiali configuration (KubeConfig).",
			},
			"resourceName": {
				Type:        genai.TypeString,
				Description: "Name of the resource to get metrics for.",
			},
			"step": {
				Type:        genai.TypeString,
				Description: "Step between data points in seconds (e.g., '15'). Optional, defaults to 15 seconds",
			},
			"rateInterval": {
				Type:        genai.TypeString,
				Description: "Rate interval for metrics (e.g., '1m', '5m'). Optional, defaults to '10m'",
			},
			"since": {
				Type:        genai.TypeString,
				Description: "Start of the time range: an RFC3339 timestamp (e.g., '2026-01-02T15:04:05Z') or a duration before 'to' (e.g., '30m', '2h', '1d'). Optional, defaults to 30 minutes before 'to'",
			},
			"to": {
				Type:        genai.TypeString,
				Description: "End of the time range as an RFC3339 timestamp (e.g., '2026-01-02T16:04:05Z'). Optional, defaults to now",
			},
			"direction": {
				Type:        genai.TypeString,
				Description: "Traffic direction. Optional, defaults to 'outbound'",
				Enum:        []string{"inbound", "outbound"},
			},
			"reporter": {
				Type:        genai.TypeString,
				Description: "Metrics reporter(s). Comma-separated list of: 'source', 'destination', 'waypoint', or the special value 'both' (no reporter filter). Optional, defaults to 'source'. Example: 'source,waypoint'",
			},
			"requestProtocol": {
				Type:        genai.TypeString,
				Description: "Desired request protocol for the telemetry: For example, 'http' or 'grpc'. Optional",
			},
			"quantiles": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of quantiles for histogram metrics (e.g., '0.5,0.95,0.99'). Optional. Default is 0.5,0.95,0.99,0.999.",
			},
			"byLabels": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of labels to group metrics by (e.g., 'source_workload,destination_service'). Optional",
			},
		},
		Required: []string{"resourceType", "namespace", "resourceName"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetPodPerformance(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_pod_performance.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"namespace": {
				Type:        genai.TypeString,
				Description: "Kubernetes namespace of the Pod.",
			},
			"podName": {
				Type:        genai.TypeString,
				Description: "Kubernetes Pod name. At least one of podName or workloadName must be provided. If workloadName is provided, the tool will attempt to resolve a Pod from that workload first.",
			},
			"workloadName": {
				Type:        genai.TypeString,
				Description: "Kubernetes Workload name (e.g. Deployment/StatefulSet/etc). At least one of podName or workloadName must be provided. Tool will look up the workload and pick one of its Pods. If not found, it will fall back to treating this value as a podName.",
			},
			"timeRange": {
				Type:        genai.TypeString,
				Description: "Time window used to compute CPU rate (Prometheus duration like '5m', '10m', '1h', '1d'). Defaults to '10m'.",
			},
			"queryTime": {
				Type:        genai.TypeString,
				Description: "Optional end timestamp (RFC3339) for the query. Defaults to now.",
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional cluster name. Defaults to the cluster name in the Kiali configuration (KubeConfig).",
			},
		},
		Required: []string{"namespace"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_ListOrGetResources(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "list_or_get_resources.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional. Name of the cluster to get resources from. If not provided, will use the default cluster name in the Kiali KubeConfig.",
			},
			"namespace": {
				Type:        genai.TypeString,
				Description: "Optional alias for 'namespaces' when querying a single namespace (e.g., 'bookinfo'). Cannot be combined with a comma-separated 'namespaces' value.",
			},
			"namespaces": {
				Type:        genai.TypeString,
				Description: "Comma-separated list of namespaces to query (e.g., 'bookinfo' or 'bookinfo,default'). If not provided, it will query across all accessible namespaces. The singular alias 'namespace' is also accepted for a single namespace value.",
			},
			"resourceName": {
				Type:        genai.TypeString,
				Description: "Optional. The specific name of the resource. If left empty, the tool returns a list of all resources of the specified type. If provided, the tool returns deep details for this specific resource.",
			},
			"resourceType": {
				Type:        genai.TypeString,
				Description: "The type of resource to query. Use 'app' for Kiali applications (grouped by the Kubernetes 'app' label). Use 'argoapp' for ArgoCD Application CRDs (requires ArgoCD installed and the Kiali service account must have read permissions on applications.argoproj.io). ArgoCD Applications have no Kiali UI page so always use this tool (not get_action_ui) for them. When resourceType is 'workload' and the workload is in Ambient mode, ztunnel networking details are included automatically.",
				Enum:        []string{"service", "workload", "app", "namespace", "argoapp"},
			},
		},
		Required: []string{"resourceType"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_ListTraces(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "list_traces.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"namespace": {
				Type:        genai.TypeString,
				Description: "Kubernetes namespace of the service (required).",
			},
			"serviceName": {
				Type:        genai.TypeString,
				Description: "Service name to search traces for (required). Returns multiple traces up to limit.",
			},
			"errorOnly": {
				Type:        genai.TypeBoolean,
				Description: "If true, only consider traces that contain errors. Default false.",
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Optional cluster name. Defaults to the cluster name in the Kiali configuration.",
			},
			"lookbackSeconds": {
				Type:        genai.TypeInteger,
				Description: "How far back to search. Default 600 (10m).",
			},
			"limit": {
				Type:        genai.TypeInteger,
				Description: "Maximum number of traces to return. Default 10.",
			},
		},
		Required: []string{"namespace", "serviceName"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_GetTraceDetails(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "get_trace_details.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"traceId": {
				Type:        genai.TypeString,
				Description: "Trace ID to fetch (required). Obtain from list_traces list response.",
			},
		},
		Required: []string{"traceId"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_ManageIstioConfig(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "manage_istio_config.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"action": {
				Type:        genai.TypeString,
				Description: "Action to perform (write)",
				Enum:        []string{"create", "patch", "delete"},
			},
			"confirmed": {
				Type:        genai.TypeBoolean,
				Description: "CRITICAL: If 'true', the destructive action (create/patch/delete) is executed. If 'false' (or omitted) for create/patch, the tool returns a YAML PREVIEW. Display it to the user and ask for confirmation before calling again with confirmed=true.",
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Cluster containing the Istio object, if not provided, will use the cluster name in the Kiali configuration (KubeConfig)",
			},
			"namespace": {
				Type:        genai.TypeString,
				Description: "Namespace containing the Istio object.",
			},
			"group": {
				Type:        genai.TypeString,
				Description: "API group of the Istio object. Use 'gateway.networking.k8s.io' for Gateway API resources. Use 'inference.networking.k8s.io' for Inference API resources.",
				Enum:        []string{"networking.istio.io", "security.istio.io", "gateway.networking.k8s.io", "inference.networking.k8s.io"},
			},
			"version": {
				Type:        genai.TypeString,
				Description: "API version. Use 'v1' for all resource types.",
			},
			"kind": {
				Type:        genai.TypeString,
				Description: "Kind of the Istio object (e.g., 'VirtualService', 'DestinationRule').",
				Enum: []string{
					"VirtualService", "DestinationRule", "Gateway", "ServiceEntry", "Sidecar",
					"WorkloadEntry", "WorkloadGroup", "EnvoyFilter",
					"AuthorizationPolicy", "PeerAuthentication", "RequestAuthentication",
					"HTTPRoute", "GRPCRoute", "ReferenceGrant", "TCPRoute", "TLSRoute",
					"InferencePool",
				},
			},
			"object": {
				Type:        genai.TypeString,
				Description: "Name of the Istio object.",
			},
			"data": {
				Type:        genai.TypeString,
				Description: "JSON or YAML data for the resource. Required for create and patch actions. For create, you can provide partial content (e.g. only spec) and it will be merged onto a valid template with defaults. Arrays (like servers, http, etc.) are REPLACED entirely, so include ALL elements you want.",
			},
			"dataFormat": {
				Type:        genai.TypeString,
				Description: "Optional hint for the payload format. Usually leave as 'auto'.",
				Enum:        []string{"auto", "json", "yaml"},
			},
		},
		Required: []string{"action", "confirmed", "namespace", "group", "version", "kind", "object"},
	}

	assert.Equal(t, expected, converted)
}

func TestConvertToolToGoogle_FromToolDefinition_ManageIstioConfigRead(t *testing.T) {
	tool, err := mcp.LoadToolDefinition(filepath.Join("..", "..", "mcp", "tools", "manage_istio_config_read.yaml"))
	require.NoError(t, err)

	converted := mapToGenAISchema(tool.GetDefinition())

	expected := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"action": {
				Type:        genai.TypeString,
				Description: "Action to perform (read-only)",
				Enum:        []string{"list", "get"},
			},
			"clusterName": {
				Type:        genai.TypeString,
				Description: "Target cluster. Defaults to Kiali config cluster.",
			},
			"namespace": {
				Type:        genai.TypeString,
				Description: "Namespace. Optional for 'list' (defaults to all). Required for 'get'.",
			},
			"group": {
				Type:        genai.TypeString,
				Description: "API group of the Istio object. Required ONLY for 'get' action. For 'list', OMIT group and kind to retrieve ALL config types in a single call. Use 'gateway.networking.k8s.io' for Gateway API resources. Use 'inference.networking.k8s.io' for Inference API resources.",
				Enum:        []string{"networking.istio.io", "security.istio.io", "gateway.networking.k8s.io", "inference.networking.k8s.io"},
			},
			"version": {
				Type:        genai.TypeString,
				Description: "API version. Use 'v1' for all resource types. Required for 'get' action.",
			},
			"kind": {
				Type:        genai.TypeString,
				Description: "Kind of the Istio object. Required ONLY for 'get' action. For 'list', OMIT to return all kinds at once \u2014 do NOT call separately for each kind.",
				Enum: []string{
					"VirtualService", "DestinationRule", "Gateway", "ServiceEntry", "Sidecar",
					"WorkloadEntry", "WorkloadGroup", "EnvoyFilter",
					"AuthorizationPolicy", "PeerAuthentication", "RequestAuthentication",
					"HTTPRoute", "GRPCRoute", "ReferenceGrant", "TCPRoute", "TLSRoute", "UDPRoute",
					"InferencePool",
				},
			},
			"object": {
				Type:        genai.TypeString,
				Description: "Name of the Istio object. Required for 'get' action.",
			},
			"serviceName": {
				Type:        genai.TypeString,
				Description: "Filter configs by service (VirtualServices, DestinationRules, Gateways). 'list' only.",
			},
		},
		Required: []string{"action"},
	}

	assert.Equal(t, expected, converted)
}
