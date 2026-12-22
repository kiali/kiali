package business

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apps_v1 "k8s.io/api/apps/v1"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/istio/istiotest"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util/certtest"
)

type fakeForwarder struct {
	kubernetes.UserClientInterface
	testURL string
}

func (f *fakeForwarder) ForwardGetRequest(_, _ string, _ int, path string) ([]byte, error) {
	return f.get(context.Background(), path)
}

func (f *fakeForwarder) WithPodPortForward(namespace, podName string, _ int, run func(*core_v1.Pod, kubernetes.ForwardedGet) error) error {
	pod, err := f.GetPod(namespace, podName)
	if err != nil {
		return err
	}
	return run(pod, f.get)
}

func (f *fakeForwarder) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.testURL+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

func istiodTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	synczBytes := kubernetes.ReadFile(t, "../tests/data/registry/registry-syncz.json")

	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/debug/syncz":
			_, _ = w.Write(synczBytes)
		case "/version":
			_, _ = io.WriteString(w, "1.28.0")
		case "/debug", "/ready":
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "Unexpected request path: "+r.URL.Path, http.StatusInternalServerError)
		}
	}))
	t.Cleanup(testServer.Close)
	return testServer
}

func runningIstiodPod() *core_v1.Pod {
	return &core_v1.Pod{
		ObjectMeta: meta_v1.ObjectMeta{
			Name:      "istiod-123",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "default",
			},
		},
		Status: core_v1.PodStatus{
			Phase: core_v1.PodRunning,
		},
	}
}

func fakeIstiodDeployment(cluster string, manageExternal bool) *apps_v1.Deployment {
	deployment := &apps_v1.Deployment{
		ObjectMeta: meta_v1.ObjectMeta{
			Name:      "istiod",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "default",
			},
		},
		Spec: apps_v1.DeploymentSpec{
			Template: core_v1.PodTemplateSpec{
				Spec: core_v1.PodSpec{
					Containers: []core_v1.Container{
						{
							Name: "discovery",
							Env: []core_v1.EnvVar{
								{
									Name:  "CLUSTER_ID",
									Value: cluster,
								},
							},
						},
					},
				},
			},
		},
	}
	if manageExternal {
		deployment.Spec.Template.Spec.Containers[0].Env = append(deployment.Spec.Template.Spec.Containers[0].Env, core_v1.EnvVar{
			Name:  "EXTERNAL_ISTIOD",
			Value: "true",
		})
	}
	return deployment
}

func TestRefreshIstioCache(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	k8s := kubetest.NewFakeK8sClient(
		runningIstiodPod(),
		fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true),
		kubetest.FakeNamespace("istio-system"),
	)
	// RefreshIstioCache relies on this being set.
	k8s.KubeClusterInfo.Name = conf.KubernetesConfig.ClusterName

	testServer := istiodTestServer(t)
	fakeForwarder := &fakeForwarder{
		UserClientInterface: k8s,
		testURL:             testServer.URL,
	}

	k8sclients := make(map[string]kubernetes.UserClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cf := kubetest.NewFakeClientFactory(conf, k8sclients)
	cache := cache.NewTestingCacheWithFactory(t, cf, *conf)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				Cluster: &models.KubeCluster{
					Name: conf.KubernetesConfig.ClusterName,
				},
				IstiodName:      "istio",
				IstiodNamespace: "istio-system",
				Revision:        "default",
				Status:          kubernetes.ComponentHealthy,
			}},
		},
	}
	cpm := NewControlPlaneMonitor(cache, cf, conf, discovery)
	err := cpm.RefreshIstioCache(context.TODO())
	require.NoError(err)

	// This is a pod that exists in the test data at: "../tests/data/registry/registry-syncz.json"
	podProxyStatus := cache.GetPodProxyStatus("Kubernetes", "beta", "b-client-8b97458bb-tghx9")
	require.NotNil(podProxyStatus)
	assert.Equal("Kubernetes", podProxyStatus.ClusterID)
}

func TestCancelingContextEndsPolling(t *testing.T) {
	conf := config.NewConfig()
	kubernetes.SetConfig(t, *conf)

	k8sclients := map[string]kubernetes.UserClientInterface{conf.KubernetesConfig.ClusterName: kubetest.NewFakeK8sClient()}
	cf := kubetest.NewFakeClientFactory(conf, k8sclients)
	cache := cache.NewTestingCacheWithFactory(t, cf, *conf)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(k8sclients), cache, conf)
	cpm := NewControlPlaneMonitor(cache, cf, conf, discovery)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cpm.PollIstiodForProxyStatus(ctx)
}

func TestPollingPopulatesCache(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()

	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: meta_v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels: map[string]string{
				config.IstioRevisionLabel: "default",
			},
		},
		Data: map[string]string{"mesh": ""},
	}

	testServer := istiodTestServer(t)

	k8s := kubetest.NewFakeK8sClient(
		runningIstiodPod(),
		fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true),
		kubetest.FakeNamespace("istio-system"),
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	k8s.KubeClusterInfo.Name = conf.KubernetesConfig.ClusterName

	fakeForwarder := &fakeForwarder{
		UserClientInterface: k8s,
		testURL:             testServer.URL,
	}

	k8sclients := make(map[string]kubernetes.UserClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cf := kubetest.NewFakeClientFactory(conf, k8sclients)
	cache := cache.NewTestingCacheWithFactory(t, cf, *conf)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(k8sclients), cache, conf)
	cpm := NewControlPlaneMonitor(cache, cf, conf, discovery)
	cpm.pollingInterval = time.Millisecond * 1

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cpm.PollIstiodForProxyStatus(ctx)
	// Cache should be populated after PollIstiod returns because the
	// pump gets primed before polling starts.
	podProxyStatus := cache.GetPodProxyStatus("Kubernetes", "beta", "b-client-8b97458bb-tghx9")
	require.NotNil(podProxyStatus)
}

type istiodPodListCache struct {
	cache.KialiCache
	ctrlclient.Reader
	emptyFirstPodList bool
	podLists          int
}

func (c *istiodPodListCache) GetKubeCache(string) (ctrlclient.Reader, error) {
	return c, nil
}

func (c *istiodPodListCache) List(ctx context.Context, list ctrlclient.ObjectList, opts ...ctrlclient.ListOption) error {
	if _, ok := list.(*core_v1.PodList); ok {
		c.podLists++
		if c.emptyFirstPodList && c.podLists == 1 {
			return nil
		}
	}
	return c.Reader.List(ctx, list, opts...)
}

func TestGetProxyStatusWithRetrySelectsReplicasAgain(t *testing.T) {
	const cluster = "Kubernetes"
	istiodPod := istiodReplica("istiod-replacement", "sha256:1-28-0")
	k8s := kubetest.NewFakeK8sClient(istiodPod)
	k8s.KubeClusterInfo.Name = cluster
	scrapeCache := &istiodPodListCache{Reader: k8s, emptyFirstPodList: true}
	monitor := NewControlPlaneMonitor(scrapeCache, nil, config.NewConfig(), nil)
	client := &fakeForwarder{UserClientInterface: k8s, testURL: istiodTestServer(t).URL}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	status, err := monitor.getProxyStatusWithRetry(ctx, time.Millisecond, client, models.ControlPlane{
		Cluster:         &models.KubeCluster{Name: cluster},
		IstiodNamespace: istiodPod.Namespace,
		Revision:        "default",
	})

	require.NoError(t, err)
	require.NotEmpty(t, status)
	assert.Equal(t, 2, scrapeCache.podLists)
	assert.Equal(t, istiodPod.Name, status[0].Pilot)
	assert.Equal(t, "1.28.0", status[0].ControlPlane.Version)
}

// refreshWithIstiods runs one scrape and returns a proxy status from the syncz fixture
// along with the number of version requests.
func refreshWithIstiods(t *testing.T, reportedVersion string, istiods ...runtime.Object) (*kubernetes.ProxyStatus, int) {
	t.Helper()
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	objects := append([]runtime.Object{
		fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true),
		kubetest.FakeNamespace("istio-system"),
	}, istiods...)
	k8s := kubetest.NewFakeK8sClient(objects...)
	k8s.KubeClusterInfo.Name = conf.KubernetesConfig.ClusterName

	client := &versionedIstiodForwarder{
		UserClientInterface: k8s,
		syncz:               kubernetes.ReadFile(t, "../tests/data/registry/registry-syncz.json"),
		version:             reportedVersion,
	}
	k8sclients := map[string]kubernetes.UserClientInterface{conf.KubernetesConfig.ClusterName: client}
	cf := kubetest.NewFakeClientFactory(conf, k8sclients)
	cache := cache.NewTestingCacheWithFactory(t, cf, *conf)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				IstiodName:      "istio",
				IstiodNamespace: "istio-system",
				Revision:        "default",
				Status:          kubernetes.ComponentHealthy,
			}},
		},
	}
	reader, err := cache.GetKubeCache(conf.KubernetesConfig.ClusterName)
	require.NoError(t, err)
	scrapeCache := &istiodPodListCache{KialiCache: cache, Reader: reader}

	require.NoError(t, NewControlPlaneMonitor(scrapeCache, cf, conf, discovery).RefreshIstioCache(t.Context()))
	require.Equal(t, 1, scrapeCache.podLists, "the scrape and version check should use a single Istiod pod list")

	ps := cache.GetPodProxyStatus("Kubernetes", "beta", "b-client-8b97458bb-tghx9")
	require.NotNil(t, ps)
	return ps, len(client.versionRequests)
}

func istiodReplica(name, imageID string) *core_v1.Pod {
	pod := runningIstiodPod()
	pod.Name = name
	pod.UID = types.UID(name)
	pod.Spec.Containers = []core_v1.Container{{Name: "discovery", Image: "istio/pilot:stable"}}
	pod.Status.ContainerStatuses = []core_v1.ContainerStatus{{
		ImageID: imageID,
		Name:    "discovery",
		State:   core_v1.ContainerState{Running: &core_v1.ContainerStateRunning{}},
	}}
	return pod
}

type versionedIstiodForwarder struct {
	kubernetes.UserClientInterface
	mu              sync.Mutex
	portForwards    int
	syncz           []byte
	unreachablePod  string
	version         string
	versionRequests []string
}

func (f *versionedIstiodForwarder) WithPodPortForward(namespace, podName string, _ int, run func(*core_v1.Pod, kubernetes.ForwardedGet) error) error {
	f.mu.Lock()
	f.portForwards++
	f.mu.Unlock()
	pod, err := f.GetPod(namespace, podName)
	if err != nil {
		return err
	}
	return run(pod, func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case "/debug/syncz":
			if podName == f.unreachablePod {
				return nil, fmt.Errorf("Istiod /debug/syncz is unavailable")
			}
			return f.syncz, nil
		case "/version":
			f.mu.Lock()
			f.versionRequests = append(f.versionRequests, podName)
			f.mu.Unlock()
			if f.version == "" {
				return nil, fmt.Errorf("Istiod /version is unavailable")
			}
			return []byte(f.version), nil
		default:
			return nil, fmt.Errorf("unexpected Istiod request %q", path)
		}
	})
}

func TestRefreshIstioCacheRecordsServingControlPlane(t *testing.T) {
	ps, versionRequests := refreshWithIstiods(t, "1.28.0",
		istiodReplica("istiod-a", "sha256:1-28-0"),
		istiodReplica("istiod-b", "sha256:1-28-0"),
	)

	assert.Equal(t, kubernetes.ProxyControlPlane{Cluster: "Kubernetes", Revision: "default", Version: "1.28.0"}, ps.ControlPlane)
	assert.Equal(t, 1, versionRequests, "the shared image needs only one sample")
}

func TestRefreshIstioCacheMixedIstiodImagesLeaveVersionUnknown(t *testing.T) {
	ps, versionRequests := refreshWithIstiods(t, "1.28.0",
		istiodReplica("istiod-a", "sha256:1-27-3"),
		istiodReplica("istiod-b", "sha256:1-28-0"),
	)

	assert.Equal(t, "default", ps.ControlPlane.Revision)
	assert.Empty(t, ps.ControlPlane.Version)
	assert.Zero(t, versionRequests)
}

func TestRefreshIstioCacheVendorVersionIsNotCompared(t *testing.T) {
	ps, versionRequests := refreshWithIstiods(t, "OSSM_3.0.1-291c5419cf19d2b015e7e5dee970c458fb8f1982-Clean",
		istiodReplica("istiod-a", "sha256:vendor"),
	)

	assert.Empty(t, ps.ControlPlane.Version)
	assert.Equal(t, 1, versionRequests)
}

func TestProxyVersionComparisonAfterIstiodReplacement(t *testing.T) {
	const cluster = "Kubernetes"
	conf := config.NewConfig()
	scrapeCache := &istiodPodListCache{}
	monitor := NewControlPlaneMonitor(scrapeCache, nil, conf, nil)
	controlPlane := models.ControlPlane{
		Cluster:         &models.KubeCluster{Name: cluster},
		IstiodNamespace: "istio-system",
		Revision:        "default",
		Version:         &models.ExternalServiceInfo{Name: "Istio", Version: "1.31.5"},
	}

	scrape := func(t *testing.T, proxyVersion, istiodVersion string, wantVerificationReads int, pods ...runtime.Object) (*models.ProxyVersionComparison, []string) {
		t.Helper()
		k8s := kubetest.NewFakeK8sClient(pods...)
		k8s.KubeClusterInfo.Name = cluster
		scrapeCache.Reader = k8s
		client := &versionedIstiodForwarder{
			UserClientInterface: k8s,
			syncz:               fmt.Appendf(nil, `[{"proxy":"test.default","istio_version":%q}]`, proxyVersion),
			unreachablePod:      "istiod-unreachable",
			version:             istiodVersion,
		}
		statuses, err := monitor.getProxyStatus(t.Context(), client, controlPlane)
		require.NoError(t, err)
		require.NotEmpty(t, statuses)
		assert.Equal(t, len(pods), client.portForwards, "one port-forward per Istiod scrape")
		actions := k8s.Kube().(*kubefake.Clientset).Actions()
		assert.Len(t, actions, len(pods)+wantVerificationReads, "one setup read per pod plus the optional verification read")
		for _, action := range actions {
			assert.True(t, action.Matches("get", "pods"))
		}
		return proxyVersionComparison(statuses[0]), client.versionRequests
	}

	old := istiodReplica("istiod-old", "sha256:old")
	comparison, requests := scrape(t, "1.31.5", "1.31.5", 1, old)
	require.Equal(t, models.ProxyVersionMatch, comparison.State)
	require.Equal(t, []string{old.Name}, requests)

	replacement := istiodReplica("istiod-new", "sha256:new")
	unreachable := istiodReplica("istiod-unreachable", "sha256:new")
	comparison, requests = scrape(t, "1.32.1", "1.32.1", 1, unreachable, replacement)
	assert.Equal(t, models.ProxyVersionMatch, comparison.State)
	assert.Equal(t, "1.32.1", comparison.ControlPlaneVersion)
	assert.Equal(t, []string{replacement.Name}, requests)

	// A proxy that still reports the old version should show real skew, without another request.
	sameImage := istiodReplica("istiod-same-image", "sha256:new")
	comparison, requests = scrape(t, "1.31.5", "", 0, sameImage)
	assert.Equal(t, models.ProxyVersionSkew, comparison.State)
	assert.Empty(t, requests)

	following := istiodReplica("istiod-following", "sha256:following")
	comparison, requests = scrape(t, "1.32.2", "", 0, following)
	assert.Equal(t, models.ProxyVersionUnknown, comparison.State)
	assert.Equal(t, models.ProxyVersionReasonControlPlaneVersionMissing, comparison.Reason)
	assert.Equal(t, "1.32.2", comparison.ProxyVersion)
	assert.Equal(t, []string{following.Name}, requests)

	// Syncz still works while the unsuccessful version lookup is backed off.
	comparison, requests = scrape(t, "1.32.2", "", 0, following)
	assert.Equal(t, models.ProxyVersionUnknown, comparison.State)
	assert.Empty(t, requests)
}

func TestProxyVersionComparisonRejectsStaleIstiodSnapshot(t *testing.T) {
	const cluster = "Kubernetes"
	snapshot := istiodReplica("istiod", "sha256:old")
	scrapeCache := &istiodPodListCache{Reader: kubetest.NewFakeK8sClient(snapshot)}
	monitor := NewControlPlaneMonitor(scrapeCache, nil, config.NewConfig(), nil)
	controlPlane := models.ControlPlane{
		Cluster:         &models.KubeCluster{Name: cluster},
		IstiodNamespace: snapshot.Namespace,
		Revision:        "default",
	}
	scrape := func(t *testing.T, live *core_v1.Pod, release string, wantPodReads, wantVersionRequests int) *models.ProxyVersionComparison {
		t.Helper()
		k8s := kubetest.NewFakeK8sClient(live)
		k8s.KubeClusterInfo.Name = cluster
		client := &versionedIstiodForwarder{
			UserClientInterface: k8s,
			syncz:               fmt.Appendf(nil, `[{"proxy":"test.default","istio_version":%q,"cluster_sent":"nonce","cluster_acked":"nonce"}]`, release),
			version:             release,
		}
		statuses, err := monitor.getProxyStatus(t.Context(), client, controlPlane)
		require.NoError(t, err)
		require.Len(t, statuses, 1)
		assert.Equal(t, "Synced", castProxyStatus(statuses[0], true).CDS)
		assert.Equal(t, 1, client.portForwards)
		assert.Len(t, k8s.Kube().(*kubefake.Clientset).Actions(), wantPodReads)
		assert.Len(t, client.versionRequests, wantVersionRequests)
		return proxyVersionComparison(statuses[0])
	}

	require.Equal(t, models.ProxyVersionMatch, scrape(t, snapshot, "1.31.5", 2, 1).State)

	restarted := istiodReplica(snapshot.Name, "sha256:new")
	replaced := snapshot.DeepCopy()
	replaced.UID = "replacement"
	for _, live := range []*core_v1.Pod{restarted, replaced} {
		comparison := scrape(t, live, "1.32.1", 1, 0)
		assert.Equal(t, models.ProxyVersionUnknown, comparison.State)
		assert.Equal(t, models.ProxyVersionReasonControlPlaneVersionMissing, comparison.Reason)
		assert.Equal(t, "1.32.1", comparison.ProxyVersion)
	}
}

func TestReadIstiodReleaseVersionRejectsChangedImage(t *testing.T) {
	snapshot := istiodReplica("istiod-restarted", "sha256:old")
	live := istiodReplica(snapshot.Name, "sha256:new")
	client := kubetest.NewFakeK8sClient(live)
	get := func(ctx context.Context, path string) ([]byte, error) {
		require.Equal(t, "/version", path)
		return []byte("1.32.1"), nil
	}

	version, err := readIstiodReleaseVersion(t.Context(), client, snapshot, get)
	require.ErrorContains(t, err, "changed during version lookup")
	assert.Empty(t, version)
}
