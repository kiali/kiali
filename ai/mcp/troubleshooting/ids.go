package troubleshooting

import "strings"

// Problem ids follow one scheme so each finding has a stable, unique identifier:
//
//	{kind}-{scope}
//
// kind is a short prefix: cp, dp, mesh, k8s, istio, sec, traffic, obs, conn.
// Parts are lowercased and separators (space, /, :, arrows) become "-". Empty parts are dropped.
//
//	cp-{cluster}-{namespace}-{name}             one control plane node
//	cp-status                                   control plane status with no node
//	dp-{cluster}-{namespace}-ns                 unhealthy namespace with no narrower cause
//	dp-{cluster}-{namespace}-{type}-{name}      service, workload, app, or argoapp
//	dp-{cluster}-{namespace}-config-{type}-{n}  resource configuration validation failure
//	dp-ztunnel-ds / dp-ztunnel-pod-{name}       ambient ztunnel
//	mesh-{cluster}-{namespace}-xds-{workload}   Envoy xDS desynchronization
//	mesh-{cluster}-{namespace}-sidecar-{wl}     missing sidecar in injection-enabled namespace
//	mesh-{cluster}-{namespace}-version-{wl}     outdated proxy version vs control plane
//	k8s-{cluster}-{namespace}-{wl}-{pod}        pod lifecycle failure (CrashLoopBackOff, OOMKilled, etc.)
//	k8s-{cluster}-{namespace}-endpoints-{svc}   service with 0 active endpoints
//	sec-ambient-{namespace}-{kind}-{name}       Ambient L7 policy missing waypoint or targetRefs
//	sec-mtls-{cluster}-{namespace}              namespace mTLS partially enabled or disabled
//	sec-plaintext-{namespace}-{from}-{to}       plaintext traffic edge
//	traffic-edge-{namespace}-{from}-{to}        failing or degraded traffic edge
//	traffic-latency-{namespace}-{from}-{to}     high response latency edge
//	traffic-egress-{namespace}-{from}-{target}  BlackHoleCluster or PassthroughCluster traffic
//	obs-{component}                             grafana, jaeger, prometheus, ...
//	conn-{from}-{to}                            one unhealthy edge
//	istio-{namespace}-{group}-{kind}-{name}     one Istio or Gateway API object and all of its checks

const (
	idControlPlaneStatus = "cp-status"
	idDataPlaneZtunnelDS = "dp-ztunnel-ds"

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

func controlPlaneNodeID(cluster, namespace, name string) string {
	return slug("cp", cluster, namespace, name)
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

func dataPlaneZtunnelPodID(podName string) string {
	return slug("dp", "ztunnel", "pod", podName)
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

func istioObjectID(namespace, group, kind, name string) string {
	return slug("istio", namespace, group, kind, name)
}

func securityAmbientPolicyID(namespace, kind, name string) string {
	return slug("sec", "ambient", namespace, kind, name)
}

func securityNamespaceMTLSID(cluster, namespace string) string {
	return slug("sec", "mtls", cluster, namespace)
}

func securityPlaintextEdgeID(namespace, from, to string) string {
	return slug("sec", "plaintext", namespace, from, to)
}

func trafficEdgeID(namespace, from, to string) string {
	return slug("traffic", "edge", namespace, from, to)
}

func trafficLatencyID(namespace, from, to string) string {
	return slug("traffic", "latency", namespace, from, to)
}

func trafficEgressID(namespace, from, target string) string {
	return slug("traffic", "egress", namespace, from, target)
}

func observabilityComponentID(name string) string {
	return slug("obs", name)
}

func connectivityEdgeID(from, to string) string {
	return slug("conn", from, to)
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
