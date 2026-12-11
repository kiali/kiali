package troubleshooting

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/kiali/kiali/ai/mcp/get_mesh_status"
	"github.com/kiali/kiali/ai/mcputil"
)

func Execute(ki *mcputil.KialiInterface, args map[string]any) (any, int) {
	if !ki.Conf.KialiInternal.Troubleshooting.Enabled {
		return "Troubleshooting is disabled", http.StatusNotFound
	}

	clusterName := mcputil.GetStringOrDefault(args, ki.Conf.KubernetesConfig.ClusterName, "clusterName")
	namespace := strings.TrimSpace(mcputil.GetStringArg(args, "namespace"))

	if namespace != "" {
		if msg, code := mcputil.ValidateNamespaceAccess(ki.Request.Context(), ki.BusinessLayer, namespace, clusterName); msg != "" {
			return msg, code
		}
	}

	result, code := get_mesh_status.ForTroubleshooting(ki, clusterName, namespace)
	if code != http.StatusOK {
		return result, code
	}
	summary, ok := result.(get_mesh_status.MeshSummaryFormatted)
	if !ok {
		return "unexpected mesh status response type", http.StatusInternalServerError
	}

	problems := collectProblems(ki, summary, clusterName, namespace)
	if problems == nil {
		problems = []Problem{}
	}
	if !suggestionsAllowed(ki) {
		clearSuggestedActions(problems)
	}

	return problems, http.StatusOK
}

func isMultiCluster(ki *mcputil.KialiInterface) bool {
	if ki == nil || ki.Discovery == nil {
		return false
	}
	clusters := ki.Discovery.Clusters()
	if len(clusters) <= 1 {
		return false
	}
	accessible := 0
	for _, c := range clusters {
		if c.Accessible {
			accessible++
		}
	}
	return accessible > 1
}

func collectProblems(ki *mcputil.KialiInterface, summary get_mesh_status.MeshSummaryFormatted, cluster, namespace string) []Problem {
	seenTargets := make(map[string]bool)
	multiCluster := isMultiCluster(ki)
	var problems []Problem

	problems = append(problems, controlPlaneProblems(summary.Components.ControlPlane, cluster, multiCluster, seenTargets)...)

	// Data-plane resource lists, Istio config/validations, Ambient policy checks, and traffic graph queries
	// hit Kiali caches/APIs. Run them together and share one lookup semaphore so a large mesh does not
	// multiply concurrent reads.
	sem := make(chan struct{}, troubleshootingLookupParallelism)
	var dataPlane []Problem
	var istio []Problem
	var ambient []Problem
	var traffic []Problem
	var plaintext []Problem
	var promScrape []Problem

	nsMeta := fetchNamespaceMetadata(ki, cluster, namespace)
	mtls := namespaceMTLSProblems(summary.Components.DataPlane.MonitoredNamespaces, nsMeta, cluster, namespace)

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		dataPlane = dataPlaneProblems(ki, summary.Components.DataPlane, proxyComparisonVersion(summary), nsMeta, cluster, namespace, multiCluster, seenTargets, sem)
	}()
	go func() {
		defer wg.Done()
		istio = istioProblems(ki, cluster, namespace, multiCluster)
	}()
	go func() {
		defer wg.Done()
		ambient = ambientPolicyProblems(ki, summary.Components.DataPlane.MonitoredNamespaces, cluster, namespace, multiCluster, sem)
	}()
	go func() {
		defer wg.Done()
		traffic, plaintext, promScrape = trafficGraphProblems(ki, summary.Components.DataPlane.MonitoredNamespaces, cluster, namespace, multiCluster, sem)
	}()
	wg.Wait()

	problems = append(problems, dataPlane...)
	problems = append(problems, istio...)
	problems = append(problems, ambient...)
	problems = append(problems, mtls...)
	problems = append(problems, plaintext...)
	problems = append(problems, traffic...)
	problems = append(problems, observabilityProblems(summary.Components.ObservabilityStack, summary.CriticalAlerts, promScrape, seenTargets)...)
	problems = append(problems, connectivityProblems(summary.ConnectivityGraph, summary.CriticalAlerts, cluster, namespace, multiCluster, seenTargets)...)

	return problems
}

// A mesh-wide version is a safe baseline only when the reported Istiod versions agree.
func proxyComparisonVersion(summary get_mesh_status.MeshSummaryFormatted) string {
	version := summary.Environment.IstioVersion
	normalized := normalizeIstioVersion(version)
	for _, node := range summary.Components.ControlPlane.Nodes {
		if current := normalizeIstioVersion(node.Version); current != "" && current != normalized {
			return ""
		}
	}
	return version
}

func controlPlaneProblems(cp get_mesh_status.MeshSummaryControlPlane, cluster string, multiCluster bool, seenTargets map[string]bool) []Problem {
	var problems []Problem
	for _, node := range cp.Nodes {
		if cluster != "" && node.Cluster != "" && node.Cluster != cluster {
			continue
		}
		if isHealthyStatus(node.Status) {
			continue
		}
		target := node.Name
		if node.Namespace != "" {
			target = node.Namespace + "/" + node.Name
		}
		markSeen(seenTargets, node.Name, target)
		nodeCluster := node.Cluster
		if nodeCluster == "" {
			nodeCluster = cluster
		}
		p := newProblemWithSeverity(
			controlPlaneNodeID(nodeCluster, node.Namespace, node.Name),
			CategoryControlPlane,
			RuleControlPlaneUnhealthy,
			fmt.Sprintf("Control plane component is %s", node.Status),
			"Control plane: "+target,
			fmt.Sprintf("status is %s", node.Status),
			"Mesh configuration, xDS synchronization, and sidecar injection may be impaired.",
			severityForHealth(node.Status),
		)
		p.Cluster = nodeCluster
		p.Namespace = node.Namespace
		p.Resource = &ResourceRef{
			Kind:      "ControlPlane",
			Name:      node.Name,
			Namespace: node.Namespace,
			Type:      ResourceTypeControlPlane,
		}
		p.SuggestedPrompt = fmt.Sprintf(
			"Analyze why control plane component %s (cluster %q) is reporting status %q. Use get_mesh_status and get_logs (in namespace %q for workload %q with severity=\"ERROR,WARN\") to identify the root cause.",
			target, nodeCluster, node.Status, node.Namespace, node.Name,
		)
		problems = append(problems, p)
	}
	if cluster == "" && len(problems) == 0 && !isHealthyStatus(cp.Status) {
		markSeen(seenTargets, "istiod", "control plane")
		p := newProblemWithSeverity(
			controlPlaneStatusID(""),
			CategoryControlPlane,
			RuleControlPlaneStatus,
			fmt.Sprintf("Control plane is %s", cp.Status),
			"Control plane",
			fmt.Sprintf("status is %s", cp.Status),
			"Mesh configuration and sidecar injection may be impaired.",
			severityForHealth(cp.Status),
		)
		p.Resource = &ResourceRef{
			Kind: "ControlPlane",
			Name: "Control plane",
			Type: ResourceTypeControlPlane,
		}
		problems = append(problems, p)
	}
	return problems
}

func dataPlaneProblems(
	ki *mcputil.KialiInterface,
	dp get_mesh_status.MeshSummaryDataPlane,
	controlPlaneVersion string,
	nsMeta map[string]namespaceMetadata,
	cluster, namespace string,
	multiCluster bool,
	seenTargets map[string]bool,
	sem chan struct{},
) []Problem {
	var pending []unhealthyNamespace
	var targets []string
	var health []string
	for _, ns := range dp.MonitoredNamespaces {
		if cluster != "" && ns.Cluster != "" && ns.Cluster != cluster {
			continue
		}
		if namespace != "" && ns.Name != namespace {
			continue
		}
		nsHealthy := isHealthyStatus(ns.Health)
		// When ki is nil (offline unit tests), only inspect namespaces already marked unhealthy.
		// When ki is available, also scan healthy monitored namespaces for sidecar injection anomalies,
		// xDS desynchronization, proxy version drift, configuration errors, or OutOfSync ArgoCD apps.
		if nsHealthy && ki == nil {
			continue
		}
		nsCluster := ns.Cluster
		if nsCluster == "" {
			nsCluster = cluster
		}
		target := ns.Name
		if nsCluster != "" {
			target = ns.Name + " (" + nsCluster + ")"
		}
		meta := nsMeta[ns.Name]
		pending = append(pending, unhealthyNamespace{
			Cluster:          nsCluster,
			InjectionEnabled: meta.InjectionEnabled,
			IsAmbient:        ns.IsAmbient,
			Name:             ns.Name,
		})
		targets = append(targets, target)
		health = append(health, ns.Health)
	}
	found := analyzeMonitoredNamespaces(ki, pending, controlPlaneVersion, sem)
	if ki != nil && ki.Request != nil && ki.Request.Context().Err() != nil {
		return nil
	}

	var problems []Problem
	for i, ns := range pending {
		nsHealthy := isHealthyStatus(health[i])
		// UNKNOWN means health was not computed yet (cache miss / incomplete data),
		// not evidence that the namespace is failing — do not emit dp-namespace-unhealthy.
		healthUnknown := strings.EqualFold(strings.TrimSpace(health[i]), "UNKNOWN")
		if (nsHealthy || healthUnknown) && len(found[i]) == 0 {
			continue
		}
		markSeen(seenTargets, ns.Name)
		if nsHealthy || healthUnknown {
			problems = append(problems, found[i]...)
			continue
		}
		nsProb := newProblemWithSeverity(
			dataPlaneNamespaceID(ns.Cluster, ns.Name),
			CategoryDataPlane,
			RuleDataPlaneNamespaceUnhealthy,
			fmt.Sprintf("Namespace %q is %s", ns.Name, health[i]),
			"Namespace: "+targets[i],
			fmt.Sprintf("health is %s", health[i]),
			"Workloads, services, or apps in this namespace may be failing or degraded.",
			severityForHealth(health[i]),
		)
		nsProb.Cluster = ns.Cluster
		nsProb.Namespace = ns.Name
		nsProb.Resource = &ResourceRef{
			Kind:      "Namespace",
			Name:      ns.Name,
			Namespace: ns.Name,
			Type:      ResourceTypeNamespace,
		}
		critical, warnings := partitionFindingsBySeverity(found[i])
		problems = append(problems, namespaceFindings(nsProb, critical, warnings)...)
	}
	problems = append(problems, buildZtunnelProblems(dp.Ztunnel, cluster, multiCluster, seenTargets)...)
	return problems
}

func buildZtunnelProblems(ztunnel *get_mesh_status.MeshSummaryZtunnel, cluster string, multiCluster bool, seenTargets map[string]bool) []Problem {
	if ztunnel == nil {
		return nil
	}
	if cluster != "" {
		status, found := ztunnel.ByCluster[cluster]
		if !found {
			return nil
		}
		return ztunnelProblemsForCluster(status, cluster, multiCluster, seenTargets)
	}

	var problems []Problem
	for _, clusterName := range slices.Sorted(maps.Keys(ztunnel.ByCluster)) {
		status := ztunnel.ByCluster[clusterName]
		problems = append(problems, ztunnelProblemsForCluster(status, clusterName, multiCluster, seenTargets)...)
	}
	return problems
}

func ztunnelProblemsForCluster(status get_mesh_status.MeshSummaryZtunnelCluster, cluster string, multiCluster bool, seenTargets map[string]bool) []Problem {
	daemonSet := status.DaemonSet
	ztunnelCluster := idCluster(multiCluster, cluster)
	var problems []Problem
	if !isHealthyStatus(daemonSet.Status) {
		p := newProblemWithSeverity(
			dataPlaneZtunnelDSID(ztunnelCluster),
			CategoryDataPlane,
			RuleDataPlaneZtunnelDS,
			fmt.Sprintf("ztunnel DaemonSet is %s", daemonSet.Status),
			"DaemonSet: ztunnel",
			fmt.Sprintf("status is %s (%d/%d pods ready)",
				daemonSet.Status, daemonSet.ReadyPods, daemonSet.DesiredPods),
			"Ambient L4 traffic and HBONE mTLS tunneling may be disrupted.",
			severityForHealth(daemonSet.Status),
		)
		p.Cluster = cluster
		p.Resource = &ResourceRef{
			Kind: "DaemonSet",
			Name: "ztunnel",
			Type: ResourceTypeZtunnel,
		}
		problems = append(problems, p)
	}
	for _, pod := range status.Pods {
		if pod.Ready && strings.EqualFold(pod.Phase, "Running") {
			continue
		}
		target := fmt.Sprintf("Pod: ztunnel/%s", pod.Name)
		if pod.Node != "" {
			target = fmt.Sprintf("Pod: ztunnel/%s (node %s)", pod.Name, pod.Node)
		}
		p := newProblemWithSeverity(
			dataPlaneZtunnelPodID(ztunnelCluster, pod.Name),
			CategoryDataPlane,
			RuleDataPlaneZtunnelPod,
			"ztunnel pod is not ready",
			target,
			fmt.Sprintf("phase is %s (ready=%t)", pod.Phase, pod.Ready),
			fmt.Sprintf("Ambient ztunnel pod %q on node %q is not ready. Workloads on this node may lose L4 mesh connectivity.", pod.Name, pod.Node),
			SeverityCritical,
		)
		p.Cluster = cluster
		p.Resource = &ResourceRef{
			Kind: "Pod",
			Name: "ztunnel/" + pod.Name,
			Type: ResourceTypeZtunnel,
		}
		problems = append(problems, p)
	}
	if len(problems) > 0 {
		markSeen(seenTargets, "ztunnel")
	}
	return problems
}

func observabilityProblems(obs get_mesh_status.MeshSummaryObservabilityStack, alerts []get_mesh_status.MeshSummaryCriticalAlert, extra []Problem, seenTargets map[string]bool) []Problem {
	type named struct {
		name, status string
	}
	components := []named{
		{"Prometheus", obs.Prometheus},
		{"Grafana", obs.Grafana},
		{"Jaeger", obs.Jaeger},
		{"Tempo", obs.Tempo},
		{"Zipkin", obs.Zipkin},
		{"OTel", obs.OTel},
		{"Perses", obs.Perses},
	}
	var problems []Problem
	for _, c := range components {
		if strings.TrimSpace(c.status) == "" || isHealthyStatus(c.status) {
			continue
		}
		alert := matchingAlert(alerts, c.name)
		impact := observabilityImpact(c.name)
		issue := fmt.Sprintf("status is %s", c.status)
		if alert.Message != "" {
			issue = alert.Message
		}
		if alert.Impact != "" {
			impact = alert.Impact
		}
		markSeen(seenTargets, c.name)
		p := newProblemWithSeverity(
			observabilityComponentID(c.name),
			CategoryObservabilityStack,
			RuleObservabilityUnreachable,
			fmt.Sprintf("%s is %s", c.name, c.status),
			c.name,
			issue,
			impact,
			severityForHealth(c.status),
		)
		p.Resource = &ResourceRef{
			Kind: "ObservabilityComponent",
			Name: c.name,
			Type: ResourceTypeObservability,
		}
		problems = append(problems, p)
	}
	problems = append(problems, extra...)
	return problems
}

func connectivityProblems(edges []get_mesh_status.MeshSummaryEdge, alerts []get_mesh_status.MeshSummaryCriticalAlert, cluster, namespace string, multiCluster bool, seenTargets map[string]bool) []Problem {
	var problems []Problem
	for _, edge := range edges {
		if isHealthyStatus(edge.Status) {
			continue
		}
		if cluster != "" && edge.FromCluster != "" && edge.FromCluster != cluster && edge.ToCluster != "" && edge.ToCluster != cluster {
			continue
		}
		if namespace != "" && !strings.Contains(edge.From, namespace) && !strings.Contains(edge.To, namespace) {
			continue
		}
		if seenTargets[componentKey(edge.To)] {
			continue
		}
		alert := matchingAlert(alerts, edge.To)
		issue := fmt.Sprintf("status is %s", edge.Status)
		impact := fmt.Sprintf("Kiali cannot use %s.", edge.To)
		if alert.Message != "" {
			issue = alert.Message
		}
		if alert.Impact != "" {
			impact = alert.Impact
		}
		markSeen(seenTargets, edge.To)
		target := fmt.Sprintf("%s → %s", edge.From, edge.To)
		edgeNS := namespaceFromSlashTarget(edge.To)
		if edgeNS == "" {
			edgeNS = namespaceFromSlashTarget(edge.From)
		}
		edgeCluster := edge.ToCluster
		if edgeCluster == "" {
			edgeCluster = edge.FromCluster
		}
		if edgeCluster == "" {
			edgeCluster = cluster
		}
		p := newProblemWithSeverity(
			connectivityEdgeID(idCluster(multiCluster, edgeCluster), edge.From, edge.To),
			CategoryConnectivity,
			RuleConnectivityUnhealthy,
			fmt.Sprintf("Connectivity to %s is %s", edge.To, edge.Status),
			target,
			issue,
			impact,
			severityForHealth(edge.Status),
		)
		p.Cluster = edgeCluster
		p.Namespace = edgeNS
		p.Resource = &ResourceRef{
			Kind:      "ConnectivityEdge",
			Name:      target,
			Namespace: edgeNS,
			Type:      ResourceTypeConnectivity,
		}
		problems = append(problems, p)
	}
	return problems
}

func namespaceFromSlashTarget(v string) string {
	v = strings.TrimSpace(v)
	ns, _, ok := strings.Cut(v, "/")
	if !ok {
		return ""
	}
	return strings.TrimSpace(ns)
}

func newProblem(id, category, ruleID, title, target, issue, impact string) Problem {
	return newProblemWithSeverity(id, category, ruleID, title, target, issue, impact, SeverityCritical)
}

func newProblemWithSeverity(id, category, ruleID, title, target, issue, impact, severity string) Problem {
	if severity == "" {
		severity = SeverityCritical
	}
	prompt, actions := generateSuggestions(target, issue)
	return Problem{
		Category:         category,
		ID:               id,
		Impact:           impact,
		Problem:          issue,
		RuleID:           ruleID,
		Severity:         severity,
		SuggestedActions: actions,
		SuggestedPrompt:  prompt,
		Target:           target,
		Title:            title,
	}
}

func generateSuggestions(target string, issue string) (string, []SuggestedAction) {
	prompt := fmt.Sprintf("Analyze why %s is reporting: '%s'. What are the potential root causes and how can I fix it?", target, issue)
	cleaned := cleanTargetName(target)
	if cleaned == "" {
		cleaned = "istio"
	}
	return prompt, []SuggestedAction{
		{
			Type:        ActionTypeQuestion,
			Description: fmt.Sprintf("Ask the AI to analyze %s", target),
		},
		{
			Type:        ActionTypeAdvice,
			Description: fmt.Sprintf("Check pod status for %s", cleaned),
			Command:     fmt.Sprintf("kubectl get pods -A | grep -i %s", cleaned),
		},
	}
}

func markSeen(seenTargets map[string]bool, names ...string) {
	if seenTargets == nil {
		return
	}
	for _, name := range names {
		if key := componentKey(name); key != "" {
			seenTargets[key] = true
		}
	}
}

func componentKey(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if i := strings.Index(n, " → "); i >= 0 {
		n = strings.TrimSpace(n[i+len(" → "):])
	}
	for _, prefix := range []string{"control plane: ", "namespace: ", "daemonset: ", "pod: "} {
		n = strings.TrimPrefix(n, prefix)
	}
	if i := strings.Index(n, " ("); i >= 0 {
		n = n[:i]
	}
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	return strings.TrimSpace(n)
}

func cleanTargetName(target string) string {
	var b strings.Builder
	for _, r := range componentKey(target) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func matchingAlert(alerts []get_mesh_status.MeshSummaryCriticalAlert, name string) get_mesh_status.MeshSummaryCriticalAlert {
	want := strings.ToLower(name)
	for _, alert := range alerts {
		comp := strings.ToLower(alert.Component)
		if strings.Contains(comp, want) || strings.Contains(want, comp) {
			return alert
		}
	}
	return get_mesh_status.MeshSummaryCriticalAlert{}
}

func observabilityImpact(name string) string {
	switch strings.ToLower(name) {
	case "prometheus":
		return "Metrics and health calculations may be unavailable."
	case "grafana", "perses":
		return "Dashboards may be unavailable."
	case "jaeger", "tempo", "zipkin":
		return "Distributed tracing may be unavailable."
	case "otel":
		return "OpenTelemetry collection may be unavailable."
	default:
		return name + " is not healthy."
	}
}

func isHealthyStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "", "HEALTHY", "NA":
		return true
	default:
		return false
	}
}

func severityForHealth(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "DEGRADED", "NOT_READY", "NOT READY", "UNKNOWN":
		return SeverityWarning
	default:
		return SeverityCritical
	}
}
