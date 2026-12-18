package authorization

import (
	"fmt"

	api_security_v1 "istio.io/api/security/v1"
	api_v1beta1 "istio.io/api/type/v1beta1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	k8s_networking_v1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/kiali/kiali/models"
)

// TargetRefsChecker validates AuthorizationPolicy targetRefs to Gateway API
// HTTPRoutes (Istio 1.32+, experimental ENABLE_GATEWAY_API_HTTPROUTE_AUTH).
// Ingress-only constraints checked here: the route must exist in the same
// namespace as the policy, only ALLOW/DENY actions are supported, and HTTPRoute
// refs cannot be mixed with other target kinds.
// Waypoints and sidecars ignore HTTPRoute targetRefs; that is covered by the
// Ambient KIA0110 allowlist, not by this checker.
type TargetRefsChecker struct {
	AuthorizationPolicy *security_v1.AuthorizationPolicy
	K8sHTTPRoutes       []*k8s_networking_v1.HTTPRoute
	// HTTPRouteAttachmentSupported indicates the cluster's Istio supports
	// attaching AuthorizationPolicies to Gateway API HTTPRoutes (Istio 1.32+).
	// When false the HTTPRoute checks are skipped: the targetRef kind is
	// rejected by older istiods, so flagging its details would only add noise.
	HTTPRouteAttachmentSupported bool
}

type targetRefWithPath struct {
	ref  *api_v1beta1.PolicyTargetReference
	path string
}

func (c TargetRefsChecker) Check() ([]*models.IstioCheck, bool) {
	checks, valid := make([]*models.IstioCheck, 0), true
	if !c.HTTPRouteAttachmentSupported || c.AuthorizationPolicy == nil {
		return checks, valid
	}
	spec := &c.AuthorizationPolicy.Spec

	refs := make([]targetRefWithPath, 0, len(spec.TargetRefs)+1)
	if spec.TargetRef != nil {
		refs = append(refs, targetRefWithPath{ref: spec.TargetRef, path: "spec/targetRef"})
	}
	for i, ref := range spec.TargetRefs {
		if ref == nil {
			continue
		}
		refs = append(refs, targetRefWithPath{ref: ref, path: fmt.Sprintf("spec/targetRefs[%d]", i)})
	}

	httpRouteRefs := make([]targetRefWithPath, 0)
	var otherKindPath string
	for _, ref := range refs {
		if isHTTPRouteTargetRef(ref.ref) {
			httpRouteRefs = append(httpRouteRefs, ref)
		} else if otherKindPath == "" {
			otherKindPath = ref.path
		}
	}
	if len(httpRouteRefs) == 0 {
		return checks, valid
	}

	if otherKindPath != "" {
		checks = append(checks, c.buildCheck("authorizationpolicy.targetrefs.mixedkinds", otherKindPath))
		valid = false
	}

	if spec.Action != api_security_v1.AuthorizationPolicy_ALLOW && spec.Action != api_security_v1.AuthorizationPolicy_DENY {
		checks = append(checks, c.buildCheck("authorizationpolicy.targetrefs.wrongaction", "spec/action"))
		valid = false
	}

	for _, ref := range httpRouteRefs {
		// Istio rejects any explicit namespace on a policy targetRef
		// ("cross namespace referencing is not supported"); an unset
		// namespace means the route must exist in the policy's namespace.
		if ref.ref.Namespace != "" {
			checks = append(checks, c.buildCheck("authorizationpolicy.targetrefs.httproute.wrongnamespace", ref.path))
			valid = false
			continue
		}

		if !c.httpRouteExists(c.AuthorizationPolicy.Namespace, ref.ref.Name) {
			checks = append(checks, c.buildCheck("authorizationpolicy.targetrefs.httproute.notfound", ref.path))
			valid = false
		}
	}

	return checks, valid
}

func (c TargetRefsChecker) buildCheck(checkID, path string) *models.IstioCheck {
	check := models.Build(checkID, path)
	return &check
}

func (c TargetRefsChecker) httpRouteExists(namespace, name string) bool {
	for _, rt := range c.K8sHTTPRoutes {
		if rt.Namespace == namespace && rt.Name == name {
			return true
		}
	}
	return false
}

func isHTTPRouteTargetRef(ref *api_v1beta1.PolicyTargetReference) bool {
	return ref.Kind == "HTTPRoute" && ref.Group == "gateway.networking.k8s.io"
}
