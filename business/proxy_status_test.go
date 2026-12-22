package business

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
)

func TestCastProxyStatusNil(t *testing.T) {
	assert.Nil(t, castProxyStatus(nil, true))
}

func TestCastProxyStatusIstioVersion(t *testing.T) {
	cases := map[string]struct {
		istioVersion string
		expected     string
	}{
		"version reported by istiod": {istioVersion: "1.28.0", expected: "1.28.0"},
		"version not reported":       {istioVersion: "", expected: ""},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ps := &kubernetes.ProxyStatus{
				SyncStatus: kubernetes.SyncStatus{
					IstioVersion: tc.istioVersion,
					ClusterSent:  "nonce",
					ClusterAcked: "nonce",
				},
			}

			status := castProxyStatus(ps, true)

			assert.Equal(t, tc.expected, status.IstioVersion)
			assert.Equal(t, "Synced", status.CDS)
		})
	}
}

func TestProxyVersionComparison(t *testing.T) {
	servedBy := func(revision, version string) kubernetes.ProxyControlPlane {
		return kubernetes.ProxyControlPlane{Cluster: "east", Revision: revision, Version: version}
	}
	cases := map[string]struct {
		ps       *kubernetes.ProxyStatus
		state    models.ProxyVersionComparisonState
		reason   string
		revision string
	}{
		"proxy not reported by istiod": {
			ps:     nil,
			state:  models.ProxyVersionUnknown,
			reason: models.ProxyVersionReasonProxyNotConnected,
		},
		"matching versions": {
			ps:       &kubernetes.ProxyStatus{SyncStatus: kubernetes.SyncStatus{IstioVersion: "1.28.0"}, ControlPlane: servedBy("default", "1.28.0")},
			state:    models.ProxyVersionMatch,
			revision: "default",
		},
		"canary pod on a matching older revision has no skew": {
			ps:       &kubernetes.ProxyStatus{SyncStatus: kubernetes.SyncStatus{IstioVersion: "1.27.3"}, ControlPlane: servedBy("canary", "1.27.3")},
			state:    models.ProxyVersionMatch,
			revision: "canary",
		},
		"in-place upgrade skew": {
			ps:       &kubernetes.ProxyStatus{SyncStatus: kubernetes.SyncStatus{IstioVersion: "1.27.3"}, ControlPlane: servedBy("default", "1.28.0")},
			state:    models.ProxyVersionSkew,
			revision: "default",
		},
		"serving istiod version unknown during a rollout": {
			ps:       &kubernetes.ProxyStatus{SyncStatus: kubernetes.SyncStatus{IstioVersion: "1.27.3"}, ControlPlane: servedBy("default", "")},
			state:    models.ProxyVersionUnknown,
			reason:   models.ProxyVersionReasonControlPlaneVersionMissing,
			revision: "default",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			result := proxyVersionComparison(tc.ps)
			assert.Equal(t, tc.state, result.State)
			assert.Equal(t, tc.reason, result.Reason)
			assert.Equal(t, tc.revision, result.ControlPlaneRevision)
		})
	}
}

func TestProxyVersionComparisonWithConflictingIstiodReports(t *testing.T) {
	result := proxyVersionComparison(&kubernetes.ProxyStatus{
		SyncStatus:      kubernetes.SyncStatus{IstioVersion: "1.31.5"},
		VersionConflict: true,
	})

	assert.Equal(t, models.ProxyVersionUnknown, result.State)
	assert.Equal(t, models.ProxyVersionReasonConflictingIstiodReports, result.Reason)
	assert.Equal(t, "1.31.5", result.ProxyVersion)
	assert.Empty(t, result.ControlPlaneVersion)
}

func TestGetPodProxyVersionIstioAPIDisabled(t *testing.T) {
	conf := config.NewConfig()
	conf.ExternalServices.Istio.IstioAPIEnabled = false
	svc := ProxyStatusService{conf: conf}

	result := svc.GetPodProxyVersion("east", "bookinfo", "reviews-v1-abc")

	assert.Equal(t, models.ProxyVersionUnknown, result.State)
	assert.Equal(t, models.ProxyVersionReasonIstioAPIDisabled, result.Reason)
}
