package generator

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/errors"

	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/grafana"
	"github.com/kiali/kiali/graph"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/mesh"
	"github.com/kiali/kiali/mesh/appender"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/observability"
	"github.com/kiali/kiali/perses"
	"github.com/kiali/kiali/util/sliceutil"
)

type componentHealthKey struct {
	Cluster   string
	Name      string
	Namespace string
}

func (c componentHealthKey) String() string {
	return c.Name + c.Namespace + c.Cluster
}

// BuildMeshMap must produce a valid MeshMap. It is recommended to use the mesh/util.go definitions for error handling.
func BuildMeshMap(ctx context.Context, o mesh.Options, gi *mesh.GlobalInfo) (mesh.MeshMap, error) {
	var end observability.EndFunc
	ctx, end = observability.StartSpan(ctx, "BuildMeshMap",
		observability.Attribute("package", "generator"),
	)
	defer end()

	_, finalizers := appender.ParseAppenders(o)
	meshMap := mesh.NewMeshMap()

	// get istio status components (istiod, grafana, prometheus, tracing)
	istioStatus, err := gi.IstioStatusGetter.GetStatus(ctx)
	if errors.IsForbidden(err) {
		return nil, err
	} else if err != nil {
		err = fmt.Errorf("when checking the health status of components in the mesh, an error occurred. Please correct the error then try again. Error: %w", err)
	}
	mesh.CheckError(err)

	// convert istio status slice into map
	healthData := map[string]string{}
	for _, data := range istioStatus {
		key := componentHealthKey{Name: data.Name, Namespace: data.Namespace, Cluster: data.Cluster}.String()
		healthData[key] = data.Status
	}

	grafanaHealthKey := componentHealthKey{Name: "grafana", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()
	persesHealthKey := componentHealthKey{Name: "perses", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()

	// get the current status info to determine versions
	var grafanaService *grafana.Service
	if gi.Grafana != nil && healthData[grafanaHealthKey] == kubernetes.ComponentHealthy {
		grafanaService = gi.Grafana
	}
	// get the current status info to determine versions
	var persesService *perses.Service
	if gi.Perses != nil && healthData[persesHealthKey] == kubernetes.ComponentHealthy {
		persesService = gi.Perses
	}
	kialiStatus := mesh.StatusGetter(ctx, gi.Conf, gi.ClientFactory, gi.KialiCache, grafanaService, persesService, gi.PromClient)
	esVersions := make(map[string]string)
	for _, es := range kialiStatus.ExternalServices {
		esVersions[es.Name] = es.Version
	}

	// start by adding istio control planes and the mesh clusters
	meshDef, err := gi.Discovery.Mesh(ctx)
	graph.CheckError(err)

	clusterMap := make(map[string]bool)
	conf := gi.Conf.Obfuscate()
	es := conf.ExternalServices
	hasExternalServices := false // external to the cluster/mesh (or a URL that can't be parsed)

	for _, cp := range meshDef.ControlPlanes {
		// Check if istio namespace is accessible for that cluster
		cpKey := mesh.GetClusterSensitiveKey(cp.Cluster.Name, cp.IstiodNamespace)
		if _, ok := o.AccessibleNamespaces[cpKey]; !ok || gi.KialiCache.IsNamespaceRevoked(cp.Cluster.Name, cp.IstiodNamespace) {
			log.Tracef("No access for control plane %s in %s cluster", cp.IstiodNamespace, cp.Cluster.Name)
			continue
		}
		// Both the Istiod and data-plane nodes serialize this SA-populated metadata.
		cp.ManagedNamespaces = sliceutil.Filter(cp.ManagedNamespaces, func(ns models.Namespace) bool {
			_, visible := o.AccessibleNamespaces[mesh.GetClusterSensitiveKey(ns.Cluster, ns.Name)]
			return visible && !gi.KialiCache.IsNamespaceRevoked(ns.Cluster, ns.Name)
		})
		// add control plane cluster if not already added
		if _, ok := clusterMap[cp.Cluster.Name]; !ok {
			k8sVersion := esVersions[fmt.Sprintf("%s-%s", "Kubernetes", cp.Cluster.Name)]
			if k8sVersion == "" {
				k8sVersion = "Unknown"
			}
			_, _, err := addInfra(meshMap, mesh.InfraTypeCluster, cp.Cluster.Name, "", cp.Cluster.Name, cp.Cluster, k8sVersion, false, "")
			mesh.CheckError(err)
			clusterMap[cp.Cluster.Name] = true
		}

		name := cp.IstiodName

		version := "Unknown"
		if cp.Version != nil {
			version = cp.Version.Version
		}

		healthDataKey := componentHealthKey{Name: cp.IstiodName, Namespace: cp.IstiodNamespace, Cluster: cp.Cluster.Name}.String()
		istiod, _, err := addInfra(meshMap, mesh.InfraTypeIstiod, cp.Cluster.Name, cp.IstiodNamespace, name, cp, version, false, healthData[healthDataKey])
		mesh.CheckError(err)

		if gi.KialiCache.IsControlPlaneNamespaceAmbient(ctx, cp.Cluster.Name, cp.IstiodNamespace, cp.IstiodName) {
			istiod.Metadata[mesh.IsAmbient] = true
		}

		for _, mc := range cp.ManagedClusters {
			// add managed clusters if not already added
			if _, ok := clusterMap[mc.Name]; !ok {
				_, _, err := addInfra(meshMap, mesh.InfraTypeCluster, mc.Name, "", mc.Name, mc, "", false, "")
				mesh.CheckError(err)
				clusterMap[mc.Name] = true
			}

			// Add the managed namespaces for this cluster.
			namespaces := sliceutil.Filter(cp.ManagedNamespaces, func(ns models.Namespace) bool {
				return ns.Cluster == mc.Name
			})
			// We don't want empty dataplane nodes that aren't attached to any controlplane and they also break the UI.
			if len(namespaces) != 0 {
				// sort namespaces by cluster,name. This is more for test data consistency than anything else, but it doesn't hurt
				slices.SortFunc(namespaces, func(a, b models.Namespace) int {
					// Compare first bycluster and then by name
					if cmp := strings.Compare(a.Cluster, b.Cluster); cmp != 0 {
						return cmp
					}
					return strings.Compare(a.Name, b.Name)
				})
				// A managed cluster can use a different tag from the hosting cluster.
				rev := namespaces[0].Revision
				if rev == "" || slices.ContainsFunc(namespaces, func(ns models.Namespace) bool { return ns.Revision != rev }) {
					rev = cp.Revision
				}
				dp, _, err := addInfra(meshMap, mesh.InfraTypeDataPlane, mc.Name, "", "Data Plane", namespaces, rev, false, "")
				graph.CheckError(err)
				istiod.AddEdge(dp)
			}
		}

		// add any Kiali instances and their observability dependencies
		if o.IncludeKiali {
			for _, ki := range cp.Cluster.KialiInstances {
				kiali, _, err := addInfra(meshMap, mesh.InfraTypeKiali, cp.Cluster.Name, ki.Namespace, ki.ServiceName, es.Istio, ki.Version, false, "")
				mesh.CheckError(err)

				if es.Istio.IstioAPIEnabled {
					kiali.AddEdge(istiod)
				}

				// add the Kiali external services...
				extServicesHasExternal, err := addKialiExternalServices(ctx, kiali, false, meshMap, conf, esVersions, healthData, gi)
				mesh.CheckError(err)
				hasExternalServices = hasExternalServices || extServicesHasExternal
			}

			if hasExternalServices {
				_, _, err = addInfra(meshMap, mesh.InfraTypeCluster, mesh.External, "", "External Deployments", nil, "", true, "")
				mesh.CheckError(err)
			}
		}

		// if included, add any waypoints
		if o.IncludeWaypoints {
			ctx = business.ContextWithGatewayWaypointSplitCache(ctx)
			for _, wp := range gi.Business.Workload.GetWaypoints(ctx) {
				// fetch the detail for each waypoint because we need the waypoint workloads and/or services
				criteria := business.WorkloadCriteria{
					Cluster: wp.Cluster, Namespace: wp.Namespace, WorkloadName: wp.Name,
				}
				wp, err = gi.Business.Workload.GetWorkload(ctx, criteria)
				if err != nil {
					// A cluster whose cache cannot serve reads (for example, an
					// authenticated-but-inaccessible remote) must not fail the whole mesh
					// graph: the waypoint is omitted, like any other data this build
					// cannot fetch live, and the rest of the mesh still renders from the
					// retained mesh data. GetWaypoints already skips the same
					// cluster-level failure when building the waypoint list.
					log.Debugf("Error fetching waypoint [%s] in cluster [%s]; omitting it from the mesh graph: %s", criteria.WorkloadName, criteria.Cluster, err.Error())
					continue
				}

				version := resolveMeshWorkloadRevision(meshDef, wp.Cluster, wp.Namespace, wp.Labels)

				infraData := struct {
					Annotations                 map[string]string
					Labels                      map[string]string
					TemplateAnnotations         map[string]string
					TemplateLabels              map[string]string
					WaypointTrafficSplitConfigs []models.GatewayWaypointTrafficSplitConfig `json:"WaypointTrafficSplitConfigs,omitempty"`
				}{
					Annotations:                 wp.Annotations,
					Labels:                      wp.Labels,
					TemplateAnnotations:         wp.TemplateAnnotations,
					TemplateLabels:              wp.TemplateLabels,
					WaypointTrafficSplitConfigs: wp.WaypointTrafficSplitConfigs,
				}

				wpNode, _, err := addInfra(meshMap, mesh.InfraTypeWaypoint, wp.Cluster, wp.Namespace, wp.Name, infraData, version, false, "")
				mesh.CheckError(err)

				// add edge to the managing control plane
				wpVersion, _ := wpNode.Metadata[mesh.Version].(string)
				for _, infraNode := range meshMap {
					if infraNode.InfraType == mesh.InfraTypeIstiod && infraNode.Cluster == wp.Cluster {
						cp := infraNode.Metadata[mesh.InfraData].(models.ControlPlane)
						if cpMatchesRevision(cp, wp.Cluster, wpVersion) {
							infraNode.AddEdge(wpNode)
							break
						}
					}
				}
			}
		}

		// if included, add gateways
		if o.IncludeGateways {
			criteria := business.IstioConfigCriteria{
				IncludeGateways:    true,
				IncludeK8sGateways: true,
			}
			configMap, err := gi.Business.IstioConfig.GetIstioConfigMap(ctx, "", criteria)
			mesh.CheckError(err)

			for cluster, conf := range configMap {
				gwNodes := []*mesh.Node{}
				for _, gw := range conf.Gateways {
					version := resolveMeshWorkloadRevision(meshDef, cluster, gw.Namespace, gw.Labels)
					gwNode, _, err := addInfra(meshMap, mesh.InfraTypeGateway, cluster, gw.Namespace, gw.Name, gw, version, false, "")
					mesh.CheckError(err)
					gwNodes = append(gwNodes, gwNode)
				}
				for _, gw := range conf.K8sGateways {
					// skip waypoints because they are treated independently
					if strings.Contains(strings.ToLower(string(gw.Spec.GatewayClassName)), "waypoint") {
						continue
					}
					version := resolveMeshWorkloadRevision(meshDef, cluster, gw.Namespace, gw.Labels)
					gwNode, _, err := addInfra(meshMap, mesh.InfraTypeGateway, cluster, gw.Namespace, gw.Name, gw, version, false, "")
					mesh.CheckError(err)
					gwNodes = append(gwNodes, gwNode)
				}

				// add edge to the managing control plane
				for _, infraNode := range meshMap {
					if infraNode.InfraType != mesh.InfraTypeIstiod || infraNode.Cluster != cluster {
						continue
					}
					cp := infraNode.Metadata[mesh.InfraData].(models.ControlPlane)
					for _, gwNode := range gwNodes {
						gwVersion, _ := gwNode.Metadata[mesh.Version].(string)
						if cpMatchesRevision(cp, cluster, gwVersion) {
							infraNode.AddEdge(gwNode)
						}
					}
				}
			}
		}
	}

	// Process ztunnels once per cluster after all control planes are added.
	clusters := make([]string, 0, len(clusterMap))
	for cluster := range clusterMap {
		clusters = append(clusters, cluster)
	}
	slices.Sort(clusters)
	for _, cluster := range clusters {
		if !gi.KialiCache.IsAmbientEnabled(ctx, cluster) {
			continue
		}

		ztunnels, err := gi.Business.Workload.GetAllWorkloads(ctx, cluster, fmt.Sprintf("%s=%s", config.IstioAppLabel, config.Ztunnel))
		mesh.CheckError(err)

		for _, ztunnel := range ztunnels {
			var infraData interface{}

			if len(ztunnel.Pods) > 0 {
				// Use the cached dump directly (unfiltered): the mesh graph only uses
				// the ztunnel pod's own Config here, which contains no tenant data.
				dump := gi.KialiCache.GetZtunnelDump(ctx, ztunnel.Cluster, ztunnel.Pods[0].Name)
				// The dump can be huge, just return the config part and defer to the ztunnel workload tab for the other stuff
				if dump != nil {
					infraData = dump.Config
				}
			}

			// if we couldn't fetch a ztunnel config, just return labels and annotation
			if infraData == nil {
				infraData = struct {
					Annotations         map[string]string
					Labels              map[string]string
					TemplateAnnotations map[string]string
					TemplateLabels      map[string]string
				}{
					Annotations:         ztunnel.Annotations,
					Labels:              ztunnel.Labels,
					TemplateAnnotations: ztunnel.TemplateAnnotations,
					TemplateLabels:      ztunnel.TemplateLabels,
				}
			}

			version := models.DefaultRevisionLabel
			hasExplicitRev := false
			if rev, ok := ztunnel.Labels[config.IstioRevisionLabel]; ok && rev != "" {
				version = rev
				hasExplicitRev = true
			}

			istiod := findManagingIstiod(meshMap, ztunnel.Cluster, version, ztunnel.Labels[config.KubernetesVersionLabel])
			if !hasExplicitRev && istiod != nil {
				if cp, ok := istiod.Metadata[mesh.InfraData].(models.ControlPlane); ok {
					version = cp.EffectiveRevision(ztunnel.Cluster)
				}
			}

			ztunnelNode, _, err := addInfra(meshMap, mesh.InfraTypeZtunnel, ztunnel.Cluster, ztunnel.Namespace, ztunnel.Name, infraData, version, false, "")
			mesh.CheckError(err)

			if istiod != nil {
				istiod.AddEdge(ztunnelNode)
			}
		}
	}

	// In local mode, add Kiali as a local infrastructure node since it's not deployed in the cluster
	if o.IncludeKiali && gi.Conf.RunMode == config.RunModeLocal {
		// Check if Kiali hasn't been added yet from any cluster
		kialiExists := false
		for _, node := range meshMap {
			if node.InfraType == mesh.InfraTypeKiali {
				kialiExists = true
				break
			}
		}

		if !kialiExists {
			// Add local Kiali instance
			// keep the existing cluster name, otherwise more changes will be required for metrics and info in a side panel
			cluster := gi.Conf.KubernetesConfig.ClusterName
			namespace := gi.Conf.Deployment.Namespace
			name := gi.Conf.Deployment.InstanceName
			// Get version info - use commit hash or fallback to "local-dev"
			version := "local-dev"
			if buildInfo, ok := debug.ReadBuildInfo(); ok {
				for _, setting := range buildInfo.Settings {
					if setting.Key == "vcs.revision" {
						version = setting.Value
						break
					}
				}
			}

			// Create local Kiali infrastructure data
			localKialiData := struct {
				Mode string `json:"mode"`
				URL  string `json:"url,omitempty"`
				config.IstioConfig
			}{
				Mode:        "local",
				URL:         fmt.Sprintf("http://localhost:%d", gi.Conf.Server.Port),
				IstioConfig: es.Istio,
			}

			kiali, _, err := addInfra(meshMap, mesh.InfraTypeKiali, cluster, namespace, name, localKialiData, version, false, kubernetes.ComponentHealthy)
			mesh.CheckError(err)

			// Connect to control planes if Istio API is enabled
			if es.Istio.IstioAPIEnabled {
				for _, infra := range meshMap {
					if infra.InfraType == mesh.InfraTypeIstiod && infra.Cluster == cluster {
						kiali.AddEdge(infra)
					}
				}
			}

			// add the Kiali external services...
			_, err = addKialiExternalServices(ctx, kiali, true, meshMap, conf, esVersions, healthData, gi)
			mesh.CheckError(err)
			// local Kiali is always considered external, as are the port-forwarded services
			hasExternalServices = true
		}
	}

	if o.IncludeKiali && meshDef.ExternalKiali != nil {
		cluster := meshDef.ExternalKiali.Cluster.Name

		// add external cluster if not already added
		if _, ok := clusterMap[cluster]; !ok {
			k8sVersion := esVersions[fmt.Sprintf("%s-%s", "Kubernetes", cluster)]
			if k8sVersion == "" {
				k8sVersion = "Unknown"
			}
			_, _, err := addInfra(meshMap, mesh.InfraTypeCluster, cluster, "", cluster, cluster, k8sVersion, false, "")
			mesh.CheckError(err)
			clusterMap[cluster] = true
		}

		ek := meshDef.ExternalKiali.Kiali
		kiali, _, err := addInfra(meshMap, mesh.InfraTypeKiali, cluster, ek.Namespace, ek.ServiceName, es.Istio, ek.Version, false, "")
		mesh.CheckError(err)

		if es.Istio.IstioAPIEnabled {
			for _, infra := range meshMap {
				if infra.InfraType == mesh.InfraTypeIstiod {
					kiali.AddEdge(infra)
				}
			}
		}

		// add the Kiali external services...
		extServicesHasExternal, err := addKialiExternalServices(ctx, kiali, false, meshMap, conf, esVersions, healthData, gi)
		mesh.CheckError(err)
		hasExternalServices = hasExternalServices || extServicesHasExternal
	}

	if hasExternalServices {
		_, _, err = addInfra(meshMap, mesh.InfraTypeCluster, mesh.External, "", "External Deployments", nil, "", true, "")
		mesh.CheckError(err)
	}

	// The finalizers can perform final manipulations on the complete graph
	for _, f := range finalizers {
		f.AppendGraph(meshMap, gi, nil)
	}

	return meshMap, nil
}

// resolveMeshWorkloadRevision returns the explicit istio.io/rev label when set on the resource,
// otherwise the effective revision of the ControlPlane managing namespace in cluster, falling
// back to DefaultRevisionLabel.
func resolveMeshWorkloadRevision(meshDef *models.Mesh, cluster, namespace string, labels map[string]string) string {
	if rev, ok := labels[config.IstioRevisionLabel]; ok && rev != "" {
		return rev
	}
	if meshDef != nil {
		if cp, err := meshDef.ControlPlaneForNamespace(cluster, namespace); err == nil && cp != nil {
			return cp.EffectiveRevision(cluster)
		}
	}
	return models.DefaultRevisionLabel
}

// cpMatchesRevision reports whether cp manages a workload or gateway with the given revision
// on cluster, matching either the control plane's effective revision (tag when set) or its
// underlying revision (e.g. when a workload carries an explicit istio.io/rev equal to cp.Revision
// while cp.Tag is set to a tag name).
func cpMatchesRevision(cp models.ControlPlane, cluster, workloadRev string) bool {
	if workloadRev == "" {
		return false
	}
	if cp.EffectiveRevision(cluster) == workloadRev {
		return true
	}
	return cp.Revision != "" && cp.Revision == workloadRev
}

// findManagingIstiod returns the istiod node that manages the given ztunnel workload.
// Control planes whose app.kubernetes.io/version conflicts with ztunnelVersion (when both are set)
// are filtered out before matching by revision or tag.
// When ztunnel carries no explicit revision (DefaultRevisionLabel) and no "default" istiod matches,
// it falls back to Ambient-enabled istiod nodes on the cluster (e.g. Sail Operator custom-named Istio CRs).
// When multiple control planes match, Ambient-enabled istiods are preferred, then (namespace, name).
func findManagingIstiod(meshMap mesh.MeshMap, ztunnelCluster, ztunnelRevision, ztunnelVersion string) *mesh.Node {
	var candidates []*mesh.Node
	var ambientFallbackCandidates []*mesh.Node
	for _, infraNode := range meshMap {
		if infraNode.InfraType != mesh.InfraTypeIstiod || infraNode.Cluster != ztunnelCluster {
			continue
		}
		cp := infraNode.Metadata[mesh.InfraData].(models.ControlPlane)
		if ztunnelVersion != "" && cp.Version != nil && cp.Version.Version != "" && ztunnelVersion != cp.Version.Version {
			continue
		}
		if cpMatchesRevision(cp, ztunnelCluster, ztunnelRevision) {
			candidates = append(candidates, infraNode)
			continue
		}
		if isAmbient, ok := infraNode.Metadata[mesh.IsAmbient].(bool); (ok && isAmbient) || cp.IsAmbient {
			ambientFallbackCandidates = append(ambientFallbackCandidates, infraNode)
		}
	}
	if len(candidates) == 0 && ztunnelRevision == models.DefaultRevisionLabel {
		candidates = ambientFallbackCandidates
	}
	if len(candidates) == 0 {
		return nil
	}
	slices.SortFunc(candidates, func(a, b *mesh.Node) int {
		aAmbient, _ := a.Metadata[mesh.IsAmbient].(bool)
		if cpA, ok := a.Metadata[mesh.InfraData].(models.ControlPlane); ok && cpA.IsAmbient {
			aAmbient = true
		}
		bAmbient, _ := b.Metadata[mesh.IsAmbient].(bool)
		if cpB, ok := b.Metadata[mesh.InfraData].(models.ControlPlane); ok && cpB.IsAmbient {
			bAmbient = true
		}
		if aAmbient != bAmbient {
			if aAmbient {
				return -1
			}
			return 1
		}
		if cmp := strings.Compare(a.Namespace, b.Namespace); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.InfraName, b.InfraName)
	})
	return candidates[0]
}

func addInfra(meshMap mesh.MeshMap, infraType, cluster, namespace, name string, infraData interface{}, version string, isExternal bool, healthData string) (*mesh.Node, bool, error) {
	id, err := mesh.Id(cluster, namespace, name, infraType, version, isExternal)
	if err != nil {
		return nil, false, err
	}

	node, found := meshMap[id]
	if !found {
		newNode := mesh.NewNode(id, mesh.NodeTypeInfra, infraType, cluster, namespace, name)
		node = newNode
		meshMap[id] = node
	}

	node.Metadata["tsHash"] = timeSeriesHash(cluster, namespace, name)

	if infraData != nil {
		node.Metadata[mesh.InfraData] = infraData
	}

	if isExternal {
		node.Metadata[mesh.IsExternal] = true
	}

	if version != "" {
		node.Metadata[mesh.Version] = version
	}

	if healthData != "" {
		node.Metadata[mesh.HealthData] = healthData
	} else {
		node.Metadata[mesh.HealthData] = kubernetes.ComponentHealthy
	}

	return node, found, nil
}

// inMeshUrlRegexp is an array of regex to be matched, in order (most to least restrictive), against external service [inCluster] URLs
// if matching it will capture the namespace and service name.
var inMeshUrlRegexp = []*regexp.Regexp{
	regexp.MustCompile(`^h.+\/\/\d+?\.\d+?\.\d+?\.\d+?.*$`),            // weed out IP-based urls, which we can't use for discovery
	regexp.MustCompile(`^h.+\/\/(.+?)\.(.+?)\.svc\.cluster\.local.*$`), // http://(namespace).(service).svc.cluster.local...
	regexp.MustCompile(`^h.+\/\/(.+?)\.(.+?)[:\/].*$`),                 // http://(namespace).(service):port... or http://(namespace).(service)/...
	regexp.MustCompile(`^h.+\/\/(.+?)\.(.+)$`),                         // http://(namespace).(service)
}

// discoverInfraService tries to determine the cluster and namespace of a service, from its URL. Currently it's only
// targeting internal URLs. If it can't resolve the URL, or it can't fetch the resulting service,
// it assumes the URL is outside the mesh and returns ("", "", true).
func discoverInfraService(url string, ctx context.Context, gi *mesh.GlobalInfo) (cluster, namespace string, isExternal bool) {
	cluster = mesh.External
	isExternal = true
	namespace = ""

	if !graph.IsOK(url) {
		return
	}

	var matches []string
	for _, regexp := range inMeshUrlRegexp {
		matches = regexp.FindStringSubmatch(url)
		if matches != nil {
			break
		}
	}
	if matches == nil || len(matches) != 3 {
		return
	}

	svc, err := gi.Business.Svc.GetService(ctx, gi.Conf.KubernetesConfig.ClusterName, matches[2], matches[1])
	if err != nil {
		return
	}

	return svc.Cluster, svc.Namespace, false
}

// addKialiExternalServices adds external services (Prometheus, Tracing, Grafana, Perses) to a Kiali node
func addKialiExternalServices(ctx context.Context, kiali *mesh.Node, isKialiLocal bool, meshMap mesh.MeshMap, conf config.Config, esVersions map[string]string, healthData map[string]string, gi *mesh.GlobalInfo) (bool, error) {
	es := conf.ExternalServices
	hasExternalServices := false

	// Health data keys
	promHealthKey := componentHealthKey{Name: "prometheus", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()
	tracingHealthKey := componentHealthKey{Name: "tracing", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()
	grafanaHealthKey := componentHealthKey{Name: "grafana", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()
	persesHealthKey := componentHealthKey{Name: "perses", Namespace: "", Cluster: gi.Conf.KubernetesConfig.ClusterName}.String()

	// metrics/prometheus
	var (
		cluster    string
		namespace  string
		isExternal bool
		name       string
		node       *mesh.Node
		err        error
	)

	if conf.ExternalServices.Prometheus.Enabled {
		cluster, namespace, isExternal = discoverInfraService(es.Prometheus.URL, ctx, gi)
		name = "Prometheus"
		isExternal = isExternal || isKialiLocal
		node, _, err = addInfra(meshMap, mesh.InfraTypeMetricStore, cluster, namespace, name, es.Prometheus, esVersions[name], isExternal, healthData[promHealthKey])
		if err != nil {
			return false, err
		}

		kiali.AddEdge(node)
		hasExternalServices = hasExternalServices || isExternal
	}

	if conf.ExternalServices.Tracing.Enabled {
		cluster, namespace, isExternal = discoverInfraService(es.Tracing.InternalURL, ctx, gi)
		name = string(es.Tracing.Provider)
		node, _, err = addInfra(meshMap, mesh.InfraTypeTraceStore, cluster, namespace, name, es.Tracing, esVersions[name], isExternal, healthData[tracingHealthKey])
		if err != nil {
			return false, err
		}

		kiali.AddEdge(node)
		hasExternalServices = hasExternalServices || isExternal
	}

	if conf.ExternalServices.Grafana.Enabled {
		cluster, namespace, isExternal = discoverInfraService(es.Grafana.InternalURL, ctx, gi)
		name = "Grafana"
		node, _, err = addInfra(meshMap, mesh.InfraTypeGrafana, cluster, namespace, name, es.Grafana, esVersions[name], isExternal, healthData[grafanaHealthKey])
		if err != nil {
			return false, err
		}

		kiali.AddEdge(node)
		hasExternalServices = hasExternalServices || isExternal
	}

	if conf.ExternalServices.Perses.Enabled {
		cluster, namespace, isExternal = discoverInfraService(es.Perses.InternalURL, ctx, gi)
		name = "Perses"
		node, _, err = addInfra(meshMap, mesh.InfraTypePerses, cluster, namespace, name, es.Perses, esVersions[name], isExternal, healthData[persesHealthKey])
		if err != nil {
			return false, err
		}

		kiali.AddEdge(node)
		hasExternalServices = hasExternalServices || isExternal
	}

	return hasExternalServices, nil
}

func timeSeriesHash(cluster, namespace, name string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{cluster, namespace, name}, ":"))))
}
