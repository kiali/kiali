package troubleshooting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProblemIDs(t *testing.T) {
	assert.Equal(t, "cp-kubernetes-istio-system-istiod", controlPlaneNodeID("Kubernetes", "istio-system", "istiod"))
	assert.Equal(t, "cp-status", controlPlaneStatusID(""))
	assert.Equal(t, "cp-east-status", controlPlaneStatusID("east"))

	assert.Equal(t, "dp-kubernetes-bookinfo-ns", dataPlaneNamespaceID("Kubernetes", "bookinfo"))
	assert.Equal(t, "dp-kubernetes-bookinfo-service-ratings", dataPlaneResourceID("Kubernetes", "bookinfo", "service", "ratings"))
	assert.Equal(t, "dp-kubernetes-bookinfo-config-service-ratings", dataPlaneConfigID("Kubernetes", "bookinfo", "service", "ratings"))
	assert.Equal(t, "dp-ztunnel-ds", dataPlaneZtunnelDSID(""))
	assert.Equal(t, "dp-east-ztunnel-ds", dataPlaneZtunnelDSID("east"))
	assert.Equal(t, "dp-ztunnel-pod-ztunnel-abc", dataPlaneZtunnelPodID("", "ztunnel-abc"))
	assert.Equal(t, "dp-east-ztunnel-pod-ztunnel-abc", dataPlaneZtunnelPodID("east", "ztunnel-abc"))

	assert.Equal(t, "mesh-kubernetes-bookinfo-xds-reviews-v1", meshSyncID("Kubernetes", "bookinfo", "reviews-v1"))
	assert.Equal(t, "mesh-kubernetes-bookinfo-sidecar-reviews-v1", meshSidecarInjectionID("Kubernetes", "bookinfo", "reviews-v1"))
	assert.Equal(t, "mesh-kubernetes-bookinfo-version-reviews-v1", meshProxyVersionID("Kubernetes", "bookinfo", "reviews-v1"))

	assert.Equal(t, "k8s-kubernetes-bookinfo-reviews-v1-reviews-v1-pod", k8sPodLifecycleID("Kubernetes", "bookinfo", "reviews-v1", "reviews-v1-pod"))
	assert.Equal(t, "k8s-kubernetes-bookinfo-endpoints-reviews", k8sServiceEndpointsID("Kubernetes", "bookinfo", "reviews"))

	assert.Equal(t, "obs-grafana", observabilityComponentID("Grafana"))
	assert.Equal(t, "obs-prometheus-health", prometheusHealthID(""))
	assert.Equal(t, "obs-east-prometheus-health", prometheusHealthID("east"))

	assert.Equal(t, "istio-bookinfo-networking.istio.io-destinationrule-details", istioObjectID("", "bookinfo", "networking.istio.io", "DestinationRule", "details"))
	assert.Equal(t, "istio-east-bookinfo-networking.istio.io-destinationrule-details", istioObjectID("east", "bookinfo", "networking.istio.io", "DestinationRule", "details"))
	assert.Equal(t, "istio-bookinfo-networking.istio.io-virtualservice-reviews", istioObjectID("", "bookinfo", "networking.istio.io", "VirtualService", "reviews"))
	assert.Equal(t, "istio-bookinfo-networking.istio.io-gateway-bookinfo-gw", istioObjectID("", "bookinfo", "networking.istio.io", "Gateway", "bookinfo-gw"))
	assert.Equal(t, "istio-bookinfo-gateway.networking.k8s.io-gateway-bookinfo-gw", istioObjectID("", "bookinfo", "gateway.networking.k8s.io", "Gateway", "bookinfo-gw"))

	assert.Equal(t, "sec-ambient-bookinfo-authorizationpolicy-allow-reviews", securityAmbientPolicyID("", "bookinfo", "AuthorizationPolicy", "allow-reviews"))
	assert.Equal(t, "sec-ambient-east-bookinfo-authorizationpolicy-allow-reviews", securityAmbientPolicyID("east", "bookinfo", "AuthorizationPolicy", "allow-reviews"))
	assert.Equal(t, "sec-mtls-kubernetes-bookinfo", securityNamespaceMTLSID("Kubernetes", "bookinfo"))
	assert.Equal(t, "sec-plaintext-bookinfo-productpage-reviews", securityPlaintextEdgeID("", "bookinfo", "productpage", "reviews", "", ""))
	assert.Equal(t, "sec-plaintext-east-bookinfo-productpage-reviews", securityPlaintextEdgeID("east", "bookinfo", "productpage", "reviews", "", ""))

	assert.Equal(t, "traffic-edge-bookinfo-productpage-reviews-v2", trafficEdgeID("", "bookinfo", "productpage", "reviews (v2)", "", ""))
	assert.Equal(t, "traffic-edge-east-bookinfo-productpage-reviews-v2", trafficEdgeID("east", "bookinfo", "productpage", "reviews (v2)", "", ""))
	assert.Equal(t, "traffic-latency-bookinfo-productpage-reviews", trafficLatencyID("", "bookinfo", "productpage", "reviews", "", ""))
	assert.Equal(t, "traffic-latency-east-bookinfo-productpage-reviews", trafficLatencyID("east", "bookinfo", "productpage", "reviews", "", ""))
	assert.Equal(t, "traffic-egress-bookinfo-ratings-blackholecluster", trafficEgressID("", "bookinfo", "ratings", "BlackHoleCluster", "", ""))
	assert.Equal(t, "traffic-egress-east-bookinfo-ratings-blackholecluster", trafficEgressID("east", "bookinfo", "ratings", "BlackHoleCluster", "", ""))

	assert.Equal(t, "conn-istio-system-kiali-istio-system-grafana", connectivityEdgeID("", "istio-system/kiali", "istio-system/Grafana"))
	assert.Equal(t, "conn-east-istio-system-kiali-istio-system-grafana", connectivityEdgeID("east", "istio-system/kiali", "istio-system/Grafana"))
}
