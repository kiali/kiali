package checkers

import (
	"fmt"

	api_v1beta1 "istio.io/api/type/v1beta1"
	extensions_v1alpha1 "istio.io/client-go/pkg/apis/extensions/v1alpha1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	telemetry_v1 "istio.io/client-go/pkg/apis/telemetry/v1"
	core_v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kiali/kiali/business/checkers/ambient"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
)

// AmbientPolicyChecker validates L7 Istio configs against Ambient waypoint enrollment.
// Classification logic is shared with the MCP analyze_ambient_policies tool.
// All warnings are Ambient-only (dataplane Ambient via NewNamespaceAmbientStatus /
// IsDataplaneAmbientNamespace). Sidecar and out-of-mesh namespaces are skipped.
//
// Rules:
//   - AuthorizationPolicy / RequestAuthentication: require targetRefs (Service/Gateway) in Ambient;
//     selector-based attachment is ignored by waypoints. Also warn when the namespace (or selected
//     workloads) are not enrolled.
//   - WasmPlugin / Telemetry: only validated when the CR namespace is Ambient (otherwise N/A).
//     Always emit a validation entry in Ambient; warn when that namespace (or selected workloads)
//     are not enrolled. Also warn when targetRefs are missing (waypoints ignore selector).
//     L4-only Telemetry is marked Valid (no waypoint / targetRefs warning).
//   - VirtualService / DestinationRule: keyed off the *destination* Service. If the destination
//     namespace is Ambient, warn when the service is not enrolled and/or when the CR is not in the
//     service namespace (cross-namespace L7 configs do not take effect for Ambient waypoints).
type AmbientPolicyChecker struct {
	AuthorizationPolicies  []*security_v1.AuthorizationPolicy
	Cluster                string
	DestinationRules       []*networking_v1.DestinationRule
	IdentityDomain         string
	Namespaces             models.Namespaces
	RequestAuthentications []*security_v1.RequestAuthentication
	Services               []core_v1.Service
	Telemetries            []*telemetry_v1.Telemetry
	VirtualServices        []*networking_v1.VirtualService
	WasmPlugins            []*extensions_v1alpha1.WasmPlugin
	WorkloadsPerNamespace  map[string]models.Workloads
}

func (c AmbientPolicyChecker) Check() models.IstioValidations {
	validations := models.IstioValidations{}

	nsByName := make(map[string]*models.Namespace, len(c.Namespaces))
	nsStatusByName := make(map[string]ambient.NamespaceAmbientStatus, len(c.Namespaces))
	for i := range c.Namespaces {
		ns := &c.Namespaces[i]
		if ns.Cluster != "" && ns.Cluster != c.Cluster {
			continue
		}
		nsByName[ns.Name] = ns
		workloads := c.WorkloadsPerNamespace[ns.Name]
		nsStatusByName[ns.Name] = ambient.NewNamespaceAmbientStatus(ns, c.Cluster, workloads)
	}

	servicesByNS := make(map[string]map[string]core_v1.Service)
	for _, svc := range c.Services {
		byName, ok := servicesByNS[svc.Namespace]
		if !ok {
			byName = make(map[string]core_v1.Service)
			servicesByNS[svc.Namespace] = byName
		}
		byName[svc.Name] = svc
	}

	nsNames := c.Namespaces.GetNames()

	for _, ap := range c.AuthorizationPolicies {
		nsStatus, ok := nsStatusByName[ap.Namespace]
		if !ok || !nsStatus.IsAmbient {
			continue
		}
		isL7, _ := ambient.IsL7AuthorizationPolicy(&ap.Spec)
		if !isL7 {
			continue
		}
		// Ingress-attached policies (HTTPRoute targetRefs only, Istio 1.32+) are
		// enforced at the gateway, not by a waypoint: no waypoint warnings apply.
		if ambient.AuthorizationPolicyHasOnlyHTTPRouteTargetRefs(&ap.Spec) {
			continue
		}
		// Waypoints ignore selector-based policies; L7 AuthPolicies must use targetRefs
		// to a Service or Gateway (HTTPRoute and other kinds do not attach to waypoints).
		if !ambient.AuthorizationPolicyHasAmbientTargetRefs(&ap.Spec) {
			validations.MergeValidations(c.buildCheck(ap.Name, ap.Namespace, kubernetes.AuthorizationPolicies, "authorizationpolicy.ambient.l7notargetrefs", ""))
		}
		matchLabels := map[string]string{}
		if ap.Spec.Selector != nil {
			matchLabels = ap.Spec.Selector.MatchLabels
		}
		if c.enrollmentNeedsWarning(ap.Spec.TargetRef, ap.Spec.TargetRefs, matchLabels, ap.Namespace, nsByName[ap.Namespace], nsStatus) {
			validations.MergeValidations(c.buildCheck(ap.Name, ap.Namespace, kubernetes.AuthorizationPolicies, "authorizationpolicy.ambient.l7nowaypoint", ""))
		}
	}

	for _, ra := range c.RequestAuthentications {
		nsStatus, ok := nsStatusByName[ra.Namespace]
		if !ok || !nsStatus.IsAmbient {
			continue
		}
		// Waypoints ignore selector-based policies; RequestAuthentication must use targetRefs
		// to a Service or Gateway (HTTPRoute and other kinds do not attach to waypoints).
		if !ambient.RequestAuthenticationHasAmbientTargetRefs(&ra.Spec) {
			validations.MergeValidations(c.buildCheck(ra.Name, ra.Namespace, kubernetes.RequestAuthentications, "requestauthentication.ambient.l7notargetrefs", ""))
		}
		matchLabels := map[string]string{}
		if ra.Spec.Selector != nil {
			matchLabels = ra.Spec.Selector.MatchLabels
		}
		if c.enrollmentNeedsWarning(ra.Spec.TargetRef, ra.Spec.TargetRefs, matchLabels, ra.Namespace, nsByName[ra.Namespace], nsStatus) {
			validations.MergeValidations(c.buildCheck(ra.Name, ra.Namespace, kubernetes.RequestAuthentications, "requestauthentication.ambient.l7nowaypoint", ""))
		}
	}

	for _, vs := range c.VirtualServices {
		classification := ambient.ClassifyVirtualService(&vs.Spec)
		if !classification.RequiresWaypoint {
			continue
		}
		validations.MergeValidations(c.checkHostBasedConfig(
			vs.Name, vs.Namespace, kubernetes.VirtualServices, vs.Spec.Hosts, nsNames, nsStatusByName, servicesByNS,
			"virtualservice.ambient.servicenotcaptured",
			"virtualservice.ambient.notinservicenamespace",
			"virtualservice.ambient.l7nowaypoint",
		))
	}

	for _, dr := range c.DestinationRules {
		isL7, _ := ambient.IsL7DestinationRule(&dr.Spec)
		if !isL7 {
			continue
		}
		validations.MergeValidations(c.checkHostBasedConfig(
			dr.Name, dr.Namespace, kubernetes.DestinationRules, []string{dr.Spec.Host}, nsNames, nsStatusByName, servicesByNS,
			"destinationrule.ambient.servicenotcaptured",
			"destinationrule.ambient.notinservicenamespace",
			"destinationrule.ambient.l7nowaypoint",
		))
	}

	for _, wp := range c.WasmPlugins {
		nsStatus, ok := nsStatusByName[wp.Namespace]
		if !ok || !nsStatus.IsAmbient {
			// Non-Ambient namespaces keep N/A (no validation entry).
			continue
		}
		key, validation := EmptyValidValidation(wp.Name, wp.Namespace, kubernetes.WasmPlugins, c.Cluster)
		if !ambient.WasmPluginHasTargetRefs(&wp.Spec) {
			check := models.Build("wasmplugin.ambient.l7notargetrefs", "")
			validation.Checks = append(validation.Checks, &check)
			validation.Valid = false
		}
		matchLabels := map[string]string{}
		if wp.Spec.Selector != nil {
			matchLabels = wp.Spec.Selector.MatchLabels
		}
		if c.enrollmentNeedsWarning(wp.Spec.TargetRef, wp.Spec.TargetRefs, matchLabels, wp.Namespace, nsByName[wp.Namespace], nsStatus) {
			check := models.Build("wasmplugin.ambient.l7nowaypoint", "")
			validation.Checks = append(validation.Checks, &check)
			validation.Valid = false
		}
		validations.MergeValidations(models.IstioValidations{key: validation})
	}

	for _, tel := range c.Telemetries {
		nsStatus, ok := nsStatusByName[tel.Namespace]
		if !ok || !nsStatus.IsAmbient {
			// Non-Ambient namespaces keep N/A (no validation entry).
			continue
		}
		key, validation := EmptyValidValidation(tel.Name, tel.Namespace, kubernetes.Telemetries, c.Cluster)
		isL7, _ := ambient.IsL7Telemetry(&tel.Spec)
		if isL7 {
			if !ambient.TelemetryHasTargetRefs(&tel.Spec) {
				check := models.Build("telemetry.ambient.l7notargetrefs", "")
				validation.Checks = append(validation.Checks, &check)
				validation.Valid = false
			}
			matchLabels := map[string]string{}
			if tel.Spec.Selector != nil {
				matchLabels = tel.Spec.Selector.MatchLabels
			}
			if c.enrollmentNeedsWarning(tel.Spec.TargetRef, tel.Spec.TargetRefs, matchLabels, tel.Namespace, nsByName[tel.Namespace], nsStatus) {
				check := models.Build("telemetry.ambient.l7nowaypoint", "")
				validation.Checks = append(validation.Checks, &check)
				validation.Valid = false
			}
		}
		validations.MergeValidations(models.IstioValidations{key: validation})
	}

	return validations
}

// checkHostBasedConfig validates L7 VS/DR against Ambient destination services.
// Warnings are based on the destination Service namespace (Ambient + enrollment), not only the CR namespace.
func (c AmbientPolicyChecker) checkHostBasedConfig(
	name, objectNamespace string,
	gvk schema.GroupVersionKind,
	hosts []string,
	nsNames []string,
	nsStatusByName map[string]ambient.NamespaceAmbientStatus,
	servicesByNS map[string]map[string]core_v1.Service,
	notCapturedID, notInServiceNsID, fallbackNoEnrollmentID string,
) models.IstioValidations {
	validations := models.IstioValidations{}
	destinations, resolved := c.resolveAmbientDestinations(hosts, objectNamespace, nsNames, servicesByNS, nsStatusByName)

	for _, dest := range destinations {
		path := ambientHostPath(gvk, dest.HostIndex)
		if objectNamespace != dest.ServiceNamespace {
			validations.MergeValidations(c.buildCheck(name, objectNamespace, gvk, notInServiceNsID, path))
		}
		if !dest.Enrolled {
			validations.MergeValidations(c.buildCheck(name, objectNamespace, gvk, notCapturedID, path))
		}
	}

	// No Ambient destinations resolved: fall back to CR-namespace enrollment when the CR itself is Ambient.
	if !resolved {
		if nsStatus, ok := nsStatusByName[objectNamespace]; ok && ambient.NeedsWaypointWarning(nsStatus, true) {
			validations.MergeValidations(c.buildCheck(name, objectNamespace, gvk, fallbackNoEnrollmentID, ambientHostPath(gvk, 0)))
		}
	}

	return validations
}

type ambientDestination struct {
	Enrolled         bool
	HostIndex        int
	ServiceName      string
	ServiceNamespace string
}

// resolveAmbientDestinations maps hosts to Ambient destination services.
func (c AmbientPolicyChecker) resolveAmbientDestinations(
	hosts []string,
	objectNamespace string,
	nsNames []string,
	servicesByNS map[string]map[string]core_v1.Service,
	nsStatusByName map[string]ambient.NamespaceAmbientStatus,
) (destinations []ambientDestination, resolved bool) {
	seen := map[string]bool{}
	for hostIdx, host := range hosts {
		if host == "" || host == "*" {
			continue
		}
		parsed := kubernetes.GetHost(host, objectNamespace, nsNames, c.IdentityDomain)
		if !parsed.CompleteInput {
			continue
		}
		svcNsStatus, ok := nsStatusByName[parsed.Namespace]
		if !ok || !svcNsStatus.IsAmbient {
			continue
		}
		svc, ok := servicesByNS[parsed.Namespace][parsed.Service]
		if !ok {
			continue
		}
		var svcNsLabels map[string]string
		if svcNs := c.Namespaces.GetNamespace(parsed.Namespace, c.Cluster); svcNs != nil {
			svcNsLabels = svcNs.Labels
		}
		resolved = true
		key := parsed.Namespace + "/" + svc.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		destinations = append(destinations, ambientDestination{
			Enrolled:         ambient.IsEnrolledForWaypoint(svc.Labels, svcNsLabels),
			HostIndex:        hostIdx,
			ServiceName:      svc.Name,
			ServiceNamespace: parsed.Namespace,
		})
	}
	return destinations, resolved
}

// ambientHostPath returns the YAML path for the host field that triggered the Ambient warning.
func ambientHostPath(gvk schema.GroupVersionKind, hostIdx int) string {
	if gvk == kubernetes.DestinationRules {
		return "spec/host"
	}
	return fmt.Sprintf("spec/hosts[%d]", hostIdx)
}

// enrollmentNeedsWarning reports whether L7 policy attachment targets are missing waypoint enrollment.
// Service targetRefs take precedence: a Service with use-waypoint=none must warn even when the
// namespace is enrolled (selector/ns fallback alone would miss that opt-out).
func (c AmbientPolicyChecker) enrollmentNeedsWarning(
	targetRef *api_v1beta1.PolicyTargetReference,
	targetRefs []*api_v1beta1.PolicyTargetReference,
	matchLabels map[string]string,
	namespace string,
	ns *models.Namespace,
	nsStatus ambient.NamespaceAmbientStatus,
) bool {
	if checked, needsWarning := c.serviceTargetRefsNeedWarning(targetRef, targetRefs, namespace, ns); checked {
		return needsWarning
	}
	return c.selectorNeedsWarning(matchLabels, namespace, ns, nsStatus)
}

// serviceTargetRefsNeedWarning checks enrollment for Service targetRefs.
// Returns checked=false when there are no resolvable Service targetRefs (caller should fall back).
func (c AmbientPolicyChecker) serviceTargetRefsNeedWarning(
	targetRef *api_v1beta1.PolicyTargetReference,
	targetRefs []*api_v1beta1.PolicyTargetReference,
	namespace string,
	ns *models.Namespace,
) (checked bool, needsWarning bool) {
	refs := make([]*api_v1beta1.PolicyTargetReference, 0, len(targetRefs)+1)
	if targetRef != nil {
		refs = append(refs, targetRef)
	}
	refs = append(refs, targetRefs...)

	var nsLabels map[string]string
	if ns != nil {
		nsLabels = ns.Labels
	}

	resolvedAny := false
	for _, ref := range refs {
		if ref == nil || ref.Kind != "Service" || (ref.Group != "" && ref.Group != "core") {
			continue
		}
		svc := c.findService(namespace, ref.Name)
		if svc == nil {
			continue
		}
		resolvedAny = true
		if !ambient.IsEnrolledForWaypoint(svc.Labels, nsLabels) {
			return true, true
		}
	}
	if resolvedAny {
		return true, false
	}
	return false, false
}

func (c AmbientPolicyChecker) findService(namespace, name string) *core_v1.Service {
	for i := range c.Services {
		if c.Services[i].Namespace == namespace && c.Services[i].Name == name {
			return &c.Services[i]
		}
	}
	return nil
}

// selectorNeedsWarning returns true when L7 config targets workloads/namespace that are not enrolled.
// Namespace-wide (empty selector): warn if namespace is not enrolled.
// With selector: warn if any matched Ambient workload is not enrolled (workload label, else namespace).
// Workloads opted out of Ambient (istio.io/dataplane-mode=none) are ignored, consistent with KIA1317.
func (c AmbientPolicyChecker) selectorNeedsWarning(matchLabels map[string]string, namespace string, ns *models.Namespace, nsStatus ambient.NamespaceAmbientStatus) bool {
	var nsLabels map[string]string
	if ns != nil {
		nsLabels = ns.Labels
	}

	if len(matchLabels) == 0 {
		return ambient.NeedsWaypointWarning(nsStatus, true)
	}

	selector := labels.Set(matchLabels).AsSelector()
	workloads := c.WorkloadsPerNamespace[namespace]
	matchedAmbient := false
	matchedOptedOutOnly := false
	for _, wl := range workloads {
		if wl == nil || wl.IsWaypointWorkload() {
			continue
		}
		if !selector.Matches(labels.Set(wl.Labels)) {
			continue
		}
		if wl.Labels[config.IstioAmbientNamespaceLabel] == config.WaypointNone {
			matchedOptedOutOnly = true
			continue
		}
		matchedAmbient = true
		if !ambient.IsEnrolledForWaypoint(wl.Labels, nsLabels) {
			return true
		}
	}
	if matchedAmbient {
		return false
	}
	if matchedOptedOutOnly {
		// Selector only hits workloads opted out of Ambient — no waypoint enrollment warning.
		return false
	}
	return ambient.NeedsWaypointWarning(nsStatus, true)
}

func (c AmbientPolicyChecker) buildCheck(name, namespace string, gvk schema.GroupVersionKind, checkID, path string) models.IstioValidations {
	key, validation := EmptyValidValidation(name, namespace, gvk, c.Cluster)
	check := models.Build(checkID, path)
	validation.Checks = append(validation.Checks, &check)
	validation.Valid = false
	return models.IstioValidations{key: validation}
}
