package references

import (
	"testing"

	"github.com/stretchr/testify/assert"
	api_v1beta1 "istio.io/api/type/v1beta1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	k8s_inference_v1 "sigs.k8s.io/gateway-api-inference-extension/api/v1"
	k8s_networking_v1 "sigs.k8s.io/gateway-api/apis/v1"
	k8s_networking_v1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/data"
)

func prepareTestForK8sHTTPRoute(route *k8s_networking_v1.HTTPRoute, inferencePools []*k8s_inference_v1.InferencePool) models.IstioReferences {
	routeReferences := K8sHTTPRouteReferences{
		IdentityDomain:     config.ResolveIdentityDomain(config.Get().ExternalServices.Istio.IstioIdentityDomain, ""),
		K8sHTTPRoutes:      []*k8s_networking_v1.HTTPRoute{route},
		K8sInferencePools:  inferencePools,
		K8sReferenceGrants: []*k8s_networking_v1beta1.ReferenceGrant{data.CreateReferenceGrant("rg", route.Namespace, "bookinfo")},
		Namespaces:         []string{"bookinfo", "bookinfo2", "bookinfo3"},
	}
	return *routeReferences.References()[models.IstioReferenceKey{ObjectGVK: kubernetes.K8sHTTPRoutes, Namespace: route.Namespace, Name: route.Name}]
}

func TestK8sHTTPRouteReferences(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	// Setup mocks
	references := prepareTestForK8sHTTPRoute(data.AddBackendRefToHTTPRoute("reviews2", "bookinfo2", data.AddBackendRefToHTTPRoute("reviews", "bookinfo", data.CreateHTTPRoute("route1", "bookinfo", "gatewayapi", []string{"bookinfo"}))), nil)
	assert.NotEmpty(references.ServiceReferences)

	// Check Service references
	assert.Len(references.ServiceReferences, 2)
	assert.Equal(references.ServiceReferences[0].Name, "reviews")
	assert.Equal(references.ServiceReferences[0].Namespace, "bookinfo")
	assert.Equal(references.ServiceReferences[1].Name, "reviews2")
	assert.Equal(references.ServiceReferences[1].Namespace, "bookinfo2")

	assert.Len(references.ObjectReferences, 2)
	// Check Gateway references
	assert.Equal(references.ObjectReferences[0].Name, "gatewayapi")
	assert.Equal(references.ObjectReferences[0].Namespace, "bookinfo")
	assert.Equal(references.ObjectReferences[0].ObjectGVK.String(), kubernetes.K8sGateways.String())
	// Reference Grant
	assert.Equal(references.ObjectReferences[1].Name, "rg")
	assert.Equal(references.ObjectReferences[1].Namespace, "bookinfo")
	assert.Equal(references.ObjectReferences[1].ObjectGVK.String(), kubernetes.K8sReferenceGrants.String())
}

func TestK8sHTTPRouteInferencePoolReferences(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	// Setup mocks
	inferencePools := []*k8s_inference_v1.InferencePool{
		fakeInferencePool("test-pool", "test-ns", map[k8s_inference_v1.LabelKey]k8s_inference_v1.LabelValue{"app": "vllm-llama3-8b-instruct"}, "my-service-epp"),
		fakeInferencePool("test-pool2", "test-ns", map[k8s_inference_v1.LabelKey]k8s_inference_v1.LabelValue{"app": "vllm-llama3-8b-instruct"}, "my-service-epp"),
	}
	httpRoute := fakeHTTPRoute("route-to-pool", "test-ns", "test-pool")
	references := prepareTestForK8sHTTPRoute(httpRoute, inferencePools)

	assert.Len(references.ObjectReferences, 1)
	assert.Equal(references.ObjectReferences[0].Name, "test-pool")
	assert.Equal(references.ObjectReferences[0].Namespace, "test-ns")
	assert.Equal(references.ObjectReferences[0].ObjectGVK.String(), kubernetes.K8sInferencePools.String())
}

func TestK8sHTTPRouteNoReferences(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	// Setup mocks
	references := prepareTestForK8sHTTPRoute(data.CreateEmptyHTTPRoute("route1", "bookinfo", []string{"details"}), nil)
	assert.Empty(references.ServiceReferences)
}

func TestK8sHTTPRouteAuthorizationPolicyReferences(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	route := data.CreateEmptyHTTPRoute("route1", "bookinfo", []string{"details"})
	ap := data.CreateEmptyAuthorizationPolicy("route-authz", "bookinfo")
	ap.Spec.TargetRefs = []*api_v1beta1.PolicyTargetReference{
		{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute", Name: "route1"},
	}
	otherNsAp := data.CreateEmptyAuthorizationPolicy("other-ns-authz", "bookinfo2")
	otherNsAp.Spec.TargetRefs = []*api_v1beta1.PolicyTargetReference{
		{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute", Name: "route1"},
	}
	// Explicit namespace (even same as the route) is rejected by istiod — do not link.
	explicitNsAp := data.CreateEmptyAuthorizationPolicy("explicit-ns-authz", "bookinfo")
	explicitNsAp.Spec.TargetRefs = []*api_v1beta1.PolicyTargetReference{
		{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute", Name: "route1", Namespace: "bookinfo"},
	}

	routeReferences := K8sHTTPRouteReferences{
		AuthorizationPolicies: []*security_v1.AuthorizationPolicy{ap, otherNsAp, explicitNsAp},
		IdentityDomain:        config.ResolveIdentityDomain(conf.ExternalServices.Istio.IstioIdentityDomain, ""),
		K8sHTTPRoutes:         []*k8s_networking_v1.HTTPRoute{route},
		Namespaces:            []string{"bookinfo", "bookinfo2"},
	}
	references := routeReferences.References()[models.IstioReferenceKey{ObjectGVK: kubernetes.K8sHTTPRoutes, Namespace: "bookinfo", Name: "route1"}]
	assert.NotNil(references)

	authzRefs := make([]models.IstioReference, 0)
	for _, ref := range references.ObjectReferences {
		if ref.ObjectGVK == kubernetes.AuthorizationPolicies {
			authzRefs = append(authzRefs, ref)
		}
	}
	assert.Len(authzRefs, 1, "expected only the unset-namespace AuthorizationPolicy reference")
	assert.Equal("route-authz", authzRefs[0].Name)
	assert.Equal("bookinfo", authzRefs[0].Namespace)
}
