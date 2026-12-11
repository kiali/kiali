package troubleshooting

import "strings"

// Problem ids follow one scheme so each finding has a stable, unique identifier:
//
//	{kind}-{scope}
//
// kind is a short prefix: cp, dp, mesh, k8s, istio, sec, traffic, obs, conn.
// Parts are lowercased and separators (space, /, :, arrows) become "-". Empty parts are dropped.
// Traffic findings include the destination cluster and namespace when they differ from the source.
//
//	cp-{cluster}-{namespace}-{name}             one control plane node
//	cp-{cluster}-status / cp-status             control plane status with no node
//	dp-{cluster}-{namespace}-ns                 unhealthy namespace with no narrower cause
//	dp-{cluster}-{namespace}-{type}-{name}      service, workload, app, or argoapp
//	dp-{cluster}-{namespace}-config-{type}-{n}  resource configuration validation failure
//	dp-{cluster}-ztunnel-ds / dp-ztunnel-ds     ambient ztunnel DaemonSet
//	dp-{cluster}-ztunnel-pod-{name}             ambient ztunnel pod
//	mesh-{cluster}-{namespace}-xds-{workload}   Envoy xDS desynchronization
//	mesh-{cluster}-{namespace}-sidecar-{wl}     missing sidecar in injection-enabled namespace
//	mesh-{cluster}-{namespace}-version-{wl}     outdated proxy version vs control plane
//	k8s-{cluster}-{namespace}-{wl}-{pod}        pod lifecycle failure (CrashLoopBackOff, OOMKilled, etc.)
//	k8s-{cluster}-{namespace}-endpoints-{svc}   service with 0 active endpoints
//	sec-ambient-{cluster}-{namespace}-{k}-{n}   Ambient L7 policy missing waypoint or targetRefs
//	sec-mtls-{cluster}-{namespace}              namespace mTLS partially enabled or disabled
//	sec-plaintext-{cluster}-{ns}-{from}-{to}    plaintext traffic edge
//	traffic-edge-{cluster}-{ns}-{from}-{to}     failing or degraded traffic edge
//	traffic-latency-{cluster}-{ns}-{from}-{to}  high response latency edge
//	traffic-egress-{cluster}-{ns}-{from}-{tgt}  BlackHoleCluster or PassthroughCluster traffic
//	obs-{component} / obs-{cluster}-prom-health observability stack / per-cluster Prometheus health
//	conn-{cluster}-{from}-{to}                  one unhealthy edge
//	istio-{cluster}-{ns}-{group}-{kind}-{name}  one Istio or Gateway API object and all of its checks

const (
	RuleConnectivityUnhealthy       = "conn-edge-unhealthy"
	RuleControlPlaneStatus          = "cp-status"
	RuleControlPlaneUnhealthy       = "cp-unhealthy"
	RuleDataPlaneArgoOutOfSync      = "dp-argo-out-of-sync"
	RuleDataPlaneConfigInvalid      = "dp-config-invalid"
	RuleDataPlaneNamespaceUnhealthy = "dp-namespace-unhealthy"
	RuleDataPlaneResourceUnhealthy  = "dp-resource-unhealthy"
	RuleDataPlaneZtunnelDS          = "dp-ztunnel-ds"
	RuleDataPlaneZtunnelPod         = "dp-ztunnel-pod"
	RuleIstioNotValidated           = "istio-not-validated"
	RuleIstioValidationFailed       = "istio-validation-failed"
	RuleIstioValidationWarning      = "istio-validation-warning"
	RuleK8sPodLifecycle             = "k8s-pod-lifecycle"
	RuleK8sSidecarNotReady          = "k8s-sidecar-not-ready"
	RuleK8sZeroEndpoints            = "k8s-zero-endpoints"
	RuleMeshMissingSidecar          = "mesh-missing-sidecar"
	RuleMeshProxyVersion            = "mesh-proxy-version"
	RuleMeshXDSSync                 = "mesh-xds-sync"
	RuleObservabilityPromHealth     = "obs-prometheus-health"
	RuleObservabilityUnreachable    = "obs-unreachable"
	RuleSecurityAmbientWarning      = "sec-ambient-warning"
	RuleSecurityAmbientWaypoint     = "sec-ambient-waypoint"
	RuleSecurityNamespaceMTLS       = "sec-namespace-mtls"
	RuleSecurityPlaintextEdge       = "sec-plaintext-edge"
	RuleTrafficBlackHole            = "traffic-blackhole"
	RuleTrafficEdgeUnhealthy        = "traffic-edge-unhealthy"
	RuleTrafficHighLatency          = "traffic-high-latency"
	RuleTrafficPassthrough          = "traffic-passthrough"
)

func idCluster(multiCluster bool, cluster string) string {
	if !multiCluster {
		return ""
	}
	return cluster
}

func controlPlaneNodeID(cluster, namespace, name string) string {
	return slug("cp", cluster, namespace, name)
}

func controlPlaneStatusID(cluster string) string {
	return slug("cp", cluster, "status")
}

func dataPlaneNamespaceID(cluster, namespace string) string {
	return slug("dp", cluster, namespace, "ns")
}

func dataPlaneResourceID(cluster, namespace, resourceType, name string) string {
	return slug("dp", cluster, namespace, resourceType, name)
}

func dataPlaneConfigID(cluster, namespace, resourceType, name string) string {
	return slug("dp", cluster, namespace, "config", resourceType, name)
}

func dataPlaneZtunnelDSID(cluster string) string {
	return slug("dp", cluster, "ztunnel", "ds")
}

func dataPlaneZtunnelPodID(cluster, podName string) string {
	return slug("dp", cluster, "ztunnel", "pod", podName)
}

func meshSyncID(cluster, namespace, workload string) string {
	return slug("mesh", cluster, namespace, "xds", workload)
}

func meshSidecarInjectionID(cluster, namespace, workload string) string {
	return slug("mesh", cluster, namespace, "sidecar", workload)
}

func meshProxyVersionID(cluster, namespace, workload string) string {
	return slug("mesh", cluster, namespace, "version", workload)
}

func k8sPodLifecycleID(cluster, namespace, workload, pod string) string {
	return slug("k8s", cluster, namespace, workload, pod)
}

func k8sServiceEndpointsID(cluster, namespace, service string) string {
	return slug("k8s", cluster, namespace, "endpoints", service)
}

func istioObjectID(cluster, namespace, group, kind, name string) string {
	return slug("istio", cluster, namespace, group, kind, name)
}

func securityAmbientPolicyID(cluster, namespace, kind, name string) string {
	return slug("sec", "ambient", cluster, namespace, kind, name)
}

func securityNamespaceMTLSID(cluster, namespace string) string {
	return slug("sec", "mtls", cluster, namespace)
}

func securityPlaintextEdgeID(cluster, namespace, from, to, destinationCluster, destinationNamespace string) string {
	return trafficFindingID(slug("sec", "plaintext", cluster, namespace, from, to), namespace, destinationCluster, destinationNamespace)
}

func trafficEdgeID(cluster, namespace, from, to, destinationCluster, destinationNamespace string) string {
	return trafficFindingID(slug("traffic", "edge", cluster, namespace, from, to), namespace, destinationCluster, destinationNamespace)
}

func trafficLatencyID(cluster, namespace, from, to, destinationCluster, destinationNamespace string) string {
	return trafficFindingID(slug("traffic", "latency", cluster, namespace, from, to), namespace, destinationCluster, destinationNamespace)
}

func trafficEgressID(cluster, namespace, from, target, destinationCluster, destinationNamespace string) string {
	return trafficFindingID(slug("traffic", "egress", cluster, namespace, from, target), namespace, destinationCluster, destinationNamespace)
}

func trafficFindingID(id, sourceNamespace, destinationCluster, destinationNamespace string) string {
	// Separate destination qualifiers from the hyphenated endpoint names.
	if destinationCluster != "" {
		id += "~" + slug(destinationCluster)
	}
	if destinationNamespace != "" && destinationNamespace != sourceNamespace {
		id += "~ns~" + slug(destinationNamespace)
	}
	return id
}

func observabilityComponentID(name string) string {
	return slug("obs", name)
}

func prometheusHealthID(cluster string) string {
	return slug("obs", cluster, "prometheus-health")
}

func connectivityEdgeID(cluster, from, to string) string {
	return slug("conn", cluster, from, to)
}

func slug(parts ...string) string {
	var out []string
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		p = strings.ReplaceAll(p, " ", "-")
		p = strings.ReplaceAll(p, "/", "-")
		p = strings.ReplaceAll(p, ":", "-")
		p = strings.ReplaceAll(p, "→", "-")
		p = strings.ReplaceAll(p, "—", "-")
		p = strings.ReplaceAll(p, "(", "")
		p = strings.ReplaceAll(p, ")", "")
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return "problem"
	}
	return strings.Join(out, "-")
}
