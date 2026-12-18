package authorization

import (
	"testing"

	"github.com/stretchr/testify/assert"
	api_security_v1 "istio.io/api/security/v1"
	api_v1beta1 "istio.io/api/type/v1beta1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	k8s_networking_v1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/data"
	"github.com/kiali/kiali/tests/testutils/validations"
)

func createHTTPRouteTargetRef(name, namespace string) *api_v1beta1.PolicyTargetReference {
	return &api_v1beta1.PolicyTargetReference{
		Group:     "gateway.networking.k8s.io",
		Kind:      "HTTPRoute",
		Name:      name,
		Namespace: namespace,
	}
}

func createAuthzWithTargetRefs(name, namespace string, targetRef *api_v1beta1.PolicyTargetReference, targetRefs []*api_v1beta1.PolicyTargetReference, action api_security_v1.AuthorizationPolicy_Action) *security_v1.AuthorizationPolicy {
	ap := security_v1.AuthorizationPolicy{}
	ap.Name = name
	ap.Namespace = namespace
	ap.Spec.TargetRef = targetRef
	ap.Spec.TargetRefs = targetRefs
	ap.Spec.Action = action
	return &ap
}

func TestTargetRefsCheckerRouteExistsValid(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	route := data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})
	checker := TargetRefsChecker{
		AuthorizationPolicy: createAuthzWithTargetRefs("ap-1", "bookinfo", nil,
			[]*api_v1beta1.PolicyTargetReference{createHTTPRouteTargetRef("my-route", "")}, api_security_v1.AuthorizationPolicy_ALLOW),
		K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{route},
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.True(valid)
	assert.Empty(checks)
}

func createAuthsPolicyWithSingleRef(name, namespace, routeName string) *security_v1.AuthorizationPolicy {
	return createAuthzWithTargetRefs(name, namespace, nil,
		[]*api_v1beta1.PolicyTargetReference{createHTTPRouteTargetRef(routeName, "")}, api_security_v1.AuthorizationPolicy_ALLOW)
}

func TestTargetRefsCheckerRouteNotFound(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	checker := TargetRefsChecker{
		AuthorizationPolicy:          createAuthsPolicyWithSingleRef("ap-1", "bookinfo", "missing-route"),
		K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})},
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.False(valid)
	assert.Len(checks, 1)
	assert.Equal(models.ErrorSeverity, checks[0].Severity)
	assert.NoError(validations.ConfirmIstioCheckMessage("authorizationpolicy.targetrefs.httproute.notfound", checks[0]))
	assert.Equal("spec/targetRefs[0]", checks[0].Path)
}

func TestTargetRefsCheckerWrongNamespace(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	route := data.CreateEmptyHTTPRoute("my-route", "other-ns", []string{"example.com"})
	checker := TargetRefsChecker{
		AuthorizationPolicy: createAuthzWithTargetRefs("ap-1", "bookinfo", nil,
			[]*api_v1beta1.PolicyTargetReference{createHTTPRouteTargetRef("my-route", "other-ns")}, api_security_v1.AuthorizationPolicy_ALLOW),
		K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{route},
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.False(valid)
	assert.Len(checks, 1)
	assert.NoError(validations.ConfirmIstioCheckMessage("authorizationpolicy.targetrefs.httproute.wrongnamespace", checks[0]))
	assert.Equal("spec/targetRefs[0]", checks[0].Path)
}

// Istio rejects any explicit namespace on a policy targetRef, even when it
// matches the policy's own namespace ("cross namespace referencing is not
// supported").
func TestTargetRefsCheckerExplicitSameNamespaceStillWarns(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	route := data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})
	checker := TargetRefsChecker{
		AuthorizationPolicy: createAuthzWithTargetRefs("ap-1", "bookinfo", nil,
			[]*api_v1beta1.PolicyTargetReference{createHTTPRouteTargetRef("my-route", "bookinfo")}, api_security_v1.AuthorizationPolicy_ALLOW),
		K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{route},
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.False(valid)
	assert.Len(checks, 1)
	assert.NoError(validations.ConfirmIstioCheckMessage("authorizationpolicy.targetrefs.httproute.wrongnamespace", checks[0]))
	assert.Equal("spec/targetRefs[0]", checks[0].Path)
}

// Istio rejects any action other than ALLOW/DENY when targeting an HTTPRoute,
// including AUDIT.
func TestTargetRefsCheckerUnsupportedAction(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	for _, action := range []api_security_v1.AuthorizationPolicy_Action{api_security_v1.AuthorizationPolicy_CUSTOM, api_security_v1.AuthorizationPolicy_AUDIT} {
		route := data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})
		checker := TargetRefsChecker{
			AuthorizationPolicy:          createAuthzWithTargetRefs("ap-1", "bookinfo", createHTTPRouteTargetRef("my-route", ""), nil, action),
			K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{route},
			HTTPRouteAttachmentSupported: true,
		}
		checks, valid := checker.Check()
		assert.False(valid, "expected KIA0113 for action %s", action.String())
		assert.Len(checks, 1)
		assert.NoError(validations.ConfirmIstioCheckMessage("authorizationpolicy.targetrefs.wrongaction", checks[0]))
		assert.Equal("spec/action", checks[0].Path)
	}
}

func TestTargetRefsCheckerMixedKinds(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	route := data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})
	serviceRef := &api_v1beta1.PolicyTargetReference{Group: "", Kind: "Service", Name: "productpage"}
	checker := TargetRefsChecker{
		AuthorizationPolicy: createAuthzWithTargetRefs("ap-1", "bookinfo", nil,
			[]*api_v1beta1.PolicyTargetReference{
				createHTTPRouteTargetRef("my-route", ""),
				serviceRef,
			}, api_security_v1.AuthorizationPolicy_ALLOW),
		K8sHTTPRoutes:                []*k8s_networking_v1.HTTPRoute{route},
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.False(valid)
	assert.Len(checks, 1)
	assert.Equal(models.ErrorSeverity, checks[0].Severity)
	assert.NoError(validations.ConfirmIstioCheckMessage("authorizationpolicy.targetrefs.mixedkinds", checks[0]))
	assert.Equal("spec/targetRefs[1]", checks[0].Path)
}

func TestTargetRefsCheckerNoHTTPRouteRefsSkipped(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	serviceRef := &api_v1beta1.PolicyTargetReference{Group: "", Kind: "Service", Name: "productpage"}
	checker := TargetRefsChecker{
		AuthorizationPolicy:          createAuthzWithTargetRefs("ap-1", "bookinfo", serviceRef, nil, api_security_v1.AuthorizationPolicy_CUSTOM),
		K8sHTTPRoutes:                nil,
		HTTPRouteAttachmentSupported: true,
	}
	checks, valid := checker.Check()
	assert.True(valid)
	assert.Empty(checks)
}

// Pre-1.32 Istio rejects HTTPRoute targetRefs at admission: the checker
// stays silent so the details view does not flag config the mesh refuses.
func TestTargetRefsCheckerAttachmentUnsupported_NoChecks(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	route := data.CreateEmptyHTTPRoute("my-route", "bookinfo", []string{"example.com"})
	checker := TargetRefsChecker{
		AuthorizationPolicy: createAuthzWithTargetRefs("ap-1", "bookinfo", nil,
			[]*api_v1beta1.PolicyTargetReference{createHTTPRouteTargetRef("missing-route", "other-ns")}, api_security_v1.AuthorizationPolicy_CUSTOM),
		K8sHTTPRoutes: []*k8s_networking_v1.HTTPRoute{route},
	}
	checks, valid := checker.Check()
	assert.True(valid)
	assert.Empty(checks)
}
