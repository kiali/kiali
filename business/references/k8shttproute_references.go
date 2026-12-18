package references

import (
	api_v1beta1 "istio.io/api/type/v1beta1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	k8s_inference_v1 "sigs.k8s.io/gateway-api-inference-extension/api/v1"
	k8s_networking_v1 "sigs.k8s.io/gateway-api/apis/v1"
	k8s_networking_v1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util"
)

type K8sHTTPRouteReferences struct {
	AuthorizationPolicies []*security_v1.AuthorizationPolicy
	Conf                  *config.Config
	IdentityDomain        string
	K8sHTTPRoutes         []*k8s_networking_v1.HTTPRoute
	K8sInferencePools     []*k8s_inference_v1.InferencePool
	K8sReferenceGrants    []*k8s_networking_v1beta1.ReferenceGrant
	Namespaces            []string
}

func (n K8sHTTPRouteReferences) References() models.IstioReferencesMap {
	result := models.IstioReferencesMap{}

	for _, rt := range n.K8sHTTPRoutes {
		key := models.IstioReferenceKey{Namespace: rt.Namespace, Name: rt.Name, ObjectGVK: kubernetes.K8sHTTPRoutes}
		references := &models.IstioReferences{}
		references.ServiceReferences = n.getServiceReferences(rt)
		references.ObjectReferences = n.getConfigReferences(rt)
		references.ObjectReferences = append(references.ObjectReferences, n.getAuthorizationPolicyReferences(rt)...)
		result.MergeReferencesMap(models.IstioReferencesMap{key: references})
	}

	return result
}

// getAuthorizationPolicyReferences returns the AuthorizationPolicies that attach
// to the HTTPRoute via targetRef(s) (Istio 1.32+ ingress policy attachment).
func (n K8sHTTPRouteReferences) getAuthorizationPolicyReferences(rt *k8s_networking_v1.HTTPRoute) []models.IstioReference {
	result := make([]models.IstioReference, 0)
	for _, ap := range n.AuthorizationPolicies {
		// HTTPRoute attachment requires the policy to be in the route's namespace.
		if ap.Namespace != rt.Namespace {
			continue
		}
		spec := &ap.Spec
		refs := make([]*api_v1beta1.PolicyTargetReference, 0, len(spec.TargetRefs)+1)
		if spec.TargetRef != nil {
			refs = append(refs, spec.TargetRef)
		}
		refs = append(refs, spec.TargetRefs...)
		for _, ref := range refs {
			if ref == nil {
				continue
			}
			// Istio rejects any explicit targetRef namespace; only unset namespace attaches.
			if ref.Kind == kubernetes.K8sHTTPRoutes.Kind && ref.Group == kubernetes.K8sHTTPRoutes.Group &&
				ref.Name == rt.Name && ref.Namespace == "" {
				result = append(result, models.IstioReference{Name: ap.Name, Namespace: ap.Namespace, ObjectGVK: kubernetes.AuthorizationPolicies})
				break
			}
		}
	}
	return result
}

func (n K8sHTTPRouteReferences) getServiceReferences(rt *k8s_networking_v1.HTTPRoute) []models.ServiceReference {
	keys := make(map[string]bool)
	allServices := make([]models.ServiceReference, 0)
	result := make([]models.ServiceReference, 0)

	for _, httpRoute := range rt.Spec.Rules {
		for _, ref := range httpRoute.BackendRefs {
			if ref.Kind == nil || string(*ref.Kind) != "Service" {
				continue
			}
			namespace := rt.Namespace
			if ref.Namespace != nil && string(*ref.Namespace) != "" {
				namespace = string(*ref.Namespace)
			}
			fqdn := kubernetes.GetHost(string(ref.Name), namespace, n.Namespaces, n.IdentityDomain)
			if !fqdn.IsWildcard() {
				allServices = append(allServices, models.ServiceReference{Name: fqdn.Service, Namespace: fqdn.Namespace})
			}
		}
	}

	// filter unique references
	for _, sv := range allServices {
		key := util.BuildNameNSKey(sv.Name, sv.Namespace)
		if !keys[key] {
			result = append(result, sv)
			keys[key] = true
		}
	}
	return result
}

func (n K8sHTTPRouteReferences) getConfigReferences(rt *k8s_networking_v1.HTTPRoute) []models.IstioReference {
	keys := make(map[string]bool)
	result := make([]models.IstioReference, 0)
	allGateways := getAllK8sGateways(rt.Spec.ParentRefs, rt.Namespace, n.IdentityDomain)
	// filter unique references
	for _, gw := range allGateways {
		key := util.BuildNameNSTypeKey(gw.Name, gw.Namespace, gw.ObjectGVK)
		if !keys[key] {
			result = append(result, gw)
			keys[key] = true
		}
	}
	result = append(result, n.getAllK8sReferenceGrants(rt)...)
	result = append(result, n.getK8sInferencePoolRefs(rt)...)

	return result
}

func getAllK8sGateways(prs []k8s_networking_v1.ParentReference, ns string, identityDomain string) []models.IstioReference {
	allGateways := make([]models.IstioReference, 0)

	gvk := kubernetes.K8sGateways

	for _, parentRef := range prs {
		if string(parentRef.Name) != "" && string(*parentRef.Kind) == gvk.Kind && string(*parentRef.Group) == gvk.Group {
			namespace := ns
			if parentRef.Namespace != nil && string(*parentRef.Namespace) != "" {
				namespace = string(*parentRef.Namespace)
			}
			allGateways = append(allGateways, getK8sGatewayReference(string(parentRef.Name), namespace, identityDomain))
		}
	}

	return allGateways
}

func (n K8sHTTPRouteReferences) getK8sInferencePoolRefs(rt *k8s_networking_v1.HTTPRoute) []models.IstioReference {
	keys := make(map[string]bool)
	result := make([]models.IstioReference, 0)
	for _, httpRoute := range rt.Spec.Rules {
		for _, ref := range httpRoute.BackendRefs {
			if ref.Kind == nil || string(*ref.Kind) != kubernetes.K8sInferencePoolsType || string(*ref.Group) != kubernetes.K8sInferencePools.Group {
				continue
			}
			namespace := rt.Namespace
			if ref.Namespace != nil && string(*ref.Namespace) != "" {
				namespace = string(*ref.Namespace)
			}
			for _, ip := range n.K8sInferencePools {
				if ip.Name == string(ref.Name) && ip.Namespace == namespace {
					// unique filtering, backendRefs can ref to the same InferencePools
					key := util.BuildNameNSTypeKey(ip.Name, ip.Namespace, kubernetes.K8sInferencePools)
					if !keys[key] {
						result = append(result, getK8sInferencePoolReference(ip.Name, ip.Namespace))
						keys[key] = true
					}
				}
			}
		}
	}

	return result
}

func (n K8sHTTPRouteReferences) getAllK8sReferenceGrants(rt *k8s_networking_v1.HTTPRoute) []models.IstioReference {
	allGrants := make([]models.IstioReference, 0)
	for _, rGrant := range n.K8sReferenceGrants {
		if len(rGrant.Spec.From) > 0 &&
			string(rGrant.Spec.From[0].Namespace) == rt.Namespace &&
			string(rGrant.Spec.From[0].Kind) == kubernetes.K8sHTTPRoutes.Kind {
			allGrants = append(allGrants, getK8sGrantReference(rGrant.Name, rGrant.Namespace))
		}
	}

	return allGrants
}

func getK8sGatewayReference(gateway string, namespace string, identityDomain string) models.IstioReference {
	gw := kubernetes.ParseGatewayAsHost(gateway, namespace, identityDomain)
	return models.IstioReference{Name: gw.Service, Namespace: gw.Namespace, ObjectGVK: kubernetes.K8sGateways}
}

func getK8sGrantReference(name string, namespace string) models.IstioReference {
	return models.IstioReference{Name: name, Namespace: namespace, ObjectGVK: kubernetes.K8sReferenceGrants}
}

func getK8sInferencePoolReference(name string, namespace string) models.IstioReference {
	return models.IstioReference{Name: name, Namespace: namespace, ObjectGVK: kubernetes.K8sInferencePools}
}
