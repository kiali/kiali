package references

import (
	api_v1beta1 "istio.io/api/type/v1beta1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	"k8s.io/apimachinery/pkg/labels"
	k8s_networking_v1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util"
)

type AuthorizationPolicyReferences struct {
	AuthorizationPolicies []*security_v1.AuthorizationPolicy
	Cluster               string
	Conf                  *config.Config
	IdentityDomain        string
	K8sHTTPRoutes         []*k8s_networking_v1.HTTPRoute
	KubeServiceHosts      kubernetes.KubeServiceHosts
	Namespace             string
	Namespaces            []string
	RootNamespaces        map[string]string
	ServiceEntries        []*networking_v1.ServiceEntry
	VirtualServices       []*networking_v1.VirtualService
	WorkloadsPerNamespace map[string]models.Workloads
}

// NewAuthorizationPolicyReferences creates a new AuthorizationPolicyReferences with all required fields.
// rootNamespaces maps each namespace to its control plane's root namespace.
func NewAuthorizationPolicyReferences(
	authorizationPolicies []*security_v1.AuthorizationPolicy,
	conf *config.Config,
	identityDomain string,
	cluster string,
	rootNamespaces map[string]string,
	namespace string,
	namespaces []string,
	serviceEntries []*networking_v1.ServiceEntry,
	virtualServices []*networking_v1.VirtualService,
	k8sHTTPRoutes []*k8s_networking_v1.HTTPRoute,
	kubeServiceHosts kubernetes.KubeServiceHosts,
	workloadsPerNamespace map[string]models.Workloads,
) AuthorizationPolicyReferences {
	return AuthorizationPolicyReferences{
		AuthorizationPolicies: authorizationPolicies,
		Cluster:               cluster,
		Conf:                  conf,
		IdentityDomain:        identityDomain,
		K8sHTTPRoutes:         k8sHTTPRoutes,
		KubeServiceHosts:      kubeServiceHosts,
		Namespace:             namespace,
		Namespaces:            namespaces,
		RootNamespaces:        rootNamespaces,
		ServiceEntries:        serviceEntries,
		VirtualServices:       virtualServices,
		WorkloadsPerNamespace: workloadsPerNamespace,
	}
}

func (n AuthorizationPolicyReferences) References() models.IstioReferencesMap {
	result := models.IstioReferencesMap{}

	for _, ap := range n.AuthorizationPolicies {
		namespace := ap.Namespace
		key := models.IstioReferenceKey{Namespace: namespace, Name: ap.Name, ObjectGVK: kubernetes.AuthorizationPolicies}
		references := &models.IstioReferences{}
		for _, rule := range ap.Spec.Rules {
			if rule == nil {
				continue
			}
			if len(rule.To) > 0 {
				for _, t := range rule.To {
					if t == nil || t.Operation == nil || len(t.Operation.Hosts) == 0 {
						continue
					}
					for _, h := range t.Operation.Hosts {
						fqdn := kubernetes.GetHost(h, namespace, n.Namespaces, n.IdentityDomain)
						if !fqdn.IsWildcard() {
							configRef := n.getConfigReferences(fqdn)
							references.ObjectReferences = append(references.ObjectReferences, configRef...)
							// if no ServiceEntry or VS is found, look into K8s Services via FQDN map
							if len(configRef) == 0 {
								references.ServiceReferences = append(references.ServiceReferences, n.getServiceReferences(fqdn, namespace)...)
							}
						}
					}
				}
			}
		}
		references.WorkloadReferences = append(references.WorkloadReferences, n.getWorkloadReferences(ap)...)
		references.ObjectReferences = append(references.ObjectReferences, n.getHTTPRouteReferences(ap)...)
		result.MergeReferencesMap(models.IstioReferencesMap{key: references})
	}

	return result
}

// getHTTPRouteReferences returns references to the Gateway API HTTPRoutes the
// policy attaches to via targetRef(s) (Istio 1.32+ ingress policy attachment).
func (n AuthorizationPolicyReferences) getHTTPRouteReferences(ap *security_v1.AuthorizationPolicy) []models.IstioReference {
	result := make([]models.IstioReference, 0)
	spec := &ap.Spec
	refs := make([]*api_v1beta1.PolicyTargetReference, 0, len(spec.TargetRefs)+1)
	if spec.TargetRef != nil {
		refs = append(refs, spec.TargetRef)
	}
	refs = append(refs, spec.TargetRefs...)

	keys := make(map[string]bool)
	for _, ref := range refs {
		if ref == nil || ref.Kind != kubernetes.K8sHTTPRoutes.Kind || ref.Group != kubernetes.K8sHTTPRoutes.Group {
			continue
		}
		// Istio rejects any explicit targetRef namespace; only unset namespace
		// means the route in the policy's namespace.
		if ref.Namespace != "" {
			continue
		}
		for _, rt := range n.K8sHTTPRoutes {
			if rt.Namespace == ap.Namespace && rt.Name == ref.Name {
				key := util.BuildNameNSTypeKey(rt.Name, rt.Namespace, kubernetes.K8sHTTPRoutes)
				if !keys[key] {
					result = append(result, models.IstioReference{Name: rt.Name, Namespace: rt.Namespace, ObjectGVK: kubernetes.K8sHTTPRoutes})
					keys[key] = true
				}
			}
		}
	}
	return result
}

func (n AuthorizationPolicyReferences) getServiceReferences(host kubernetes.Host, itemNamespace string) []models.ServiceReference {
	result := make([]models.ServiceReference, 0)
	if n.KubeServiceHosts.IsValidForNamespace(host.String(), itemNamespace) {
		result = append(result, models.ServiceReference{Name: host.Service, Namespace: host.Namespace})
	}
	return result
}

func (n AuthorizationPolicyReferences) getConfigReferences(host kubernetes.Host) []models.IstioReference {
	result := make([]models.IstioReference, 0)
	for _, se := range n.ServiceEntries {
		for _, seHost := range se.Spec.Hosts {
			if seHost == host.String() {
				result = append(result, models.IstioReference{Name: se.Name, Namespace: se.Namespace, ObjectGVK: kubernetes.ServiceEntries})
				continue
			}
		}
	}
	for _, vs := range n.VirtualServices {
		for hostIdx := 0; hostIdx < len(vs.Spec.Hosts); hostIdx++ {
			vHost := vs.Spec.Hosts[hostIdx]

			hostS := kubernetes.ParseHost(vHost, vs.Namespace, n.IdentityDomain)
			if hostS.String() == host.String() {
				result = append(result, models.IstioReference{Name: vs.Name, Namespace: vs.Namespace, ObjectGVK: kubernetes.VirtualServices})
				continue
			}
		}
	}
	return result
}

func (n AuthorizationPolicyReferences) getWorkloadReferences(ap *security_v1.AuthorizationPolicy) []models.WorkloadReference {
	result := make([]models.WorkloadReference, 0)
	if ap.Spec.Selector != nil {
		selector := labels.SelectorFromSet(ap.Spec.Selector.MatchLabels)

		// AuthPolicy searches Workloads from own namespace, or from all namespaces when AuthPolicy is in root namespace
		for ns, workloads := range n.WorkloadsPerNamespace {
			if n.RootNamespaces[ns] != ap.Namespace && ns != ap.Namespace {
				continue
			}
			for _, wl := range workloads {
				wlLabelSet := labels.Set(wl.Labels)
				if selector.Matches(wlLabelSet) {
					result = append(result, models.WorkloadReference{Name: wl.Name, Namespace: ns})
				}
			}
		}
	}
	return result
}
