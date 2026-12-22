package cache

import (
	"strings"

	"github.com/kiali/kiali/kubernetes"
)

func proxyStatusKey(cluster, namespace, pod string) string {
	return cluster + "/" + namespace + "/" + pod
}

type ProxyStatusCache interface {
	SetPodProxyStatus([]*kubernetes.ProxyStatus)
	GetPodProxyStatus(cluster, namespace, pod string) *kubernetes.ProxyStatus
}

func (c *kialiCacheImpl) SetPodProxyStatus(proxyStatus []*kubernetes.ProxyStatus) {
	podProxyByID := make(map[string]*kubernetes.ProxyStatus)
	for _, ps := range proxyStatus {
		if ps != nil {
			// Expected format <pod-name>.<namespace>
			// "proxy": "control-7bcc64d69d-qzsdk.travel-control"
			podId := strings.Split(ps.ProxyID, ".")
			if len(podId) == 2 {
				pod := podId[0]
				ns := podId[1]
				cluster := ps.ClusterID
				key := proxyStatusKey(cluster, ns, pod)
				if previous := podProxyByID[key]; previous != nil {
					ps = mergeProxyVersionReports(previous, ps)
				}
				podProxyByID[key] = ps
			}
		}
	}
	c.proxyStatusStore.Replace(podProxyByID)
}

// mergeProxyVersionReports keeps the version values that the reports agree on.
// Istiods can observe different connections for the same pod during a poll.
func mergeProxyVersionReports(previous, report *kubernetes.ProxyStatus) *kubernetes.ProxyStatus {
	merged := *report
	merged.VersionConflict = previous.VersionConflict || report.VersionConflict
	if previous.IstioVersion != report.IstioVersion {
		merged.IstioVersion = ""
		merged.VersionConflict = true
	}
	if previous.ControlPlane.Version != report.ControlPlane.Version {
		merged.ControlPlane.Version = ""
		merged.VersionConflict = true
	}
	if previous.ControlPlane.Cluster != report.ControlPlane.Cluster {
		merged.ControlPlane.Cluster = ""
	}
	if previous.ControlPlane.Revision != report.ControlPlane.Revision {
		merged.ControlPlane.Revision = ""
	}
	return &merged
}

func (c *kialiCacheImpl) GetPodProxyStatus(cluster, namespace, pod string) *kubernetes.ProxyStatus {
	key := proxyStatusKey(cluster, namespace, pod)
	proxyStatus, found := c.proxyStatusStore.Get(key)
	if !found {
		return nil
	}
	return proxyStatus
}
