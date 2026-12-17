package get_troubleshooting_snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	core_v1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/kiali/kiali/ai/mcp/get_mesh_traffic_graph"
	"github.com/kiali/kiali/ai/mcp/get_metrics"
	"github.com/kiali/kiali/ai/mcp/get_pod_performance"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/graph"
	graphApi "github.com/kiali/kiali/graph/api"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	jaegerModel "github.com/kiali/kiali/tracing/jaeger/model"
	jaegerModels "github.com/kiali/kiali/tracing/jaeger/model/json"
)

const (
	defaultSnapshotSeconds     = 900
	defaultMaxLogPods          = 3
	defaultTailLines           = 100
	defaultTraceLimit          = 20
	maxLogFetchBytes           = int64(256 * 1024)
	maxMaxLogPods              = 20
	maxSnapshotDurationSeconds = 24 * 60 * 60

	maxSummarizedLogEntries = 20
	recentLogTailEntries    = 5

	targetKindObservabilityService = "observabilityService"
	observabilityOnlySourceReason  = "observability integrations with no in-cluster resource are diagnosed from observabilityStack only"
)

func Execute(kialiInterface *mcputil.KialiInterface, args map[string]interface{}) (TroubleshootingSnapshotResponse, string, int) {
	parsed, errMsg, code := parseArgs(args, kialiInterface)
	if code != http.StatusOK {
		return TroubleshootingSnapshotResponse{}, errMsg, code
	}
	if errMsg, code := validateNamespaceAccess(kialiInterface, parsed); code != http.StatusOK {
		return TroubleshootingSnapshotResponse{}, errMsg, code
	}

	obsTarget := matchObservabilityTarget(kialiInterface.Conf, parsed.WorkloadName, parsed.ServiceName, parsed.Namespace)

	workloads, target, resolveWarnings, resolveErrMsg, resolveCode := resolveTarget(kialiInterface, parsed)
	if resolveCode != http.StatusOK {
		if obsTarget == nil && isObservabilityResolveFallback(resolveCode) {
			// The target may name a configured observability integration even
			// when the configured URL host does not match name.namespace (e.g.
			// Perses configured with an external URL and no in-cluster
			// deployment of its own).
			obsTarget = matchObservabilityTargetByName(kialiInterface.Conf, parsed.WorkloadName, parsed.ServiceName)
		}
		if obsTarget == nil || !isObservabilityResolveFallback(resolveCode) {
			return TroubleshootingSnapshotResponse{}, resolveErrMsg, resolveCode
		}
		// Observability integrations can be pure external URLs with no in-cluster
		// resource; diagnose them from the observability stack source only.
		targetName := parsed.WorkloadName
		if targetName == "" {
			targetName = parsed.ServiceName
		}
		workloads = nil
		target = TargetSummary{Kind: targetKindObservabilityService, Name: targetName}
	}
	parsed.IsExternalService = target.Kind == "externalService"
	parsed.IsObservabilityOnly = target.Kind == targetKindObservabilityService
	if parsed.IsExternalService && !parsed.ReporterExplicit {
		// External destinations have no sidecar reporting telemetry, so the
		// only metrics available are the ones reported by client proxies
		// (reporter=source). The query stays destination-scoped via
		// destination_service_name, which direction=inbound provides.
		parsed.Reporter = "source"
	}

	response := TroubleshootingSnapshotResponse{
		Query:    parsed,
		Sources:  map[string]SourceStatus{},
		Target:   snapshotTargetSummary(parsed, target),
		Warnings: resolveWarnings,
	}

	// The Prometheus client swallows connection failures and returns empty data,
	// so reachability is probed live up front (via the IstioStatusService addon
	// probe) to keep "no traffic in the window" distinguishable from "Prometheus
	// is down" in the sources statuses. The result is shared with the
	// observability stack source so a Prometheus target is not probed twice.
	promHealth, promErrMsg := "", ""
	if kialiInterface.Conf.ExternalServices.Prometheus.Enabled {
		promHealth, promErrMsg = observabilityHealth(kialiInterface, &observabilityTarget{component: "Prometheus", configKey: "prometheus"}, parsed.ClusterName)
	}
	var promErr string
	if promHealth != "Healthy" {
		promErr = promErrMsg
	}

	serviceDetails := &serviceDetailsResult{}
	collectObservabilityStack(kialiInterface, parsed, obsTarget, promHealth, promErrMsg, &response)
	collectHealth(kialiInterface, parsed, promErr, &response, serviceDetails)
	collectIstioValidations(kialiInterface, parsed, &response, serviceDetails)
	collectMetrics(kialiInterface, parsed, promErr, &response)
	collectGraph(kialiInterface, parsed, promErr, &response)
	collectTraces(kialiInterface, parsed, workloads, &response)
	collectLogs(kialiInterface, parsed, workloads, &response)
	collectPodPerformance(kialiInterface, parsed, promErr, workloads, &response)

	return response, "", http.StatusOK
}

func parseArgs(args map[string]interface{}, kialiInterface *mcputil.KialiInterface) (TroubleshootingSnapshotArgs, string, int) {
	parsed := TroubleshootingSnapshotArgs{}
	if kialiInterface == nil || kialiInterface.Conf == nil {
		return parsed, "Kiali interface is not available", http.StatusInternalServerError
	}

	parsed.Namespace = mcputil.GetStringArg(args, "namespace", "ns")
	parsed.WorkloadName = mcputil.GetStringArg(args, "workloadName", "workload_name", "workload")
	parsed.ServiceName = mcputil.GetStringArg(args, "serviceName", "service_name", "service")
	parsed.ClusterName = mcputil.GetStringOrDefault(args, kialiInterface.Conf.KubernetesConfig.ClusterName, "clusterName", "cluster_name", "cluster")
	parsed.GraphType = mcputil.GetStringOrDefault(args, "versionedApp", "graphType", "graph_type")
	// Service metrics are destination-side in Istio telemetry: only inbound/destination
	// queries carry the destination_service_name scoping label. Outbound would match
	// traffic for the whole cluster, so the defaults differ per target kind.
	defaultDirection, defaultReporter := "outbound", "source"
	if parsed.ServiceName != "" {
		defaultDirection, defaultReporter = "inbound", "destination"
	}
	parsed.Direction = mcputil.GetStringOrDefault(args, defaultDirection, "direction")
	parsed.Reporter = mcputil.GetStringOrDefault(args, defaultReporter, "reporter")
	parsed.ReporterExplicit = argsContainAny(args, "reporter")
	parsed.Since = mcputil.GetStringArg(args, "since", "startTime", "start_time")
	parsed.To = mcputil.GetStringArg(args, "to", "endTime", "end_time")
	var errMsg string
	var code int
	parsed.DurationSeconds, errMsg, code = parsePositiveIntArg(args, defaultSnapshotSeconds, maxSnapshotDurationSeconds, "durationSeconds", "duration_seconds")
	if code != http.StatusOK {
		return parsed, errMsg, code
	}
	parsed.IncludeLogs = mcputil.AsBoolOrDefault(args, true, "includeLogs", "include_logs")
	parsed.IncludeMetrics = mcputil.AsBoolOrDefault(args, true, "includeMetrics", "include_metrics")
	parsed.IncludeTraces = mcputil.AsBoolOrDefault(args, true, "includeTraces", "include_traces")
	parsed.IncludePodPerformance = mcputil.AsBoolOrDefault(args, true, "includePodPerformance", "include_pod_performance")
	parsed.IncludeHealth = mcputil.AsBoolOrDefault(args, true, "includeHealth", "include_health")
	parsed.IncludeValidations = mcputil.AsBoolOrDefault(args, true, "includeValidations", "include_validations")
	parsed.IncludeGraph = mcputil.AsBoolOrDefault(args, true, "includeGraph", "include_graph")
	parsed.MaxLogPods, errMsg, code = parsePositiveIntArg(args, defaultMaxLogPods, maxMaxLogPods, "maxLogPods", "max_log_pods")
	if code != http.StatusOK {
		return parsed, errMsg, code
	}
	if parsed.Namespace == "" {
		return parsed, "namespace is required", http.StatusBadRequest
	}
	if parsed.WorkloadName == "" && parsed.ServiceName == "" {
		return parsed, "workloadName or serviceName is required", http.StatusBadRequest
	}
	if parsed.WorkloadName != "" && parsed.ServiceName != "" {
		return parsed, "provide either workloadName or serviceName, not both", http.StatusBadRequest
	}
	if (parsed.Since == "") != (parsed.To == "") {
		return parsed, "provide both since and to, or omit them to use durationSeconds ending now", http.StatusBadRequest
	}
	// An explicit since/to window wins over durationSeconds: models often send
	// both, and rejecting the call forces a wasted round-trip for no benefit.
	if parsed.Direction != "inbound" && parsed.Direction != "outbound" {
		return parsed, "direction must be inbound or outbound", http.StatusBadRequest
	}
	if err := models.ValidateReporter(parsed.Reporter); err != nil {
		return parsed, err.Error(), http.StatusBadRequest
	}
	switch parsed.GraphType {
	case graph.GraphTypeApp, graph.GraphTypeService, graph.GraphTypeVersionedApp, graph.GraphTypeWorkload:
	default:
		return parsed, "graphType must be one of app, service, versionedApp, workload", http.StatusBadRequest
	}

	now := time.Now().UTC()
	if parsed.Since != "" && parsed.To != "" {
		start, startErr := time.Parse(time.RFC3339, parsed.Since)
		if startErr != nil {
			return parsed, "invalid since timestamp: expected RFC3339", http.StatusBadRequest
		}
		end, endErr := time.Parse(time.RFC3339, parsed.To)
		if endErr != nil {
			return parsed, "invalid to timestamp: expected RFC3339", http.StatusBadRequest
		}
		if !end.After(start) {
			return parsed, "to must be later than since", http.StatusBadRequest
		}
		if end.Sub(start) > time.Duration(maxSnapshotDurationSeconds)*time.Second {
			return parsed, fmt.Sprintf("the since/to window must not exceed %d seconds", maxSnapshotDurationSeconds), http.StatusBadRequest
		}
		parsed.SinceTime = start
		parsed.ToTime = end
	} else {
		parsed.ToTime = now
		parsed.SinceTime = now.Add(-time.Duration(parsed.DurationSeconds) * time.Second)
		parsed.Since = parsed.SinceTime.Format(time.RFC3339)
		parsed.To = parsed.ToTime.Format(time.RFC3339)
	}

	return parsed, "", http.StatusOK
}

func parsePositiveIntArg(args map[string]interface{}, defaultValue, maxValue int, keys ...string) (int, string, int) {
	label := keys[0]
	for _, key := range keys {
		if val, ok := args[key]; ok {
			parsed := mcputil.AsInt(val)
			if parsed <= 0 {
				return 0, fmt.Sprintf("%s must be greater than zero", label), http.StatusBadRequest
			}
			if parsed > maxValue {
				return 0, fmt.Sprintf("%s must not exceed %d", label, maxValue), http.StatusBadRequest
			}
			return parsed, "", http.StatusOK
		}
	}
	return defaultValue, "", http.StatusOK
}

func argsContainAny(args map[string]interface{}, names ...string) bool {
	for _, name := range names {
		if _, ok := args[name]; ok {
			return true
		}
	}
	return false
}

func validateNamespaceAccess(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs) (string, int) {
	_, err := kialiInterface.BusinessLayer.Namespace.GetClusterNamespace(kialiInterface.Request.Context(), args.Namespace, args.ClusterName)
	if err == nil {
		return "", http.StatusOK
	}
	if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) || k8serrors.IsUnauthorized(err) || business.IsAccessibleError(err) {
		return fmt.Sprintf("Namespace %q is not accessible in cluster %q.", args.Namespace, args.ClusterName), http.StatusForbidden
	}
	return fmt.Sprintf("failed to validate namespace %q in cluster %q: %v", args.Namespace, args.ClusterName, err), http.StatusInternalServerError
}

func resolveTarget(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs) ([]*models.Workload, TargetSummary, []string, string, int) {
	ctx := kialiInterface.Request.Context()
	if args.ServiceName != "" {
		svc, err := kialiInterface.BusinessLayer.Svc.GetService(ctx, args.ClusterName, args.Namespace, args.ServiceName)
		if err != nil {
			errMsg, code := resourceError("service", args.Namespace, args.ServiceName, err)
			return nil, TargetSummary{}, nil, errMsg, code
		}

		kind := "service"
		target := TargetSummary{Kind: kind, Name: args.ServiceName}
		var warnings []string
		if svc.Type == "External" {
			// External services are backed by a ServiceEntry and have no pods
			// of their own, so workload-based sources do not apply.
			kind = "externalService"
			target.Kind = kind
			serviceEntry, seErr := findServiceEntryForHost(kialiInterface, args, svc.Name)
			if seErr != nil {
				// A failed lookup must not read as "no ServiceEntry exists".
				warnings = append(warnings, fmt.Sprintf("failed to look up the ServiceEntry for external service %q in namespace %q: %v", args.ServiceName, args.Namespace, seErr))
			} else {
				target.ServiceEntry = serviceEntry
			}
		}

		rateInterval := args.ToTime.Sub(args.SinceTime).String()
		workloads := make([]*models.Workload, 0)
		labelSelector := labels.Set(svc.Selectors).String()
		if labelSelector != "" {
			namespaceWorkloads, listErr := kialiInterface.BusinessLayer.Workload.GetNamespaceWorkloads(ctx, args.ClusterName, args.Namespace, labelSelector)
			if listErr != nil {
				// An empty workload list must mean "no backing workloads", not a
				// failed listing; otherwise the snapshot would mislead the model.
				return nil, TargetSummary{}, nil, fmt.Sprintf("failed to list workloads backing service %q in namespace %q: %v", args.ServiceName, args.Namespace, listErr), http.StatusInternalServerError
			}
			workloads = make([]*models.Workload, 0, len(namespaceWorkloads))
			for _, workload := range namespaceWorkloads {
				if workload == nil || workload.Name == "" {
					continue
				}
				fullWorkload, workloadErr := kialiInterface.BusinessLayer.Workload.GetWorkload(ctx, business.WorkloadCriteria{
					Cluster:      args.ClusterName,
					Namespace:    args.Namespace,
					WorkloadName: workload.Name,
					QueryTime:    args.ToTime,
					RateInterval: rateInterval,
				})
				if workloadErr != nil {
					// Partial resolution stays usable; surface it so the model does not
					// treat the missing workload as nonexistent.
					warnings = append(warnings, fmt.Sprintf("failed to resolve workload %q backing service %q: %v", workload.Name, args.ServiceName, workloadErr))
					continue
				}
				workloads = append(workloads, fullWorkload)
			}
		}

		names := make([]string, 0, len(workloads))
		for _, workload := range workloads {
			names = append(names, workload.Name)
		}
		target.Workloads = names
		return workloads, target, warnings, "", http.StatusOK
	}

	workload, err := kialiInterface.BusinessLayer.Workload.GetWorkload(ctx, business.WorkloadCriteria{
		Cluster:      args.ClusterName,
		Namespace:    args.Namespace,
		WorkloadName: args.WorkloadName,
		QueryTime:    args.ToTime,
		RateInterval: args.ToTime.Sub(args.SinceTime).String(),
	})
	if err != nil {
		errMsg, code := resourceError("workload", args.Namespace, args.WorkloadName, err)
		return nil, TargetSummary{}, nil, errMsg, code
	}
	return []*models.Workload{workload}, TargetSummary{Kind: "workload", Name: workload.Name, Workloads: []string{workload.Name}}, nil, "", http.StatusOK
}

func findServiceEntryForHost(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, host string) (*ServiceEntryInfo, error) {
	configs, err := kialiInterface.BusinessLayer.IstioConfig.GetIstioConfigListForNamespace(
		kialiInterface.Request.Context(),
		args.ClusterName,
		args.Namespace,
		business.IstioConfigCriteria{IncludeServiceEntries: true},
	)
	if err != nil {
		return nil, err
	}
	for _, se := range configs.ServiceEntries {
		if se == nil {
			continue
		}
		for _, seHost := range se.Spec.Hosts {
			if seHost == host {
				return &ServiceEntryInfo{
					Hosts:      se.Spec.Hosts,
					Location:   string(se.Spec.Location),
					Name:       se.Name,
					Namespace:  se.Namespace,
					Resolution: string(se.Spec.Resolution),
				}, nil
			}
		}
	}
	return nil, nil
}

func resourceError(kind, namespace, name string, err error) (string, int) {
	message := fmt.Sprintf("failed to get %s %q in namespace %q: %v", kind, name, namespace, err)
	if k8serrors.IsNotFound(err) {
		return message, http.StatusNotFound
	}
	if k8serrors.IsForbidden(err) || k8serrors.IsUnauthorized(err) || business.IsAccessibleError(err) {
		return message, http.StatusForbidden
	}
	return message, http.StatusInternalServerError
}

func isObservabilityResolveFallback(code int) bool {
	return code == http.StatusNotFound || code == http.StatusForbidden
}

func snapshotTargetSummary(parsed TroubleshootingSnapshotArgs, target TargetSummary) TargetSummary {
	return TargetSummary{
		Cluster:      parsed.ClusterName,
		Kind:         target.Kind,
		Name:         target.Name,
		Namespace:    parsed.Namespace,
		ServiceEntry: target.ServiceEntry,
		Workloads:    target.Workloads,
	}
}

func skipMeshSourceForObservabilityOnly(args TroubleshootingSnapshotArgs, source string, response *TroubleshootingSnapshotResponse) bool {
	if !args.IsObservabilityOnly {
		return false
	}
	response.Sources[source] = SourceStatus{Enabled: true, Included: false, Reason: observabilityOnlySourceReason}
	return true
}

func collectMetrics(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, promErr string, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: kialiInterface.Conf.ExternalServices.Prometheus.Enabled, Included: false}
	response.Metrics = nil
	if skipMeshSourceForObservabilityOnly(args, "metrics", response) {
		return
	}
	if !args.IncludeMetrics {
		status.Reason = "disabled by request"
		response.Sources["metrics"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "Prometheus is disabled"
		response.Sources["metrics"] = status
		return
	}
	if promErr != "" {
		setError(response, "metrics", errors.New(promErr))
		status.Reason = "Prometheus is unreachable"
		response.Sources["metrics"] = status
		return
	}

	query := models.IstioMetricsQuery{
		Cluster:   args.ClusterName,
		Namespace: args.Namespace,
	}
	// FillDefaults unconditionally overwrites Direction and Reporter, so it must
	// run before assigning the validated args.
	query.FillDefaults()
	query.Direction = args.Direction
	query.Reporter = args.Reporter
	if args.ServiceName != "" {
		query.Service = args.ServiceName
	} else {
		query.Workload = args.WorkloadName
	}
	query.Start = args.SinceTime
	query.End = args.ToTime
	query.Step = time.Duration(defaultStepSeconds(args)) * time.Second
	query.RateInterval = defaultRateInterval(args)
	query.Quantiles = []string{"0.5", "0.95", "0.99", "0.999"}
	query.Avg = true

	metrics, err := business.NewMetricsService(kialiInterface.Prom, kialiInterface.Conf).GetMetrics(kialiInterface.Request.Context(), query, nil)
	if err != nil {
		setError(response, "metrics", err)
		status.Reason = "metrics request failed"
	} else {
		resourceType := "workload"
		resourceName := args.WorkloadName
		if args.ServiceName != "" {
			resourceType = "service"
			resourceName = args.ServiceName
		}
		summary := get_metrics.SummarizeMetricsForLLM(metrics, resourceType, args.Namespace, resourceName, &query)
		response.Metrics = &summary
		status.Included = true
	}
	response.Sources["metrics"] = status
}

func collectGraph(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, promErr string, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: kialiInterface.Conf.ExternalServices.Prometheus.Enabled, Included: false}
	response.Graph = nil
	if skipMeshSourceForObservabilityOnly(args, "graph", response) {
		return
	}
	if !args.IncludeGraph {
		status.Reason = "disabled by request"
		response.Sources["graph"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "Prometheus is disabled"
		response.Sources["graph"] = status
		return
	}
	if promErr != "" {
		setError(response, "graph", errors.New(promErr))
		status.Reason = "Prometheus is unreachable"
		response.Sources["graph"] = status
		return
	}

	graphRequest, _ := http.NewRequestWithContext(kialiInterface.Request.Context(), http.MethodGet, "/internal/troubleshooting/graph", nil)
	query := graphRequest.URL.Query()
	query.Set("clusterName", args.ClusterName)
	query.Set("duration", args.ToTime.Sub(args.SinceTime).String())
	query.Set("graphType", args.GraphType)
	query.Set("namespaces", args.Namespace)
	query.Set("queryTime", strconv.FormatInt(args.ToTime.Unix(), 10))
	graphRequest.URL.RawQuery = query.Encode()

	// The graph API signals errors via panic; without a recover a transient
	// failure (e.g. Prometheus unreachable) would crash the whole Kiali process.
	var code int
	var payload interface{}
	func() {
		defer func() {
			if r := recover(); r != nil {
				msg := graphPanicMessage(r)
				log.Errorf("get_troubleshooting_snapshot: graph collection recovered from panic: %s", msg)
				code = http.StatusInternalServerError
				payload = msg
			}
		}()
		code, payload, _ = graphApi.GraphNamespaces(
			kialiInterface.Request.Context(),
			kialiInterface.BusinessLayer,
			kialiInterface.Prom,
			graph.NewOptions(graphRequest, kialiInterface.BusinessLayer, kialiInterface.Conf),
		)
	}()
	if code != http.StatusOK {
		setError(response, "graph", fmt.Errorf("%v", payload))
		status.Reason = "graph request failed"
	} else {
		raw, err := json.Marshal(payload)
		if err != nil {
			setError(response, "graph", err)
			status.Reason = "graph response encoding failed"
		} else {
			graph := get_mesh_traffic_graph.TransformGraph(raw, args.GraphType, []string{args.Namespace}, nil, nil)
			if warning := trimGraphToTarget(&graph, args); warning != "" {
				response.Warnings = append(response.Warnings, warning)
			}
			response.Graph = &graph
			status.Included = true
		}
	}
	response.Sources["graph"] = status
}

// maxGraphNodes caps the graph so a busy namespace cannot dominate the LLM
// context even after the neighborhood trim (e.g. a target with many edges).
const maxGraphNodes = 40

// trimGraphToTarget narrows the namespace graph to the target node and its
// immediate neighbors (plus the hard maxGraphNodes cap). Returns a warning to
// surface when anything was trimmed, or "" when the graph is left untouched.
func trimGraphToTarget(graph *get_mesh_traffic_graph.CompactGraphResponse, args TroubleshootingSnapshotArgs) string {
	targetName := args.WorkloadName
	targetKind := "workload"
	if targetName == "" {
		targetName = args.ServiceName
		targetKind = "service"
	}
	if targetName == "" || len(graph.Nodes) == 0 {
		return ""
	}

	isTarget := func(name string) bool {
		return graphNameMatchesTarget(name, targetName, targetKind) ||
			graphNameMatchesTarget(graphNameKey(name), targetName, targetKind)
	}
	targetFound := false
	for _, node := range graph.Nodes {
		if isTarget(node.Name) {
			targetFound = true
			break
		}
	}

	keep := map[string]bool{}
	if targetFound {
		for _, node := range graph.Nodes {
			if isTarget(node.Name) {
				keep[node.Name] = true
			}
		}
		for _, edge := range graph.Traffic {
			if isTarget(edge.Source) || isTarget(edge.Target) {
				keep[graphNameKey(edge.Source)] = true
				keep[graphNameKey(edge.Target)] = true
			}
		}
	} else {
		// Nothing to center the neighborhood on (e.g. an external host that
		// is not a graph node); only the hard cap applies.
		for _, node := range graph.Nodes {
			keep[node.Name] = true
		}
	}

	nodeNames := make([]string, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if keep[node.Name] {
			nodeNames = append(nodeNames, node.Name)
		}
	}
	capped := false
	if len(nodeNames) > maxGraphNodes {
		// Target nodes sort first so the cap never drops the target itself.
		sort.SliceStable(nodeNames, func(i, j int) bool {
			return isTarget(nodeNames[i]) && !isTarget(nodeNames[j])
		})
		nodeNames = nodeNames[:maxGraphNodes]
		capped = true
	}
	if len(nodeNames) == len(graph.Nodes) {
		return ""
	}

	kept := map[string]bool{}
	for _, name := range nodeNames {
		kept[name] = true
	}
	nodes := make([]get_mesh_traffic_graph.CompactNode, 0, len(nodeNames))
	for _, node := range graph.Nodes {
		if kept[node.Name] {
			nodes = append(nodes, node)
		}
	}
	edges := make([]get_mesh_traffic_graph.CompactEdge, 0, len(graph.Traffic))
	for _, edge := range graph.Traffic {
		if kept[graphNameKey(edge.Source)] && kept[graphNameKey(edge.Target)] {
			edges = append(edges, edge)
		}
	}

	var warning string
	switch {
	case targetFound && capped:
		warning = fmt.Sprintf("graph was limited to the target's immediate neighborhood and capped at %d of %d nodes", maxGraphNodes, len(graph.Nodes))
	case targetFound:
		warning = fmt.Sprintf("graph was limited to the target and its immediate neighbors (%d of %d nodes)", len(nodes), len(graph.Nodes))
	default:
		warning = fmt.Sprintf("graph was capped at %d of %d nodes", len(nodes), len(graph.Nodes))
	}
	graph.Nodes = nodes
	graph.Traffic = edges
	return warning
}

// graphNameKey strips the version suffix edge endpoints carry in versioned
// graphs ("name (version)") so they can be matched against node names.
func graphNameKey(name string) string {
	if i := strings.Index(name, " ("); i >= 0 {
		return name[:i]
	}
	return name
}

// graphNameMatchesTarget matches a graph node name or edge endpoint label
// against the snapshot target. Edge endpoints carry a version suffix in
// versioned graphs, and in app graphs the node is named after the app while
// the target is the workload ("productpage" vs "productpage-v1").
func graphNameMatchesTarget(name, targetName, targetKind string) bool {
	if name == "" || targetName == "" {
		return false
	}
	if name == targetName || strings.HasPrefix(name, targetName+" (") {
		return true
	}
	return targetKind == "workload" && strings.HasPrefix(targetName, name)
}

func collectTraces(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, workloads []*models.Workload, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: kialiInterface.Conf.ExternalServices.Tracing.Enabled, Included: false}
	response.Traces = nil
	if skipMeshSourceForObservabilityOnly(args, "traces", response) {
		return
	}
	if !args.IncludeTraces {
		status.Reason = "disabled by request"
		response.Sources["traces"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "tracing is disabled"
		response.Sources["traces"] = status
		return
	}

	traceQuery := models.TracingQuery{
		Start:   args.SinceTime,
		End:     args.ToTime,
		Limit:   defaultTraceLimit,
		Cluster: args.ClusterName,
		Tags:    map[string]string{},
	}
	for key, value := range kialiInterface.Conf.ExternalServices.Tracing.QueryScope {
		traceQuery.Tags[key] = value
	}
	traceQuery.Tags[models.IstioClusterTag] = args.ClusterName

	traces, err := fetchSnapshotTraces(kialiInterface.Request.Context(), &kialiInterface.BusinessLayer.Tracing, args, traceQuery)
	if err != nil {
		setError(response, "traces", err)
		status.Reason = "trace request failed"
	} else if len(traces.Traces) > 0 {
		response.Traces = &traces
		status.Included = true
	} else {
		status.Reason = "no traces found"
	}
	response.Sources["traces"] = status
}

func collectPodPerformance(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, promErr string, workloads []*models.Workload, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: kialiInterface.Conf.ExternalServices.Prometheus.Enabled, Included: false}
	if skipMeshSourceForObservabilityOnly(args, "podPerformance", response) {
		return
	}
	if !args.IncludePodPerformance {
		status.Reason = "disabled by request"
		response.Sources["podPerformance"] = status
		return
	}
	if args.IsExternalService {
		status.Reason = "external services are backed by a ServiceEntry and have no pods to collect performance for"
		response.Sources["podPerformance"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "Prometheus is disabled"
		response.Sources["podPerformance"] = status
		return
	}
	if promErr != "" {
		setError(response, "podPerformance", errors.New(promErr))
		status.Reason = "Prometheus is unreachable"
		response.Sources["podPerformance"] = status
		return
	}

	timeRange := snapshotPerformanceTimeRange(args)
	podCount := 0
	for _, workload := range workloads {
		if workload == nil {
			continue
		}
		for _, pod := range workload.Pods {
			if pod == nil || pod.Name == "" || podCount >= args.MaxLogPods {
				continue
			}
			// Count every attempt, not just successes, so failing requests
			// don't defeat the cap and make the loop hit every pod.
			podCount++
			item := PodPerformanceSource{
				Cluster:   args.ClusterName,
				Kind:      "pod",
				Name:      pod.Name,
				Namespace: args.Namespace,
				Workload:  workload.Name,
			}
			perf, err := get_pod_performance.BuildPodPerformanceForPod(
				kialiInterface,
				args.ClusterName,
				args.Namespace,
				workload.Name,
				pod.Name,
				timeRange,
				args.ToTime,
			)
			if err != nil {
				item.Error = err.Error()
			} else {
				item.Data = perf
				status.Included = true
			}
			response.PodPerformance = append(response.PodPerformance, item)
		}
	}
	// The same cap as logs (maxLogPods) gates this collection; warn so raising
	// log coverage is not mistaken for full performance coverage.
	eligiblePods := countPods(workloads)
	if eligiblePods > args.MaxLogPods {
		response.Warnings = append(response.Warnings, fmt.Sprintf("pod performance was limited to %d of %d pods", args.MaxLogPods, eligiblePods))
	}
	if !status.Included && len(response.PodPerformance) == 0 {
		status.Reason = "no pod performance was collected"
	} else if !status.Included {
		status.Reason = "all pod performance requests failed"
	}
	response.Sources["podPerformance"] = status
}

func snapshotPerformanceTimeRange(args TroubleshootingSnapshotArgs) string {
	window := args.ToTime.Sub(args.SinceTime)
	if window < time.Minute {
		window = time.Minute
	}
	if window > 10*time.Minute {
		window = 10 * time.Minute
	}
	seconds := int(window.Round(time.Second).Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return fmt.Sprintf("%ds", seconds)
}

func collectLogs(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, workloads []*models.Workload, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: !config.IsFeatureDisabled(config.FeatureLogView), Included: false}
	if skipMeshSourceForObservabilityOnly(args, "logs", response) {
		return
	}
	if !args.IncludeLogs {
		status.Reason = "disabled by request"
		response.Sources["logs"] = status
		return
	}
	if args.IsExternalService {
		status.Reason = "external services are backed by a ServiceEntry and have no pods to collect logs from"
		response.Sources["logs"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "Pod Logs access is disabled"
		response.Sources["logs"] = status
		return
	}

	podCount := 0
	for _, workload := range workloads {
		if workload == nil {
			continue
		}
		for _, pod := range workload.Pods {
			if pod == nil || pod.Name == "" || podCount >= args.MaxLogPods {
				continue
			}
			// Count every attempt, not just successes, so failing requests
			// don't defeat the cap and make the loop hit every pod.
			podCount++
			item := PodLogSource{
				Cluster:   args.ClusterName,
				Kind:      "pod",
				Name:      pod.Name,
				Namespace: args.Namespace,
			}
			logs, logWarnings, err := fetchPodLogs(kialiInterface.Request.Context(), kialiInterface, args, workload.Name, pod)
			response.Warnings = append(response.Warnings, logWarnings...)
			if err != nil {
				item.Error = err.Error()
			} else {
				item.Data = summarizeLogs(logs)
				status.Included = true
			}
			response.Logs = append(response.Logs, item)
		}
	}
	eligiblePods := countPods(workloads)
	if eligiblePods > args.MaxLogPods {
		response.Warnings = append(response.Warnings, fmt.Sprintf("logs were limited to %d of %d pods", args.MaxLogPods, eligiblePods))
	}
	if !status.Included && len(response.Logs) == 0 {
		status.Reason = "no logs were collected"
	} else if !status.Included {
		status.Reason = "all log requests failed"
	}
	response.Sources["logs"] = status
}

func fetchPodLogs(ctx context.Context, kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, workloadName string, pod *models.Pod) (LogsResult, []string, error) {
	candidates := containerCandidatesForPod(pod)
	if len(candidates) == 0 {
		return LogsResult{}, nil, fmt.Errorf("pod %s has no containers to fetch logs from", pod.Name)
	}

	var warnings []string
	if len(candidates) > 1 {
		warnings = append(warnings, fmt.Sprintf("pod %s has multiple non-proxy containers (%s); trying them in order until logs are found", pod.Name, strings.Join(candidates, ", ")))
	}

	// MaxLines (enforced by Kiali while streaming) is used instead of the k8s
	// TailLines: TailLines takes the last N lines of the whole log, which for a
	// historical since/to window returns only recent lines that then get filtered
	// out, and it never reports truncation. MaxLines keeps the time window correct
	// and makes linesTruncated accurate.
	maxLines := defaultTailLines
	limitBytes := maxLogFetchBytes
	window := args.ToTime.Sub(args.SinceTime)

	var result LogsResult
	for i, container := range candidates {
		opts := &business.LogOptions{
			LogType:  models.LogTypeApp,
			Duration: &window,
			MaxLines: &maxLines,
			PodLogOptions: core_v1.PodLogOptions{
				Timestamps: true,
				Container:  container,
				LimitBytes: &limitBytes,
				SinceTime:  &meta_v1.Time{Time: args.SinceTime},
			},
		}

		recorder := httptest.NewRecorder()
		if err := kialiInterface.BusinessLayer.Workload.StreamPodLogs(ctx, args.ClusterName, args.Namespace, workloadName, "", pod.Name, opts, recorder); err != nil {
			return LogsResult{}, warnings, err
		}

		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			return LogsResult{}, warnings, err
		}
		if len(result.Entries) > 0 || i == len(candidates)-1 {
			if len(candidates) > 1 {
				skipped := append([]string{}, candidates...)
				skipped = append(skipped[:i], skipped[i+1:]...)
				warnings = append(warnings, fmt.Sprintf("logs for pod %s were collected from container %q; other containers were skipped: %v", pod.Name, container, skipped))
			}
			break
		}
	}
	return result, warnings, nil
}

// summarizeLogs keeps the error and warning log lines (capped), plus counts of
// the scanned lines. When no errors or warnings are found, a short recent tail
// is kept so the model still has some context from the pod.
func summarizeLogs(result LogsResult) LogsResult {
	entries := make([]LogEntry, 0, len(result.Entries))
	errorCount, warningCount := 0, 0
	for _, entry := range result.Entries {
		switch {
		case strings.HasPrefix(entry.Severity, "ERROR"):
			errorCount++
			entries = append(entries, entry)
		case strings.HasPrefix(entry.Severity, "WARN"):
			warningCount++
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		start := len(result.Entries) - recentLogTailEntries
		if start < 0 {
			start = 0
		}
		entries = append(entries, result.Entries[start:]...)
	}
	if len(entries) > maxSummarizedLogEntries {
		entries = entries[len(entries)-maxSummarizedLogEntries:]
	}
	return LogsResult{
		Entries:        entries,
		ErrorCount:     errorCount,
		LinesTruncated: result.LinesTruncated,
		TotalLines:     len(result.Entries),
		WarningCount:   warningCount,
	}
}

func containerCandidatesForPod(pod *models.Pod) []string {
	candidates := make([]string, 0, len(pod.Containers))
	for _, container := range pod.Containers {
		if container != nil && container.Name != "" && container.Name != "istio-proxy" {
			candidates = append(candidates, container.Name)
		}
	}
	if len(candidates) == 0 {
		for _, container := range pod.IstioContainers {
			if container != nil && container.Name != "" {
				candidates = append(candidates, container.Name)
			}
		}
	}
	return candidates
}

func countPods(workloads []*models.Workload) int {
	count := 0
	for _, workload := range workloads {
		if workload == nil {
			continue
		}
		for _, pod := range workload.Pods {
			if pod != nil && pod.Name != "" {
				count++
			}
		}
	}
	return count
}

type snapshotTracing interface {
	GetServiceTraces(ctx context.Context, ns, service string, query models.TracingQuery) (*jaegerModel.TracingResponse, error)
	GetWorkloadTraces(ctx context.Context, ns, workload string, query models.TracingQuery) (*jaegerModel.TracingResponse, error)
}

func fetchSnapshotTraces(ctx context.Context, tracing snapshotTracing, args TroubleshootingSnapshotArgs, query models.TracingQuery) (TracesResult, error) {
	if args.WorkloadName != "" {
		traces, err := tracing.GetWorkloadTraces(ctx, args.Namespace, args.WorkloadName, query)
		if err != nil {
			return TracesResult{}, err
		}
		return buildTraceSummary(args.WorkloadName, traces), nil
	}
	traces, err := tracing.GetServiceTraces(ctx, args.Namespace, args.ServiceName, query)
	if err != nil {
		return TracesResult{}, err
	}
	return buildTraceSummary(args.ServiceName, traces), nil
}

func buildTraceSummary(serviceName string, traces *jaegerModel.TracingResponse) TracesResult {
	result := TracesResult{Service: serviceName, Traces: []TraceSummary{}}
	if traces == nil {
		return result
	}
	for _, trace := range traces.Data {
		summary := TraceSummary{
			ID:         string(trace.TraceID),
			SpansCount: len(trace.Spans),
		}
		var minStart uint64
		var maxEnd uint64
		for i, span := range trace.Spans {
			if i == 0 || span.StartTime < minStart {
				minStart = span.StartTime
			}
			if end := span.StartTime + span.Duration; end > maxEnd {
				maxEnd = end
			}
			if summary.RootOperation == "" && len(span.References) == 0 && span.ParentSpanID == "" {
				summary.RootOperation = span.OperationName
			}
			if spanHasError(&trace.Spans[i]) {
				summary.HasErrors = true
			}
		}
		summary.DurationMs = float64(maxEnd-minStart) / 1000
		result.Traces = append(result.Traces, summary)
	}
	result.TotalFound = len(result.Traces)
	return result
}

func spanHasError(span *jaegerModels.Span) bool {
	for _, tag := range span.Tags {
		switch tag.Key {
		case "error":
			// An explicit error=false must not stop the scan: other tags
			// (e.g. http.status_code) can still report an error.
			if tag.Value == true || strings.EqualFold(fmt.Sprintf("%v", tag.Value), "true") {
				return true
			}
		case "http.status_code":
			// 4xx counts as an error, matching Kiali's own error-rate queries.
			if code, err := strconv.Atoi(fmt.Sprintf("%v", tag.Value)); err == nil && code >= 400 {
				return true
			}
		case "grpc.status_code":
			// gRPC status codes are 0 (OK) through 16; any non-zero code is an error.
			if code, err := strconv.Atoi(fmt.Sprintf("%v", tag.Value)); err == nil && code > 0 {
				return true
			}
		case "status":
			if strings.EqualFold(fmt.Sprintf("%v", tag.Value), "error") {
				return true
			}
		}
	}
	return false
}

func defaultRateInterval(args TroubleshootingSnapshotArgs) string {
	window := args.ToTime.Sub(args.SinceTime)
	if window > 10*time.Minute {
		window = 10 * time.Minute
	}
	return window.String()
}

func defaultStepSeconds(args TroubleshootingSnapshotArgs) int {
	step := int(args.ToTime.Sub(args.SinceTime).Seconds() / 100)
	if step < 15 {
		step = 15
	}
	return step
}

func setError(response *TroubleshootingSnapshotResponse, source string, err error) {
	if response.Errors == nil {
		response.Errors = map[string]string{}
	}
	response.Errors[source] = err.Error()
}

func graphPanicMessage(r any) string {
	switch v := r.(type) {
	case graph.Response:
		return v.Message
	case error:
		return v.Error()
	case string:
		return v
	default:
		return fmt.Sprintf("%v", v)
	}
}

// observabilityTarget describes a configured Kiali external_services observability
// component (Prometheus, Grafana, Perses, or the tracing backend) that the snapshot
// target refers to.
type observabilityTarget struct {
	checkURL  string
	component string
	configKey string
	url       string
}

// matchObservabilityTarget returns the configured observability integration that the
// target refers to, if any. A target matches when its name.namespace (or the name
// itself, for host-style names) resolves to a host of one of the integration's
// configured URLs. Unrelated mesh workloads and services that merely share a name
// with an observability component do not match.
func matchObservabilityTarget(conf *config.Config, workloadName, serviceName, namespace string) *observabilityTarget {
	if conf == nil {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(serviceName))
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(workloadName))
	}
	if name == "" {
		return nil
	}
	fqdn := name
	if ns := strings.ToLower(strings.TrimSpace(namespace)); ns != "" {
		fqdn = name + "." + ns
	}

	candidates := []struct {
		enabled bool
		match   observabilityTarget
		urls    []string
	}{
		{
			enabled: conf.ExternalServices.Prometheus.Enabled,
			match:   observabilityTarget{component: "Prometheus", configKey: "prometheus"},
			urls:    []string{conf.ExternalServices.Prometheus.URL},
		},
		{
			enabled: conf.ExternalServices.Grafana.Enabled,
			match:   observabilityTarget{component: "Grafana", configKey: "grafana"},
			urls:    []string{conf.ExternalServices.Grafana.InternalURL, conf.ExternalServices.Grafana.ExternalURL},
		},
		{
			enabled: conf.ExternalServices.Perses.Enabled,
			match:   observabilityTarget{component: "Perses", configKey: "perses"},
			urls:    []string{conf.ExternalServices.Perses.InternalURL, conf.ExternalServices.Perses.ExternalURL},
		},
		{
			enabled: conf.ExternalServices.Tracing.Enabled,
			match:   observabilityTarget{component: tracingDisplayName(conf.ExternalServices.Tracing.Provider), configKey: "tracing"},
			urls:    []string{conf.ExternalServices.Tracing.InternalURL, conf.ExternalServices.Tracing.ExternalURL},
		},
	}

	for _, candidate := range candidates {
		if !candidate.enabled {
			continue
		}
		for _, host := range urlHostnames(candidate.urls...) {
			if hostnameMatchesObservabilityTarget(host, name, fqdn) {
				return &candidate.match
			}
		}
	}
	return nil
}

// observabilityComponentNames maps component short names that a target may
// use to refer to a configured integration.
var observabilityComponentNames = map[string]string{
	"grafana":    "grafana",
	"jaeger":     "tracing",
	"perses":     "perses",
	"prometheus": "prometheus",
	"tempo":      "tracing",
}

// matchObservabilityTargetByName matches a target that names a configured
// observability component directly (e.g. the "perses" service), even when the
// configured URL host does not match the target's name.namespace. It is only
// consulted when no in-cluster resource exists for the target, so an unrelated
// mesh service that happens to share a component name is not hijacked.
func matchObservabilityTargetByName(conf *config.Config, workloadName, serviceName string) *observabilityTarget {
	if conf == nil {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(serviceName))
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(workloadName))
	}
	if name == "" {
		return nil
	}

	var component string
	enabled := false
	switch observabilityComponentNames[name] {
	case "prometheus":
		enabled = conf.ExternalServices.Prometheus.Enabled
		component = "Prometheus"
	case "grafana":
		enabled = conf.ExternalServices.Grafana.Enabled
		component = "Grafana"
	case "perses":
		enabled = conf.ExternalServices.Perses.Enabled
		component = "Perses"
	case "tracing":
		enabled = conf.ExternalServices.Tracing.Enabled
		component = tracingDisplayName(conf.ExternalServices.Tracing.Provider)
	default:
		return nil
	}
	if !enabled {
		return nil
	}
	return &observabilityTarget{component: component, configKey: observabilityComponentNames[name]}
}

func hostnameMatchesObservabilityTarget(host, name, fqdn string) bool {
	if host == "" {
		return false
	}
	if host == fqdn || host == fqdn+".svc" || host == fqdn+".svc.cluster.local" {
		return true
	}
	// serviceName may be the full host (e.g. prometheus.istio-system in any namespace).
	if host == name && strings.Contains(name, ".") {
		return true
	}
	// A single-label configured hostname only matches an unqualified service in that namespace (fqdn == host).
	if !strings.Contains(host, ".") && host == name && fqdn == host {
		return true
	}
	return false
}

// fillURLs resolves the primary and health check URLs of the integration for reporting.
func (t *observabilityTarget) fillURLs(conf *config.Config) {
	switch t.configKey {
	case "prometheus":
		es := conf.ExternalServices.Prometheus
		t.url = es.URL
		t.checkURL = es.HealthCheckUrl
		if t.checkURL == "" {
			// https://github.com/kiali/kiali/issues/6966 - use the well-known Prom healthy endpoint
			t.checkURL = es.URL + "/-/healthy"
		}
	case "grafana":
		es := conf.ExternalServices.Grafana
		t.url = firstNonEmpty(es.InternalURL, es.ExternalURL)
		t.checkURL = firstNonEmpty(es.HealthCheckUrl, t.url)
	case "perses":
		es := conf.ExternalServices.Perses
		t.url = firstNonEmpty(es.InternalURL, es.ExternalURL)
		t.checkURL = firstNonEmpty(es.HealthCheckUrl, t.url)
	case "tracing":
		es := conf.ExternalServices.Tracing
		t.url = firstNonEmpty(es.InternalURL, es.ExternalURL)
		t.checkURL = firstNonEmpty(es.HealthCheckUrl, t.url)
	}
}

func observabilitySnapshotContext(ki *mcputil.KialiInterface) context.Context {
	if ki != nil && ki.Request != nil {
		return ki.Request.Context()
	}
	return context.Background()
}

// istioStatusProber matches business.IstioStatusService; overridable in tests.
type istioStatusProber interface {
	ProbeAddon(ctx context.Context, cluster, name string) (string, string)
}

// istioStatusProberFromKI resolves the live addon prober; overridable in tests.
var istioStatusProberFromKI = func(ki *mcputil.KialiInterface) istioStatusProber {
	if ki == nil || ki.BusinessLayer == nil {
		return nil
	}
	return &ki.BusinessLayer.IstioStatus
}

// observabilityHealth runs the live reachability probe of the configured
// integration through the IstioStatusService, bypassing the cached mesh
// component status the UI shows: a cached status can report Healthy long after
// the integration went down, which is not acceptable for diagnostics.
func observabilityHealth(ki *mcputil.KialiInterface, target *observabilityTarget, cluster string) (health, errMsg string) {
	prober := istioStatusProberFromKI(ki)
	if prober == nil {
		return "Unknown", "Istio status service is unavailable"
	}
	if target == nil {
		return "Unknown", "no observability target to probe"
	}
	return prober.ProbeAddon(observabilitySnapshotContext(ki), cluster, target.configKey)
}

// collectObservabilityStack checks the reachability of the configured integration
// the target refers to with a live probe. promHealth/promErrMsg carry the result
// of the up-front Prometheus reachability check so a Prometheus target reuses it
// instead of being probed twice.
func collectObservabilityStack(ki *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, target *observabilityTarget, promHealth, promErrMsg string, response *TroubleshootingSnapshotResponse) {
	status := SourceStatus{Enabled: true, Included: false}
	if ki == nil || ki.Conf == nil || response == nil || target == nil {
		return
	}
	target.fillURLs(ki.Conf)

	source := ObservabilityStackSource{
		Component:      target.component,
		ConfigKey:      target.configKey,
		HealthCheckURL: target.checkURL,
		URL:            target.url,
	}

	if target.configKey == "prometheus" && promHealth != "" {
		source.Health = promHealth
		source.Error = promErrMsg
	} else {
		source.Health, source.Error = observabilityHealth(ki, target, args.ClusterName)
	}
	if source.Health == "Unreachable" {
		log.Tracef("snapshot observability health check failed: component=[%v], url=[%v]", target.component, source.URL)
	}

	response.ObservabilityStack = &source
	status.Included = true
	response.Sources["observabilityStack"] = status
}

func urlHostnames(rawURLs ...string) []string {
	hosts := make([]string, 0, len(rawURLs))
	for _, raw := range rawURLs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if host := strings.ToLower(u.Hostname()); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func tracingDisplayName(provider config.TracingProvider) string {
	switch provider {
	case config.TempoProvider:
		return "Tempo tracing"
	case config.JaegerProvider:
		return "Jaeger tracing"
	default:
		return "Tracing"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
