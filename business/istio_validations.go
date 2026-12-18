package business

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	istiov1alpha1 "istio.io/api/mesh/v1alpha1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	apps_v1 "k8s.io/api/apps/v1"
	core_v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kiali/kiali/business/checkers"
	"github.com/kiali/kiali/business/checkers/common"
	"github.com/kiali/kiali/business/references"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/observability"
	"github.com/kiali/kiali/prometheus/internalmetrics"
	"github.com/kiali/kiali/util/sliceutil"
)

func NewValidationsService(
	conf *config.Config,
	istioConfig *IstioConfigService,
	kialiCache cache.KialiCache,
	meshService *MeshService,
	namespaceService *NamespaceService,
	service *SvcService,
	userClients map[string]kubernetes.UserClientInterface,
	workloadService *WorkloadService,
) IstioValidationsService {
	return IstioValidationsService{
		conf:        conf,
		istioConfig: istioConfig,
		kialiCache:  kialiCache,
		mesh:        meshService,
		namespace:   namespaceService,
		service:     service,
		userClients: userClients,
		workload:    workloadService,
	}
}

type IstioValidationsService struct {
	conf        *config.Config
	istioConfig *IstioConfigService
	kialiCache  cache.KialiCache
	mesh        *MeshService
	namespace   *NamespaceService
	service     *SvcService
	userClients map[string]kubernetes.UserClientInterface
	workload    *WorkloadService
}

type ReferenceChecker interface {
	References() models.IstioReferencesMap
}

func (in *IstioValidationsService) GetValidations(ctx context.Context, cluster string) (models.IstioValidations, error) {
	// A cluster the requesting user has no client for (no session on it, in
	// non-impersonation mode) has nothing to validate for them: return the
	// empty set rather than an error, matching the cluster-scoped istio
	// config list this is attached to (the sibling /api/istio/validations
	// route already degrades to an empty summary for the same condition).
	// Namespace-scoped reads keep failing closed with 403 via
	// accessibleNamespaceSet.
	if in.userClients[cluster] == nil {
		return models.IstioValidations{}, nil
	}

	// The validations cache is populated by the Kiali ServiceAccount, so the
	// Kubernetes API cannot enforce the user's RBAC here: filter the
	// validations (and their references) to the namespaces in the user's
	// accessible set for the cluster, and drop the entries of config types
	// the user cannot list — the same per-type filter the config list API
	// applies, so the summaries derived from these entries (e.g. the Istio
	// Config object count) match what the list shows. Fail closed when the
	// set cannot be computed.
	accessible, err := in.accessibleNamespaceSet(ctx, cluster)
	if err != nil {
		return nil, err
	}

	validations := models.IstioValidations(in.kialiCache.Validations().Items()).FilterByCluster(cluster)
	pending := make(map[listVerdictKey]struct{})
	for key := range validations {
		if _, ok := accessible[key.Namespace]; !ok {
			continue
		}
		if key.ObjectGVK.Group != "" {
			pending[listVerdictKey{gvk: key.ObjectGVK, namespace: key.Namespace}] = struct{}{}
		}
	}
	verdicts := resolveListVerdicts(ctx, in.kialiCache, in.userClients, cluster, pending)

	filtered := models.IstioValidations{}
	for key, validation := range validations {
		// Filter on the KEY's namespace, not the value's: several checkers
		// (e.g. the gateway multimatch checkers) build the IstioValidation
		// value without setting its Namespace field, and only the key carries
		// it reliably. GetValidationsForNamespace matches on the key too.
		if _, ok := accessible[key.Namespace]; !ok {
			continue
		}
		if !validationTypeAccessible(key, verdicts) {
			continue
		}
		filtered[key] = pruneInaccessibleReferences(validation, accessible)
	}
	return filtered, nil
}

// validationTypeAccessible reports whether the per-type list RBAC filter
// permits returning the entry. Pseudo-types (service, workload, app) carry an
// empty Group and never appear in the Istio config list, so the filter does
// not apply to them — the same distinction SummarizeValidation makes when
// counting objects (#10473). Config-group entries always have a resolved
// verdict: every (namespace, GVK) pair reachable here was added to the
// pending set passed to resolveListVerdicts.
func validationTypeAccessible(key models.IstioValidationKey, verdicts map[listVerdictKey]bool) bool {
	if key.ObjectGVK.Group == "" {
		return true
	}
	return verdicts[listVerdictKey{gvk: key.ObjectGVK, namespace: key.Namespace}]
}

// accessibleNamespaceSet resolves the user's accessible namespaces for the
// cluster into a lookup set used to authorization-filter SA-backed
// validations. Fails closed when the set cannot be computed. The per-cluster
// path is used rather than the GetNamespaces union: the namespace gates in
// the callers resolve and cache exactly this token+cluster entry, so this is
// a cache hit in any topology (the union could also warm unrelated clusters'
// entries on a cold token cache, only to filter them away), and a cluster
// with no user client surfaces as an AccessibleNamespaceError (403, "no
// client means denied") rather than an empty set.
func (in *IstioValidationsService) accessibleNamespaceSet(ctx context.Context, cluster string) (map[string]struct{}, error) {
	accessibleNamespaces, err := in.namespace.GetClusterNamespacesForCluster(ctx, cluster)
	if err != nil {
		return nil, err
	}
	accessible := make(map[string]struct{}, len(accessibleNamespaces))
	for _, ns := range accessibleNamespaces {
		if !in.kialiCache.IsNamespaceRevoked(cluster, ns.Name) {
			accessible[ns.Name] = struct{}{}
		}
	}
	return accessible, nil
}

// pruneInaccessibleReferences returns a copy of the validation with
// references that point into namespaces outside the accessible set removed,
// so object names in denied namespaces are not disclosed through references.
// The map values are pointers into the shared SA-populated cache and must not
// be mutated, hence the copy.
func pruneInaccessibleReferences(validation *models.IstioValidation, accessible map[string]struct{}) *models.IstioValidation {
	filteredValidation := *validation
	filteredValidation.References = accessibleReferences(validation.References, accessible)
	return &filteredValidation
}

// referenceAccessible reports whether a reference may be returned to the
// user: references to non-namespaced objects (e.g. the reserved "mesh"
// gateway, Namespace == "") disclose no namespace and are kept, while
// namespaced references must point into the user's accessible set. Both
// pruning helpers go through it so they cannot drift.
func referenceAccessible(namespace string, accessible map[string]struct{}) bool {
	if namespace == "" {
		return true
	}
	_, ok := accessible[namespace]
	return ok
}

// accessibleReferences returns only the references that may be shown to the
// user (see referenceAccessible). A nil input stays nil so the pruning does
// not change the response shape of entries without references.
func accessibleReferences(references []models.IstioValidationKey, accessible map[string]struct{}) []models.IstioValidationKey {
	if references == nil {
		return nil
	}
	filteredReferences := make([]models.IstioValidationKey, 0, len(references))
	for _, ref := range references {
		if referenceAccessible(ref.Namespace, accessible) {
			filteredReferences = append(filteredReferences, ref)
		}
	}
	return filteredReferences
}

// pruneInaccessibleObjectReferences returns a copy of the on-demand
// validation references with entries the user may not see removed, so
// object, service and workload names in denied namespaces are not disclosed
// through the references map. Non-namespaced references are kept (see
// referenceAccessible). Copy before pruning: the values may be shared with
// other callers.
func pruneInaccessibleObjectReferences(references *models.IstioReferences, accessible map[string]struct{}) *models.IstioReferences {
	if references == nil {
		return nil
	}
	filtered := models.IstioReferences{
		ObjectReferences:   make([]models.IstioReference, 0, len(references.ObjectReferences)),
		ServiceReferences:  make([]models.ServiceReference, 0, len(references.ServiceReferences)),
		WorkloadReferences: make([]models.WorkloadReference, 0, len(references.WorkloadReferences)),
	}
	for _, ref := range references.ObjectReferences {
		if referenceAccessible(ref.Namespace, accessible) {
			filtered.ObjectReferences = append(filtered.ObjectReferences, ref)
		}
	}
	for _, ref := range references.ServiceReferences {
		if referenceAccessible(ref.Namespace, accessible) {
			filtered.ServiceReferences = append(filtered.ServiceReferences, ref)
		}
	}
	for _, ref := range references.WorkloadReferences {
		if referenceAccessible(ref.Namespace, accessible) {
			filtered.WorkloadReferences = append(filtered.WorkloadReferences, ref)
		}
	}
	return &filtered
}

func (in *IstioValidationsService) GetValidationsForNamespace(ctx context.Context, cluster, namespace string) (models.IstioValidations, error) {
	// Check if user has access to the namespace (RBAC) in cache scenarios and/or
	// if namespace is accessible from Kiali (Deployment.AccessibleNamespaces)
	if _, err := in.namespace.GetClusterNamespace(ctx, namespace, cluster); err != nil {
		return nil, err
	}

	// The validations cache is populated by the Kiali ServiceAccount, so the
	// Kubernetes API cannot enforce the user's RBAC on the returned entries
	// or their references: prune references into namespaces outside the
	// user's accessible set and drop entries of config types the user cannot
	// list, the same way the cluster-wide GetValidations does. Fail closed
	// when the set cannot be computed.
	accessible, err := in.accessibleNamespaceSet(ctx, cluster)
	if err != nil {
		return nil, err
	}

	matches := models.IstioValidations{}
	pending := make(map[listVerdictKey]struct{})
	for validationKey, validation := range in.kialiCache.Validations().Items() {
		if validationKey.Namespace != namespace || validationKey.Cluster != cluster {
			continue
		}
		matches[validationKey] = validation
		if validationKey.ObjectGVK.Group != "" {
			pending[listVerdictKey{gvk: validationKey.ObjectGVK, namespace: namespace}] = struct{}{}
		}
	}
	verdicts := resolveListVerdicts(ctx, in.kialiCache, in.userClients, cluster, pending)

	namespaceValidations := models.IstioValidations{}
	for validationKey, validation := range matches {
		if !validationTypeAccessible(validationKey, verdicts) {
			continue
		}
		namespaceValidations[validationKey] = pruneInaccessibleReferences(validation, accessible)
	}
	return namespaceValidations, nil
}

func (in *IstioValidationsService) GetValidationsForService(ctx context.Context, cluster, namespace, service string) (models.IstioValidations, error) {
	// Check if user has access to the namespace (RBAC) in cache scenarios and/or
	// if namespace is accessible from Kiali (Deployment.AccessibleNamespaces)
	if _, err := in.namespace.GetClusterNamespace(ctx, namespace, cluster); err != nil {
		return nil, err
	}

	// Ensure the service exists
	_, err := in.service.GetService(ctx, cluster, namespace, service)
	if err != nil {
		return nil, fmt.Errorf("service [namespace: %s] [name: %s] doesn't exist for Validations", namespace, service)
	}

	return in.prunedValidationsFor(ctx, cluster, schema.GroupVersionKind{Group: "", Version: "", Kind: "service"}, service)
}

func (in *IstioValidationsService) GetValidationsForWorkload(ctx context.Context, cluster, namespace, workload string) (models.IstioValidations, error) {
	if namespace == "" {
		return nil, fmt.Errorf("namespace param should be set for Validations in cluster [%s]", cluster)
	}
	// Check if user has access to the namespace (RBAC) in cache scenarios and/or
	// if namespace is accessible from Kiali (Deployment.AccessibleNamespaces)
	if _, err := in.namespace.GetClusterNamespace(ctx, namespace, cluster); err != nil {
		return nil, err
	}

	return in.prunedValidationsFor(ctx, cluster, schema.GroupVersionKind{Group: "", Version: "", Kind: "workload"}, workload)
}

// prunedValidationsFor returns the cached validations of the single object
// identified by objectGVK and name, with entries in namespaces outside the
// user's accessible set removed and the remaining entries' references pruned
// (see pruneInaccessibleReferences). FilterBySingleType keeps every entry of
// every other resource type, so the accessible-set filter on the entry keys
// is what prevents denied-namespace entries from being returned — the same
// filter the cluster-wide GetValidations applies. Fail closed when the set
// cannot be computed.
func (in *IstioValidationsService) prunedValidationsFor(ctx context.Context, cluster string, objectGVK schema.GroupVersionKind, name string) (models.IstioValidations, error) {
	accessible, err := in.accessibleNamespaceSet(ctx, cluster)
	if err != nil {
		return nil, err
	}

	filtered := models.IstioValidations(in.kialiCache.Validations().Items()).FilterByCluster(cluster).FilterBySingleType(objectGVK, name)
	pruned := models.IstioValidations{}
	for key, validation := range filtered {
		if _, ok := accessible[key.Namespace]; !ok {
			continue
		}
		pruned[key] = pruneInaccessibleReferences(validation, accessible)
	}
	return pruned, nil
}

type validationNamespaceInfo struct {
	istioConfig *models.IstioConfigList //
	mtlsDetails *kubernetes.MTLSDetails // mtls info for the namespace
	namespace   *models.Namespace       // the [cluster] namespace being validated
	rbacDetails *kubernetes.RBACDetails //
}

type validationClusterInfo struct {
	cluster                string                        // the cluster being validated
	deployments            []apps_v1.Deployment          // K8s deployments for the cluster (all namespaces)
	identityDomain         string                        // resolved Istio identity domain for this cluster's control plane
	istioConfig            *models.IstioConfigList       // config for the cluster (all namespaces)
	kubeServiceHosts       kubernetes.KubeServiceHosts   // pre-built host lookup from K8s services
	namespaceMeshConfigs   map[string]*models.MeshConfig // requesting namespace => effective mesh snapshot
	rootNamespaces         map[string]string             // namespace => rootNamespace, pre-computed from ControlPlaneForNamespace
	serviceEntryVisibility *serviceEntryVisibilityCache  // derived state for this validation pass
	services               []core_v1.Service             // K8s services for the cluster (all namespaces)
}

// changeMap key values are determined by the validation logic, and typically identifies a config object,
// or set of confg objects. The value is typically resourceVersion, or some equivalent.
type ValidationChangeMap map[string]string

func (in ValidationChangeMap) update(key, value string, report bool) bool {
	prev, exists := in[key]

	if !exists {
		if report {
			log.Tracef("validations: new config detected: %s", key)
		}
		in[key] = value
		return true
	}

	if prev != value {
		if report {
			log.Tracef("validations: config change detected: %s", key)
		}
		in[key] = value
		return true
	}

	return false
}

// validationInfo holds information gathered during a single validation reconciliation. It is used to hold information that
// may otherwise need to be recalculated.
type validationInfo struct {
	// cross-cluster information
	clusters          []string                               // all clusters being validated
	conf              *config.Config                         // kiali config
	knownTrustDomains []string                               // all trust domains + aliases across clusters
	mesh              *models.Mesh                           // control plane info
	nsMap             map[string][]models.Namespace          // cluster => namespaces
	saMap             map[string][]string                    // cluster => serviceAccounts
	wlMap             map[string]map[string]models.Workloads // cluster => namespace => Workloads, all workloads

	// clusterInfo is reset for each cluster being validated
	clusterInfo *validationClusterInfo

	// nsInfo is reset for each namespace being validated (for the cluster being validated)
	nsInfo *validationNamespaceInfo

	// changeMap is used to store config ResourceVersion, or an equivalent. When supplied to
	// NewValidationInfo() it sets changeDetection enabled.  It is expected to persist through
	// multiple validation runs, and it is used to check for changes and eliminate checker runs
	// when nothing significant has changed. If not supplied then no change detection is performed.
	changeMap ValidationChangeMap

	// hasBaseChange indicates whether a change is detected in the base data, likely meaning that
	// we need a full validation pass, on each cluster
	hasBaseChange bool

	// reportChange is an internal flag for debugging, that logs keys that have a value change
	reportChange bool
}

// NewValidationInfo returns an initialized validationInfo structure. This is not a "free" call, the initial structure is
// populated with cross-cluster information to be used during the validation. This structure should then be used throughout
// a validation pass to hold "computed" information, and avoid performing the same work multiple times, when evaluating
// different clusters, or different namespaces for a cluster. Initially unused structures/maps will be set to nil, and
// arrays will be initialized to empty.
func (in *IstioValidationsService) NewValidationInfo(ctx context.Context, clusters []string, changeMap ValidationChangeMap) (*validationInfo, error) {
	return in.newValidationInfo(ctx, clusters, changeMap, false)
}

// newValidationInfoSA builds the validationInfo with the Kiali
// ServiceAccount's namespace visibility instead of the requesting user's.
// It backs the on-demand single-object validation: that result is written
// into the shared validation cache, which is otherwise populated by the
// background reconciler running with SA visibility, so computing it with
// the requesting user's visibility would both miss cross-namespace checks
// that fire for every other user (a warning visible in the list view would
// vanish in the details view) and overwrite SA-computed cache entries with
// user-scoped ones.
func (in *IstioValidationsService) newValidationInfoSA(ctx context.Context, clusters []string, changeMap ValidationChangeMap) (*validationInfo, error) {
	return in.newValidationInfo(ctx, clusters, changeMap, true)
}

func (in *IstioValidationsService) newValidationInfo(ctx context.Context, clusters []string, changeMap ValidationChangeMap, saVisibility bool) (*validationInfo, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "newValidationInfo",
		observability.Attribute("package", "business"),
	)
	defer end()

	vInfo := validationInfo{
		changeMap: changeMap,
		clusters:  clusters,
		conf:      in.conf,
		nsMap:     map[string][]models.Namespace{},
		saMap:     map[string][]string{},
		wlMap:     map[string]map[string]models.Workloads{},
	}
	mesh, err := in.mesh.discovery.Mesh(ctx)
	if err != nil {
		return nil, err
	}
	vInfo.mesh = mesh

	// Always refresh waypoints before building the workload map used by checkers. Otherwise a
	// waypointStore miss that cached an empty list (TTL defaults to 4m) can produce KIA1313 and,
	// without a tracked change after the cache refreshes, leave that false positive stuck forever.
	in.workload.cache.ClearWaypoints()

	// gather base info, mapped by cluster
	for _, cluster := range clusters {
		var namespaces []models.Namespace
		var workloads models.Workloads
		if saVisibility {
			namespaces, err = in.namespace.GetSAClusterNamespaces(ctx, cluster)
			if err != nil {
				return nil, err
			}
			// The SA-scoped workload fetch: the same inputs the background
			// reconciler's SA layer produces through GetAllWorkloads. The
			// waypoints must be SA-scoped too: a user-scoped set would
			// falsify the waypoint-related checks in a result that is
			// written into the shared validation cache.
			waypoints := in.workload.GetSAWaypoints(ctx)
			workloads, err = in.workload.fetchWorkloadsInNamespaces(ctx, cluster, getNsNames(namespaces), "", waypoints)
		} else {
			namespaces, err = in.namespace.GetClusterNamespaces(ctx, cluster)
			if err != nil {
				return nil, err
			}
			workloads, err = in.workload.GetAllWorkloads(ctx, cluster, "")
		}
		if err != nil {
			return nil, err
		}
		vInfo.nsMap[cluster] = namespaces
		vInfo.wlMap[cluster] = toWorkloadMap(workloads)

		identityDomain := ResolveClusterIdentityDomain(mesh, cluster, in.conf.ExternalServices.Istio.IstioIdentityDomain)
		aliases := ResolveClusterTrustDomainAliases(mesh, cluster)
		vInfo.saMap[cluster] = in.getServiceAccounts(namespaces, vInfo.wlMap[cluster], identityDomain, aliases)
	}

	vInfo.knownTrustDomains = collectKnownTrustDomains(mesh, clusters, in.conf.ExternalServices.Istio.IstioIdentityDomain)

	// if changeDetection is enabled then loop through the namespaces and workloads, looking for a change
	if changeMap != nil {
		vInfo.reportChange = true
		changeDetected := false

		// loop through namespaces, looking for label/annotation changes that affect validations
		numNamespaces := 0
		for cluster, namespaces := range vInfo.nsMap {
			numNamespaces += len(namespaces)
			for _, ns := range namespaces {
				nsKey := strings.Join([]string{"NS", cluster, ns.Name}, ":")
				nsVersion := fmt.Sprintf("%v:%v", ns.Labels, ns.Annotations)
				changeDetected = changeMap.update(nsKey, nsVersion, vInfo.reportChange) || changeDetected
			}
		}
		changeDetected = changeMap.update("validation-num-namespaces", strconv.Itoa(numNamespaces), vInfo.reportChange) || changeDetected

		// Track the resolved waypoint set itself. Waypoint appearance/disappearance is not
		// otherwise visible via namespace/workload label keys alone once enrollment is stable.
		waypoints := in.workload.GetWaypoints(ctx)
		changeDetected = changeMap.update("validation-waypoints", waypointWorkloadsValidationDigest(waypoints), vInfo.reportChange) || changeDetected

		// loop through workloads, looking for label/serviceAccount/waypoint changes that affect validations
		numWorkloads := 0
		for _, workloadsMap := range vInfo.wlMap {
			for _, workloads := range workloadsMap {
				numWorkloads += len(workloads)
				for _, w := range workloads {
					changeDetected = changeMap.update(w.ValidationKey, w.ValidationVersion, vInfo.reportChange) || changeDetected
				}
			}
		}
		changeDetected = changeMap.update("validation-num-workloads", strconv.Itoa(numWorkloads), vInfo.reportChange) || changeDetected

		vInfo.hasBaseChange = changeDetected
	}

	return &vInfo, nil
}

func (in *validationInfo) changeDetectionEnabled() bool {
	return in.changeMap != nil
}

func (in *validationInfo) update(kind, cluster, namespace, name, value string) bool {
	key := strings.Join([]string{kind, cluster, namespace, name}, ":")
	return in.changeMap.update(key, value, in.reportChange)
}

func (in *validationInfo) forceCheckers() bool {
	return in.hasBaseChange
}

// allIstioConfigCriteria includes every config type the validation checkers consume.
// The background Validate and the on-demand ValidateIstioObject must sweep the same set:
// a type listed by one and missed by the other would validate on one path only.
func allIstioConfigCriteria() IstioConfigCriteria {
	return IstioConfigCriteria{
		IncludeAuthorizationPolicies:  true,
		IncludeDestinationRules:       true,
		IncludeGateways:               true,
		IncludeK8sGateways:            true,
		IncludeK8sGRPCRoutes:          true,
		IncludeK8sHTTPRoutes:          true,
		IncludeK8sInferencePools:      true,
		IncludeK8sReferenceGrants:     true,
		IncludePeerAuthentications:    true,
		IncludeRequestAuthentications: true,
		IncludeServiceEntries:         true,
		IncludeSidecars:               true,
		IncludeTelemetry:              true,
		IncludeVirtualServices:        true,
		IncludeWasmPlugins:            true,
		IncludeWorkloadEntries:        true,
		IncludeWorkloadGroups:         true,
	}
}

// Validate runs a full validation on all objects. The first return variable is the "validationPerformed" bool, indicating whether or not
// the validation checkers were run. It will return false if a changeMap is provided in vInfo and no config changes were detected for the
// cluster. Otherwise, it will return true. When true the new "validations" are returned in the second return variable. When false
// the second argument is nil.
func (in *IstioValidationsService) Validate(ctx context.Context, cluster string, vInfo *validationInfo) (bool, models.IstioValidations, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "getValidations",
		observability.Attribute("package", "business"),
		observability.Attribute(observability.TracingClusterTag, cluster),
	)
	defer end()

	timer := internalmetrics.GetValidationProcessingTimePrometheusTimer("", "")
	defer internalmetrics.ObserveDurationAndLogResults(ctx, in.conf, timer, "ValidationProcessingTime", nil, "Total validation time")

	validations := models.IstioValidations{}
	vInfo.clusterInfo = &validationClusterInfo{
		cluster:        cluster,
		identityDomain: ResolveClusterIdentityDomain(vInfo.mesh, cluster, in.conf.ExternalServices.Istio.IstioIdentityDomain),
	}

	kubeCache, err := in.kialiCache.GetKubeCache(cluster)
	if err != nil {
		return false, nil, fmt.Errorf("unable to get kube cache for cluster [%s]: %w", cluster, err)
	}
	// List per readable namespace (see cache.ListInNamespaces): an all-namespace list
	// stalls on the never-syncing informer of a revoked namespace and then fails, which
	// would break the whole reconcile.
	svcList := &core_v1.ServiceList{}
	if err := cache.ListReadable(ctx, kubeCache, in.conf, in.kialiCache, cluster, svcList); err != nil {
		return false, nil, fmt.Errorf("unable to list services for cluster [%s]: %w", cluster, err)
	}
	vInfo.clusterInfo.services = svcList.Items
	vInfo.clusterInfo.kubeServiceHosts = kubernetes.NewKubeServiceHostsWithNamespaceDefaults(svcList.Items, vInfo.clusterInfo.identityDomain, buildNamespaceToExportTo(vInfo.mesh, cluster, svcList.Items))

	depList := &apps_v1.DeploymentList{}
	if err := cache.ListReadable(ctx, kubeCache, in.conf, in.kialiCache, cluster, depList); err != nil {
		return false, nil, fmt.Errorf("unable to list deployments for cluster [%s]: %w", cluster, err)
	}
	vInfo.clusterInfo.deployments = depList.Items

	// grab all config for the cluster
	criteria := allIstioConfigCriteria()
	// Raw SA-wide fetch, like ValidateIstioObject below: the background
	// reconciler must not run the per-user list RBAC filter. Its "user" is
	// the service account, so the SSARs would always ask for the SA's own
	// permissions and their verdicts would fail closed into the shared
	// validation cache. cache.ReadableNamespaces is the SA-wide scope in
	// both access modes (nil = cluster-wide in cluster-wide access;
	// the readable namespaces otherwise), and
	// filterIstioConfigByManagedNamespaces scopes the result to the
	// managed namespaces.
	istioConfigList, err := in.istioConfig.getIstioConfigList(ctx, cluster, cache.ReadableNamespaces(in.conf, in.kialiCache, cluster), criteria)
	if err != nil {
		return false, nil, err
	}
	nsNames := getNsNames(vInfo.nsMap[cluster])
	filterIstioConfigByManagedNamespaces(istioConfigList, vInfo.mesh, cluster, nsNames)
	vInfo.clusterInfo.istioConfig = istioConfigList

	// Pre-compute namespace → rootNamespace so we can skip unmanaged namespaces and avoid
	// repeated ControlPlaneForNamespace calls later in getAllObjectCheckers and filterPeerAuths.
	// Uses ControlPlaneForNamespace directly (not BuildNamespaceToMeshConfig) because a namespace
	// should be validated even if cp.MeshConfig is nil.
	rootNamespaces := make(map[string]string, len(nsNames))
	namespaceMeshConfigs := make(map[string]*models.MeshConfig, len(nsNames))
	if vInfo.mesh != nil {
		for _, ns := range nsNames {
			if cp, err := vInfo.mesh.ControlPlaneForNamespace(cluster, ns); cp != nil && err == nil {
				rootNamespaces[ns] = cp.RootNamespace
				namespaceMeshConfigs[ns] = cp.MeshConfig
			}
		}
	}
	vInfo.clusterInfo.rootNamespaces = rootNamespaces
	vInfo.clusterInfo.namespaceMeshConfigs = namespaceMeshConfigs

	// if change detection is enabled then decide if we need to run the checkers
	if vInfo.changeDetectionEnabled() {
		changeDetected := detectClusterConfigChange(vInfo)
		if !changeDetected && !vInfo.forceCheckers() {
			return false, nil, nil
		}
	}

	// Cluster-scoped ignore annotations; reuse for namespace checkers and ServiceChecker.
	perObjectIgnores := buildObjectIgnoreValidations(vInfo, cluster)

	for _, namespace := range vInfo.nsMap[cluster] {
		// Skip validations for a particular namespace, mesh config was not found
		if _, managed := rootNamespaces[namespace.Name]; !managed {
			continue
		}

		vInfo.nsInfo = &validationNamespaceInfo{
			namespace: &namespace,
		}

		err := in.setNamespaceIstioConfig(vInfo)
		if err != nil {
			// Skip validations for a particular namespace, mesh config was not found
			log.Trace(err)
			continue
		}

		if err := in.setNonLocalMTLSConfig(vInfo); err != nil {
			// Skip validations for a particular namespace, mesh config was not found
			log.Trace(err)
			continue
		}

		objectCheckers, err := in.getAllObjectCheckers(ctx, vInfo)
		// Skip validations for a particular namespace, mesh config was not found
		if err != nil {
			log.Trace(err)
			continue
		}

		validations.MergeValidations(runObjectCheckers(ctx, objectCheckers, in.conf, perObjectIgnores))
	}

	// Declaration checks do not depend on which namespaces can see an entry.
	// Run once over the cluster config, including entries hidden from every caller.
	declarationChecker := checkers.ServiceEntryDeclarationChecker{Cluster: cluster, Namespaces: vInfo.nsMap[cluster], ServiceEntries: vInfo.clusterInfo.istioConfig.ServiceEntries}
	validations.MergeValidations(runObjectCheckers(ctx, []checkers.ObjectChecker{declarationChecker}, in.conf, perObjectIgnores))

	// Service port-mapping validations are independent of per-namespace Istio config and run once per cluster.
	// Pods are fetched only when checkers run (not during change detection) and scoped to managed namespaces.
	managedServices := make([]core_v1.Service, 0, len(vInfo.clusterInfo.services))
	for _, svc := range vInfo.clusterInfo.services {
		if _, managed := rootNamespaces[svc.Namespace]; managed {
			managedServices = append(managedServices, svc)
		}
	}
	var pods []core_v1.Pod
	for ns := range rootNamespaces {
		var podList core_v1.PodList
		if err := kubeCache.List(ctx, &podList, client.InNamespace(ns)); err != nil {
			return false, nil, fmt.Errorf("unable to list pods for cluster [%s] namespace [%s]: %w", cluster, ns, err)
		}
		pods = append(pods, podList.Items...)
	}
	serviceChecker := checkers.NewServiceChecker(
		cluster,
		vInfo.clusterInfo.deployments,
		in.mesh.discovery,
		pods,
		managedServices,
	)
	validations.MergeValidations(runObjectCheckers(ctx, []checkers.ObjectChecker{serviceChecker}, in.conf, perObjectIgnores))

	return true, validations, nil
}

// toWorkloadMap takes a list of workloads from different namespaces, and returns a map: namespace => models.Workloads
func toWorkloadMap(workloads models.Workloads) map[string]models.Workloads {
	workloadMap := map[string]models.Workloads{}

	for _, w := range workloads {
		workloads, ok := workloadMap[w.Namespace]
		if ok {
			workloads = append(workloads, w)
		} else {
			workloads = models.Workloads{w}
		}
		workloadMap[w.Namespace] = workloads
	}
	return workloadMap
}

// detectClusterConfigChange checks the version values for all of the relevant cluster config, updating
// as needed, and returns whether a change was detected.
func detectClusterConfigChange(vInfo *validationInfo) bool {
	cluster := vInfo.clusterInfo.cluster
	change := vInfo.update("SEV", cluster, "", "", vInfo.serviceEntryVisibility().version())

	// loop through the services and gather up their resourceVersions
	for _, s := range vInfo.clusterInfo.services {
		serviceVersion := fmt.Sprintf("%s:%s", s.ResourceVersion, s.Annotations[models.IgnoreValidationsAnnotation])
		change = vInfo.update("SV", cluster, s.Namespace, s.Name, serviceVersion) || change
	}

	// Deployments affect service port-mapping validations (KIA0601/KIA0701).
	// Pods are intentionally not tracked: they churn too often and would force frequent revalidation.
	for _, d := range vInfo.clusterInfo.deployments {
		change = vInfo.update("DP", cluster, d.Namespace, d.Name, d.ResourceVersion) || change
	}
	change = vInfo.update("validation-num-deployments", cluster, "", "", strconv.Itoa(len(vInfo.clusterInfo.deployments))) || change

	// loop through the config and gather up their resourceVersions
	config := vInfo.clusterInfo.istioConfig
	for _, c := range config.AuthorizationPolicies {
		change = vInfo.update("AP", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.DestinationRules {
		change = vInfo.update("DR", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.EnvoyFilters {
		change = vInfo.update("EF", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.Gateways {
		change = vInfo.update("GW", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sGateways {
		change = vInfo.update("KG", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sGRPCRoutes {
		change = vInfo.update("KGRPC", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sHTTPRoutes {
		change = vInfo.update("KHTTP", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sReferenceGrants {
		change = vInfo.update("KRG", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sTCPRoutes {
		change = vInfo.update("KTCP", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sTLSRoutes {
		change = vInfo.update("KTLS", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.K8sUDPRoutes {
		change = vInfo.update("KUDP", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.PeerAuthentications {
		change = vInfo.update("PA", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.RequestAuthentications {
		change = vInfo.update("RA", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.ServiceEntries {
		change = vInfo.update("SE", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.Sidecars {
		change = vInfo.update("SC", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.Telemetries {
		change = vInfo.update("TE", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.VirtualServices {
		change = vInfo.update("VS", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.TrafficExtensions {
		change = vInfo.update("TX", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.WasmPlugins {
		change = vInfo.update("WP", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.WorkloadEntries {
		change = vInfo.update("WE", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}
	for _, c := range config.WorkloadGroups {
		change = vInfo.update("WG", cluster, c.Namespace, c.Name, c.ResourceVersion) || change
	}

	numConfig := len(config.AuthorizationPolicies) +
		len(config.DestinationRules) +
		len(config.EnvoyFilters) +
		len(config.Gateways) +
		len(config.K8sGateways) +
		len(config.K8sGRPCRoutes) +
		len(config.K8sHTTPRoutes) +
		len(config.K8sReferenceGrants) +
		len(config.K8sTCPRoutes) +
		len(config.K8sTLSRoutes) +
		len(config.K8sUDPRoutes) +
		len(config.PeerAuthentications) +
		len(config.RequestAuthentications) +
		len(config.ServiceEntries) +
		len(config.Sidecars) +
		len(config.Telemetries) +
		len(config.VirtualServices) +
		len(config.WorkloadEntries) +
		len(config.WorkloadGroups) +
		len(config.TrafficExtensions) +
		len(config.WasmPlugins)
	change = vInfo.update("validation-num-config", cluster, "", "", strconv.Itoa(numConfig)) || change

	return change
}

// istioMajorMinorExpr extracts the leading "major.minor" of an Istio version,
// tolerating release ("1.32.1"), RC ("1.32.0 (beta.1)") and dev
// ("1.32 (dev abc)") forms. The minor is capped at two digits on a word
// boundary so the date-encoded snapshot form ("1.3020260101-sha") does not
// parse as minor=3020260101 — snapshots fail the match and stay ungated
// (conservative: their exact minor is not recoverable).
var istioMajorMinorExpr = regexp.MustCompile(`^(\d+)\.(\d{1,2})\b`)

// controlPlaneManagesCluster reports whether the control plane runs on or
// manages the given cluster (primary-remote: the remote hosts no istiod but
// is listed in the control plane's ManagedClusters).
func controlPlaneManagesCluster(cp *models.ControlPlane, cluster string) bool {
	if cp.Cluster != nil && cp.Cluster.Name == cluster {
		return true
	}
	for _, mc := range cp.ManagedClusters {
		if mc != nil && mc.Name == cluster {
			return true
		}
	}
	return false
}

// clusterIstioVersionAtLeast reports whether every control plane managing the
// given cluster reports an upstream Istio version of at least minMajor.minMinor.
// It returns false when the version is unknown, not upstream Istio (e.g. OSSM,
// whose Version is the product version, not the Istio one), or older for any
// control plane: checks guarded by it (Istio 1.32-only features like
// jwtRule.presence or HTTPRoute policy attachment) stay silent rather than
// suggesting config the mesh rejects at admission.
func clusterIstioVersionAtLeast(mesh *models.Mesh, cluster string, minMajor, minMinor int) bool {
	if mesh == nil {
		return false
	}
	matched := false
	for i := range mesh.ControlPlanes {
		cp := &mesh.ControlPlanes[i]
		if !controlPlaneManagesCluster(cp, cluster) {
			continue
		}
		if cp.Version == nil || !strings.HasPrefix(cp.Version.Name, "Istio") {
			return false
		}
		m := istioMajorMinorExpr.FindStringSubmatch(strings.TrimSpace(cp.Version.Version))
		if m == nil {
			return false
		}
		major, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		if major < minMajor || (major == minMajor && minor < minMinor) {
			return false
		}
		matched = true
	}
	return matched
}

// getAllObjectCheckers returns all of the checkers to be executed for a full validation.
// TODO: we may want to to pass vInfo into all of these, if the checkers themselves are re-computing information
// getAllObjectCheckers returns all of the checkers to be executed for a full validation.
// The ctx is the caller's request deadline: it bounds the capability probes the
// checker construction may trigger (see KialiCache.GatewayAPIClasses).
func (in *IstioValidationsService) getAllObjectCheckers(ctx context.Context, vInfo *validationInfo) ([]checkers.ObjectChecker, error) {
	cluster := vInfo.clusterInfo.cluster
	namespaces := vInfo.nsMap[cluster]
	nsNames := getNsNames(namespaces)
	istioConfigList := vInfo.nsInfo.istioConfig
	workloadsPerNamespace := vInfo.wlMap[cluster]
	mtlsDetails := vInfo.nsInfo.mtlsDetails
	rbacDetails := vInfo.nsInfo.rbacDetails
	services := vInfo.clusterInfo.services
	kubeServiceHosts := vInfo.clusterInfo.kubeServiceHosts
	conf := in.conf

	policyAllowAny, err := in.isPolicyAllowAny(vInfo)
	if err != nil {
		return nil, err
	}

	gatewayToNamespace, err := in.isGatewayToNamespace(vInfo)
	if err != nil {
		return nil, err
	}

	identityDomain := vInfo.clusterInfo.identityDomain
	importScope := in.buildImportScope(vInfo, nsNames, identityDomain)
	supportsIstio132 := clusterIstioVersionAtLeast(vInfo.mesh, cluster, 1, 32)

	return []checkers.ObjectChecker{
		checkers.AuthorizationPolicyChecker{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, KnownTrustDomains: vInfo.knownTrustDomains, KubeServiceHosts: kubeServiceHosts, MtlsDetails: *mtlsDetails, Namespaces: nsNames, PolicyAllowAny: policyAllowAny, ServiceAccounts: vInfo.saMap, ServiceEntries: istioConfigList.ServiceEntries, Services: services, SupportsHTTPRouteTargetRefs: supportsIstio132, VirtualServices: istioConfigList.VirtualServices, WorkloadsPerNamespace: workloadsPerNamespace},
		checkers.DestinationRulesChecker{Cluster: cluster, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, ImportScope: importScope, MTLSDetails: *mtlsDetails, Namespaces: namespaces},
		checkers.GatewayChecker{Cluster: cluster, Conf: conf, Gateways: istioConfigList.Gateways, IsGatewayToNamespace: gatewayToNamespace, WorkloadsPerNamespace: workloadsPerNamespace},
		checkers.K8sGatewayChecker{Cluster: cluster, GatewayClasses: in.kialiCache.GatewayAPIClasses(ctx, cluster), K8sGateways: istioConfigList.K8sGateways},
		checkers.K8sGRPCRouteChecker{Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, K8sGateways: istioConfigList.K8sGateways, K8sGRPCRoutes: istioConfigList.K8sGRPCRoutes, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces, Services: services},
		checkers.K8sHTTPRouteChecker{Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, K8sGateways: istioConfigList.K8sGateways, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces, Services: services},
		checkers.K8sReferenceGrantChecker{Cluster: cluster, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces},
		checkers.NoServiceChecker{AuthorizationDetails: rbacDetails, Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, IsGatewayToNamespace: gatewayToNamespace, IstioConfigList: istioConfigList, KubeServiceHosts: kubeServiceHosts, Namespaces: namespaces, PolicyAllowAny: policyAllowAny, Services: services, ValidatingNamespace: vInfo.nsInfo.namespace.Name, WorkloadsPerNamespace: workloadsPerNamespace},
		checkers.NewPeerAuthenticationChecker(cluster, conf, identityDomain, vInfo.clusterInfo.rootNamespaces, *mtlsDetails, mtlsDetails.PeerAuthentications, workloadsPerNamespace),
		checkers.RequestAuthenticationChecker{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Cluster: cluster, RequestAuthentications: istioConfigList.RequestAuthentications, SupportsJwtRulePresence: supportsIstio132, WorkloadsPerNamespace: workloadsPerNamespace},
		checkers.ServiceEntryChecker{Cluster: cluster, ImportScope: importScope, ServiceEntries: istioConfigList.ServiceEntries},
		checkers.NewSidecarChecker(cluster, conf, identityDomain, vInfo.clusterInfo.rootNamespaces, namespaces, kubeServiceHosts, istioConfigList.ServiceEntries, istioConfigList.Sidecars, workloadsPerNamespace),
		checkers.TelemetryChecker{Namespaces: namespaces, Telemetries: istioConfigList.Telemetries},
		checkers.VirtualServiceChecker{Cluster: cluster, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, ImportScope: importScope, Namespaces: namespaces, VirtualServices: istioConfigList.VirtualServices},
		checkers.TrafficExtensionChecker{Namespaces: namespaces, TrafficExtensions: istioConfigList.TrafficExtensions},
		checkers.WasmPluginChecker{Namespaces: namespaces, WasmPlugins: istioConfigList.WasmPlugins},
		checkers.NewWorkloadChecker(rbacDetails.AuthorizationPolicies, cluster, conf, vInfo.clusterInfo.rootNamespaces, namespaces, workloadsPerNamespace, services),
		checkers.WorkloadGroupsChecker{Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, ServiceAccounts: vInfo.saMap, WorkloadGroups: istioConfigList.WorkloadGroups},
		newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain),
	}, nil
}

// ValidateIstioObject validates a single Istio object of the given type with the given name found in the given namespace. Note that
// even validating a single object requires a fair amount of information, as it may interact with many other configs.
func (in *IstioValidationsService) ValidateIstioObject(ctx context.Context, cluster, namespace string, objectGVK schema.GroupVersionKind, object string) (models.IstioValidations, models.IstioReferencesMap, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "GetIstioObjectValidations",
		observability.Attribute("package", "business"),
		observability.Attribute(observability.TracingClusterTag, cluster),
		observability.Attribute("namespace", namespace),
		observability.Attribute("objectGVK", objectGVK.String()),
		observability.Attribute("object", object),
	)
	defer end()

	istioReferences := models.IstioReferencesMap{}

	// Check if user has access to the namespace (RBAC) in cache scenarios and/or
	// if namespace is accessible from Kiali (Deployment.AccessibleNamespaces)
	ns, err := in.namespace.GetClusterNamespace(ctx, namespace, cluster)
	if err != nil {
		return nil, istioReferences, err
	}

	// Types without an object checker or reference checker (see
	// noValidationGVKs) have nothing to validate and nothing to
	// reference-compute: skip the SA-wide validation-input preparation
	// entirely, so an unrelated remote-cluster failure cannot fail their
	// details view — and the expensive input build is not paid for nothing.
	if !objectValidationSupported(objectGVK) {
		return models.IstioValidations{}, istioReferences, nil
	}

	// time this function execution so we can capture how long it takes to fully validate this istio object
	timer := internalmetrics.GetSingleValidationProcessingTimePrometheusTimer(namespace, objectGVK.String(), object)
	defer internalmetrics.ObserveDurationAndLogResults(
		ctx,
		in.conf,
		timer,
		"SingleValidationProcessingTime",
		map[string]string{
			"namespace": namespace,
			"gvk":       objectGVK.String(),
		},
		"Single object validation time")

	// validating a single object is not particularly efficient, it still requires a lot of up-front setup.
	// The validation info is built with the Kiali SA's visibility, matching
	// the background reconciler that populates the shared validation cache:
	// the requesting user's visibility would miss cross-namespace checks
	// that fire for every other user, and the result is written into the
	// shared cache below. The per-user pruning at the end of this function
	// still narrows the response to what the requesting user can see.
	vInfo, err := in.newValidationInfoSA(ctx, in.namespace.GetKialiSAClusterList(), nil)
	if err != nil {
		// Gathering the SA-wide validation inputs reads every SA-visible
		// cluster, so one unreachable remote (its namespace cache entry
		// expired, its API down) fails this call — and with it the details
		// response for an object on a healthy cluster. Serve the shared
		// cache's last-known-good entry for the object instead, pruned for
		// this user like every cache read path. It may be stale (bounded by
		// the reconcile interval) and its references come back empty (they
		// are not cached per-object), but nothing is written back, so the
		// shared cache keeps whatever the background reconciler last
		// computed. With no cached entry — types without a checker never
		// write one, and a newly created object may not be cached yet —
		// serve the details without a validation rather than fail the page:
		// missing validation means unknown, not valid, and the response has
		// the same shape these requests return when everything is healthy.
		// Only this cross-cluster input-gathering failure degrades; the
		// errors below stay fatal.
		log.Warningf("Error gathering validation info for [%s/%s], falling back to its cached validation: %s", namespace, object, err)
		objectKey := models.IstioValidationKey{ObjectGVK: objectGVK, Namespace: namespace, Name: object, Cluster: cluster}
		if cached, found := in.kialiCache.Validations().Get(objectKey); found {
			return in.pruneValidationsForUser(ctx, cluster, models.IstioValidations{objectKey: cached}, models.IstioReferencesMap{})
		}
		return models.IstioValidations{}, models.IstioReferencesMap{}, nil
	}

	vInfo.clusterInfo = &validationClusterInfo{
		cluster:        cluster,
		identityDomain: ResolveClusterIdentityDomain(vInfo.mesh, cluster, in.conf.ExternalServices.Istio.IstioIdentityDomain),
	}
	kubeCache, err := in.kialiCache.GetKubeCache(cluster)
	if err != nil {
		return nil, istioReferences, fmt.Errorf("unable to get kube cache for cluster [%s]: %w", cluster, err)
	}
	// Same per-namespace listing as Validate: an all-namespace list would stall on a
	// never-syncing informer.
	svcList := &core_v1.ServiceList{}
	if err := cache.ListReadable(ctx, kubeCache, in.conf, in.kialiCache, cluster, svcList); err != nil {
		return nil, istioReferences, fmt.Errorf("unable to list services for cluster [%s]: %w", cluster, err)
	}
	vInfo.clusterInfo.services = svcList.Items
	vInfo.clusterInfo.kubeServiceHosts = kubernetes.NewKubeServiceHostsWithNamespaceDefaults(svcList.Items, vInfo.clusterInfo.identityDomain, buildNamespaceToExportTo(vInfo.mesh, cluster, svcList.Items))

	criteria := allIstioConfigCriteria()
	// The raw, unfiltered config fetch: GetIstioConfigList filters its
	// result by the requesting user's accessible namespaces, which would
	// hide cross-namespace conflicts from the checkers (the same divergence
	// the SA visibility above fixes for the namespace and workload maps).
	// The per-user pruning at the end of this function narrows the response.
	// getIstioConfigList keeps that SA-wide view while still listing per
	// readable namespace, like the service fetch above.
	clusterIstioConfigList, err := in.istioConfig.getIstioConfigList(ctx, cluster, cache.ReadableNamespaces(in.conf, in.kialiCache, cluster), criteria)
	if err != nil {
		return nil, istioReferences, err
	}
	nsNames := getNsNames(vInfo.nsMap[cluster])
	filterIstioConfigByManagedNamespaces(clusterIstioConfigList, vInfo.mesh, cluster, nsNames)
	vInfo.clusterInfo.istioConfig = clusterIstioConfigList

	rootNamespaces := make(map[string]string, len(nsNames))
	namespaceMeshConfigs := make(map[string]*models.MeshConfig, len(nsNames))
	if vInfo.mesh != nil {
		for _, ns := range nsNames {
			if cp, err := vInfo.mesh.ControlPlaneForNamespace(cluster, ns); cp != nil && err == nil {
				rootNamespaces[ns] = cp.RootNamespace
				namespaceMeshConfigs[ns] = cp.MeshConfig
			}
		}
	}
	vInfo.clusterInfo.rootNamespaces = rootNamespaces
	vInfo.clusterInfo.namespaceMeshConfigs = namespaceMeshConfigs

	// Validate the object from its own namespace and, for the types supporting
	// exportTo, from every other managed namespace the object is visible in. The
	// background validation (see Validate) validates each managed namespace with
	// that namespace's exportTo visibility; running the same set of perspectives
	// here keeps the on-demand result and the shared validation cache in
	// agreement, so that reading an object's details does not clear an error that
	// only manifests outside the object's own namespace (e.g. a route host defined
	// by a ServiceEntry not exported to the namespaces the object is visible in).
	validationNamespaces := in.validationNamespacesFor(vInfo, cluster, ns, objectGVK, object)

	perObjectIgnores := buildObjectIgnoreValidations(vInfo, cluster)
	validations := models.IstioValidations{}
	for i := range validationNamespaces {
		vInfo.nsInfo = &validationNamespaceInfo{
			namespace:   &validationNamespaces[i],
			mtlsDetails: &kubernetes.MTLSDetails{},
		}

		if err := in.setNamespaceIstioConfig(vInfo); err != nil {
			log.Trace(err)
			return nil, istioReferences, nil
		}

		if err := in.setNonLocalMTLSConfig(vInfo); err != nil {
			log.Trace(err)
			return nil, istioReferences, nil
		}

		objectCheckers, referenceChecker, err := in.getSingleObjectCheckers(ctx, vInfo, cluster, validationNamespaces[i].Name, objectGVK)
		if err != nil {
			log.Trace(err)
			return nil, istioReferences, err
		}

		if referenceChecker != nil {
			istioReferences = istioReferences.MergeReferencesMap(runObjectReferenceChecker(ctx, in.conf, referenceChecker))
		}

		if objectCheckers == nil {
			break
		}

		validations = validations.MergeValidations(runObjectCheckers(ctx, objectCheckers, in.conf, perObjectIgnores).FilterByKey(objectGVK, object))
	}

	if objectGVK == kubernetes.ServiceEntries {
		// Preserve declaration results even when visibility removes the object
		// from every namespace-specific list used by conflict/reference checkers.
		for _, entry := range clusterIstioConfigList.ServiceEntries {
			if entry.Namespace == namespace && entry.Name == object {
				declarationChecker := checkers.ServiceEntryDeclarationChecker{Cluster: cluster, Namespaces: vInfo.nsMap[cluster], ServiceEntries: []*networking_v1.ServiceEntry{entry}}
				validations.MergeValidations(runObjectCheckers(ctx, []checkers.ObjectChecker{declarationChecker}, in.conf, perObjectIgnores))
				break
			}
		}
	}

	// FilterByKey matches on GVK and name only; keep just the requested object's
	// entry so that same-named objects in other namespaces are neither returned
	// nor overwritten in the shared cache below.
	objectKey := models.IstioValidationKey{ObjectGVK: objectGVK, Namespace: namespace, Name: object, Cluster: cluster}
	if validation, found := validations[objectKey]; found {
		validations = models.IstioValidations{objectKey: validation}
	} else {
		validations = models.IstioValidations{}
	}
	referenceKey := models.IstioReferenceKey{ObjectGVK: objectGVK, Namespace: namespace, Name: object}
	if objectReferences, found := istioReferences[referenceKey]; found {
		istioReferences = models.IstioReferencesMap{referenceKey: objectReferences}
	} else {
		istioReferences = models.IstioReferencesMap{}
	}

	for k, v := range validations {
		// The computation used SA visibility, so what lands in the shared
		// cache is consistent with the background reconciler's entries —
		// it can only refresh them, never degrade them for other users.
		in.kialiCache.Validations().Set(k, v)
	}

	// This result is served directly to the requesting user (the config
	// details, update and delete responses), so prune references into
	// namespaces outside the user's accessible set — the same protection the
	// cache read paths (GetValidations and friends) apply. The shared cache
	// above keeps the unpruned entry: pruning is a per-user, read-path
	// concern. Fail closed when the set cannot be computed.
	return in.pruneValidationsForUser(ctx, cluster, validations, istioReferences)
}

// pruneValidationsForUser narrows validations and their references to the
// requesting user's accessible namespaces for the cluster, the same
// protection the cache read paths apply. The values may point into the
// shared SA-populated cache; the prune helpers copy rather than mutate. Fail
// closed when the accessible set cannot be computed.
func (in *IstioValidationsService) pruneValidationsForUser(ctx context.Context, cluster string, validations models.IstioValidations, istioReferences models.IstioReferencesMap) (models.IstioValidations, models.IstioReferencesMap, error) {
	accessible, err := in.accessibleNamespaceSet(ctx, cluster)
	if err != nil {
		return nil, nil, err
	}
	for key, validation := range validations {
		validations[key] = pruneInaccessibleReferences(validation, accessible)
	}
	for key, references := range istioReferences {
		istioReferences[key] = pruneInaccessibleObjectReferences(references, accessible)
	}
	return validations, istioReferences, nil
}

// getSingleObjectCheckers returns the object checkers and reference checker used
// to validate a single object from the point of view of the given namespace.
// vInfo.nsInfo must be set to that namespace and populated with
// setNamespaceIstioConfig and setNonLocalMTLSConfig before calling, since the
// exportTo visibility applied to the config lists depends on it.
// noValidationGVKs lists the object types that getSingleObjectCheckers has
// neither an object checker nor a reference checker for. The on-demand
// single-object validation consults this list (objectValidationSupported)
// to skip the SA-wide validation-input preparation for them: there is
// nothing to compute, and the input build reads remote clusters whose
// unrelated failure must not fail the details view. Keep in sync with the
// no-checker cases in getSingleObjectCheckers' switch.
var noValidationGVKs = map[schema.GroupVersionKind]struct{}{
	kubernetes.EnvoyFilters:      {},
	kubernetes.TrafficExtensions: {},
	kubernetes.K8sTCPRoutes:      {},
	kubernetes.K8sTLSRoutes:      {},
	kubernetes.K8sUDPRoutes:      {},
}

// objectValidationSupported reports whether the given object type has an
// object checker or a reference checker in the single-object validation.
func objectValidationSupported(objectGVK schema.GroupVersionKind) bool {
	_, unsupported := noValidationGVKs[objectGVK]
	return !unsupported
}

// getSingleObjectCheckers returns the checkers for a single object's validation. The
// ctx is the caller's request deadline: it bounds the capability probes the checker
// construction may trigger (see KialiCache.GatewayAPIClasses).
func (in *IstioValidationsService) getSingleObjectCheckers(ctx context.Context, vInfo *validationInfo, cluster, namespace string, objectGVK schema.GroupVersionKind) ([]checkers.ObjectChecker, ReferenceChecker, error) {
	namespaces := vInfo.nsMap[cluster]
	nsNames := getNsNames(namespaces)
	istioConfigList := vInfo.nsInfo.istioConfig
	workloadsPerNamespace := vInfo.wlMap[cluster]
	mtlsDetails := vInfo.nsInfo.mtlsDetails
	rbacDetails := vInfo.nsInfo.rbacDetails
	services := vInfo.clusterInfo.services
	kubeServiceHosts := vInfo.clusterInfo.kubeServiceHosts
	conf := in.conf
	identityDomain := vInfo.clusterInfo.identityDomain
	rootNamespaces := vInfo.clusterInfo.rootNamespaces

	var objectCheckers []checkers.ObjectChecker
	var referenceChecker ReferenceChecker

	policyAllowAny, err := in.isPolicyAllowAny(vInfo)
	if err != nil {
		return nil, nil, err
	}

	gatewayToNamespace, err := in.isGatewayToNamespace(vInfo)
	if err != nil {
		return nil, nil, err
	}

	noServiceChecker := checkers.NoServiceChecker{AuthorizationDetails: rbacDetails, Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, IsGatewayToNamespace: gatewayToNamespace, IstioConfigList: istioConfigList, KubeServiceHosts: kubeServiceHosts, Namespaces: namespaces, PolicyAllowAny: policyAllowAny, Services: services, ValidatingNamespace: namespace, WorkloadsPerNamespace: workloadsPerNamespace}
	importScope := in.buildImportScope(vInfo, nsNames, identityDomain)
	supportsIstio132 := clusterIstioVersionAtLeast(vInfo.mesh, cluster, 1, 32)

	switch objectGVK {
	case kubernetes.Gateways:
		objectCheckers = []checkers.ObjectChecker{
			checkers.GatewayChecker{Conf: conf, Cluster: cluster, Gateways: istioConfigList.Gateways, WorkloadsPerNamespace: workloadsPerNamespace, IsGatewayToNamespace: gatewayToNamespace},
		}
		referenceChecker = references.GatewayReferences{Conf: conf, Gateways: istioConfigList.Gateways, IdentityDomain: identityDomain, VirtualServices: istioConfigList.VirtualServices, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.VirtualServices:
		virtualServiceChecker := checkers.VirtualServiceChecker{Cluster: cluster, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, ImportScope: importScope, Namespaces: namespaces, VirtualServices: istioConfigList.VirtualServices}
		objectCheckers = []checkers.ObjectChecker{noServiceChecker, virtualServiceChecker, newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain)}
		referenceChecker = references.VirtualServiceReferences{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, Namespace: namespace, Namespaces: nsNames, VirtualServices: istioConfigList.VirtualServices}
	case kubernetes.DestinationRules:
		destinationRulesChecker := checkers.DestinationRulesChecker{Cluster: cluster, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, ImportScope: importScope, MTLSDetails: *mtlsDetails, Namespaces: namespaces}
		objectCheckers = []checkers.ObjectChecker{noServiceChecker, destinationRulesChecker, newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain)}
		referenceChecker = references.DestinationRuleReferences{Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, KubeServiceHosts: kubeServiceHosts, Namespace: namespace, Namespaces: nsNames, ServiceEntries: istioConfigList.ServiceEntries, Services: services, VirtualServices: istioConfigList.VirtualServices, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.ServiceEntries:
		serviceEntryChecker := checkers.ServiceEntryChecker{Cluster: cluster, ImportScope: importScope, ServiceEntries: istioConfigList.ServiceEntries}
		objectCheckers = []checkers.ObjectChecker{serviceEntryChecker}
		referenceChecker = references.ServiceEntryReferences{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Conf: conf, DestinationRules: istioConfigList.DestinationRules, IdentityDomain: identityDomain, KubeServiceHosts: kubeServiceHosts, Namespace: namespace, Namespaces: nsNames, ServiceEntries: istioConfigList.ServiceEntries, Sidecars: istioConfigList.Sidecars}
	case kubernetes.Sidecars:
		sidecarsChecker := checkers.NewSidecarChecker(cluster, conf, identityDomain, rootNamespaces, namespaces, kubeServiceHosts, istioConfigList.ServiceEntries, istioConfigList.Sidecars, workloadsPerNamespace)
		objectCheckers = []checkers.ObjectChecker{sidecarsChecker}
		referenceChecker = references.SidecarReferences{Conf: conf, IdentityDomain: identityDomain, KubeServiceHosts: kubeServiceHosts, Namespace: namespace, Namespaces: namespaces, ServiceEntries: istioConfigList.ServiceEntries, Sidecars: istioConfigList.Sidecars, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.AuthorizationPolicies:
		authPoliciesChecker := checkers.AuthorizationPolicyChecker{
			AuthorizationPolicies:       rbacDetails.AuthorizationPolicies,
			Cluster:                     cluster,
			Conf:                        conf,
			IdentityDomain:              identityDomain,
			K8sHTTPRoutes:               istioConfigList.K8sHTTPRoutes,
			KnownTrustDomains:           vInfo.knownTrustDomains,
			KubeServiceHosts:            kubeServiceHosts,
			MtlsDetails:                 *mtlsDetails,
			Namespaces:                  nsNames,
			PolicyAllowAny:              policyAllowAny,
			ServiceAccounts:             vInfo.saMap,
			ServiceEntries:              istioConfigList.ServiceEntries,
			Services:                    services,
			SupportsHTTPRouteTargetRefs: supportsIstio132,
			VirtualServices:             istioConfigList.VirtualServices,
			WorkloadsPerNamespace:       workloadsPerNamespace,
		}
		objectCheckers = []checkers.ObjectChecker{authPoliciesChecker, newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain)}
		referenceChecker = references.NewAuthorizationPolicyReferences(rbacDetails.AuthorizationPolicies, conf, identityDomain, cluster, rootNamespaces, namespace, nsNames, istioConfigList.ServiceEntries, istioConfigList.VirtualServices, istioConfigList.K8sHTTPRoutes, kubeServiceHosts, workloadsPerNamespace)
	case kubernetes.PeerAuthentications:
		peerAuthnChecker := checkers.NewPeerAuthenticationChecker(cluster, conf, identityDomain, rootNamespaces, *mtlsDetails, mtlsDetails.PeerAuthentications, workloadsPerNamespace)
		objectCheckers = []checkers.ObjectChecker{peerAuthnChecker}
		referenceChecker = references.NewPeerAuthReferences(cluster, conf, identityDomain, rootNamespaces, *mtlsDetails, workloadsPerNamespace)
	case schema.GroupVersionKind{Group: "", Version: "", Kind: "workload"}:
		workloadChecker := checkers.NewWorkloadChecker(rbacDetails.AuthorizationPolicies, cluster, conf, rootNamespaces, namespaces, workloadsPerNamespace, services)
		objectCheckers = []checkers.ObjectChecker{workloadChecker}
	case kubernetes.WorkloadEntries:
		referenceChecker = references.WorkloadEntryReferences{WorkloadGroups: istioConfigList.WorkloadGroups, WorkloadEntries: istioConfigList.WorkloadEntries}
	case kubernetes.WorkloadGroups:
		wlGroupsChecker := checkers.WorkloadGroupsChecker{
			Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, ServiceAccounts: vInfo.saMap, WorkloadGroups: istioConfigList.WorkloadGroups,
		}
		objectCheckers = []checkers.ObjectChecker{wlGroupsChecker}
		referenceChecker = references.WorkloadGroupReferences{WorkloadGroups: istioConfigList.WorkloadGroups, WorkloadEntries: istioConfigList.WorkloadEntries, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.RequestAuthentications:
		requestAuthnChecker := checkers.RequestAuthenticationChecker{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Cluster: cluster, RequestAuthentications: istioConfigList.RequestAuthentications, SupportsJwtRulePresence: supportsIstio132, WorkloadsPerNamespace: workloadsPerNamespace}
		objectCheckers = []checkers.ObjectChecker{requestAuthnChecker, newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain)}
	case kubernetes.EnvoyFilters, kubernetes.TrafficExtensions, kubernetes.K8sTCPRoutes, kubernetes.K8sTLSRoutes, kubernetes.K8sUDPRoutes:
		// No object checker and no reference checker for these types (the
		// EnvoyFilter one is not yet in place; the rest are not expected).
		// They are listed in noValidationGVKs, which ValidateIstioObject
		// consults to skip the validation-input preparation entirely — keep
		// the two in sync.
	case kubernetes.WasmPlugins:
		objectCheckers = []checkers.ObjectChecker{
			checkers.WasmPluginChecker{Namespaces: namespaces, WasmPlugins: istioConfigList.WasmPlugins},
			newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain),
		}
	case kubernetes.Telemetries:
		objectCheckers = []checkers.ObjectChecker{
			checkers.TelemetryChecker{Namespaces: namespaces, Telemetries: istioConfigList.Telemetries},
			newAmbientPolicyChecker(cluster, namespaces, workloadsPerNamespace, rbacDetails.AuthorizationPolicies, istioConfigList, services, identityDomain),
		}
	case kubernetes.K8sGateways:
		objectCheckers = []checkers.ObjectChecker{
			checkers.K8sGatewayChecker{Cluster: cluster, K8sGateways: istioConfigList.K8sGateways, GatewayClasses: in.kialiCache.GatewayAPIClasses(ctx, cluster)},
		}
		referenceChecker = references.K8sGatewayReferences{Conf: conf, IdentityDomain: identityDomain, K8sGateways: istioConfigList.K8sGateways, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, K8sGRPCRoutes: istioConfigList.K8sGRPCRoutes, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.K8sGRPCRoutes:
		grpcRouteChecker := checkers.K8sGRPCRouteChecker{Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, K8sGateways: istioConfigList.K8sGateways, K8sGRPCRoutes: istioConfigList.K8sGRPCRoutes, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces, Services: services}
		objectCheckers = []checkers.ObjectChecker{noServiceChecker, grpcRouteChecker}
		referenceChecker = references.K8sGRPCRouteReferences{Conf: conf, IdentityDomain: identityDomain, K8sGRPCRoutes: istioConfigList.K8sGRPCRoutes, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: nsNames}
	case kubernetes.K8sHTTPRoutes:
		httpRouteChecker := checkers.K8sHTTPRouteChecker{Cluster: cluster, Conf: conf, IdentityDomain: identityDomain, K8sGateways: istioConfigList.K8sGateways, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces, Services: services}
		objectCheckers = []checkers.ObjectChecker{noServiceChecker, httpRouteChecker}
		referenceChecker = references.K8sHTTPRouteReferences{AuthorizationPolicies: rbacDetails.AuthorizationPolicies, Conf: conf, IdentityDomain: identityDomain, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, K8sInferencePools: istioConfigList.K8sInferencePools, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: nsNames}
	case kubernetes.K8sInferencePools:
		referenceChecker = references.K8sInferencePoolReferences{Conf: conf, IdentityDomain: identityDomain, K8sHTTPRoutes: istioConfigList.K8sHTTPRoutes, K8sInferencePools: istioConfigList.K8sInferencePools, KubeServiceHosts: kubeServiceHosts, Namespaces: nsNames, WorkloadsPerNamespace: workloadsPerNamespace}
	case kubernetes.K8sReferenceGrants:
		objectCheckers = []checkers.ObjectChecker{
			checkers.K8sReferenceGrantChecker{Cluster: cluster, K8sReferenceGrants: istioConfigList.K8sReferenceGrants, Namespaces: namespaces},
		}
	default:
		return nil, nil, fmt.Errorf("object type not found: %v", objectGVK.String())
	}

	return objectCheckers, referenceChecker, nil
}

// validationNamespacesFor returns the namespaces a single-object validation
// should run from: the object's own namespace first, followed by every other
// managed namespace the object is exported to. This mirrors the per-namespace
// loop of the background validation (see Validate), so an object gets the same
// result whether it is validated by the background sweep or on demand.
func (in *IstioValidationsService) validationNamespacesFor(vInfo *validationInfo, cluster string, own *models.Namespace, objectGVK schema.GroupVersionKind, object string) []models.Namespace {
	namespaces := []models.Namespace{*own}

	// Only VirtualServices, DestinationRules and ServiceEntries support exportTo;
	// other objects are not visible outside their own namespace.
	if objectGVK != kubernetes.VirtualServices && objectGVK != kubernetes.DestinationRules && objectGVK != kubernetes.ServiceEntries {
		return namespaces
	}

	clusterIstioConfig := vInfo.clusterInfo.istioConfig
	if clusterIstioConfig == nil {
		return namespaces
	}

	if objectGVK == kubernetes.ServiceEntries {
		for _, entry := range clusterIstioConfig.ServiceEntries {
			if entry.Namespace != own.Name || entry.Name != object {
				continue
			}
			visibility := vInfo.serviceEntryVisibility()
			for _, ns := range vInfo.nsMap[cluster] {
				if ns.Name == own.Name {
					continue
				}
				if _, managed := vInfo.clusterInfo.rootNamespaces[ns.Name]; managed && visibility.isVisible(entry, ns.Name) {
					namespaces = append(namespaces, ns)
				}
			}
			break
		}
		return namespaces
	}

	exportTo, found := objectExportTo(clusterIstioConfig, objectGVK, own.Name, object)
	if !found {
		// The object is not in the cluster config yet (e.g. the config cache has
		// not caught up with a recent change); fall back to the own namespace only.
		return namespaces
	}

	// Mesh-wide default exportTo for the object's namespace, if configured.
	var meshExportTo []string
	if vInfo.mesh != nil {
		if nsMeshConfig := vInfo.mesh.BuildNamespaceToMeshConfig(cluster, []string{own.Name})[own.Name]; nsMeshConfig != nil {
			switch objectGVK {
			case kubernetes.VirtualServices:
				meshExportTo = nsMeshConfig.DefaultVirtualServiceExportTo
			case kubernetes.DestinationRules:
				meshExportTo = nsMeshConfig.DefaultDestinationRuleExportTo
			case kubernetes.ServiceEntries:
				meshExportTo = nsMeshConfig.DefaultServiceExportTo
			}
		}
	}

	for _, ns := range vInfo.nsMap[cluster] {
		if ns.Name == own.Name {
			continue
		}
		if _, managed := vInfo.clusterInfo.rootNamespaces[ns.Name]; !managed {
			continue
		}
		if in.isExportedObjectIncluded(exportTo, meshExportTo, own.Name, vInfo, ns.Name) {
			namespaces = append(namespaces, ns)
		}
	}

	return namespaces
}

// objectExportTo returns the exportTo of the given object and whether the object
// was found in the cluster-wide config list.
func objectExportTo(configList *models.IstioConfigList, objectGVK schema.GroupVersionKind, namespace, object string) ([]string, bool) {
	switch objectGVK {
	case kubernetes.VirtualServices:
		for _, vs := range configList.VirtualServices {
			if vs.Namespace == namespace && vs.Name == object {
				return vs.Spec.ExportTo, true
			}
		}
	case kubernetes.DestinationRules:
		for _, dr := range configList.DestinationRules {
			if dr.Namespace == namespace && dr.Name == object {
				return dr.Spec.ExportTo, true
			}
		}
	case kubernetes.ServiceEntries:
		for _, se := range configList.ServiceEntries {
			if se.Namespace == namespace && se.Name == object {
				return se.Spec.ExportTo, true
			}
		}
	}
	return nil, false
}

func runObjectCheckers(ctx context.Context, objectCheckers []checkers.ObjectChecker, conf *config.Config, perObjectIgnores models.ObjectIgnoreValidations) models.IstioValidations {
	objectTypeValidations := models.IstioValidations{}

	// Run checks for each IstioObject type
	for _, objectChecker := range objectCheckers {
		objectTypeValidations.MergeValidations(runObjectChecker(ctx, conf, objectChecker))
	}

	objectTypeValidations.StripIgnoredChecks(conf, perObjectIgnores)

	return objectTypeValidations
}

func buildObjectIgnoreValidations(vInfo *validationInfo, cluster string) models.ObjectIgnoreValidations {
	perObjectIgnores := models.ObjectIgnoreValidations{}
	if vInfo.clusterInfo != nil {
		if vInfo.clusterInfo.istioConfig != nil {
			perObjectIgnores.Merge(vInfo.clusterInfo.istioConfig.ObjectIgnoreValidations(cluster))
		}
		perObjectIgnores.Merge(models.BuildServiceIgnoreValidations(vInfo.clusterInfo.services, cluster))
	}
	if workloadsPerNamespace, ok := vInfo.wlMap[cluster]; ok {
		perObjectIgnores.Merge(models.BuildWorkloadIgnoreValidations(workloadsPerNamespace, cluster))
	}
	return perObjectIgnores
}

func runObjectChecker(ctx context.Context, conf *config.Config, objectChecker checkers.ObjectChecker) models.IstioValidations {
	// tracking the time it takes to execute the Check
	theType := fmt.Sprintf("%T", objectChecker)
	promtimer := internalmetrics.GetCheckerProcessingTimePrometheusTimer(theType)
	defer internalmetrics.ObserveDurationAndLogResults(
		ctx,
		conf,
		promtimer,
		"CheckerProcessingTime",
		map[string]string{"obj": theType},
		"Object validation checker time")
	return objectChecker.Check()
}

func runObjectReferenceChecker(ctx context.Context, conf *config.Config, referenceChecker ReferenceChecker) models.IstioReferencesMap {
	// tracking the time it takes to execute the Check
	theRef := fmt.Sprintf("%T", referenceChecker)
	promtimer := internalmetrics.GetCheckerProcessingTimePrometheusTimer(theRef)
	defer internalmetrics.ObserveDurationAndLogResults(
		ctx,
		conf,
		promtimer,
		"CheckerProcessingTime",
		map[string]string{"ref": theRef},
		"Reference validation checker time")
	return referenceChecker.References()
}

// collectKnownTrustDomains gathers all trust domains and aliases across every
// cluster so that the principals checker can distinguish between principals
// referencing a known-but-missing SA (KIA0106) and those referencing a
// completely foreign trust domain that Kiali cannot validate (KIA0108).
func collectKnownTrustDomains(mesh *models.Mesh, clusters []string, configuredIdentityDomain string) []string {
	seen := map[string]struct{}{}
	for _, cluster := range clusters {
		idDomain := ResolveClusterIdentityDomain(mesh, cluster, configuredIdentityDomain)
		td := strings.TrimPrefix(idDomain, "svc.")
		seen[td] = struct{}{}
		for _, alias := range ResolveClusterTrustDomainAliases(mesh, cluster) {
			seen[alias] = struct{}{}
		}
	}
	return slices.Collect(maps.Keys(seen))
}

// getServiceAccounts gets SA information given the namespaces and workloads for a given cluster.
// trustDomainAliases are additional trust domains (from MeshConfig.TrustDomainAliases) that
// Istio treats as equivalent to the primary trust domain. Entries are generated for both the
// primary domain and each alias so that AuthorizationPolicy principals referencing any of them
// are validated correctly.
func (in *IstioValidationsService) getServiceAccounts(
	namespaces []models.Namespace,
	workloadsMap map[string]models.Workloads,
	identityDomain string,
	trustDomainAliases []string,
) []string {
	serviceAccounts := map[string]bool{}
	istioDomain := strings.TrimPrefix(identityDomain, "svc.")

	domains := []string{istioDomain}
	for _, alias := range trustDomainAliases {
		if alias != istioDomain {
			domains = append(domains, alias)
		}
	}

	for _, ns := range namespaces {
		workloads := workloadsMap[ns.Name]
		for _, w := range workloads {
			for _, sAccountName := range w.ServiceAccountNames {
				for _, domain := range domains {
					saFullName := fmt.Sprintf("%s/ns/%s/sa/%s", domain, ns.Name, sAccountName)
					serviceAccounts[saFullName] = true
				}
			}
		}
	}
	return slices.Collect(maps.Keys(serviceAccounts))
}

// buildImportScope returns the Sidecar egress import scope for the namespace under validation.
// Ambient namespaces skip Sidecar filtering (Sidecar does not apply to ambient workloads).
func (in *IstioValidationsService) buildImportScope(vInfo *validationInfo, nsNames []string, identityDomain string) common.ImportScope {
	if vInfo.nsInfo == nil || vInfo.nsInfo.namespace == nil {
		return common.ImportScope{}
	}
	namespace := vInfo.nsInfo.namespace.Name
	cluster := vInfo.clusterInfo.cluster
	if namespace == "" {
		return common.ImportScope{}
	}
	if namespaces := vInfo.nsMap[cluster]; models.Namespaces(namespaces).IsNamespaceAmbient(namespace, cluster) {
		return common.ImportScope{}
	}

	rootNS := ""
	if vInfo.clusterInfo.rootNamespaces != nil {
		rootNS = vInfo.clusterInfo.rootNamespaces[namespace]
	}
	// Use cluster-wide Sidecars so EffectiveSidecar can fall back to the root
	// namespace Sidecar (nsInfo.Sidecars currently copies all cluster Sidecars, but
	// clusterInfo is the authoritative source for cross-namespace resolution).
	var sidecars []*networking_v1.Sidecar
	if vInfo.clusterInfo.istioConfig != nil {
		sidecars = vInfo.clusterInfo.istioConfig.Sidecars
	}
	return common.NewImportScope(namespace, rootNS, sidecars, nsNames, identityDomain)
}

// setNamespaceIstioConfig assumes the following are set:
//
//	vInfo.clusterInfo.istioConfig
//	vInfo.nsInfo.namespace
//
// It takes the clusterInfoConfig and calculates the namespace config information. It sets:
//
//	vInfo.nsInfo.istioConfig
//	vInfo.nsInfo.mtlsDetails
//	vInfo.nsInfo.rbacDetails
func (in *IstioValidationsService) setNamespaceIstioConfig(
	vInfo *validationInfo,
) error {
	var namespaceIstioConfigList models.IstioConfigList
	var mtlsDetails kubernetes.MTLSDetails
	var rbacDetails kubernetes.RBACDetails

	clusterIstioConfig := vInfo.clusterInfo.istioConfig

	// Filter VS
	filteredVSs := in.filterVSExportToNamespaces(clusterIstioConfig.VirtualServices, vInfo)
	namespaceIstioConfigList.VirtualServices = append(namespaceIstioConfigList.VirtualServices, filteredVSs...)

	// Filter DR
	filteredDRs := in.filterDRExportToNamespaces(kubernetes.FilterAutogeneratedDestinationRules(clusterIstioConfig.DestinationRules), vInfo)
	namespaceIstioConfigList.DestinationRules = append(namespaceIstioConfigList.DestinationRules, filteredDRs...)
	mtlsDetails.DestinationRules = append(mtlsDetails.DestinationRules, filteredDRs...)

	// Filter SE
	filteredSEs := in.filterSEExportToNamespaces(clusterIstioConfig.ServiceEntries, vInfo)
	namespaceIstioConfigList.ServiceEntries = append(namespaceIstioConfigList.ServiceEntries, filteredSEs...)

	// All Gateways
	namespaceIstioConfigList.Gateways = append(namespaceIstioConfigList.Gateways, kubernetes.FilterAutogeneratedGateways(clusterIstioConfig.Gateways)...)

	// All K8sGateways
	namespaceIstioConfigList.K8sGateways = append(namespaceIstioConfigList.K8sGateways, clusterIstioConfig.K8sGateways...)

	// All K8sHTTPRoutes
	namespaceIstioConfigList.K8sHTTPRoutes = append(namespaceIstioConfigList.K8sHTTPRoutes, clusterIstioConfig.K8sHTTPRoutes...)

	// All K8sGRPCRoutes
	namespaceIstioConfigList.K8sGRPCRoutes = append(namespaceIstioConfigList.K8sGRPCRoutes, clusterIstioConfig.K8sGRPCRoutes...)

	// All K8sInferencePools
	namespaceIstioConfigList.K8sInferencePools = append(namespaceIstioConfigList.K8sInferencePools, clusterIstioConfig.K8sInferencePools...)

	// All K8sReferenceGrants
	namespaceIstioConfigList.K8sReferenceGrants = append(namespaceIstioConfigList.K8sReferenceGrants, clusterIstioConfig.K8sReferenceGrants...)

	// All Sidecars
	namespaceIstioConfigList.Sidecars = append(namespaceIstioConfigList.Sidecars, clusterIstioConfig.Sidecars...)

	// All RequestAuthentications
	namespaceIstioConfigList.RequestAuthentications = append(namespaceIstioConfigList.RequestAuthentications, clusterIstioConfig.RequestAuthentications...)

	// All Telemetries (needed by AmbientPolicyChecker for Ambient L7 checks)
	namespaceIstioConfigList.Telemetries = append(namespaceIstioConfigList.Telemetries, clusterIstioConfig.Telemetries...)

	// All WasmPlugins (needed by AmbientPolicyChecker for Ambient L7 checks)
	namespaceIstioConfigList.WasmPlugins = append(namespaceIstioConfigList.WasmPlugins, clusterIstioConfig.WasmPlugins...)

	// All WorkloadEntries
	namespaceIstioConfigList.WorkloadEntries = append(namespaceIstioConfigList.WorkloadEntries, clusterIstioConfig.WorkloadEntries...)

	// All WorkloadGroups
	namespaceIstioConfigList.WorkloadGroups = append(namespaceIstioConfigList.WorkloadGroups, clusterIstioConfig.WorkloadGroups...)

	in.filterPeerAuths(vInfo, &mtlsDetails, clusterIstioConfig.PeerAuthentications)
	in.filterAuthPolicies(vInfo, &rbacDetails, clusterIstioConfig.AuthorizationPolicies)

	vInfo.nsInfo.istioConfig = &namespaceIstioConfigList
	vInfo.nsInfo.mtlsDetails = &mtlsDetails
	vInfo.nsInfo.rbacDetails = &rbacDetails

	return nil
}

func (in *IstioValidationsService) filterPeerAuths(vInfo *validationInfo, mtlsDetails *kubernetes.MTLSDetails, peerAuths []*security_v1.PeerAuthentication) {
	namespace := vInfo.nsInfo.namespace.Name
	rootNs := vInfo.clusterInfo.rootNamespaces[namespace]
	for _, pa := range peerAuths {
		if rootNs != "" && pa.Namespace == rootNs {
			mtlsDetails.MeshPeerAuthentications = append(mtlsDetails.MeshPeerAuthentications, pa)
		}
		if pa.Namespace == namespace || namespace == "" {
			mtlsDetails.PeerAuthentications = append(mtlsDetails.PeerAuthentications, pa)
		}
	}
}

func (in *IstioValidationsService) filterAuthPolicies(vInfo *validationInfo, rbacDetails *kubernetes.RBACDetails, authPolicies []*security_v1.AuthorizationPolicy) {
	namespace := vInfo.nsInfo.namespace.Name
	for _, ap := range authPolicies {
		if ap.Namespace == namespace || namespace == "" {
			rbacDetails.AuthorizationPolicies = append(rbacDetails.AuthorizationPolicies, ap)
		}
	}
}

func (in *IstioValidationsService) filterVSExportToNamespaces(vsList []*networking_v1.VirtualService, vInfo *validationInfo) []*networking_v1.VirtualService {
	if vInfo.nsInfo.namespace.Name == "" {
		return kubernetes.FilterAutogeneratedVirtualServices(vsList)
	}
	cluster := vInfo.clusterInfo.cluster
	var nsMeshConfigs map[string]*models.MeshConfig
	if vInfo.mesh != nil {
		nsNames := make([]string, 0, len(vsList))
		for _, vs := range vsList {
			nsNames = append(nsNames, vs.Namespace)
		}
		nsMeshConfigs = vInfo.mesh.BuildNamespaceToMeshConfig(cluster, nsNames)
	}

	var result []*networking_v1.VirtualService
	for _, vs := range vsList {
		if kubernetes.IsAutogenerated(vs.Name) {
			continue
		}
		var meshExportTo []string
		if nsMeshConfigs != nil && nsMeshConfigs[vs.Namespace] != nil {
			meshExportTo = nsMeshConfigs[vs.Namespace].DefaultVirtualServiceExportTo
		}
		// When no mesh config is found (unmanaged namespace), meshExportTo stays nil.
		// isExportedObjectIncluded treats empty exportTo + empty meshExportTo as
		// "exported to all namespaces", matching Istio's default behavior.
		if in.isExportedObjectIncluded(vs.Spec.ExportTo, meshExportTo, vs.Namespace, vInfo, vInfo.nsInfo.namespace.Name) {
			result = append(result, vs)
		}
	}
	return result
}

func (in *IstioValidationsService) filterDRExportToNamespaces(dr []*networking_v1.DestinationRule, vInfo *validationInfo) []*networking_v1.DestinationRule {
	if vInfo.nsInfo.namespace.Name == "" {
		return dr
	}
	cluster := vInfo.clusterInfo.cluster
	var nsMeshConfigs map[string]*models.MeshConfig
	if vInfo.mesh != nil {
		nsNames := make([]string, 0, len(dr))
		for _, d := range dr {
			nsNames = append(nsNames, d.Namespace)
		}
		nsMeshConfigs = vInfo.mesh.BuildNamespaceToMeshConfig(cluster, nsNames)
	}

	var result []*networking_v1.DestinationRule
	for _, d := range dr {
		var meshExportTo []string
		if nsMeshConfigs != nil && nsMeshConfigs[d.Namespace] != nil {
			meshExportTo = nsMeshConfigs[d.Namespace].DefaultDestinationRuleExportTo
		}
		if in.isExportedObjectIncluded(d.Spec.ExportTo, meshExportTo, d.Namespace, vInfo, vInfo.nsInfo.namespace.Name) {
			result = append(result, d)
		}
	}
	return result
}

// filterSEExportToNamespaces supplies only ServiceEntries visible to the current
// requester. Declaration checks use the unfiltered cluster list separately.
func (in *IstioValidationsService) filterSEExportToNamespaces(se []*networking_v1.ServiceEntry, vInfo *validationInfo) []*networking_v1.ServiceEntry {
	if vInfo.nsInfo.namespace == nil {
		return se
	}
	visibility := vInfo.serviceEntryVisibility()
	var result []*networking_v1.ServiceEntry
	for _, entry := range se {
		if visibility.isVisible(entry, vInfo.nsInfo.namespace.Name) {
			result = append(result, entry)
		}
	}
	return result
}

// isExportedObjectIncluded returns whether an object living in objectNamespace and
// carrying the given exportTo (or the mesh default one) is visible from
// viewerNamespace.
func (in *IstioValidationsService) isExportedObjectIncluded(exportTo []string, meshExportTo []string, objectNamespace string, vInfo *validationInfo, viewerNamespace string) bool {
	// Ambient mode namespace does not support ExportTo, so export only to own namespace
	cluster := vInfo.clusterInfo.cluster
	allNamespaces := vInfo.nsMap[cluster]
	if isAmbient(allNamespaces, objectNamespace) {
		return objectNamespace == viewerNamespace
	}
	if len(exportTo) == 0 {
		// using mesh defaultExportTo values
		exportTo = meshExportTo
	}
	if len(exportTo) > 0 {
		for _, exportToNs := range exportTo {
			// take only namespaces where it is exported to, or if it is exported to all namespaces, or export to own namespace
			if checkExportTo(exportToNs, viewerNamespace, objectNamespace, allNamespaces) {
				return true
			}
		}
	} else {
		// no exportTo field, means object exported to all namespaces
		return true
	}
	return false
}

// filterIstioConfigByManagedNamespaces keeps Istio configs from namespaces that are managed by
// a control plane on this cluster, as well as configs from namespaces that are not managed by
// ANY control plane. Istio processes configs from all namespaces (unless discovery selectors
// restrict this), so configs in non-injected namespaces can still affect the mesh and must not
// be silently dropped. Only configs from namespaces that belong to a DIFFERENT control plane
// in a multi-primary setup would ideally be excluded, but that scoping is handled later by the
// per-namespace export-to filters.
func filterIstioConfigByManagedNamespaces(config *models.IstioConfigList, mesh *models.Mesh, cluster string, namespaces []string) {
	if mesh == nil {
		return
	}
	managed := mesh.BuildNamespaceToMeshConfig(cluster, namespaces)
	allowedSet := make(map[string]struct{})
	for ns := range managed {
		allowedSet[ns] = struct{}{}
	}

	// Also allow namespaces that appear in the config objects but aren't managed by any CP.
	// These could contain valid configs (ServiceEntries, DestinationRules, etc.) that affect
	// mesh traffic even though the namespace itself doesn't have injection enabled.
	for _, ns := range config.Namespaces() {
		if _, alreadyAllowed := allowedSet[ns]; !alreadyAllowed {
			if _, err := mesh.ControlPlaneForNamespace(cluster, ns); err != nil {
				allowedSet[ns] = struct{}{}
			}
		}
	}

	allowedNames := slices.Collect(maps.Keys(allowedSet))

	config.AuthorizationPolicies = kubernetes.FilterByNamespaceNames(config.AuthorizationPolicies, allowedNames)
	config.DestinationRules = kubernetes.FilterByNamespaceNames(config.DestinationRules, allowedNames)
	config.Gateways = kubernetes.FilterByNamespaceNames(config.Gateways, allowedNames)
	config.K8sGateways = kubernetes.FilterByNamespaceNames(config.K8sGateways, allowedNames)
	config.K8sGRPCRoutes = kubernetes.FilterByNamespaceNames(config.K8sGRPCRoutes, allowedNames)
	config.K8sHTTPRoutes = kubernetes.FilterByNamespaceNames(config.K8sHTTPRoutes, allowedNames)
	config.K8sInferencePools = kubernetes.FilterByNamespaceNames(config.K8sInferencePools, allowedNames)
	config.K8sReferenceGrants = kubernetes.FilterByNamespaceNames(config.K8sReferenceGrants, allowedNames)
	config.PeerAuthentications = kubernetes.FilterByNamespaceNames(config.PeerAuthentications, allowedNames)
	config.RequestAuthentications = kubernetes.FilterByNamespaceNames(config.RequestAuthentications, allowedNames)
	config.ServiceEntries = kubernetes.FilterByNamespaceNames(config.ServiceEntries, allowedNames)
	config.Sidecars = kubernetes.FilterByNamespaceNames(config.Sidecars, allowedNames)
	config.Telemetries = kubernetes.FilterByNamespaceNames(config.Telemetries, allowedNames)
	config.VirtualServices = kubernetes.FilterByNamespaceNames(config.VirtualServices, allowedNames)
	config.TrafficExtensions = kubernetes.FilterByNamespaceNames(config.TrafficExtensions, allowedNames)
	config.WasmPlugins = kubernetes.FilterByNamespaceNames(config.WasmPlugins, allowedNames)
	config.WorkloadEntries = kubernetes.FilterByNamespaceNames(config.WorkloadEntries, allowedNames)
	config.WorkloadGroups = kubernetes.FilterByNamespaceNames(config.WorkloadGroups, allowedNames)
}

// buildNamespaceToExportTo precomputes namespace -> DefaultServiceExportTo for unique service namespaces.
// Delegates to Mesh.BuildNamespaceToExportTo after extracting namespace names from the service list.
func buildNamespaceToExportTo(mesh *models.Mesh, cluster string, services []core_v1.Service) map[string][]string {
	nsNames := make([]string, 0, len(services))
	for _, svc := range services {
		nsNames = append(nsNames, svc.Namespace)
	}
	return mesh.BuildNamespaceToExportTo(cluster, nsNames)
}

// setNonLocalMTLSConfig updates vInfo.nsInfo.mtlsDetails.EnabledAutoMtls based on the control plane
// that manages the namespace being validated (multi-primary support).
func (in *IstioValidationsService) setNonLocalMTLSConfig(vInfo *validationInfo) error {
	if vInfo.nsInfo == nil || vInfo.nsInfo.mtlsDetails == nil {
		return nil
	}
	cluster, namespace := "", ""
	if vInfo.clusterInfo != nil {
		cluster = vInfo.clusterInfo.cluster
	}
	if vInfo.nsInfo.namespace != nil {
		namespace = vInfo.nsInfo.namespace.Name
	}
	// Istio defaults enableAutoMtls to true when unset. Reuse autoMTLSFromMesh so KIA0105
	// matches the Namespaces TLS badge and does not false-positive on inherited mesh PERMISSIVE.
	vInfo.nsInfo.mtlsDetails.EnabledAutoMtls = autoMTLSFromMesh(vInfo.mesh, cluster, namespace)
	return nil
}

func (in *IstioValidationsService) isGatewayToNamespace(vInfo *validationInfo) (bool, error) {
	cluster := vInfo.clusterInfo.cluster
	namespace := vInfo.nsInfo.namespace.Name
	// Error ignored: unmanaged namespaces have no CP — default to false (conservative).
	cp, _ := vInfo.mesh.ControlPlaneForNamespace(cluster, namespace)
	if cp == nil {
		return false, nil
	}
	return cp.IsGatewayToNamespace, nil
}

func (in *IstioValidationsService) isPolicyAllowAny(vInfo *validationInfo) (bool, error) {
	cluster := vInfo.clusterInfo.cluster
	namespace := vInfo.nsInfo.namespace.Name
	// Error ignored: unmanaged namespaces have no CP — default to false (REGISTRY_ONLY).
	cp, _ := vInfo.mesh.ControlPlaneForNamespace(cluster, namespace)
	if cp == nil {
		return false, nil
	}
	if cp.MeshConfig != nil && cp.MeshConfig.OutboundTrafficPolicy != nil {
		return cp.MeshConfig.OutboundTrafficPolicy.Mode == istiov1alpha1.MeshConfig_OutboundTrafficPolicy_ALLOW_ANY, nil
	}
	return false, nil
}

func checkExportTo(exportToNs string, currentNamespace string, ownNs string, allNamespaces []models.Namespace) bool {
	// check if namespaces where it is exported to, or if it is exported to all namespaces, or export to own namespace
	// when exported to non-existing namespace, consider it to show validation error
	return exportToNs == "*" ||
		exportToNs == currentNamespace ||
		(exportToNs == "." && ownNs == currentNamespace) ||
		(exportToNs != "." && exportToNs != "*" && !exists(allNamespaces, exportToNs))
}

func exists(namespaces []models.Namespace, namespace string) bool {
	return sliceutil.Some(namespaces, func(ns models.Namespace) bool { return ns.Name == namespace })
}

func isAmbient(namespaces []models.Namespace, namespace string) bool {
	ns := sliceutil.Find(namespaces, func(ns models.Namespace) bool { return ns.Name == namespace })
	return ns != nil && ns.IsAmbient
}

// newAmbientPolicyChecker centralizes Ambient policy checker setup for both
// full-resource and single-object validation pipelines.
func newAmbientPolicyChecker(
	cluster string,
	namespaces models.Namespaces,
	workloadsPerNamespace map[string]models.Workloads,
	authorizationPolicies []*security_v1.AuthorizationPolicy,
	istioConfigList *models.IstioConfigList,
	services []core_v1.Service,
	identityDomain string,
) checkers.AmbientPolicyChecker {
	checker := checkers.AmbientPolicyChecker{
		AuthorizationPolicies: authorizationPolicies,
		Cluster:               cluster,
		IdentityDomain:        identityDomain,
		Namespaces:            namespaces,
		Services:              services,
		WorkloadsPerNamespace: workloadsPerNamespace,
	}
	if istioConfigList != nil {
		checker.DestinationRules = istioConfigList.DestinationRules
		checker.RequestAuthentications = istioConfigList.RequestAuthentications
		checker.Telemetries = istioConfigList.Telemetries
		checker.VirtualServices = istioConfigList.VirtualServices
		checker.WasmPlugins = istioConfigList.WasmPlugins
	}
	return checker
}

func getNsNames(nss []models.Namespace) []string {
	// Pre-existing bug fix: was make([]string, len(nss)) which pre-fills with
	// empty strings, then append added real names after them. Use length 0 with
	// capacity so append starts at index 0.
	names := make([]string, 0, len(nss))
	for _, ns := range nss {
		names = append(names, ns.Name)
	}
	return names
}
