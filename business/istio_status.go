package business

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/observability"
	"github.com/kiali/kiali/prometheus/internalmetrics"
	"github.com/kiali/kiali/util"
	"github.com/kiali/kiali/util/httputil"
	"github.com/kiali/kiali/util/sliceutil"
)

func NewIstioStatusService(
	cache cache.KialiCache,
	conf *config.Config,
	discovery istio.MeshDiscovery,
	homeClusterSAClient kubernetes.ClientInterface,
	tracing *TracingService,
	userClients map[string]kubernetes.UserClientInterface,
	workloads *WorkloadService,
	health *HealthService,
	namespace *NamespaceService,
) IstioStatusService {
	return IstioStatusService{
		cache:               cache,
		conf:                conf,
		discovery:           discovery,
		health:              health,
		homeClusterSAClient: homeClusterSAClient,
		namespace:           namespace,
		tracing:             tracing,
		userClients:         userClients,
		workloads:           workloads,
	}
}

// IstioStatusService deals with fetching istio/kubernetes component status
type IstioStatusService struct {
	// The global kiali cache. This should be passed into the IstioStatusService rather than created inside of it.
	cache               cache.KialiCache
	conf                *config.Config
	discovery           istio.MeshDiscovery
	health              *HealthService
	homeClusterSAClient kubernetes.ClientInterface
	namespace           *NamespaceService
	tracing             *TracingService
	userClients         map[string]kubernetes.UserClientInterface
	workloads           *WorkloadService
}

func (iss *IstioStatusService) GetStatus(ctx context.Context) (kubernetes.IstioComponentStatus, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "GetStatus",
		observability.Attribute("package", "business"),
	)
	defer end()

	if !iss.conf.ExternalServices.Istio.ComponentStatuses.Enabled {
		return kubernetes.IstioComponentStatus{}, nil
	}

	// When Istio API is disabled we cannot query istiod for component health, but we still
	// want to resolve clusters to support queries about clusters.
	// Use the health cache (workload health for the control plane namespace) when available.
	if !iss.conf.ExternalServices.Istio.IstioAPIEnabled {
		mesh, err := iss.discovery.Mesh(ctx)
		if err != nil {
			return nil, err
		}
		result := kubernetes.IstioComponentStatus{}
		seen := make(map[string]bool)
		for _, cp := range mesh.ControlPlanes {
			var cpStatus string
			if cp.Cluster != nil {
				cpStatus = iss.GetNamespaceStatus(ctx, cp.Cluster.Name, cp.IstiodNamespace)
			}
			if cp.Cluster != nil && !seen[cp.Cluster.Name] {
				seen[cp.Cluster.Name] = true
				meshId := getMeshId(&cp)
				result = append(result, kubernetes.ComponentStatus{
					Cluster:   cp.Cluster.Name,
					Name:      cp.IstiodName,
					Namespace: cp.IstiodNamespace,
					Status:    cpStatus,
					IsCore:    true,
					MeshId:    meshId,
				})
			}
			for _, cl := range cp.ManagedClusters {
				if cl != nil && !seen[cl.Name] {
					seen[cl.Name] = true
					result = append(result, kubernetes.ComponentStatus{
						Cluster: cl.Name,
						Name:    "istiod",
						Status:  cpStatus,
						IsCore:  true,
					})
				}
			}
		}
		return result, nil
	}

	if istioStatus, ok := iss.cache.GetIstioStatus(); ok {
		return iss.filterStatusForUser(ctx, istioStatus)
	}

	// Fetch mesh once and build lookup maps to avoid repeated calls
	mesh, err := iss.discovery.Mesh(ctx)
	if err != nil {
		return nil, err
	}

	// Build efficient lookup maps
	namespaceMeshMap := iss.buildNamespaceMeshMap(mesh)

	result := kubernetes.IstioComponentStatus{}

	for cluster := range iss.userClients {
		ics, err := iss.getIstioComponentStatus(ctx, cluster, mesh, namespaceMeshMap)
		if err != nil {
			// istiod should be running
			return nil, err
		}
		result.Merge(ics)
	}

	// for local cluster only get addons
	result.Merge(iss.getAddonComponentStatus(ctx, iss.conf.KubernetesConfig.ClusterName))

	iss.cache.SetIstioStatus(result)

	return iss.filterStatusForUser(ctx, result)
}

// filterStatusForUser removes the status entries the requesting user cannot
// see. The autodiscovered gateways are tenant data — they live in arbitrary
// namespaces and the shared status and gateway caches hold them SA-wide — so
// a namespace-bearing entry outside the control-plane namespaces is kept
// only when the user can access its namespace in its cluster. Control-plane
// entries are kept for every user: the control plane's status is mesh-wide
// information Kiali exposes deliberately, like the mesh endpoints do. The
// istiod namespaces discovered from the mesh exempt only the cluster that
// hosts the control plane — a same-named namespace in another cluster is
// ordinary tenant space and is not exempt — while the configured component
// namespaces are a deliberate global exemption (the operator declares them
// by name, without cluster identity). Entries without a namespace (addons,
// managed-cluster istiod placeholders) disclose no namespace and are kept.
func (iss *IstioStatusService) filterStatusForUser(ctx context.Context, status kubernetes.IstioComponentStatus) (kubernetes.IstioComponentStatus, error) {
	if len(status) == 0 {
		return status, nil
	}
	accessible, err := iss.namespace.GetNamespaces(ctx)
	if err != nil {
		return nil, err
	}
	accessiblePairs := make(map[string]struct{}, len(accessible))
	for _, ns := range accessible {
		accessiblePairs[models.ClusterNamespaceKey(ns.Cluster, ns.Name)] = struct{}{}
	}

	mesh, err := iss.discovery.Mesh(ctx)
	if err != nil {
		return nil, err
	}
	// Discovered control-plane namespaces are cluster-scoped: a namespace
	// that hosts a control plane in one cluster may be an ordinary tenant
	// namespace in another, and must not exempt the latter's entries.
	controlPlanePairs := make(map[string]struct{})
	for _, cp := range mesh.ControlPlanes {
		if cp.Cluster != nil && cp.IstiodNamespace != "" {
			controlPlanePairs[models.ClusterNamespaceKey(cp.Cluster.Name, cp.IstiodNamespace)] = struct{}{}
		}
	}
	// Configured component namespaces are a deliberate global exemption:
	// the operator declares them by name, without cluster identity.
	configuredNamespaces := make(map[string]struct{})
	for _, ns := range getComponentNamespaces(iss.conf) {
		configuredNamespaces[ns] = struct{}{}
	}

	filtered := make(kubernetes.IstioComponentStatus, 0, len(status))
	for _, component := range status {
		if component.Namespace == "" {
			filtered = append(filtered, component)
			continue
		}
		if _, ok := controlPlanePairs[models.ClusterNamespaceKey(component.Cluster, component.Namespace)]; ok {
			filtered = append(filtered, component)
			continue
		}
		if _, ok := configuredNamespaces[component.Namespace]; ok {
			filtered = append(filtered, component)
			continue
		}
		if _, ok := accessiblePairs[models.ClusterNamespaceKey(component.Cluster, component.Namespace)]; ok {
			filtered = append(filtered, component)
		}
	}
	return filtered, nil
}

func (iss *IstioStatusService) getIstioComponentStatus(ctx context.Context, cluster string, mesh *models.Mesh, namespaceMeshMap namespaceMeshMap) (kubernetes.IstioComponentStatus, error) {
	// Fetching workloads from component namespaces
	// If there's some explicit config then use that. Otherwise autodiscover.
	if len(iss.conf.ExternalServices.Istio.ComponentStatuses.Components) > 0 {
		log.Trace("Istio components config set. Using this instead of autodetecting components.")
		workloads, err := iss.getComponentNamespacesWorkloads(ctx, cluster)
		if err != nil {
			return kubernetes.IstioComponentStatus{}, err
		}

		return iss.getStatusOf(workloads, cluster, namespaceMeshMap), nil
	}

	log.Trace("Istio components config not set. Autodetecting components.")

	var istiodStatus kubernetes.IstioComponentStatus
	isManaged := false
	for _, cp := range mesh.ControlPlanes {
		if cp.Cluster.Name == cluster {
			// Get mesh ID for this specific control plane
			cpMeshId := getMeshId(&cp)
			istiodStatus = append(istiodStatus, kubernetes.ComponentStatus{
				Cluster:   cp.Cluster.Name,
				Name:      cp.IstiodName,
				Namespace: cp.IstiodNamespace,
				Status:    cp.Status,
				IsCore:    true,
				MeshId:    cpMeshId,
			})
		}
		for _, cl := range cp.ManagedClusters {
			if cl.Name == cluster {
				isManaged = true
				break
			}
		}
	}

	// Ignore istiod status for a mgmt cluster (external kiali)
	if mesh.ExternalKiali == nil || cluster != mesh.ExternalKiali.Cluster.Name {
		// if no control plane and no any other control plane which manages this cluster
		if len(istiodStatus) == 0 && !isManaged {
			// Since istiod is not found and we don't have namespace information,
			// and a cluster can have multiple meshes, we cannot determine the mesh ID.
			// Leave mesh ID empty.
			istiodStatus = append(istiodStatus, kubernetes.ComponentStatus{
				Cluster:   cluster,
				Name:      "istiod",
				Namespace: "",
				Status:    kubernetes.ComponentNotFound,
				IsCore:    true,
				MeshId:    "",
			})
		}
	}

	// Autodiscover gateways.
	allGateways, err := iss.workloads.GetGateways(ctx)
	if err != nil {
		// Don't error on gateways since they are non-essential.
		log.Debugf("Unable to get gateway workloads when building istio component status. Cluster: %s. Err: %s", cluster, err)
		return istiodStatus, nil
	}
	gateways := sliceutil.Filter(allGateways, func(gw *models.Workload) bool {
		return gw.Cluster == cluster
	})

	// Get mesh ID for each gateway based on its namespace
	for _, gateway := range gateways {
		gatewayMeshId := namespaceMeshMap[makeNamespaceKey(gateway.Cluster, gateway.Namespace)]
		istiodStatus = append(istiodStatus, kubernetes.ComponentStatus{
			Cluster:   gateway.Cluster,
			Name:      gateway.Name,
			Namespace: gateway.Namespace,
			Status:    GetWorkloadStatus(*gateway),
			IsCore:    false,
			MeshId:    gatewayMeshId,
		})
	}

	return istiodStatus, nil
}

func (iss *IstioStatusService) getComponentNamespacesWorkloads(ctx context.Context, cluster string) ([]*models.Workload, error) {
	var wg sync.WaitGroup

	nss := map[string]bool{}
	wls := make([]*models.Workload, 0)

	comNs := getComponentNamespaces(iss.conf)

	wlChan := make(chan []*models.Workload, len(comNs))
	errChan := make(chan error, len(comNs))

	for _, n := range comNs {
		if !nss[n] {
			wg.Add(1)
			nss[n] = true

			go func(ctx context.Context, n string, wliChan chan []*models.Workload, errChan chan error) {
				defer wg.Done()
				var wls models.Workloads
				var err error
				wls, err = iss.workloads.GetNamespaceWorkloads(ctx, cluster, n, "")
				wliChan <- wls
				errChan <- err
			}(ctx, n, wlChan, errChan)
		}
	}

	wg.Wait()

	close(wlChan)
	close(errChan)
	for err := range errChan {
		if err != nil {
			return nil, err
		}
	}

	for wl := range wlChan {
		if wl != nil {
			wls = append(wls, wl...)
		}
	}

	return wls, nil
}

func getComponentNamespaces(conf *config.Config) []string {
	nss := make([]string, 0)

	// Adding Istio Components namespaces
	externalServices := conf.ExternalServices
	for _, cmp := range externalServices.Istio.ComponentStatuses.Components {
		if cmp.Namespace != "" {
			nss = append(nss, cmp.Namespace)
		}
	}

	return nss
}

// namespaceMeshMap provides fast lookup from cluster:namespace to meshID
type namespaceMeshMap map[string]string

// getMeshId returns the mesh ID from a control plane's mesh config.
// It uses MeshId if available, otherwise falls back to TrustDomain.
func getMeshId(cp *models.ControlPlane) string {
	if cp == nil || cp.MeshConfig == nil {
		return ""
	}
	meshId := cp.MeshConfig.DefaultConfig.MeshId
	if meshId == "" {
		// MeshId defaults to trust domain in istio if not set.
		meshId = cp.MeshConfig.TrustDomain
	}
	return meshId
}

// GetNamespaceStatus returns the component status (Healthy, NotReady, Unhealthy) for the given
// cluster and namespace by merging app, service, and workload health from the health cache, or
// by computing health on-demand when the cache is disabled.
func (iss *IstioStatusService) GetNamespaceStatus(ctx context.Context, cluster, namespace string) string {
	cachedData, found := iss.cache.GetHealth(cluster, namespace, internalmetrics.HealthTypeNamespace)
	if found && cachedData != nil {
		return iss.mergeCachedHealthToStatus(cachedData)
	}
	// Cache miss: compute on-demand when health service is available (e.g. when health cache is disabled)
	if iss.health != nil {
		criteria := NamespaceHealthCriteria{
			Cluster:        cluster,
			IncludeMetrics: true,
			Namespace:      namespace,
			QueryTime:      util.Clock.Now(),
			RateInterval:   "10m",
		}
		appHealth, appErr := iss.health.GetNamespaceAppHealth(ctx, criteria)
		serviceHealth, svcErr := iss.health.GetNamespaceServiceHealth(ctx, criteria)
		workloadHealth, wkErr := iss.health.GetNamespaceWorkloadHealth(ctx, criteria)
		if appErr != nil && svcErr != nil && wkErr != nil {
			log.Debugf("failed to compute namespace health for %s/%s: app=%v service=%v workload=%v", cluster, namespace, appErr, svcErr, wkErr)
			return kubernetes.ComponentHealthy
		}
		var worst models.HealthStatus
		for _, ah := range appHealth {
			if ah != nil && ah.Status != nil {
				if worst == "" {
					worst = ah.Status.Status
				} else {
					worst = models.MergeHealthStatus(worst, ah.Status.Status)
				}
			}
		}
		for _, sh := range serviceHealth {
			if sh != nil && sh.Status != nil {
				if worst == "" {
					worst = sh.Status.Status
				} else {
					worst = models.MergeHealthStatus(worst, sh.Status.Status)
				}
			}
		}
		for _, wh := range workloadHealth {
			if wh != nil && wh.Status != nil {
				if worst == "" {
					worst = wh.Status.Status
				} else {
					worst = models.MergeHealthStatus(worst, wh.Status.Status)
				}
			}
		}
		return healthStatusToComponentStatus(worst)
	}
	return kubernetes.ComponentHealthy
}

func (iss *IstioStatusService) mergeCachedHealthToStatus(cachedData *models.CachedHealthData) string {
	var worst models.HealthStatus
	for _, ah := range cachedData.AppHealth {
		if ah != nil && ah.Status != nil {
			if worst == "" {
				worst = ah.Status.Status
			} else {
				worst = models.MergeHealthStatus(worst, ah.Status.Status)
			}
		}
	}
	for _, sh := range cachedData.ServiceHealth {
		if sh != nil && sh.Status != nil {
			if worst == "" {
				worst = sh.Status.Status
			} else {
				worst = models.MergeHealthStatus(worst, sh.Status.Status)
			}
		}
	}
	for _, wh := range cachedData.WorkloadHealth {
		if wh != nil && wh.Status != nil {
			if worst == "" {
				worst = wh.Status.Status
			} else {
				worst = models.MergeHealthStatus(worst, wh.Status.Status)
			}
		}
	}
	return healthStatusToComponentStatus(worst)
}

// healthStatusToComponentStatus maps models.HealthStatus to kubernetes component status string.
func healthStatusToComponentStatus(h models.HealthStatus) string {
	switch h {
	case models.HealthStatusHealthy:
		return kubernetes.ComponentHealthy
	case models.HealthStatusNotReady:
		return kubernetes.ComponentNotReady
	case models.HealthStatusFailure, models.HealthStatusDegraded:
		return kubernetes.ComponentUnhealthy
	default:
		return kubernetes.ComponentHealthy
	}
}

// makeNamespaceKey creates a "cluster:namespace" key for namespace-based lookups.
func makeNamespaceKey(cluster, namespace string) string {
	return cluster + ":" + namespace
}

// buildNamespaceMeshMap builds efficient lookup map from mesh data to avoid repeated iterations.
// Handles the hierarchy: multiple clusters -> each cluster can have multiple meshes -> each mesh can have multiple control planes.
func (iss *IstioStatusService) buildNamespaceMeshMap(mesh *models.Mesh) namespaceMeshMap {
	nsMeshMap := make(namespaceMeshMap)

	for _, cp := range mesh.ControlPlanes {
		meshId := getMeshId(&cp)

		// Map control plane namespace (e.g., istio-system) - this is the most reliable mapping
		// Components in the control plane namespace belong to that control plane's mesh
		nsMeshMap[makeNamespaceKey(cp.Cluster.Name, cp.IstiodNamespace)] = meshId
	}

	return nsMeshMap
}

func istioCoreComponents(conf *config.Config) map[string]config.ComponentStatus {
	components := map[string]config.ComponentStatus{}
	cs := conf.ExternalServices.Istio.ComponentStatuses
	for _, c := range cs.Components {
		components[c.AppLabel] = c
	}
	return components
}

func (iss *IstioStatusService) getStatusOf(workloads []*models.Workload, cluster string, namespaceMeshMap namespaceMeshMap) kubernetes.IstioComponentStatus {
	statusComponents := istioCoreComponents(iss.conf)
	isc := kubernetes.IstioComponentStatus{}
	// cf tracks which non-multicluster components (by appLabel) have been found
	cf := map[string]bool{}
	// mcf tracks which multicluster components (by appLabel) have been found and counts instances
	mcf := map[string]int{}
	// Track added components to prevent duplicates: cluster+namespace+name
	addedComponents := make(map[string]bool)

	// Map workloads there by app name
	for _, workload := range workloads {
		appLabelName, hasAppLabel := iss.conf.GetAppLabelName(workload.Labels)
		if !hasAppLabel {
			continue
		}
		appLabel := workload.Labels[appLabelName]
		if appLabel == "" {
			continue
		}

		stat, found := statusComponents[appLabel]
		if !found {
			continue
		}

		// Determine namespace to use
		namespace := workload.Namespace
		if stat.Namespace != "" {
			namespace = stat.Namespace
		}

		// Create unique key for this component to prevent duplicates
		componentKey := strings.Join([]string{cluster, namespace, workload.Name}, ":")
		if addedComponents[componentKey] {
			continue
		}

		if stat.IsMultiCluster {
			mcf[appLabel]++
		} else {
			// Component found
			cf[appLabel] = true
			// @TODO when components exists on remote clusters only but config not marked multicluster
		}

		// Get mesh ID for this component based on its namespace
		componentMeshId := namespaceMeshMap[makeNamespaceKey(cluster, namespace)]

		status := GetWorkloadStatus(*workload)
		// Add status
		isc = append(isc, kubernetes.ComponentStatus{
			Cluster:   cluster,
			Namespace: namespace,
			Name:      workload.Name,
			Status:    status,
			IsCore:    stat.IsCore,
			MeshId:    componentMeshId,
		})
		addedComponents[componentKey] = true

	}

	// Add missing deployments
	componentNotFound := 0
	for comp, stat := range statusComponents {
		if _, found := cf[comp]; !found {
			// @TODO for remote cluster
			// multicluster components should exist on all clusters
			// !mfound || number < len(iss.userClients)
			if _, mfound := mcf[comp]; !mfound {
				componentNotFound += 1
				namespace := ""
				if stat.Namespace != "" {
					namespace = stat.Namespace
				}
				// Get mesh ID for missing component based on its namespace
				componentMeshId := namespaceMeshMap[makeNamespaceKey(cluster, namespace)]
				isc = append(isc, kubernetes.ComponentStatus{
					Cluster:   cluster,
					Namespace: namespace,
					Name:      comp,
					Status:    kubernetes.ComponentNotFound,
					IsCore:    stat.IsCore,
					MeshId:    componentMeshId,
				})
			}
		}
	}

	return isc
}

func GetWorkloadStatus(wl models.Workload) string {
	status := kubernetes.ComponentUnhealthy

	if wl.DesiredReplicas == 0 {
		status = kubernetes.ComponentNotReady
	} else if wl.DesiredReplicas == wl.AvailableReplicas && wl.DesiredReplicas == wl.CurrentReplicas {
		status = kubernetes.ComponentHealthy
	}
	return status
}

func (iss *IstioStatusService) getAddonComponentStatus(ctx context.Context, cluster string) kubernetes.IstioComponentStatus {
	var wg sync.WaitGroup
	wg.Add(5)

	staChan := make(chan kubernetes.IstioComponentStatus, 5)
	extServices := iss.conf.ExternalServices

	// https://github.com/kiali/kiali/issues/6966 - use the well-known Prom healthy endpoint
	if extServices.Prometheus.HealthCheckUrl == "" {
		extServices.Prometheus.HealthCheckUrl = extServices.Prometheus.URL + "/-/healthy"
	}

	ics := kubernetes.IstioComponentStatus{}

	go iss.getAddonStatus(cluster, "prometheus", extServices.Prometheus.Enabled, extServices.Prometheus.IsCore, &extServices.Prometheus.Auth, extServices.Prometheus.URL, extServices.Prometheus.HealthCheckUrl, staChan, &wg)
	go iss.getAddonStatus(cluster, "grafana", extServices.Grafana.Enabled, extServices.Grafana.IsCore, &extServices.Grafana.Auth, extServices.Grafana.InternalURL, extServices.Grafana.HealthCheckUrl, staChan, &wg)
	go iss.getAddonStatus(cluster, "perses", extServices.Perses.Enabled, extServices.Perses.IsCore, &extServices.Perses.Auth, extServices.Perses.InternalURL, extServices.Perses.HealthCheckUrl, staChan, &wg)
	go iss.getTracingStatus(ctx, cluster, "tracing", extServices.Tracing.Enabled, extServices.Tracing.IsCore, staChan, &wg)

	// Custom dashboards may use the main Prometheus config
	customProm := extServices.CustomDashboards.Prometheus
	if customProm.URL == "" {
		customProm = extServices.Prometheus
	}
	go iss.getAddonStatus(cluster, "custom dashboards", extServices.CustomDashboards.Enabled, extServices.CustomDashboards.IsCore, &customProm.Auth, customProm.URL, customProm.HealthCheckUrl, staChan, &wg)

	wg.Wait()

	close(staChan)
	for stat := range staChan {
		ics.Merge(stat)
	}

	return ics
}

func (iss *IstioStatusService) getAddonStatus(cluster string, name string, enabled bool, isCore bool, auth *config.Auth, url string, healthCheckUrl string, staChan chan<- kubernetes.IstioComponentStatus, wg *sync.WaitGroup) {
	defer wg.Done()

	// When the addOn is disabled, don't perform any check
	if !enabled {
		return
	}

	status, _ := iss.probeAddon(cluster, name, isCore, auth, url, healthCheckUrl)
	staChan <- kubernetes.IstioComponentStatus{status}
}

// probeAddon performs a single live addon reachability check and returns the
// resulting component status plus a message describing the failure (empty when
// the addon is healthy). It is the synchronous core shared by the mesh status
// fan-out and by ProbeAddon.
func (iss *IstioStatusService) probeAddon(cluster string, name string, isCore bool, auth *config.Auth, url string, healthCheckUrl string) (kubernetes.ComponentStatus, string) {
	// Take the alternative health check url if present
	if healthCheckUrl != "" {
		url = healthCheckUrl
	}

	if auth.UseKialiToken {
		auth.Token = config.Credential(iss.userClients[cluster].GetToken())
	}

	status := kubernetes.ComponentHealthy
	// Call the addOn service endpoint to find out whether is reachable or not
	_, statusCode, _, err := httputil.HttpGet(url, auth, 10*time.Second, nil, nil, iss.conf)
	var errMsg string
	if err != nil {
		log.Tracef("addon health check failed: name=[%v], url=[%v], code=[%v]", name, url, statusCode)
		status = kubernetes.ComponentUnreachable
		errMsg = fmt.Sprintf("%s health check failed at %s: %v", name, url, err)
	} else if statusCode > 399 {
		log.Tracef("addon health check failed: name=[%v], url=[%v], code=[%v]", name, url, statusCode)
		status = kubernetes.ComponentUnreachable
		errMsg = fmt.Sprintf("%s health check at %s returned status %d", name, url, statusCode)
	}

	return kubernetes.ComponentStatus{
		Cluster: cluster,
		Name:    name,
		Status:  status,
		IsCore:  isCore,
	}, errMsg
}

// ProbeAddon performs a live reachability check of one configured observability
// addon ("prometheus", "grafana", "perses", or "tracing") in the given cluster,
// bypassing the cached mesh component status that the UI shows: the cached
// status can report Healthy long after the addon went down, which is not
// acceptable for diagnostics. Returns the addon status ("Healthy" or
// "Unreachable", or "Unknown" when the addon is disabled or unknown) and a
// message describing the failure when it is not healthy.
func (iss *IstioStatusService) ProbeAddon(ctx context.Context, cluster, name string) (string, string) {
	extServices := iss.conf.ExternalServices

	var status kubernetes.ComponentStatus
	var errMsg string
	switch name {
	case "prometheus":
		prom := extServices.Prometheus
		if !prom.Enabled {
			return "Unknown", fmt.Sprintf("%s is disabled", name)
		}
		healthCheckURL := prom.HealthCheckUrl
		if healthCheckURL == "" {
			// https://github.com/kiali/kiali/issues/6966 - use the well-known Prom healthy endpoint
			healthCheckURL = prom.URL + "/-/healthy"
		}
		status, errMsg = iss.probeAddon(cluster, name, prom.IsCore, &prom.Auth, prom.URL, healthCheckURL)
	case "grafana":
		grafana := extServices.Grafana
		if !grafana.Enabled {
			return "Unknown", fmt.Sprintf("%s is disabled", name)
		}
		status, errMsg = iss.probeAddon(cluster, name, grafana.IsCore, &grafana.Auth, grafana.InternalURL, grafana.HealthCheckUrl)
	case "perses":
		perses := extServices.Perses
		if !perses.Enabled {
			return "Unknown", fmt.Sprintf("%s is disabled", name)
		}
		status, errMsg = iss.probeAddon(cluster, name, perses.IsCore, &perses.Auth, perses.InternalURL, perses.HealthCheckUrl)
	case "tracing":
		if !extServices.Tracing.Enabled {
			return "Unknown", fmt.Sprintf("%s is disabled", name)
		}
		status, errMsg = iss.probeTracing(ctx, cluster, name, extServices.Tracing.IsCore)
	default:
		return "Unknown", fmt.Sprintf("unknown observability addon %q", name)
	}
	return status.Status, errMsg
}

func (iss *IstioStatusService) getTracingStatus(ctx context.Context, cluster string, name string, enabled bool, isCore bool, staChan chan<- kubernetes.IstioComponentStatus, wg *sync.WaitGroup) {
	defer wg.Done()

	if !enabled {
		return
	}

	status, _ := iss.probeTracing(ctx, cluster, name, isCore)
	staChan <- kubernetes.IstioComponentStatus{status}
}

// probeTracing is the synchronous tracing reachability check shared by the mesh
// status fan-out and ProbeAddon.
func (iss *IstioStatusService) probeTracing(ctx context.Context, cluster string, name string, isCore bool) (kubernetes.ComponentStatus, string) {
	accessible, err := iss.tracing.GetStatus(ctx)
	if !accessible {
		log.Errorf("Error fetching availability of the tracing service: %v", err)
		errMsg := fmt.Sprintf("%s is not accessible", name)
		if err != nil {
			errMsg = fmt.Sprintf("%s health check failed: %v", name, err)
		}
		return kubernetes.ComponentStatus{
			Cluster: cluster,
			Name:    name,
			Status:  kubernetes.ComponentUnreachable,
			IsCore:  isCore,
		}, errMsg
	}
	return kubernetes.ComponentStatus{
		Cluster: cluster,
		Name:    name,
		Status:  kubernetes.ComponentHealthy,
		IsCore:  isCore,
	}, ""
}
