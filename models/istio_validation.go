package models

import (
	"encoding/json"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/util"
)

const IgnoreValidationsAnnotation = "kiali.io/ignore-validations"

// IgnoreValidationsRule describes which validation checks to ignore for a single object.
// When IgnoreAll is true, all checks for the object are ignored.
// Otherwise, only the listed validation codes are ignored.
type IgnoreValidationsRule struct {
	Codes     []string
	IgnoreAll bool
}

// ObjectIgnoreValidations maps validation object keys to per-object ignore rules.
type ObjectIgnoreValidations map[IstioValidationKey]IgnoreValidationsRule

func ParseIgnoreValidationsAnnotation(annotations map[string]string) (IgnoreValidationsRule, bool) {
	value, ok := annotations[IgnoreValidationsAnnotation]
	if !ok {
		return IgnoreValidationsRule{}, false
	}

	value = strings.TrimSpace(value)
	if value == "" {
		return IgnoreValidationsRule{IgnoreAll: true}, true
	}

	codes := strings.Split(value, ",")
	for i, code := range codes {
		codes[i] = strings.TrimSpace(code)
	}

	return IgnoreValidationsRule{Codes: codes}, true
}

func (rules ObjectIgnoreValidations) Merge(other ObjectIgnoreValidations) {
	for key, rule := range other {
		rules[key] = rule
	}
}

// NamespaceValidations represents a set of IstioValidations grouped by namespace
type NamespaceValidations map[string]IstioValidations

// IstioValidationKey is the key value composed of an Istio ObjectType and Name.
// Its field order (ObjectGVK, Name, Namespace, Cluster) predates the project's
// alphabetical struct-field ordering rule and is a deliberate, accepted
// exception: literals across the checkers follow this order, and reordering
// the fields would churn every checker for no functional gain.
type IstioValidationKey struct {
	ObjectGVK schema.GroupVersionKind `json:"objectGVK"`
	Name      string                  `json:"name"`
	Namespace string                  `json:"namespace"`
	Cluster   string                  `json:"cluster"`
}

// IstioValidationSummary represents the number of errors/warnings of a set of Istio Validations.
type IstioValidationSummary struct {
	// Number of validations with error severity
	// required: true
	// example: 2
	Errors int `json:"errors"`
	// Number of Istio Objects analyzed
	// required: true
	// example: 6
	ObjectCount int `json:"objectCount"`
	// Number of validations with warning severity
	// required: true
	// example: 4
	Warnings int `json:"warnings"`
	// Namespace of the Istio Objects.
	// required: true
	// example: bookinfo
	Namespace string `json:"namespace"`
	// Cluster of the Istio Objects.
	// required: true
	// example: east
	Cluster string `json:"cluster"`
}

// ValidationSummaries holds a map of IstioValidationSummary per cluster and namespace
type ValidationSummaries map[string]map[string]*IstioValidationSummary

// IstioValidations represents a set of IstioValidation grouped by IstioValidationKey.
type IstioValidations map[IstioValidationKey]*IstioValidation

// IstioValidation represents a list of checks associated to an Istio object.
// swagger:model
type IstioValidation struct {
	// Name of the object itself
	// required: true
	// example: reviews
	Name string `json:"name"`

	// Namespace of the object
	// required: true
	// example: bookinfo
	Namespace string `json:"namespace"`

	// Cluster of the object
	// required: true
	// example: east
	Cluster string `json:"cluster"`

	// Type of the object
	// required: true
	// example: group=networking.istio.io, version=v1, kind=Gateway
	ObjectGVK schema.GroupVersionKind `json:"objectGVK"`

	// Represents validity of the object: in case of warning, validity remains as true
	// required: true
	// example: false
	Valid bool `json:"valid"`

	// Array of checks. It might be empty.
	Checks []*IstioCheck `json:"checks"`

	// Related objects (only validation errors)
	References []IstioValidationKey `json:"references"`
}

// IstioCheck represents an individual check.
// swagger:model
type IstioCheck struct {
	// The check code used to identify a check
	// required: true
	// example: KIA0001
	Code string `json:"code"`

	// Description of the check
	// required: true
	// example: Weight sum should be 100
	Message string `json:"message"`

	// Indicates the level of importance: error or warning
	// required: true
	// example: error
	Severity SeverityLevel `json:"severity"`

	// String that describes where in the yaml file is the check located
	// example: spec/http[0]/route
	Path string `json:"path"`
}

type SeverityLevel string

const (
	ErrorSeverity   SeverityLevel = "error"
	WarningSeverity SeverityLevel = "warning"
	Unknown         SeverityLevel = "unknown"
)

var checkDescriptors = map[string]IstioCheck{
	"authorizationpolicy.source.namespacenotfound": {
		Code:     "KIA0101",
		Message:  "Namespace not found for this rule",
		Severity: WarningSeverity,
	},
	"authorizationpolicy.source.principalnotfound": {
		Code:     "KIA0106",
		Message:  "Service Account not found for this principal",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.source.principalremote": {
		Code:     "KIA0107",
		Message:  "Service Account for this principal is on remote cluster",
		Severity: Unknown,
	},
	"authorizationpolicy.source.principalforeign": {
		Code:     "KIA0108",
		Message:  "Unable to verify principal, trust domain is not known to Kiali",
		Severity: WarningSeverity,
	},
	"authorizationpolicy.to.wrongmethod": {
		Code:     "KIA0102",
		Message:  "Only HTTP methods and Istio wildcards are allowed",
		Severity: WarningSeverity,
	},
	"authorizationpolicy.nodest.matchingregistry": {
		Code:     "KIA0104",
		Message:  "This host has no matching entry in the service registry",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.mtls.needstobeenabled": {
		Code:     "KIA0105",
		Message:  "This field requires mTLS to be enabled",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.ambient.l7nowaypoint": {
		Code:     "KIA0109",
		Message:  "L7 AuthorizationPolicy in Ambient namespace requires waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"authorizationpolicy.ambient.l7notargetrefs": {
		Code:     "KIA0110",
		Message:  "L7 AuthorizationPolicy in Ambient requires targetRefs to a Service or Gateway; selector policies are ignored by waypoints",
		Severity: WarningSeverity,
	},
	"authorizationpolicy.targetrefs.httproute.notfound": {
		Code:     "KIA0111",
		Message:  "The HTTPRoute referenced in targetRefs does not exist in this namespace",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.targetrefs.httproute.wrongnamespace": {
		Code:     "KIA0112",
		Message:  "The targetRef namespace must not be set; the AuthorizationPolicy must be in the same namespace as the HTTPRoute it targets",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.targetrefs.wrongaction": {
		Code:     "KIA0113",
		Message:  "Only ALLOW and DENY actions are supported when targeting an HTTPRoute",
		Severity: ErrorSeverity,
	},
	"authorizationpolicy.targetrefs.mixedkinds": {
		Code:     "KIA0114",
		Message:  "HTTPRoute targetRefs cannot be mixed with other target kinds in the same AuthorizationPolicy",
		Severity: WarningSeverity,
	},
	"destinationrules.multimatch": {
		Code:     "KIA0201",
		Message:  "More than one DestinationRules for the same host subset combination",
		Severity: WarningSeverity,
	},
	"destinationrules.nodest.matchingregistry": {
		Code:     "KIA0202",
		Message:  "This host has no matching entry in the service registry (service, workload or service entries)",
		Severity: ErrorSeverity,
	},
	"destinationrules.nodest.subsetlabels": {
		Code:     "KIA0203",
		Message:  "This subset's labels are not found in any matching host",
		Severity: ErrorSeverity,
	},
	"destinationrules.trafficpolicy.notlssettings": {
		Code:     "KIA0204",
		Message:  "mTLS settings of a non-local Destination Rule are overridden",
		Severity: WarningSeverity,
	},
	"destinationrules.mtls.meshpolicymissing": {
		Code:     "KIA0205",
		Message:  "PeerAuthentication enabling mTLS at mesh level is missing",
		Severity: ErrorSeverity,
	},
	"destinationrules.mtls.nspolicymissing": {
		Code:     "KIA0206",
		Message:  "PeerAuthentication enabling namespace-wide mTLS is missing",
		Severity: ErrorSeverity,
	},
	"destinationrules.mtls.policymtlsenabled": {
		Code:     "KIA0207",
		Message:  "PeerAuthentication with TLS strict mode found, it should be permissive",
		Severity: ErrorSeverity,
	},
	"destinationrules.mtls.meshpolicymtlsenabled": {
		Code:     "KIA0208",
		Message:  "PeerAuthentication enabling mTLS found, permissive mode needed",
		Severity: ErrorSeverity,
	},
	"destinationrules.nodest.subsetnolabels": {
		Code:     "KIA0209",
		Message:  "This subset has not labels",
		Severity: WarningSeverity,
	},
	"destinationrule.ambient.l7nowaypoint": {
		Code:     "KIA0210",
		Message:  "L7 DestinationRule features in Ambient namespace require waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"destinationrule.ambient.servicenotcaptured": {
		Code:     "KIA0211",
		Message:  "L7 DestinationRule targets a service not enrolled to use a waypoint (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"destinationrule.ambient.notinservicenamespace": {
		Code:     "KIA0212",
		Message:  "L7 DestinationRule should be in the same namespace as the Ambient destination service to take effect",
		Severity: WarningSeverity,
	},
	"gateways.multimatch": {
		Code:     "KIA0301",
		Message:  "More than one Gateway for the same host port combination",
		Severity: WarningSeverity,
	},
	"gateways.selector": {
		Code:     "KIA0302",
		Message:  "No matching workload found for gateway selector in this namespace",
		Severity: WarningSeverity,
	},
	"generic.exportto.namespacenotfound": {
		Code:     "KIA0005",
		Message:  "No matching namespace found or namespace is not accessible",
		Severity: ErrorSeverity,
	},
	"generic.multimatch.selectorless": {
		Code:     "KIA0002",
		Message:  "More than one selector-less object in the same namespace",
		Severity: ErrorSeverity,
	},
	"generic.multimatch.selector": {
		Code:     "KIA0003",
		Message:  "More than one object applied to the same workload",
		Severity: ErrorSeverity,
	},
	"generic.selector.workloadnotfound": {
		Code:     "KIA0004",
		Message:  "No matching workload found for the selector in this namespace",
		Severity: WarningSeverity,
	},
	"k8sgateways.gatewayclassnotfound": {
		Code:     "KIA1504",
		Message:  "Gateway API Class not found in Kiali configuration",
		Severity: ErrorSeverity,
	},
	"k8sgateways.multimatch.listener": {
		Code:     "KIA1501",
		Message:  "More than one K8s Gateway for the same host port combination",
		Severity: WarningSeverity,
	},
	"k8sgateways.multimatch.ip": {
		Code:     "KIA1502",
		Message:  "More than one K8s Gateway for the same address and type combination",
		Severity: WarningSeverity,
	},
	"k8sgateways.unique.listener": {
		Code:     "KIA1503",
		Message:  "Each listener must have a unique combination of Hostname, Port, and Protocol",
		Severity: ErrorSeverity,
	},
	"k8sreferencegrants.from.namespacenotfound": {
		Code:     "KIA1601",
		Message:  "Namespace is not found or is not accessible",
		Severity: ErrorSeverity,
	},
	"k8sroutes.nohost.namenotfound": {
		Code:     "KIA1402",
		Message:  "Reference doesn't have a valid service (Service name not found)",
		Severity: ErrorSeverity,
	},
	"k8sroutes.nok8sgateway": {
		Code:     "KIA1401",
		Message:  "Route is pointing to a non-existent or inaccessible K8s gateway",
		Severity: ErrorSeverity,
	},
	"peerauthentication.mtls.destinationrulemissing": {
		Code:     "KIA0401",
		Message:  "Mesh-wide Destination Rule enabling mTLS is missing",
		Severity: ErrorSeverity,
	},
	"peerauthentications.mtls.destinationrulemissing": {
		Code:     "KIA0501",
		Message:  "Destination Rule enabling namespace-wide mTLS is missing",
		Severity: ErrorSeverity,
	},
	"peerauthentications.mtls.disabledestinationrulemissing": {
		Code:     "KIA0505",
		Message:  "Destination Rule disabling namespace-wide mTLS is missing",
		Severity: ErrorSeverity,
	},
	"peerauthentications.mtls.disablemeshdestinationrulemissing": {
		Code:     "KIA0506",
		Message:  "Destination Rule disabling mesh-wide mTLS is missing",
		Severity: ErrorSeverity,
	},
	"port.appprotocol.mismatch": {
		Code:     "KIA0602",
		Message:  "Port appProtocol must follow <protocol> form",
		Severity: ErrorSeverity,
	},
	"port.name.mismatch": {
		Code:     "KIA0601",
		Message:  "Port name must follow <protocol>[-suffix] form",
		Severity: ErrorSeverity,
	},
	"service.deployment.port.mismatch": {
		Code:     "KIA0701",
		Message:  "Deployment exposing same port as Service not found",
		Severity: WarningSeverity,
	},
	"serviceentries.catchall.address": {
		Code:     "KIA1213",
		Message:  "This address is a catch-all or overly broad CIDR; combined with resolution NONE and mesh-wide exportTo it can open mesh-wide passthrough traffic and bypass REGISTRY_ONLY outbound policy. Use a narrower CIDR and restrict visibility with exportTo: [\".\"]",
		Severity: WarningSeverity,
	},
	"serviceentries.multimatch": {
		Code:     "KIA1211",
		Message:  "More than one ServiceEntry for the same host and port",
		Severity: WarningSeverity,
	},
	"serviceentries.port.protocol.conflict": {
		Code:     "KIA1212",
		Message:  "ServiceEntries have conflicting protocols for the same host and port",
		Severity: WarningSeverity,
	},
	"sidecar.egress.servicenotfound": {
		Code:     "KIA1004",
		Message:  "This host has no matching entry in the service registry",
		Severity: WarningSeverity,
	},
	"sidecar.global.selector": {
		Code:     "KIA1006",
		Message:  "Global default sidecar should not have workloadSelector",
		Severity: WarningSeverity,
	},
	"sidecar.outboundtrafficpolicy.mode.ambiguous": {
		Code:     "KIA1007",
		Message:  "OutboundTrafficPolicy with empty mode value is ambiguous due to an Istio limitation. This may indicate ALLOW_ANY or REGISTRY_ONLY. Inspect the value using other means.",
		Severity: Unknown,
	},
	"virtualservices.gateway.oldnomenclature": {
		Code:     "KIA1108",
		Message:  "Preferred nomenclature: <gateway namespace>/<gateway name>",
		Severity: Unknown,
	},
	"virtualservices.nohost.hostnotfound": {
		Code:     "KIA1101",
		Message:  "DestinationWeight on route doesn't have a valid service (host not found)",
		Severity: ErrorSeverity,
	},
	"virtualservices.nogateway": {
		Code:     "KIA1102",
		Message:  "VirtualService is pointing to a non-existent gateway",
		Severity: ErrorSeverity,
	},
	"virtualservices.route.singleweight": {
		Code:     "KIA1104",
		Message:  "The weight is assumed to be 100 because there is only one route destination",
		Severity: WarningSeverity,
	},
	"virtualservices.route.repeatedsubset": {
		Code:     "KIA1105",
		Message:  "This host subset combination is already referenced in another route destination",
		Severity: WarningSeverity,
	},
	"virtualservices.singlehost": {
		Code:     "KIA1106",
		Message:  "More than one Virtual Service for same host",
		Severity: WarningSeverity,
	},
	"virtualservices.subsetpresent.subsetnotfound": {
		Code:     "KIA1107",
		Message:  "Subset not found",
		Severity: WarningSeverity,
	},
	"virtualservice.ambient.l7nowaypoint": {
		Code:     "KIA1109",
		Message:  "L7 VirtualService for mesh traffic in Ambient namespace requires waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"virtualservice.ambient.servicenotcaptured": {
		Code:     "KIA1113",
		Message:  "L7 VirtualService targets a service not enrolled to use a waypoint (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"virtualservice.ambient.notinservicenamespace": {
		Code:     "KIA1114",
		Message:  "L7 VirtualService should be in the same namespace as the Ambient destination service to take effect",
		Severity: WarningSeverity,
	},
	"requestauthentication.ambient.l7nowaypoint": {
		Code:     "KIA1110",
		Message:  "RequestAuthentication in Ambient namespace requires waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"requestauthentication.ambient.l7notargetrefs": {
		Code:     "KIA1115",
		Message:  "RequestAuthentication in Ambient requires targetRefs to a Service or Gateway; selector policies are ignored by waypoints",
		Severity: WarningSeverity,
	},
	"requestauthentication.jwt.presence.optional": {
		Code:     "KIA1118",
		Message:  "An AuthorizationPolicy in this namespace relies on JWT identity/claims, but this jwtRule is OPTIONAL: with multiple jwtRules, requests missing this token are still accepted and lack its claims. Set presence: REQUIRED when the token must always be present",
		Severity: WarningSeverity,
	},
	"wasmplugin.ambient.l7nowaypoint": {
		Code:     "KIA1111",
		Message:  "WasmPlugin in Ambient namespace requires waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"wasmplugin.ambient.l7notargetrefs": {
		Code:     "KIA1116",
		Message:  "WasmPlugin in Ambient requires targetRefs to a Service or Gateway; selector policies are ignored by waypoints",
		Severity: WarningSeverity,
	},
	"telemetry.ambient.l7nowaypoint": {
		Code:     "KIA1112",
		Message:  "L7 Telemetry in Ambient namespace requires waypoint enrollment (istio.io/use-waypoint)",
		Severity: WarningSeverity,
	},
	"telemetry.ambient.l7notargetrefs": {
		Code:     "KIA1117",
		Message:  "L7 Telemetry in Ambient requires targetRefs to a Service or Gateway; selector policies are ignored by waypoints",
		Severity: WarningSeverity,
	},
	"workload.ambient.sidecarandlabel": {
		Code:     "KIA1311",
		Message:  "This workload has both sidecar and Ambient label",
		Severity: ErrorSeverity,
	},
	"workload.ambient.waypointandnotambient": {
		Code:     "KIA1312",
		Message:  "This workload has waypoint labels but is not in Ambient",
		Severity: WarningSeverity,
	},
	"workload.ambient.waypointnotfound": {
		Code:     "KIA1313",
		Message:  "This workload has annotated waypoint but it does not exist or is misconfigured",
		Severity: ErrorSeverity,
	},
	"workload.ambient.podsidecarlabelandambientredirection": {
		Code:     "KIA1314",
		Message:  "This workload has a sidecar label and ambient redirection",
		Severity: ErrorSeverity,
	},
	"workload.ambient.podsidecarinjectandambientlabel": {
		Code:     "KIA1315",
		Message:  "This workload has a pod with both a sidecar container and ambient labels",
		Severity: ErrorSeverity,
	},
	"workload.ambient.sidecarinambientnamespace": {
		Code:     "KIA1316",
		Message:  "This workload has a sidecar but is in an Ambient-enabled namespace",
		Severity: WarningSeverity,
	},
	"workload.ambient.authpolicybutnowaypoint": {
		Code:     "KIA1317",
		Message:  "This workload has L7 Authorization Policies but no Waypoint",
		Severity: WarningSeverity,
	},
	"workload.authorizationpolicy.needstobecovered": {
		Code:     "KIA1301",
		Message:  "This workload is not covered by any authorization policy",
		Severity: WarningSeverity,
	},
	"workloadgroup.labels.duplicate": {
		Code:     "KIA1702",
		Message:  "More than one Workload Group with duplicate labels found in the same namespace",
		Severity: WarningSeverity,
	},
	"workloadgroup.template.serviceaccount.notfound": {
		Code:     "KIA1701",
		Message:  "Service Account not found in this namespace",
		Severity: WarningSeverity,
	},
}

func Build(checkId string, path string) IstioCheck {
	check := checkDescriptors[checkId]
	check.Path = path
	return check
}

func BuildKey(objectGVK schema.GroupVersionKind, name, namespace, cluster string) IstioValidationKey {
	return IstioValidationKey{Cluster: cluster, ObjectGVK: objectGVK, Namespace: namespace, Name: name}
}

func CheckMessage(checkId string) string {
	if val, ok := checkDescriptors[checkId]; ok {
		return val.GetFullMessage()
	} else {
		return "ISTIO CHECK ID DOES NOT EXIST:" + checkId
	}
}

func (ic IstioCheck) GetFullMessage() string {
	return ic.Code + " " + ic.Message
}

func (iv IstioValidations) FilterBySingleType(objectGVK schema.GroupVersionKind, name string) IstioValidations {
	fiv := IstioValidations{}
	for k, v := range iv {
		// We don't want to filter other types
		if k.ObjectGVK != objectGVK {
			fiv[k] = v
		} else {
			// But for this exact type we're strict
			if k.Name == name {
				fiv[k] = v
			}
		}
	}

	return fiv
}

func (iv IstioValidations) FilterByKey(objectGVK schema.GroupVersionKind, name string) IstioValidations {
	fiv := IstioValidations{}
	for k, v := range iv {
		if k.Name == name && k.ObjectGVK == objectGVK {
			fiv[k] = v
		}
	}

	return fiv
}

func (iv IstioValidations) FilterByCluster(cluster string) IstioValidations {
	fiv := IstioValidations{}
	for k, v := range iv {
		if v.Cluster == cluster {
			fiv[k] = v
		}
	}

	return fiv
}

// FilterByTypes takes an input as ObjectTypes, transforms to singular types and filters the validations
func (iv IstioValidations) FilterByTypes(objectTypes []string) IstioValidations {
	types := make(map[string]bool, len(objectTypes))
	for _, objectType := range objectTypes {
		types[objectType] = true
	}
	fiv := IstioValidations{}
	for k, v := range iv {
		if _, found := types[k.ObjectGVK.String()]; found {
			fiv[k] = v
		}
	}

	return fiv
}

func (iv IstioValidations) MergeValidations(validations IstioValidations) IstioValidations {
	for key, validation := range validations {
		v, ok := iv[key]
		if !ok {
			iv[key] = validation
		} else {
		AddUnique:
			for _, toAdd := range validation.Checks {
				for _, existing := range v.Checks {
					if toAdd.Path == existing.Path &&
						toAdd.Severity == existing.Severity &&
						toAdd.Message == existing.Message {
						continue AddUnique
					}
				}
				v.Checks = append(v.Checks, toAdd)
			}
			v.Valid = v.Valid && validation.Valid
		AddUniqueReference:
			for _, toAdd := range validation.References {
				for _, existing := range v.References {
					if toAdd == existing {
						continue AddUniqueReference
					}
				}
				v.References = append(v.References, toAdd)
			}
		}
	}
	return iv
}

func (iv IstioValidations) MergeReferences(validations IstioValidations) IstioValidations {
	for _, currentValidations := range iv {
		if currentValidations.References == nil {
			currentValidations.References = make([]IstioValidationKey, 0, len(validations))
		}
		for k := range validations {
			currentValidations.References = append(currentValidations.References, k)
		}
	}

	return iv
}

func (iv IstioValidations) SummarizeValidation(ns string, cluster string) *IstioValidationSummary {
	ivs := IstioValidationSummary{
		Namespace: ns,
		Cluster:   cluster,
	}
	for k, v := range iv {
		// Only count Istio / Gateway API config objects. Service, workload, and app
		// validations use an empty Group and must not inflate the Istio Config summary
		// shown on Namespace Details (see https://github.com/kiali/kiali/issues/10473).
		if k.Namespace == ns && k.Cluster == cluster && k.ObjectGVK.Group != "" {
			ivs.mergeSummaries(v.Checks)
		}
	}
	return &ivs
}

func (summary *IstioValidationSummary) mergeSummaries(cs []*IstioCheck) {
	for _, c := range cs {
		switch c.Severity {
		case ErrorSeverity:
			summary.Errors += 1
		case WarningSeverity:
			summary.Warnings += 1
		}
	}
	summary.ObjectCount += 1
}

// MarshalJSON implements the json.Marshaler interface.
func (iv IstioValidations) MarshalJSON() ([]byte, error) {
	out := make(map[string]map[string]*IstioValidation)
	for k, v := range iv {
		key := k.ObjectGVK.String()
		if k.ObjectGVK.Group == "" {
			// wor workloads, apps and services
			key = k.ObjectGVK.Kind
		}
		_, ok := out[key]
		if !ok {
			out[key] = make(map[string]*IstioValidation)
		}
		out[key][util.BuildNameNSKey(k.Name, k.Namespace)] = v
	}
	return json.Marshal(out)
}

func (iv *IstioValidations) UnmarshalJSON(data []byte) error {
	temp := make(map[string]map[string]*IstioValidation)

	if err := json.Unmarshal(data, &temp); err != nil {
		return err
	}

	*iv = make(IstioValidations)
	for gvkString, innerMap := range temp {
		// Parse the GVK string back into a schema.GroupVersionKind
		gvk, err := util.StringToGVK(gvkString)
		if err != nil {
			return err
		}

		for nameNs, validation := range innerMap {
			// Split the Name.Namespace key into its components
			name, namespace := util.ParseNameNSKey(nameNs)

			validationKey := IstioValidationKey{
				ObjectGVK: gvk,
				Name:      name,
				Namespace: namespace,
				Cluster:   "", // @TODO multicluster validations
			}

			(*iv)[validationKey] = validation
		}
	}

	return nil
}

func (iv *IstioValidations) StripIgnoredChecks(conf *config.Config, perObjectIgnores ObjectIgnoreValidations) {
	// strip away codes that are to be ignored
	codesToIgnore := conf.KialiFeatureFlags.Validations.Ignore
	if len(codesToIgnore) == 0 && len(perObjectIgnores) == 0 {
		return
	}

	for curValidationKey, curValidation := range *iv {
		perObjectRule, hasPerObjectRule := perObjectIgnores[curValidationKey]
		idx := 0
		// loop over each IstioCheck in the current Validation and only keep it if it is not ignored
		for _, curCheck := range curValidation.Checks {
			if shouldIgnoreCheck(curCheck.Code, codesToIgnore, hasPerObjectRule, perObjectRule) {
				log.Tracef("Ignoring validation failure [%+v] for object [%s:%s] in namespace [%s]", curCheck, curValidationKey.ObjectGVK.String(), curValidationKey.Name, curValidationKey.Namespace)
				continue
			}
			curValidation.Checks[idx] = curCheck
			idx++
		}
		// Prevent memory leak - nil out ignored checks
		for extraIdx := idx; extraIdx < len(curValidation.Checks); extraIdx++ {
			curValidation.Checks[extraIdx] = nil
		}
		curValidation.Checks = curValidation.Checks[:idx]
	}
}

func shouldIgnoreCheck(code string, globalIgnores []string, hasPerObjectRule bool, perObjectRule IgnoreValidationsRule) bool {
	for _, ignoredCode := range globalIgnores {
		if ignoredCode == code {
			return true
		}
	}

	if !hasPerObjectRule {
		return false
	}

	if perObjectRule.IgnoreAll {
		return true
	}

	for _, ignoredCode := range perObjectRule.Codes {
		if ignoredCode == code {
			return true
		}
	}

	return false
}
