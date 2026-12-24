# MCP Tools Documentation

This directory contains the Model Context Protocol (MCP) tools that enable the Kiali AI Assistant to interact with the service mesh, Kubernetes resources, and Istio configuration. These tools are called by the AI model to gather information, perform actions, and provide navigation capabilities.

## Table of Contents

- [Overview](#overview)
- [Token Consumption](#token-consumption)
- [Multicluster token consumption](#multicluster-token-consumption)
- [Available Tools](#available-tools)
  - [get_action_ui](#1-get_action_ui)
  - [get_referenced_docs](#2-get_referenced_docs)
  - [get_logs](#3-get_logs)
  - [get_mesh_status](#4-get_mesh_status)
  - [get_mesh_traffic_graph](#5-get_mesh_traffic_graph)
  - [list_traces](#6-list_traces)
  - [get_trace_details](#7-get_trace_details)
  - [get_metrics](#8-get_metrics)
  - [get_pod_performance](#9-get_pod_performance)
  - [list_or_get_resources](#10-list_or_get_resources)
  - [manage_istio_config_read](#11-manage_istio_config_read)
  - [manage_istio_config](#12-manage_istio_config)
  - [troubleshooting](#13-troubleshooting)
  - [get_troubleshooting_snapshot](#14-get_troubleshooting_snapshot)
- [Tool Definitions (YAML)](#tool-definitions-yaml)
- [Tool Execution Flow](#tool-execution-flow)
  - [ExcludedToolNames](#excludedtoolnames)
- [Response Format](#response-format)
- [Usage in AI Conversations](#usage-in-ai-conversations)
- [Adding New Tools](#adding-new-tools)
- [Local MCP Inspector (dev)](#local-mcp-inspector-dev)
- [Testing layers](#testing-layers)
- [Release MCP and pin validation](#release-mcp-and-pin-validation)
  - [Validate pin without publishing](#validate-pin-without-publishing)
  - [When to update mcp_tools tests](#when-to-update-mcp_tools-tests)
  - [Local equivalents](#local-equivalents)

## Overview

MCP tools are functions that the AI can call to:
- Retrieve service mesh topology, health, and traffic data
- List and inspect Kubernetes resources (services, workloads, apps, namespaces)
- Manage Istio configuration objects (create, patch, delete)
- Get logs, metrics, traces, and pod performance data
- Check mesh-wide status (control plane, observability stack, connectivity)
- Generate navigation actions for the Kiali UI
- Find relevant documentation referenced_docs

All tools accept a `*mcputil.KialiInterface` struct and a `map[string]any` of arguments. Tool definitions live in YAML files under `ai/mcp/tools/`.

## Available Tools

### 1. `get_action_ui`

Generates navigation actions for the Kiali UI. The AI calls this tool whenever the user asks to navigate, view, show, or open a resource.

**Parameters**:
- `resourceType` (string, required): The view category — `"service"`, `"workload"`, `"app"`, `"istio"`, `"graph"`, `"overview"`, or `"namespaces"`.
- `namespaces` (string, optional): Comma-separated list of namespaces. If empty, uses all accessible namespaces.
- `resourceName` (string, optional): Specific resource name for detail views. Leave empty for list views.
- `graph` (string, optional): Required only if `resourceType` is `"graph"`. Values: `"mesh"` or `"traffic"`.
- `graphType` (string, optional): Graph granularity — `"versionedApp"`, `"app"`, `"service"`, `"workload"`. Default: `"versionedApp"`.
- `tab` (string, optional): Tab to open for details — `"info"`, `"logs"`, `"metrics"`, `"in_metrics"`, `"out_metrics"`, `"traffic"`, `"traces"`, `"envoy"`. Default: `"info"`.

**Returns**: `GetActionUIResponse` with `actions` array and optional `errors`.

**Examples**:
```json
{"resourceType": "graph", "namespaces": "bookinfo", "graph": "traffic", "graphType": "versionedApp"}
{"resourceType": "service", "namespaces": "default"}
{"resourceType": "workload", "namespaces": "bookinfo", "resourceName": "reviews-v1", "tab": "metrics"}
```

---

### 2. `get_referenced_docs`

Surfaces relevant Istio/Kiali documentation links when the user asks conceptual questions or needs troubleshooting help.

**Parameters**:
- `keywords` (string, required): Comma-separated keywords extracted from the user's query.
- `domain` (string, optional): `"kiali"`, `"istio"`, or `"all"` (default).

**Returns**: Array of up to 3 `Citation` objects with `link`, `title`, and `body`.

**Examples**:
```json
{"keywords": "traffic shifting,canary", "domain": "istio"}
{"keywords": "mtls,security,authentication"}
```

---

### 3. `get_logs`

Gets logs from a Kubernetes Pod or workload. If the pod name is not found, it resolves the workload name and picks a running pod.

**Parameters**:
- `namespace` (string, required): Namespace of the pod.
- `name` (string, required): Pod name (falls back to workload name resolution).
- `workload` (string, optional): Workload name override.
- `container` (string, optional): Container name.
- `tail` (integer, optional): Number of lines from the end. Default 50, max 200.
- `severity` (string, optional): Client-side filter — `"ERROR"`, `"WARN"`, or `"ERROR,WARN"`.
- `previous` (boolean, optional): Return logs from previous terminated container.
- `since` (string, optional): Only return logs from this time on, as an RFC3339 timestamp or a duration before `to` (or now) such as `"30m"`, `"2h"` or `"1d"`.
- `to` (string, optional): Only return logs up to this RFC3339 timestamp. Without `since`, the range starts 30 minutes earlier. The last `tail` lines of the range are returned, but at most 256 KiB of logs are read from the start of the range.
- `clusterName` (string, optional): Cluster name.
- `format` (string, optional): `"codeblock"` (recommended) or `"plain"`.

**Example**:
```json
{"namespace": "bookinfo", "name": "reviews-v1", "tail": 100, "severity": "ERROR"}
```

---

### 4. `get_mesh_status`

Retrieves the high-level health and environment details of the Istio service mesh. Returns control plane status, data plane namespace health, observability stack health (Prometheus, Grafana, tracing), component connectivity, and critical alerts. Use this as the first diagnostic step for mesh-wide issues.

**Parameters**: None required. The tool uses the current Kiali configuration to determine the cluster and mesh.

**Returns**: Compact mesh status with:
- `components.control_plane`: Istiod nodes with cluster, name, namespace, status, version
- `components.data_plane`: Monitored namespaces with injection, ambient, and health status
- `components.data_plane.ztunnel` includes mesh-wide DaemonSet and pod health. The `by_cluster` field reports the same details for each Ambient cluster with ztunnel data.
- `components.observability_stack`: Health of Grafana, Prometheus, tracing (Jaeger/Tempo)
- `connectivity_graph`: Array of `{from, to, status}` connections between mesh components
- `critical_alerts`: Array of `{component, message, impact}` for unhealthy components
- `environment`: Istio version, Kiali version, trust domain, timestamp

**Example**:
```json
{}
```

---

### 5. `get_mesh_traffic_graph`

Returns a compact service-to-service traffic topology with network metrics (throughput, response time, mTLS) for the specified namespaces. The output is LLM-optimized — Cytoscape hash IDs are resolved to human-readable names and the mesh/namespace metadata is stripped.

**Parameters**:
- `namespaces` (string, required): Comma-separated list of namespaces to map.
- `graphType` (string, optional): `"versionedApp"`, `"app"`, `"service"`, `"workload"`. Default: `"versionedApp"`.
- `clusterName` (string, optional): Cluster name. Defaults to the Kiali configuration cluster.

**Returns**: `CompactGraphResponse` with:
- `graphType`, `namespaces`: Metadata
- `nodes`: Array of `{name, type, version}` — only real nodes, no box/compound nodes
- `traffic`: Array of `{source, target, protocol, throughput, responseTimeMs, mTLS, health}` — source/target are human-readable labels like `"productpage (v1)"`
- `health`: Optional `MeshHealthSummary` with overall status and per-namespace breakdown

**Example**:
```json
{"namespaces": "bookinfo", "graphType": "versionedApp"}
```

### 6. `list_traces`

Lists distributed traces for a service from the configured tracing backend (Jaeger/Tempo). Returns a **summary** (namespace, service, total_found, avg_duration_ms) and a **traces** list with id, duration_ms, spans_count, root_op, slowest_service, has_errors. Use **get_trace_details** with a trace id to get the full call hierarchy.

**Parameters** (JSON Schema camelCase; use these names in tool calls):
- `namespace` (string, required): Namespace of the service.
- `serviceName` (string, required): Service name to search traces for.
- `errorOnly` (boolean, optional): If true, only consider error traces.
- `lookbackSeconds` (integer, optional): Search window. Default 600.
- `limit` (integer, optional): Max traces to return. Default 10.
- `clusterName` (string, optional): Cluster name.

**Returns**: `GetTracesListResponse` with `summary` and `traces` (list of lightweight items).

**Example**: List traces for a service
```json
{
  "namespace": "bookinfo",
  "serviceName": "reviews",
  "errorOnly": true,
  "lookbackSeconds": 900
}
```

---

### 7. `get_trace_details`

Fetches one distributed trace by id and returns a **call hierarchy** (service tree with duration, status, nested calls). Call this **after** `list_traces` using a trace `id` from the list.

**Parameters**:
- `traceId` (string, required): Trace id from the tracing backend.

**Returns**: `GetTraceDetailResponse` with `traceId`, `totalMs`, and `hierarchy`.

**Example**:
```json
{"traceId": "1a2b3c4d5e6f7890"}
```

---

### 8. `get_metrics`

Returns Istio/Envoy metrics for a specific resource.

**Parameters**:
- `resourceType` (string, required): `"service"`, `"workload"`, or `"app"`.
- `namespace` (string, required): Namespace.
- `resourceName` (string, required): Resource name.
- `direction` (string, optional): `"inbound"` or `"outbound"`. Default: `"outbound"`.
- `reporter` (string, optional): `"source"`, `"destination"`, or `"both"`. Default: `"source"`.
- `rateInterval` (string, optional): Rate interval. Default: `"10m"`.
- `step` (string, optional): Step between data points in seconds. Default: `"15"`.
- `since` (string, optional): Start of the time range, as an RFC3339 timestamp or a duration before `to` such as `"30m"`, `"2h"` or `"1d"`. Default: 30 minutes before `to`.
- `to` (string, optional): End of the time range, as an RFC3339 timestamp. Default: now. Without `step`, the step is widened for long ranges to stay under the Prometheus limit of 11,000 points per series.
- `requestProtocol` (string, optional): `"http"` or `"grpc"`.
- `quantiles` (string, optional): Comma-separated quantiles. Default: `"0.5,0.95,0.99,0.999"`.
- `byLabels` (string, optional): Comma-separated labels to group by.
- `clusterName` (string, optional): Cluster name.
- `filters` (string, optional): Comma-separated metric filters.
- `rateFunc` (string, optional): `"rate"` or `"irate"`.
- `avg` (string, optional): `"true"` to average over the step interval.
- `queryTime` (string, optional): Legacy Unix end time (prefer `to`).
- `duration` (string, optional): Legacy window before end (prefer `since`).

**Example**:
```json
{"resourceType": "service", "namespace": "bookinfo", "resourceName": "reviews", "direction": "inbound", "rateInterval": "5m"}
```

---

### 9. `get_pod_performance`

Returns a human-readable summary of Pod CPU/memory usage (from Prometheus) compared to Kubernetes requests/limits.

**Parameters**:
- `namespace` (string, required): Namespace.
- `podName` (string, optional): Pod name.
- `workloadName` (string, optional): Workload name (resolves to a pod).
- `timeRange` (string, optional): Time window for CPU rate. Default: `"10m"`.
- `queryTime` (string, optional): End timestamp (RFC3339). Default: now.
- `clusterName` (string, optional): Cluster name.

**Example**:
```json
{"namespace": "bookinfo", "workloadName": "reviews-v1", "timeRange": "10m"}
```

---

### 10. `list_or_get_resources`

Unified tool to list or get details for services, workloads, apps, namespaces, and ArgoCD applications. If `resourceName` is omitted, returns a compact list. If provided, returns detailed information for that specific resource.

**Parameters**:
- `resourceType` (string, required): `"service"`, `"workload"`, `"app"`, `"namespace"`, or `"argoapp"` (ArgoCD).
- `namespaces` (string, optional): Comma-separated namespaces. If empty, queries all accessible namespaces.
- `resourceName` (string, optional): If provided, returns detail view. If empty, returns list view.
- `clusterName` (string, optional): Cluster name. Defaults to the Kiali configuration cluster.

**Returns (list mode)**:
- **Services/Workloads**: `map[cluster][]ResourceListItem` with `name`, `namespace`, `health`, `configuration`, `details`, `labels`, `type` (workloads only).
- **Apps**: `AppListResponse` with `cluster` at root, `applications` array with `name`, `namespace`, `health`, `istio` status, `versions`, `istioReferences`.
- **Namespaces**: `NamespaceListResponse` with `cluster` at root, `namespaces` array with `name`, `injection`, `health`, `counts`, `validations` (omitted when zero).
- **ArgoCD Apps**: `ArgoCDAppListResponse` with `cluster` at root, `applications` array with `name`, `namespace`, `health`, `syncStatus`, `repoURL`.

**Returns (detail mode)**:
- **Services**: `ServiceDetailResponse` with service info, istio config, workloads, endpoints, health status, inbound success rate.
- **Workloads**: `WorkloadDetailResponse` with workload info, replica status, traffic success rates, istio mode/proxy version/sync status, pods, associated services.
- **Apps**: `AppDetailResponse` with app name, services, istio context, workloads with versions.
- **Namespaces**: `NamespaceDetailResponse` with istio context (injection, discovery, revision) and resource counts.
- **ArgoCD Apps**: `ArgoCDAppDetailResponse` with source, destination, sync status, health, managed resources, revision history, operation state.

> **RBAC Requirement**: The `argoapp` resource type queries ArgoCD `Application` CRDs (`applications.argoproj.io`) using a Kubernetes dynamic client. The **Kiali Service Account must have `get` and `list` permissions** on `applications.argoproj.io` in the relevant namespaces (or cluster-wide). Without these permissions, queries will return a permission-denied error. See [ArgoCD RBAC Setup](#argocd-rbac-setup) below.

**Examples**:
```json
{"resourceType": "service", "namespaces": "bookinfo"}
{"resourceType": "workload", "namespaces": "bookinfo", "resourceName": "reviews-v1"}
{"resourceType": "namespace"}
{"resourceType": "namespace", "resourceName": "bookinfo"}
{"resourceType": "app", "namespaces": "bookinfo", "resourceName": "productpage"}
{"resourceType": "argoapp", "namespaces": "argocd"}
{"resourceType": "argoapp", "namespaces": "argocd", "resourceName": "guestbook"}
```

---

### 11. `manage_istio_config_read`

Read-only: list or get Istio configuration objects.

**Parameters**:
- `action` (string, required): `"list"` or `"get"`.
- `namespace` (string, optional for list, required for get): Namespace.
- `group`, `version`, `kind` (required for get): API group/version/kind.
- `object` (string, required for get): Object name.
- `serviceName` (string, optional): Filter by service (list only).
- `clusterName` (string, optional): Cluster name.

**Examples**:
```json
{"action": "list", "namespace": "bookinfo"}
{"action": "get", "namespace": "bookinfo", "group": "networking.istio.io", "version": "v1", "kind": "VirtualService", "object": "reviews"}
```

---

### 12. `manage_istio_config`

Create, patch, or delete Istio configuration. Always use `confirmed: false` first for a preview, then `confirmed: true` after user confirmation.

**Parameters**:
- `action` (string, required): `"create"`, `"patch"`, or `"delete"`.
- `confirmed` (boolean, required): `false` for preview, `true` to execute.
- `namespace` (string, required): Namespace.
- `group` (string, required): API group (e.g. `"networking.istio.io"`).
- `version` (string, required): API version (e.g. `"v1"`).
- `kind` (string, required): Kind (e.g. `"VirtualService"`, `"DestinationRule"`).
- `object` (string, required): Object name.
- `data` (string, required for create/patch): Complete JSON or YAML manifest.
- `dataFormat` (string, optional): `"auto"`, `"json"`, or `"yaml"`.
- `clusterName` (string, optional): Cluster name.

**Example**:
```json
{
  "action": "create",
  "confirmed": false,
  "namespace": "bookinfo",
  "group": "networking.istio.io",
  "version": "v1",
  "kind": "DestinationRule",
  "object": "reviews",
  "data": "apiVersion: networking.istio.io/v1\nkind: DestinationRule\nmetadata:\n  name: reviews\nspec:\n  host: reviews\n  trafficPolicy:\n    loadBalancer:\n      simple: LEAST_CONN\n"
}
```

---

### 13. `troubleshooting`

Runs a comprehensive mesh troubleshooting scan across `get_mesh_status`, `list_or_get_resources`, `manage_istio_config_read`, `analyze_ambient_policies`, and `get_mesh_traffic_graph` (control plane, data plane workloads/services/apps/ArgoCD, Envoy xDS sync status & proxy version drift, missing sidecars, 0-endpoint services, pod lifecycle failures, Istio config validations, Ambient L7 policy enforcement & mTLS status, real-time traffic edge errors/latency/BlackHoleCluster/PassthroughCluster, observability stack, and connectivity) and returns a dashboard of issues. Duplicate targets are reported once.

**Parameters**:
- `namespace` (string, optional): Limit the scan to one namespace. If omitted, checks all accessible namespaces.
- `clusterName` (string, optional): Cluster name. Default: Kiali config cluster.

**Returns**: a JSON array of issues. When chat is enabled and the caller is allowed to use chat, each sub-problem includes `suggestedPrompt` and `suggestedActions`. Otherwise `suggestedActions` is omitted.

The Kiali UI calls this through `POST /api/ai/troubleshooting`. An empty body runs the scan when AI is enabled. `action` plus `prompt` submits an Ask/Fix click and requires the same rights as chat.

---

### 14. `get_troubleshooting_snapshot`

Returns one time-scoped troubleshooting snapshot for a workload, service, External Service, or observability stack component (Prometheus, Grafana, Perses, Tempo/Jaeger). The tool calls Kiali's internal business, graph, tracing, and log services directly, aggregating Kiali workload/service health, Istio config validations related to the target, pod logs summarized to error and warning lines, pod CPU/memory vs requests/limits, Istio metrics, namespace traffic topology, and distributed traces. Health, metrics, topology, and pod performance require Prometheus when enabled; traces are omitted when tracing is disabled. Validations use Kiali's validation cache and do not require Prometheus. This is the preferred first tool for workload and service diagnostics.

External Services (ServiceEntry-backed services, addressed by any of their hosts) have no pods of their own: logs and pod performance are skipped with an explanatory reason, and the snapshot includes the backing ServiceEntry definition (`target.serviceEntry`: hosts, location, resolution). Because external destinations have no sidecar reporting telemetry, metrics default to `reporter=source` for these targets unless overridden.

When the target resolves to a configured observability integration (its `name.namespace` or host matches one of the `external_services` URLs), the snapshot also includes an `observabilityStack` section with a live reachability health check of the integration, plus its configured URLs. If the integration has no in-cluster resource (pure external URL), the target kind is `observabilityService` and mesh sources are skipped; when the component also runs in the cluster, the regular service diagnostics (logs, pod performance, etc.) apply on top.

**Parameters**:
- `namespace` (string, required): Namespace of the target.
- `since` (string, optional): Start of an explicit window, in RFC3339 format. Omit both `since` and `to` to use `durationSeconds`.
- `to` (string, optional): End of an explicit window, in RFC3339 format. Omit both `since` and `to` to use `durationSeconds`.
- `durationSeconds` (integer, optional): Length of a current window ending now. Defaults to `900`.
- `workloadName` (string, optional): Target workload. Provide exactly one of `workloadName` or `serviceName`.
- `serviceName` (string, optional): Target service. Can be a Kubernetes service, an External Service (any host of a ServiceEntry in the namespace), or an observability stack component (e.g. the Prometheus service). Provide exactly one of `workloadName` or `serviceName`.
- `clusterName` (string, optional): Cluster name.
- `direction` (string, optional): Metrics traffic direction. `"inbound"` or `"outbound"`. Default: `"outbound"` for workload targets, `"inbound"` for service targets.
- `graphType` (string, optional): `"versionedApp"` (default), `"app"`, `"service"`, or `"workload"`. The graph is trimmed to the target and its immediate neighbors (capped at 40 nodes) so a busy namespace does not dominate the response.
- `includeHealth`, `includeValidations`, `includeLogs`, `includeMetrics`, `includeGraph`, `includePodPerformance`, `includeTraces` (boolean, optional): Source selectors. All default to `true`.
- `maxLogPods` (integer, optional): Bound for high-cardinality targets; caps both log and pod performance collection. Default is `3`.
- `reporter` (string, optional): Metrics reporter. Default: `"source"` for workload targets, `"destination"` for service targets.

**Returns**: A structured snapshot with `target`, per-source status, and the collected data.

**Example**:
```json
{
  "namespace": "bookinfo",
  "serviceName": "productpage",
  "since": "2026-01-01T10:00:00Z",
  "to": "2026-01-01T11:00:00Z"
}
```

---

## ArgoCD RBAC Setup

To use the `argoapp` resource type in `list_or_get_resources`, the Kiali Service Account needs read access to ArgoCD Application CRDs. Create a `ClusterRole` and `ClusterRoleBinding` (or namespace-scoped `Role`/`RoleBinding` if ArgoCD applications are limited to specific namespaces):

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kiali-argocd-reader
rules:
- apiGroups: ["argoproj.io"]
  resources: ["applications"]
  verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: kiali-argocd-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: kiali-argocd-reader
subjects:
- kind: ServiceAccount
  name: kiali
  namespace: kiali  # adjust to your Kiali namespace
```

Without these permissions, the AI assistant will return a message indicating that ArgoCD Application resources could not be queried.

---

## Tool Definitions (YAML)

Tool definitions are described in YAML files under `ai/mcp/tools/`. Each file defines a single tool (or a list with exactly one tool). The loader reads all `*.yaml`/`*.yml` files and registers them by name.

**Schema**:
- `name`: Tool name, must match the switch case in `ToolDef.Call` in `mcp_tools.go`.
- `description`: Description sent to the AI model. Should instruct the model when and how to use the tool.
- `toolset`: List of handler sets — `default` (chatbot UI), `mcp` (full MCP endpoint). A tool can be in one or both.
- `input_schema`: JSON Schema object describing the tool parameters.

**Example**:
```yaml
- name: "list_or_get_resources"
  description: "Fetches a list of resources OR retrieves detailed data for a specific resource."
  toolset: [default, mcp]
  input_schema:
    type: "object"
    required: ["resourceType"]
    properties:
      resourceType:
        type: "string"
        description: "The type of resource to query."
        enum: ["service", "workload", "app", "namespace", "argoapp"]
      namespaces:
        type: "string"
        description: "Comma-separated list of namespaces to query."
```

## Tool Execution Flow

Tools are loaded via `mcp.LoadTools()` and exposed to providers as tool definitions. Execution is routed by name in `ToolDef.Call`, which receives a `*mcputil.KialiInterface` (bundling the HTTP request, business layer, cache, config, and all service clients) and the tool arguments.

### ExcludedToolNames

`ExcludedToolNames` defines tools that **return UI actions or referenced_docs only**. For these tools, the AI does not interpret the result — the UI consumes the `actions` or `referenced_docs` directly. The AI response includes only an acknowledgment so the conversation can continue.

Current excluded tools: `get_action_ui`, `get_referenced_docs`.

## Response Format

All tools return:
- **Success**: Tool-specific response object + HTTP `200`
- **Error**: Error message string + appropriate HTTP status code (`400`, `403`, `404`, `500`)

Tool responses for `list_or_get_resources` and `get_mesh_traffic_graph` are **compact/LLM-optimized** — raw Kubernetes/Istio model objects are transformed to reduce token usage by 75-90%.

## Usage in AI Conversations

The AI model calls tools based on user queries:
- Navigate/show/view → `get_action_ui`
- Documentation/how-to → `get_referenced_docs`
- Pod logs → `get_logs`
- Mesh health/status/versions → `get_mesh_status`
- Traffic topology/dependencies → `get_mesh_traffic_graph`
- Resource metrics → `get_metrics`
- CPU/memory analysis → `get_pod_performance`
- Distributed traces (list) → `list_traces`; drill-down by id → `get_trace_details`
- Time-scoped incident troubleshooting → `get_troubleshooting_snapshot`
- List/detail resources → `list_or_get_resources`
- List accessible clusters → `list_clusters`
- List/get Istio config → `manage_istio_config_read`
- Create/patch/delete Istio config → `manage_istio_config`

## Adding New Tools

1. Add a YAML definition in `ai/mcp/tools/<tool_name>.yaml`.
2. Implement the tool in `ai/mcp/<tool_name>/` with an `Execute(ki *mcputil.KialiInterface, args map[string]any) (any, int)` function.
3. Add a switch case in `ToolDef.Call` in `mcp_tools.go`.
4. If the tool only emits UI actions/referenced_docs, add the name to `ExcludedToolNames`.
5. Add an integration test at `tests/integration/mcp_tools/<tool_name>_test.go` (file name must match the tool / MCP endpoint name). See [When to update mcp_tools tests](#when-to-update-mcp_tools-tests).
6. If the tool is exposed through [kubernetes-mcp-server](https://github.com/containers/kubernetes-mcp-server), ensure the matching entry exists in that repo's `pkg/toolsets/kiali/tools/endpoints.go` (or coordinate a paired PR).

See existing tools for end-to-end examples.

## Local MCP Inspector (dev)

To exercise tools from this repo in [MCP Inspector](https://modelcontextprotocol.io/docs/tools/inspector) **without** kubernetes-mcp-server, use the stdio shim under [`__dev__/`](__dev__/):

```bash
cd ai/mcp/__dev__
./run.sh   # KIALI_URL=http://localhost:20001, KIALI_TOKEN from `oc whoami -t`
```

See [`__dev__/README.md`](__dev__/README.md) for overrides, auth, and toolset filters.

## Testing layers

MCP coverage uses several complementary layers:

| Layer | Location | What it checks | When it runs |
|-------|----------|----------------|--------------|
| Unit | `ai/mcp/<tool>/…_test.go` | Tool logic in isolation | `make test` / PR CI |
| Integration (`mcp_tools`) | `tests/integration/mcp_tools/` | Live HTTP `/api/chat/mcp/<tool>` against a Kind cluster | PR CI (`integration-tests-backend-mcp`), Release MCP validate |
| Endpoint coverage | `hack/mcp/check-mcp-endpoint-coverage.sh` | Every MCP→Kiali path in kubernetes-mcp-server has a `*_test.go` | Release MCP validate job |
| LLM evals (mcpchecker) | `tests/evals/` | Agent tool use with a real model | Manual / `/run-mcpchecker` — see [MCP evaluation (CI)](#mcp-evaluation-ci) |
| MCP Inspector (dev) | `ai/mcp/__dev__/` | Manual tool calls via Inspector → live Kiali | Local only |

`TestAllToolsHaveIntegrationTests` in `tools_coverage_test.go` also fails CI if a YAML tool under `ai/mcp/tools/` lacks a matching `tests/integration/mcp_tools/<name>_test.go`.

## Release MCP and pin validation

The manual **Release MCP** workflow (`.github/workflows/release-mcp.yml`) publishes Kiali images used by kubernetes-mcp-server to `quay.io/kiali/kiali_mcp`, and can validate the version that MCP currently pins.

**Publish path** (default):

1. Build from the selected `release_branch` (e.g. `v2.33`).
2. Compute the next patch from existing Quay tags and push:
   - `quay.io/kiali/kiali_mcp:vX.Y.Z-<sha7>` (immutable)
   - `quay.io/kiali/kiali_mcp:vX.Y` (floating branch line)
3. Optionally run pin validation (non-blocking after a successful publish).

**Validate path** reads pins from the chosen kubernetes-mcp-server git ref (`build/kiali.mk` → `KIALI_VERSION` / `ISTIO_VERSION`), deploys `quay.io/kiali/kiali_mcp:<KIALI_VERSION>`, runs endpoint coverage, then `tests/integration/mcp_tools`.

Important details:

- Validation checks out **this workflow’s commit** for Kiali hack scripts and `mcp_tools` (so docs/tests from the branch you ran the workflow on are used), while the **deployed image** is the pin from MCP — not necessarily the image just published.
- After publish, validation uses `continue-on-error` so a pin mismatch does not fail the release. With `skip_publication=true`, validation is **blocking**.

Workflow inputs:

| Input | Purpose |
|-------|---------|
| `release_branch` | Branch line to publish from (`v2.33`, `v2.27`, `v2.22`, …) |
| `skip_publication` | Skip Quay push; run pin validation only |
| `kubernetes_mcp_server_ref` | MCP git ref whose `build/kiali.mk` pins are used (default `main`) |
| `run_validation` | Enable/disable the validate job (default `true`) |

### Validate pin without publishing

Use this when you want to confirm that the Kiali image currently pinned by kubernetes-mcp-server still passes `mcp_tools`, without publishing a new tag:

1. GitHub → **Actions** → **Release MCP** → **Run workflow**.
2. Set:
   - `skip_publication` = **true**
   - `run_validation` = **true**
   - `kubernetes_mcp_server_ref` = `main` (or a PR branch / tag / SHA in kubernetes-mcp-server)
   - `release_branch` still required by the form (initialize runs; publish jobs are skipped)
3. Confirm the job summary shows the resolved `KIALI_VERSION` / `ISTIO_VERSION` and that **Validate MCP pin** succeeds (blocking).

Typical uses: before bumping the pin in kubernetes-mcp-server, after changing `mcp_tools` on master, or when debugging a pin breakage without releasing.

### When to update mcp_tools tests

Update or add tests under `tests/integration/mcp_tools/` when:

| Change | Required test update |
|--------|----------------------|
| New tool YAML in `ai/mcp/tools/` | Add `<tool_name>_test.go` (enforced by `TestAllToolsHaveIntegrationTests`) |
| New MCP→Kiali endpoint in kubernetes-mcp-server `endpoints.go` | Add `<endpoint>_test.go` (enforced by `check-mcp-endpoint-coverage.sh` on Release MCP validate) |
| Behavior / contract change of an existing tool | Update that tool’s integration test (and unit tests as needed) |
| Internal-only refactor with no API/YAML change | Usually no new `mcp_tools` file; keep existing tests green |

Naming rule: the integration test file must be named `<endpoint>_test.go` where `<endpoint>` matches both the tool YAML basename and the path segment after `/api/chat/mcp/` in kubernetes-mcp-server.

### Local equivalents

Endpoint coverage (clone kubernetes-mcp-server first):

```bash
hack/mcp/check-mcp-endpoint-coverage.sh /path/to/kubernetes-mcp-server tests/integration/mcp_tools
```

Run `mcp_tools` against a pinned `kiali_mcp` image (same idea as validate-only):

```bash
# Read KIALI_VERSION / ISTIO_VERSION from kubernetes-mcp-server build/kiali.mk, then:
hack/run-integration-tests.sh \
  --test-suite backend \
  --mcp-tools true \
  --kiali-version "<KIALI_VERSION>" \
  --kiali-image-name quay.io/kiali/kiali_mcp \
  --istio-version "<ISTIO_VERSION>"
```

For day-to-day PR work against a locally built binary/image, CI uses:

```bash
hack/run-integration-tests.sh --test-suite backend --mcp-tools true
```

# Token Consumption
<!-- TOKENS-CONSUMPTION-START -->

### Evaluation Summary

| Metric | Value |
|--------|-------|
| Tasks Passed | 22/22 (100%) |
| Assertions Pass Rate | 100% |
| Total Tokens Estimate | 96035 |
| MCP Schema Tokens | 66748 |

### Per-Task Breakdown

| Task | Tokens Estimate | MCP Schema Tokens | Passed |
|------|----------------:|------------------:|--------|
| Create Istio Gateway | 4040 | 3034 | ✅ |
| Remove Fault Injection | 9060 | 3034 | ✅ |
| List and Validate VirtualServices | 4621 | 3034 | ✅ |
| List Comprehensive Istio Configuration | 3330 | 3034 | ✅ |
| List and Validate DestinationRules | 3168 | 3034 | ✅ |
| Update Traffic Shifting | 5901 | 3034 | ✅ |
| Analyze Service Traffic Volume | 4399 | 3034 | ✅ |
| Analyze Workload Response Times | 3339 | 3034 | ✅ |
| Identify Degraded Namespaces | 3440 | 3034 | ✅ |
| List Mesh-Enabled Namespaces | 3440 | 3034 | ✅ |
| Inspect Service Details | 4989 | 3034 | ✅ |
| Inspect Workload Details | 3398 | 3034 | ✅ |
| Inventory Namespace Services | 3444 | 3034 | ✅ |
| Inventory Workloads with Sidecar Status | 3760 | 3034 | ✅ |
| Comprehensive Mesh Health Audit | 4535 | 3034 | ✅ |
| Visualize Namespace Traffic | 3943 | 3034 | ✅ |
| Audit Control Plane Connectivity | 3440 | 3034 | ✅ |
| Visualize Cross-Namespace Traffic | 4049 | 3034 | ✅ |
| Visualize Workload-Level Topology | 3993 | 3034 | ✅ |
| Debug Service Errors via Logs | 6011 | 3034 | ✅ |
| Analyze Latency with Distributed Tracing | 6127 | 3034 | ✅ |
| Retrieve Recent Workload Logs | 3608 | 3034 | ✅ |
<!-- TOKENS-CONSUMPTION-END -->

## Multicluster token consumption

Results from the **multicluster** mcpchecker job (`tests/evals/gemini/eval-multicluster.yaml`). Updated automatically when `tests/evals/results/mcpchecker-gemini-multicluster-eval-out.json` exists (for example after a successful baseline run on `master`).

<!-- TOKENS-CONSUMPTION-MULTICLUSTER-START -->

### Evaluation Summary

| Metric | Value |
|--------|-------|
| Tasks Passed | 6/6 (100%) |
| Assertions Pass Rate | 100% |
| Total Tokens Estimate | 26497 |
| MCP Schema Tokens | 18204 |

### Per-Task Breakdown

| Task | Tokens Estimate | MCP Schema Tokens | Passed |
|------|----------------:|------------------:|--------|
| Audit Multicluster Mesh Health | 5514 | 3034 | ✅ |
| Analyze Remote Service Metrics | 4276 | 3034 | ✅ |
| Discover Accessible Clusters | 3439 | 3034 | ✅ |
| Inspect Remote Cluster Workload | 5473 | 3034 | ✅ |
| Visualize West Cluster Traffic | 3808 | 3034 | ✅ |
| List Remote Cluster Traces | 3987 | 3034 | ✅ |
<!-- TOKENS-CONSUMPTION-MULTICLUSTER-END -->

## MCP evaluation (CI)

The repository runs [mcpchecker](https://github.com/mcpchecker/mcpchecker) in GitHub Actions against:

1. A **single-cluster** Kind environment with Istio and Kiali (`hack/run-integration-tests.sh --test-suite backend --setup-only true`)
2. A **primary-remote multicluster** Kind environment — same setup as Cypress multicluster tests (`hack/run-integration-tests.sh --test-suite frontend-primary-remote --setup-only true`; Jaeger tracing, no Tempo)

Multicluster-specific tasks live under `tests/evals/tasks-multicluster/` and run only in the second job. This is separate from unit/integration tests: it uses an LLM agent and costs API usage.

### Multicluster evaluation tasks

Primary-remote setup uses Kind clusters **east** (home, where Kiali runs) and **west** (remote). Bookinfo is split: productpage and most workloads on east; reviews versions (v1–v3) on west.

| Task | MCP tools exercised | What it validates |
|------|---------------------|-------------------|
| Discover Accessible Clusters | `list_clusters`¹ | Cluster names (east/west) and which is home |
| Inspect Remote Cluster Workload | `list_or_get_resources` | Workload detail with `clusterName=west` |
| Visualize West Cluster Traffic | `get_mesh_traffic_graph` | Traffic graph scoped to west |
| Analyze Remote Service Metrics | `get_metrics` | Inbound metrics for reviews on west |
| List Remote Cluster Traces | `list_traces` | Traces for reviews on west (Jaeger, same as frontend-primary-remote CI) |
| Audit Multicluster Mesh Health | `get_mesh_status` | Control/data plane health across clusters |

¹ Kiali implements `list_clusters` and lists it in `KubernetesMCPServerEndpoints` (`tests/integration/mcp_tools`) ahead of a paired [kubernetes-mcp-server](https://github.com/containers/kubernetes-mcp-server) change to delegate `/api/chat/mcp/list_clusters`. Until that upstream PR lands, evals reach Kiali tools through kubernetes-mcp-server's existing kiali toolset (for example `get_mesh_status` for cluster discovery).

Task definitions: `tests/evals/tasks-multicluster/*/`.

### Running multicluster evals locally

```bash
# 1. Build and set up primary-remote Kind + Kiali (same suite as Cypress multicluster tests)
make build-ui build
hack/run-integration-tests.sh --test-suite frontend-primary-remote --setup-only true

# 2. Install eval tooling and start kubernetes-mcp-server
make mcp-install-tools mcp-start-server

# 3. Run multicluster eval (requires GEMINI_API_KEY)
export GEMINI_API_KEY=...
make mcp-run-eval-multicluster
make mcp-eval-summary MCP_EVAL_RESULTS=tests/evals/results/mcpchecker-gemini-multicluster-eval-out.json

# 4. Stop MCP server when done
make mcp-stop-server
```

### How to trigger the workflow

1. **On a pull request** — Comment `/run-mcpchecker` on the PR. Only collaborators with **write** or **admin** permission on the repository can trigger it. When the run completes, the **mcpchecker MCP Evaluation - Report** workflow posts a results comment on the same PR.

2. **Manually** — In GitHub: **Actions** → workflow **mcpchecker MCP Evaluation** → **Run workflow**. Pick the branch and optionally enable **verbose** output.

### Requirements

- Configure the **`GEMINI_API_KEY`** repository secret. Eval configuration lives under `tests/evals/`:
  - Single-cluster: `tests/evals/gemini/eval.yaml`
  - Multicluster: `tests/evals/gemini/eval-multicluster.yaml`

### Where it is defined

| Piece | Location |
|-------|----------|
| Main workflow | `.github/workflows/mcpchecker.yml` |
| Single-cluster eval config | `tests/evals/gemini/eval.yaml` |
| Multicluster eval config | `tests/evals/gemini/eval-multicluster.yaml` |
| Multicluster tasks | `tests/evals/tasks-multicluster/` |
| PR results comment | `.github/workflows/mcpchecker.yml` (`post-pr-eval-report` job) |
| Make targets (install, run eval, token summary) | `make/Makefile.mcp.mk` |
| Multicluster local setup | `hack/run-integration-tests.sh --test-suite frontend-primary-remote --setup-only true` |
| Multicluster eval run | `make mcp-run-eval-multicluster` |

### Token baseline

Successful runs that are **not** tied to a PR comment trigger (for example a manual run on `master`) can update the committed eval baselines via the **Update Token Baseline** job: it refreshes `tests/evals/results/mcpchecker-gemini-eval-out.json`, `tests/evals/results/mcpchecker-gemini-multicluster-eval-out.json`, and the [Token Consumption](#token-consumption) and [Multicluster token consumption](#multicluster-token-consumption) sections (through `hack/mcp/update-token-readme.sh`) and may open an automated PR.

The multicluster baseline file is created on the first successful multicluster run on `master`; until then, PR diff comments show _no baseline_ for that job. The update job refreshes each baseline independently when its eval job succeeds.

