package business

import (
	"context"
	"fmt"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
)

func NewProxyStatusService(conf *config.Config, cache cache.KialiCache, discovery istio.MeshDiscovery, kialiSAClients map[string]kubernetes.ClientInterface, namespace *NamespaceService) ProxyStatusService {
	return ProxyStatusService{
		conf:           conf,
		discovery:      discovery,
		kialiCache:     cache,
		kialiSAClients: kialiSAClients,
		namespace:      namespace,
	}
}

type ProxyStatusService struct {
	conf           *config.Config
	discovery      istio.MeshDiscovery
	kialiCache     cache.KialiCache
	kialiSAClients map[string]kubernetes.ClientInterface
	namespace      *NamespaceService
}

// populatePodProxyStatus derives xDS status and version comparison from the same Istiod poll.
func (in *ProxyStatusService) populatePodProxyStatus(cluster, namespace string, pod *models.Pod, isWaypoint bool) {
	if !isWaypoint && !pod.HasIstioSidecar() {
		return
	}
	if !in.conf.ExternalServices.Istio.IstioAPIEnabled {
		pod.ProxyStatus = nil
		pod.ProxyVersion = models.UnknownProxyVersion(models.ProxyVersionReasonIstioAPIDisabled)
		return
	}

	status := in.kialiCache.GetPodProxyStatus(cluster, namespace, pod.Name)
	pod.ProxyStatus = castProxyStatus(status, !isWaypoint)
	pod.ProxyVersion = proxyVersionComparison(status)
}

func proxyVersionComparison(ps *kubernetes.ProxyStatus) *models.ProxyVersionComparison {
	if ps == nil {
		return models.UnknownProxyVersion(models.ProxyVersionReasonProxyNotConnected)
	}
	comparison := &models.ProxyVersionComparison{
		ProxyVersion:         ps.IstioVersion,
		ControlPlaneVersion:  ps.ControlPlane.Version,
		ControlPlaneRevision: ps.ControlPlane.Revision,
		ControlPlaneCluster:  ps.ControlPlane.Cluster,
	}
	if ps.VersionConflict {
		comparison.State = models.ProxyVersionUnknown
		comparison.Reason = models.ProxyVersionReasonConflictingIstiodReports
		return comparison
	}
	comparison.State, comparison.Reason = models.CompareProxyVersions(ps.IstioVersion, ps.ControlPlane.Version)
	return comparison
}

// castProxyStatus returns a status string depending on the proxyStatus and whether the proxy is subscribed
// See https://github.com/istio/istio/pull/51638/files#diff-fded610aca2639111f0d6b42e18dfc1ce047126340a2d36bb976cfa4c575b984R8
func castProxyStatus(ps *kubernetes.ProxyStatus, isSubscribed bool) *models.ProxyStatus {
	if ps == nil {
		return nil
	}

	return &models.ProxyStatus{
		CDS: xdsStatus(ps.ClusterSent, ps.ClusterAcked, isSubscribed),
		EDS: xdsStatus(ps.EndpointSent, ps.EndpointAcked, isSubscribed),
		LDS: xdsStatus(ps.ListenerSent, ps.ListenerAcked, isSubscribed),
		RDS: xdsStatus(ps.RouteSent, ps.RouteAcked, isSubscribed),

		IstioVersion: ps.IstioVersion,
	}
}

func xdsStatus(sent, acked string, isSubscribed bool) string {
	if sent == "" {
		if isSubscribed {
			return "NOT_SENT"
		}
		return "IGNORED"
	}
	if sent == acked {
		return "Synced"
	}
	// acked will be empty string when there is never Acknowledged
	if acked == "" {
		return "Stale (Never Acknowledged)"
	}
	// Since the Nonce changes to uuid, so there is no more any time diff info
	return "Stale"
}

func (in *ProxyStatusService) GetConfigDump(cluster, namespace, pod string) (models.EnvoyProxyDump, error) {
	kialiSAClient, ok := in.kialiSAClients[cluster]
	if !ok {
		return models.EnvoyProxyDump{}, fmt.Errorf("cluster [%s] not found", cluster)
	}

	dump, err := kialiSAClient.GetConfigDump(namespace, pod)
	return models.EnvoyProxyDump{ConfigDump: dump}, err
}

func (in *ProxyStatusService) GetConfigDumpResourceEntries(ctx context.Context, cluster, namespace, pod, resource string) (*models.EnvoyProxyDump, error) {
	kialiSAClient, ok := in.kialiSAClients[cluster]
	if !ok {
		return nil, fmt.Errorf("cluster [%s] not found", cluster)
	}

	dump, err := kialiSAClient.GetConfigDump(namespace, pod)
	if err != nil {
		return nil, err
	}

	namespaces, err := in.namespace.GetClusterNamespaces(ctx, cluster)
	if err != nil {
		return nil, err
	}

	identityDomain := resolveIdentityDomainWithDiscovery(ctx, in.discovery, cluster, in.conf.ExternalServices.Istio.IstioIdentityDomain)
	return buildDump(dump, resource, namespaces, identityDomain)
}

func buildDump(dump *kubernetes.ConfigDump, resource string, namespaces []models.Namespace, identityDomain string) (*models.EnvoyProxyDump, error) {
	response := &models.EnvoyProxyDump{}
	var err error

	nss := make([]string, 0, len(namespaces))
	for _, ns := range namespaces {
		nss = append(nss, ns.Name)
	}

	switch resource {
	case "clusters":
		summary := &models.Clusters{}
		err = summary.Parse(dump, identityDomain)
		response.Clusters = summary
	case "routes":
		summary := &models.Routes{}
		err = summary.Parse(dump, nss, identityDomain)
		response.Routes = summary
	case "bootstrap":
		summary := &models.Bootstrap{}
		err = summary.Parse(dump)
		response.Bootstrap = summary
	case "listeners":
		summary := &models.Listeners{}
		err = summary.Parse(dump)
		response.Listeners = summary
	}

	return response, err
}
