package cache

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/store"
)

func TestSetPodProxyStatusMergesVersionReports(t *testing.T) {
	oldReport := kubernetes.ProxyStatus{
		Pilot: "istiod-a",
		SyncStatus: kubernetes.SyncStatus{
			ClusterID:    "east",
			IstioVersion: "1.31.5",
			ProxyID:      "reviews.bookinfo",
		},
		ControlPlane: kubernetes.ProxyControlPlane{Cluster: "east", Revision: "stable", Version: "1.31.5"},
	}
	sameVersions := oldReport
	sameVersions.Pilot = "istiod-b"

	differentControlPlane := sameVersions
	differentControlPlane.ControlPlane.Revision = "canary"
	differentControlPlane.ControlPlane.Version = "1.32.1"

	differentProxy := sameVersions
	differentProxy.IstioVersion = "1.32.1"

	cases := map[string]struct {
		reports         []*kubernetes.ProxyStatus
		versionConflict bool
		proxyVersion    string
		controlPlane    kubernetes.ProxyControlPlane
	}{
		"matching reports": {
			reports:      []*kubernetes.ProxyStatus{&oldReport, &sameVersions},
			proxyVersion: "1.31.5",
			controlPlane: oldReport.ControlPlane,
		},
		"conflicting control plane versions": {
			reports:         []*kubernetes.ProxyStatus{&oldReport, &differentControlPlane, &sameVersions},
			versionConflict: true,
			proxyVersion:    "1.31.5",
			controlPlane:    kubernetes.ProxyControlPlane{Cluster: "east"},
		},
		"conflicting proxy versions": {
			reports:         []*kubernetes.ProxyStatus{&oldReport, &differentProxy},
			versionConflict: true,
			controlPlane:    oldReport.ControlPlane,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cache := &kialiCacheImpl{proxyStatusStore: store.New[string, *kubernetes.ProxyStatus]()}
			reports := slices.Clone(tc.reports)

			for range 2 {
				cache.SetPodProxyStatus(reports)

				result := cache.GetPodProxyStatus("east", "bookinfo", "reviews")
				require.NotNil(t, result)
				assert.Equal(t, tc.versionConflict, result.VersionConflict)
				assert.Equal(t, tc.proxyVersion, result.IstioVersion)
				assert.Equal(t, tc.controlPlane, result.ControlPlane)
				slices.Reverse(reports)
			}

			cache.SetPodProxyStatus([]*kubernetes.ProxyStatus{&oldReport})
			result := cache.GetPodProxyStatus("east", "bookinfo", "reviews")
			require.NotNil(t, result)
			assert.False(t, result.VersionConflict)
			assert.Equal(t, oldReport.IstioVersion, result.IstioVersion)
			assert.Equal(t, oldReport.ControlPlane, result.ControlPlane)
		})
	}
}

func TestProxyStatusKeySeparatesPodAndNamespace(t *testing.T) {
	assert.NotEqual(t, proxyStatusKey("east", "book", "info"), proxyStatusKey("east", "booki", "nfo"))
}
