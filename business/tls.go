package business

import (
	"context"
	"fmt"
	"slices"

	istiov1alpha1 "istio.io/api/mesh/v1alpha1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/observability"
	"github.com/kiali/kiali/util/mtls"
	"github.com/kiali/kiali/util/sliceutil"
)

type TLSService struct {
	businessLayer *Layer
	conf          *config.Config
	discovery     istio.MeshDiscovery
	kialiCache    cache.KialiCache
	userClients   map[string]kubernetes.UserClientInterface
}

const (
	MTLSDisabled               = "MTLS_DISABLED"
	MTLSEnabled                = "MTLS_ENABLED"
	MTLSEnabledExtended        = "MTLS_ENABLED_EXTENDED"
	MTLSNotEnabled             = "MTLS_NOT_ENABLED"
	MTLSPartiallyEnabled       = "MTLS_PARTIALLY_ENABLED"
	MTLSUnset                  = "UNSET"
	MTLSUnsetInheritedDisabled = "UNSET_INHERITED_DISABLED"
	MTLSUnsetInheritedStrict   = "UNSET_INHERITED_STRICT"
	MTLSValidationError        = "MTLS_VALIDATION_ERROR"
)

func (in *TLSService) MeshWidemTLSStatus(ctx context.Context, cluster string, revision string) (models.MTLSStatus, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "MeshWidemTLSStatus",
		observability.Attribute("package", "business"),
		observability.Attribute(observability.TracingClusterTag, cluster),
		observability.Attribute("revision", revision),
	)
	defer end()

	criteria := IstioConfigCriteria{
		IncludeDestinationRules:    true,
		IncludePeerAuthentications: true,
	}

	mesh, err := in.discovery.Mesh(ctx)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	if len(mesh.ControlPlanes) == 0 {
		return models.MTLSStatus{}, fmt.Errorf("no controlplanes found on cluster [%s]", cluster)
	}

	idx := slices.IndexFunc(mesh.ControlPlanes, func(controlPlane models.ControlPlane) bool {
		return (controlPlane.Revision == revision || controlPlane.EffectiveRevision(cluster) == revision) && controlPlane.Cluster.Name == cluster
	})
	if idx == -1 {
		return models.MTLSStatus{}, fmt.Errorf("revision [%s] not found on cluster [%s]", revision, cluster)
	}
	controlPlane := mesh.ControlPlanes[idx]

	// Aggregate mesh-level computation: fetch the raw SA-wide list. The
	// per-user list RBAC filter would drop types the user cannot list
	// (e.g. an empty PeerAuthentication set in the root namespace) and
	// report a wrong mesh-wide status.
	istioConfigList, err := in.businessLayer.IstioConfig.getIstioConfigList(ctx, cluster, cache.ReadableNamespaces(in.conf, in.kialiCache, cluster), criteria)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	namespaces, err := in.businessLayer.Namespace.GetClusterNamespaces(ctx, cluster)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	managedNamespaces := make(map[string]struct{}, len(controlPlane.ManagedNamespaces))
	for _, mns := range controlPlane.ManagedNamespaces {
		mnsCluster := mns.Cluster
		if mnsCluster == "" && controlPlane.Cluster != nil {
			mnsCluster = controlPlane.Cluster.Name
		}
		managedNamespaces[models.ClusterNamespaceKey(mnsCluster, mns.Name)] = struct{}{}
	}

	// Include namespaces managed by this control plane on this cluster (including Ambient namespaces without istio.io/rev),
	// explicit revision matches, and legacy istio-injection=enabled for the default revision.
	namespacesForRevision := sliceutil.Filter(namespaces, func(ns models.Namespace) bool {
		nsCluster := ns.Cluster
		if nsCluster == "" {
			nsCluster = cluster
		}
		_, isManaged := managedNamespaces[models.ClusterNamespaceKey(nsCluster, ns.Name)]
		return isManaged ||
			ns.Revision == revision ||
			ns.Labels[config.IstioRevisionLabel] == revision ||
			(controlPlane.EffectiveRevision(cluster) == models.DefaultRevisionLabel && ns.Labels[config.IstioInjectionLabelName] == models.IstioInjectionEnabledLabelValue)
	})
	namespaceNames := sliceutil.Map(namespacesForRevision, func(ns models.Namespace) string {
		return ns.Name
	})

	pas := kubernetes.FilterByNamespaceNames(istioConfigList.PeerAuthentications, []string{controlPlane.IstiodNamespace})
	drs := kubernetes.FilterByNamespaceNames(istioConfigList.DestinationRules, namespaceNames)

	mtlsStatus := mtls.MtlsStatus{
		PeerAuthentications: pas,
		DestinationRules:    drs,
		AutoMtlsEnabled:     controlPlane.MeshConfig.EnableAutoMtls.Value,
		AllowPermissive:     false,
	}

	// The default is TLSV1_2 unless it's explicitly set to TLSV1_3 so we can ignore AUTO.
	minTLS := istiov1alpha1.MeshConfig_TLSConfig_TLSV1_2
	if controlPlane.MeshConfig != nil && controlPlane.MeshConfig.MeshMTLS != nil &&
		controlPlane.MeshConfig.MeshMTLS.MinProtocolVersion == istiov1alpha1.MeshConfig_TLSConfig_TLSV1_3 {
		minTLS = istiov1alpha1.MeshConfig_TLSConfig_TLSV1_3
	}

	return models.MTLSStatus{
		Status:          mtlsStatus.MeshMtlsStatus().OverallStatus,
		AutoMTLSEnabled: mtlsStatus.AutoMtlsEnabled,
		MinTLS:          minTLS.String(),
	}, nil
}

func (in *TLSService) NamespaceWidemTLSStatus(ctx context.Context, namespace, cluster string) (models.MTLSStatus, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "NamespaceWidemTLSStatus",
		observability.Attribute("package", "business"),
		observability.Attribute(observability.TracingClusterTag, cluster),
		observability.Attribute("namespace", namespace),
	)
	defer end()

	mesh, err := in.discovery.Mesh(ctx)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	allNamespaces, err := in.businessLayer.Namespace.GetClusterNamespaces(ctx, cluster)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	criteria := IstioConfigCriteria{
		IncludeDestinationRules:    true,
		IncludePeerAuthentications: true,
	}

	// Aggregate mesh-level computation: fetch the raw SA-wide list so the
	// mTLS status does not depend on the user's per-type list RBAC. The
	// results are narrowed to the requested namespace below.
	istioConfigList, err := in.businessLayer.IstioConfig.getIstioConfigList(ctx, cluster, cache.ReadableNamespaces(in.conf, in.kialiCache, cluster), criteria)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	pasAll := kubernetes.FilterByNamespaceNames(istioConfigList.PeerAuthentications, []string{namespace})
	rootNamespace := rootNamespaceFromMesh(mesh, cluster, namespace)
	if rootNamespace == namespace {
		pasAll = []*security_v1.PeerAuthentication{}
	}
	pas := in.filterNamespaceWidePeerAuthentications(pasAll)
	allNamespaceNames := sliceutil.Map(allNamespaces, func(ns models.Namespace) string {
		return ns.Name
	})
	drs := kubernetes.FilterByNamespaceNames(istioConfigList.DestinationRules, allNamespaceNames)

	ns, err := in.businessLayer.Namespace.GetClusterNamespace(ctx, namespace, cluster)
	if err != nil {
		return models.MTLSStatus{}, err
	}

	mtlsStatus := mtls.MtlsStatus{
		PeerAuthentications: pas,
		DestinationRules:    drs,
		AutoMtlsEnabled:     autoMTLSFromMesh(mesh, cluster, namespace),
		AllowPermissive:     false,
	}

	status := in.namespaceMTLSOverallStatus(ctx, cluster, namespace, pas, mtlsStatus)
	if status == MTLSUnset {
		var cp *models.ControlPlane
		if mesh != nil {
			cp, _ = mesh.ControlPlaneForNamespace(cluster, namespace)
		}
		status = in.resolveUnsetNamespaceStatus(ctx, cluster, namespace, rootNamespace, ns, cp)
	}

	return models.MTLSStatus{
		Status:          status,
		AutoMTLSEnabled: mtlsStatus.AutoMtlsEnabled,
		Cluster:         cluster,
		Namespace:       namespace,
	}, nil
}

func (in *TLSService) ClusterWideNSmTLSStatus(ctx context.Context, namespaces []models.Namespace, cluster string) ([]models.MTLSStatus, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "ClusterWideNSmTLSStatus",
		observability.Attribute("package", "business"),
		observability.Attribute(observability.TracingClusterTag, cluster),
	)
	defer end()

	result := []models.MTLSStatus{}

	criteria := IstioConfigCriteria{
		IncludeDestinationRules:    true,
		IncludePeerAuthentications: true,
	}

	// Aggregate mesh-level computation: fetch the raw SA-wide list so the
	// per-namespace statuses do not depend on the user's per-type list
	// RBAC. DestinationRules from namespaces the user cannot access can
	// still apply to accessible namespaces (exportTo) and must be seen.
	istioConfigList, err := in.businessLayer.IstioConfig.getIstioConfigList(ctx, cluster, cache.ReadableNamespaces(in.conf, in.kialiCache, cluster), criteria)
	if err != nil {
		return result, err
	}

	mesh, err := in.discovery.Mesh(ctx)
	if err != nil {
		return result, err
	}

	cpForNamespace := make(map[string]*models.ControlPlane, len(namespaces))
	for _, ns := range namespaces {
		if cp, err := mesh.ControlPlaneForNamespace(cluster, ns.Name); err == nil && cp != nil {
			cpForNamespace[ns.Name] = cp
		}
	}

	meshStatusByRevision := in.meshStatusByRevisionForNamespaces(ctx, cluster, namespaces, cpForNamespace)

	for _, namespace := range namespaces {
		pasAll := kubernetes.FilterByNamespaceNames(istioConfigList.PeerAuthentications, []string{namespace.Name})

		cp := cpForNamespace[namespace.Name]
		rootNamespace := ""
		autoMtls := true
		if cp != nil {
			rootNamespace = cp.RootNamespace
			if cp.MeshConfig != nil && cp.MeshConfig.EnableAutoMtls != nil {
				autoMtls = cp.MeshConfig.EnableAutoMtls.Value
			}
		}

		if rootNamespace == namespace.Name {
			pasAll = []*security_v1.PeerAuthentication{}
		}
		pas := in.filterNamespaceWidePeerAuthentications(pasAll)

		mtlsStatus := mtls.MtlsStatus{
			PeerAuthentications: pas,
			DestinationRules:    istioConfigList.DestinationRules,
			AutoMtlsEnabled:     autoMtls,
			AllowPermissive:     false,
		}

		status := in.namespaceMTLSOverallStatus(ctx, cluster, namespace.Name, pas, mtlsStatus)
		if status == MTLSUnset {
			revision := resolveNamespaceRevision(cluster, &namespace, cp)
			status = in.resolveUnsetStatusWithMeshStatus(meshStatusByRevision[revision], cluster, namespace.Name, rootNamespace)
		}

		result = append(result, models.MTLSStatus{
			Status:          status,
			AutoMTLSEnabled: mtlsStatus.AutoMtlsEnabled,
			Cluster:         cluster,
			Namespace:       namespace.Name,
		})
	}

	return result, nil
}

// resolveNamespaceRevision determines the control plane revision for a namespace, preferring explicit
// namespace revision/labels, then the owning ControlPlane's effective revision from mesh discovery
// (e.g. custom-named Sail Operator Ambient Istio CRs or tagged control planes where namespaces have no
// istio.io/rev label), and finally DefaultRevisionLabel.
func resolveNamespaceRevision(cluster string, ns *models.Namespace, cp *models.ControlPlane) string {
	if ns != nil {
		if ns.Revision != "" {
			return ns.Revision
		}
		if ns.Labels != nil {
			if rev := ns.Labels[config.IstioRevisionLabel]; rev != "" {
				return rev
			}
		}
	}
	if cp != nil {
		if effRev := cp.EffectiveRevision(cluster); effRev != "" {
			return effRev
		}
	}
	return models.DefaultRevisionLabel
}

// resolveUnsetNamespaceStatus returns the effective mTLS status when namespace status is UNSET:
// - Control plane (root) namespace: mesh-wide status for its revision.
// - Data plane namespace with mesh in STRICT: MTLS_ENABLED_EXTENDED so the UI shows a closed lock.
func (in *TLSService) resolveUnsetNamespaceStatus(ctx context.Context, cluster, namespace, rootNamespace string, ns *models.Namespace, cp *models.ControlPlane) string {
	revision := resolveNamespaceRevision(cluster, ns, cp)
	meshStatus, err := in.MeshWidemTLSStatus(ctx, cluster, revision)
	if err != nil {
		return MTLSUnset
	}
	return in.resolveUnsetStatusWithMeshStatus(meshStatus.Status, cluster, namespace, rootNamespace)
}

// meshStatusByRevisionForNamespaces returns mesh-wide mTLS status per revision for the given namespaces.
func (in *TLSService) meshStatusByRevisionForNamespaces(ctx context.Context, cluster string, namespaces []models.Namespace, cpForNamespace map[string]*models.ControlPlane) map[string]string {
	revisions := make(map[string]struct{})
	for i := range namespaces {
		rev := resolveNamespaceRevision(cluster, &namespaces[i], cpForNamespace[namespaces[i].Name])
		revisions[rev] = struct{}{}
	}
	out := make(map[string]string, len(revisions))
	for rev := range revisions {
		meshStatus, err := in.MeshWidemTLSStatus(ctx, cluster, rev)
		if err != nil {
			continue
		}
		out[rev] = meshStatus.Status
	}
	return out
}

// resolveUnsetStatusWithMeshStatus returns the effective status when namespace is UNSET given mesh status.
func (in *TLSService) resolveUnsetStatusWithMeshStatus(meshStatus, cluster, namespaceName, rootNamespace string) string {
	if rootNamespace == namespaceName {
		if meshStatus != "" {
			return meshStatus
		}
		return MTLSUnset
	}
	// Namespace has no policy (UNSET) but mesh is STRICT: show "Unset" label with closed lock icon only.
	if meshStatus == MTLSEnabled {
		return MTLSUnsetInheritedStrict
	}
	// Namespace has no policy (UNSET) but mesh is DISABLED: show "Unset" label with disabled-style icon/tooltip.
	if meshStatus == MTLSDisabled {
		return MTLSUnsetInheritedDisabled
	}
	return MTLSUnset
}

func (in *TLSService) namespaceMTLSOverallStatus(ctx context.Context, cluster, namespace string, peerAuthentications []*security_v1.PeerAuthentication, mtlsStatus mtls.MtlsStatus) string {
	// If there are validation errors on any PeerAuthentication in the namespace, surface that as a distinct status.
	// This has priority over UNSET.
	if in.peerAuthenticationHasValidationErrors(cluster, peerAuthentications) {
		return MTLSValidationError
	}

	// Treat the namespace as UNSET when there is no namespace-wide PeerAuthentication that actually defines mTLS.
	// This covers both cases:
	// - no PeerAuthentications at all
	// - PeerAuthentications present but with mtls unset / not specified
	if !in.hasNamespaceWideMTLSPolicy(peerAuthentications) {
		return MTLSUnset
	}

	return mtlsStatus.NamespaceMtlsStatus(namespace, resolveIdentityDomainWithDiscovery(ctx, in.discovery, cluster, in.conf.ExternalServices.Istio.IstioIdentityDomain)).OverallStatus
}

func (in *TLSService) hasNamespaceWideMTLSPolicy(peerAuthentications []*security_v1.PeerAuthentication) bool {
	for _, pa := range peerAuthentications {
		if pa == nil || pa.Spec.Mtls == nil {
			continue
		}

		// If mtls is specified but mode is UNSET, it doesn't actually modify mTLS behavior.
		if pa.Spec.Mtls.Mode.String() != "UNSET" {
			return true
		}
	}
	return false
}

// filterNamespaceWidePeerAuthentications returns only those PeerAuthentications that apply namespace-wide.
// Selector-less PeerAuthentications apply to the entire namespace. Some users/tools may send an explicit
// selector with an empty MatchLabels (which also applies to the whole namespace); treat that as namespace-wide too.
func (in *TLSService) filterNamespaceWidePeerAuthentications(peerAuthentications []*security_v1.PeerAuthentication) []*security_v1.PeerAuthentication {
	filtered := make([]*security_v1.PeerAuthentication, 0, len(peerAuthentications))
	for _, pa := range peerAuthentications {
		if pa == nil {
			continue
		}
		if pa.Spec.Selector == nil {
			filtered = append(filtered, pa)
			continue
		}
		if len(pa.Spec.Selector.MatchLabels) == 0 {
			filtered = append(filtered, pa)
		}
	}
	return filtered
}

func (in *TLSService) peerAuthenticationHasValidationErrors(cluster string, peerAuthentications []*security_v1.PeerAuthentication) bool {
	validations := in.kialiCache.Validations().Items()

	for _, pa := range peerAuthentications {
		if pa == nil {
			continue
		}

		key := models.IstioValidationKey{
			ObjectGVK: kubernetes.PeerAuthentications,
			Name:      pa.Name,
			Namespace: pa.Namespace,
			Cluster:   cluster,
		}

		validation, found := validations[key]
		if !found || validation == nil {
			continue
		}

		if !validation.Valid {
			return true
		}

		for _, check := range validation.Checks {
			if check != nil && check.Severity == models.ErrorSeverity {
				return true
			}
		}
	}

	return false
}

func rootNamespaceFromMesh(mesh *models.Mesh, cluster, namespace string) string {
	if mesh == nil {
		return ""
	}
	cp, err := mesh.ControlPlaneForNamespace(cluster, namespace)
	if err != nil || cp == nil {
		return ""
	}
	return cp.RootNamespace
}

// autoMTLSFromMesh returns whether auto mTLS is enabled for the control plane managing the given namespace.
// Uses ControlPlaneForNamespace to find the correct CP without requiring revision labels.
func autoMTLSFromMesh(mesh *models.Mesh, cluster, namespace string) bool {
	if mesh == nil {
		return true
	}
	cp, err := mesh.ControlPlaneForNamespace(cluster, namespace)
	if err != nil || cp == nil || cp.MeshConfig == nil || cp.MeshConfig.EnableAutoMtls == nil {
		return true
	}
	return cp.MeshConfig.EnableAutoMtls.Value
}
