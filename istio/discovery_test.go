package istio_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/exp/maps"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	apps_v1 "k8s.io/api/apps/v1"
	authv1 "k8s.io/api/authorization/v1"
	core_v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/cache/cachetest"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/testutils"
	"github.com/kiali/kiali/util/certtest"
	"github.com/kiali/kiali/util/slicetest"
)

func fakeIstiodDeployment(cluster string, manageExternal bool) *apps_v1.Deployment {
	deployment := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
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

func TestGetClustersResolvesTheKialiCluster(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "KialiCluster"

	istioDeploymentMock := apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod",
			Namespace: "istio-system",
		},
		Spec: apps_v1.DeploymentSpec{
			Template: core_v1.PodTemplateSpec{
				Spec: core_v1.PodSpec{
					Containers: []core_v1.Container{
						{
							Env: []core_v1.EnvVar{
								{
									Name:  "CLUSTER_ID",
									Value: "KialiCluster",
								},
								{
									Name:  "PILOT_SCOPE_GATEWAY_TO_NAMESPACE",
									Value: "true",
								},
							},
						},
					},
				},
			},
		},
	}

	sidecarConfigMapMock := core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio-sidecar-injector",
			Namespace: "istio-system",
		},
		Data: map[string]string{
			"values": "{ \"global\": { \"network\": \"kialiNetwork\" } }",
		},
	}

	kialiNs := kubetest.FakeNamespace("foo")

	kialiSvc := []core_v1.Service{
		{
			ObjectMeta: v1.ObjectMeta{
				Annotations: map[string]string{
					"operator-sdk/primary-resource": "kiali-operator/myKialiCR",
					"kiali.io/external-url":         "http://kiali.url.local",
				},
				Labels: map[string]string{
					"app.kubernetes.io/part-of":   "kiali",
					config.KubernetesVersionLabel: "v1.25",
				},
				Name:      "kiali-service",
				Namespace: "foo",
			},
			Spec: core_v1.ServiceSpec{
				Selector: map[string]string{
					"app.kubernetes.io/part-of": "kiali",
				},
			},
		},
	}

	objects := []runtime.Object{
		&istioDeploymentMock,
		&sidecarConfigMapMock,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
		kialiNs,
	}

	for _, obj := range kialiSvc {
		o := obj
		objects = append(objects, &o)
	}

	k8s := kubetest.NewFakeK8sClient(objects...)
	k8s.KubeClusterInfo = kubernetes.ClusterInfo{
		ClientConfig: &rest.Config{
			Host: "http://127.0.0.2:9443",
		},
	}

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	cache := cache.NewTestingCache(t, k8s, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	a := discovery.Clusters()

	require.NotNil(a, "GetClusters returned nil")
	require.Len(a, 1, "GetClusters didn't resolve the Kiali cluster")
	assert.Equal("KialiCluster", a[0].Name, "Unexpected cluster name")
	assert.True(a[0].IsKialiHome, "Kiali cluster not properly marked as such")
	assert.Equal("http://127.0.0.2:9443", a[0].ApiEndpoint)

	require.Len(a[0].KialiInstances, 1, "GetClusters didn't resolve the local Kiali instance")
	assert.Equal("foo", a[0].KialiInstances[0].Namespace, "GetClusters didn't set the right namespace of the Kiali instance")
	assert.Equal("kiali-operator/myKialiCR", a[0].KialiInstances[0].OperatorResource, "GetClusters didn't set the right operator resource of the Kiali instance")
	assert.Equal("http://kiali.url.local", a[0].KialiInstances[0].Url, "GetClusters didn't set the right URL of the Kiali instance")
	assert.Equal("v1.25", a[0].KialiInstances[0].Version, "GetClusters didn't set the right version of the Kiali instance")
	assert.Equal("kiali-service", a[0].KialiInstances[0].ServiceName, "GetClusters didn't set the right service name of the Kiali instance")
}

func TestGetClustersResolvesRemoteClusters(t *testing.T) {
	check := require.New(t)

	conf := config.NewConfig()

	remoteNs := kubetest.FakeNamespaceWithLabels(config.IstioNamespaceDefault, map[string]string{"topology.istio.io/network": "TheRemoteNetwork"})

	kialiSvc := &core_v1.Service{
		ObjectMeta: v1.ObjectMeta{
			Annotations: map[string]string{
				"operator-sdk/primary-resource": "kiali-operator/myKialiCR",
			},
			Labels: map[string]string{
				config.KubernetesVersionLabel: "v1.25",
				"app.kubernetes.io/part-of":   "kiali",
			},
			Name:      "kiali-service",
			Namespace: config.IstioNamespaceDefault,
		},
		Spec: core_v1.ServiceSpec{
			Selector: map[string]string{
				"app.kubernetes.io/part-of": "kiali",
			},
		},
	}

	remoteClient := kubetest.NewFakeK8sClient(remoteNs, kialiSvc)
	remoteClient.KubeClusterInfo = kubernetes.ClusterInfo{
		Name: "KialiCluster",
		ClientConfig: &rest.Config{
			Host: "https://192.168.144.17:123",
			TLSClientConfig: rest.TLSClientConfig{
				CAData: []byte("eAo="),
			},
		},
	}
	clients := map[string]kubernetes.ClientInterface{
		"KialiCluster":                    remoteClient,
		conf.KubernetesConfig.ClusterName: kubetest.NewFakeK8sClient(),
	}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	a := discovery.Clusters()

	remoteCluster := slicetest.FindOrFail(t, a, func(c models.KubeCluster) bool { return c.Name == "KialiCluster" })

	check.NotNil(a, "GetClusters returned nil")
	check.Len(a, 2, "GetClusters didn't resolve the remote clusters")
	check.Equal("KialiCluster", remoteCluster.Name, "Unexpected cluster name")
	check.False(remoteCluster.IsKialiHome, "Remote cluster mistakenly marked as the Kiali home")
	check.Equal("https://192.168.144.17:123", remoteCluster.ApiEndpoint)

	check.Len(remoteCluster.KialiInstances, 1, "GetClusters didn't resolve the remote Kiali instance")
	check.Equal(config.IstioNamespaceDefault, remoteCluster.KialiInstances[0].Namespace, "GetClusters didn't set the right namespace of the Kiali instance")
	check.Equal("kiali-operator/myKialiCR", remoteCluster.KialiInstances[0].OperatorResource, "GetClusters didn't set the right operator resource of the Kiali instance")
	check.Equal("", remoteCluster.KialiInstances[0].Url, "GetClusters didn't set the right URL of the Kiali instance")
	check.Equal("v1.25", remoteCluster.KialiInstances[0].Version, "GetClusters didn't set the right version of the Kiali instance")
	check.Equal("kiali-service", remoteCluster.KialiInstances[0].ServiceName, "GetClusters didn't set the right service name of the Kiali instance")
}

type fakeClusterCache struct {
	cache.KialiCache
	clusters []models.KubeCluster
}

func (f *fakeClusterCache) GetClusters() []models.KubeCluster {
	return f.clusters
}

func (f *fakeClusterCache) SetClusters(clusters []models.KubeCluster) {
	f.clusters = clusters
}

// TestGetClusters verifies that GetClusters is properly caching it's findings and the cached value is being returned.
func TestResolveKialiControlPlaneClusterIsCached(t *testing.T) {
	check := assert.New(t)
	require := require.New(t)

	// Prepare mocks for first time call.
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "KialiCluster"

	istioDeploymentMock := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod",
			Namespace: "foo",
			Labels: map[string]string{
				"app": "istiod",
			},
		},
		Spec: apps_v1.DeploymentSpec{
			Template: core_v1.PodTemplateSpec{
				Spec: core_v1.PodSpec{
					Containers: []core_v1.Container{
						{
							Env: []core_v1.EnvVar{
								{
									Name:  "CLUSTER_ID",
									Value: "KialiCluster",
								},
								{
									Name:  "PILOT_SCOPE_GATEWAY_TO_NAMESPACE",
									Value: "false",
								},
							},
						},
					},
				},
			},
		},
	}

	kialiSvc := &core_v1.Service{
		ObjectMeta: v1.ObjectMeta{
			Annotations: map[string]string{
				"operator-sdk/primary-resource": "kiali-operator/myKialiCR",
			},
			Labels: map[string]string{
				config.KubernetesVersionLabel: "v1.25",
				"app.kubernetes.io/part-of":   "kiali",
			},
			Name:      "kiali-service",
			Namespace: "foo",
		},
		Spec: core_v1.ServiceSpec{
			Selector: map[string]string{
				"app.kubernetes.io/part-of": "kiali",
			},
		},
	}

	// Create a MeshService and invoke GetClusters. This should cache the result.
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("foo"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
		istioDeploymentMock,
		kialiSvc,
	)
	cache := cache.NewTestingCache(t, k8s, *conf)
	getClustersCache := &fakeClusterCache{KialiCache: cache}
	discovery := istio.NewDiscovery(map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}, getClustersCache, conf)
	result := discovery.Clusters()
	require.NotNil(result)
	require.Len(result, 1)
	check.Equal("KialiCluster", result[0].Name) // Sanity check. Rest of values are tested in TestGetClustersResolvesTheKialiCluster
	// Check that the cache now has clusters populated.
	check.Len(getClustersCache.clusters, 1)

	result = discovery.Clusters()
	require.NotNil(result)
	require.Len(result, 1)
	check.Equal("KialiCluster", result[0].Name)
}

func TestMesh(t *testing.T) {
	istiodDeployment := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "default",
			},
		},
	}
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	sideCarConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio-sidecar-injector",
			Namespace: "istio-system",
		},
		Data: map[string]string{
			"values": "{ \"global\": { \"network\": \"kialiNetwork\" } }",
		},
	}

	require := require.New(t)
	conf := config.NewConfig()
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		sideCarConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	cache := cache.NewTestingCache(t, k8s, *conf)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.True(mesh.ControlPlanes[0].MeshConfig.EnableAutoMtls.Value)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 1)
	require.Equal("kialiNetwork", mesh.ControlPlanes[0].Config.Network)
}

func TestControlPlaneCertificate(t *testing.T) {
	istiodDeployment := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "default",
			},
		},
	}
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	sideCarConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio-sidecar-injector",
			Namespace: "istio-system",
		},
		Data: map[string]string{
			"values": "{ \"global\": { \"network\": \"kialiNetwork\" } }",
		},
	}

	require := require.New(t)
	conf := config.NewConfig()
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		sideCarConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	cache := cache.NewTestingCache(t, k8s, *conf)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.Len(mesh.ControlPlanes[0].Config.Certificates, 1)
	require.Equal("O=cluster.local", mesh.ControlPlanes[0].Config.Certificates[0].Issuer)
	require.Equal("2021-07-27 14:37:00 +0000 UTC", mesh.ControlPlanes[0].Config.Certificates[0].NotBefore.String())
	require.Equal("2031-07-25 14:37:00 +0000 UTC", mesh.ControlPlanes[0].Config.Certificates[0].NotAfter.String())
}

func TestMeshResolvesNetwork(t *testing.T) {
	cases := map[string]struct {
		expectedNetwork          string
		sideCarInjectorConfigMap *core_v1.ConfigMap
		revision                 string // defaults to "default"
		istiodName               string // defaults to "istiod"
		istioConfigMapName       string // defaults to "istio"
	}{
		"Network from sidecar injector configmap": {
			expectedNetwork: "kialiNetwork",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{"global": {"network": "kialiNetwork"}}`,
				},
			},
		},
		"Network from revisioned sidecar injector configmap": {
			expectedNetwork:    "revisionedNetwork",
			revision:           "v1-19-0",
			istiodName:         "istiod-v1-19-0",
			istioConfigMapName: "istio-v1-19-0",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector-v1-19-0",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{"global": {"network": "revisionedNetwork"}}`,
				},
			},
		},
		"bad sidecar injector configmap json returns empty string": {
			expectedNetwork: "",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": "bad json",
				},
			},
		},
		"bad sidecar injector configmap global json returns empty string": {
			expectedNetwork: "",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{"global": "bad json"}`,
				},
			},
		},
		"sidecar injector configmap without global key returns empty string": {
			expectedNetwork: "",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{}`,
				},
			},
		},
		"sidecar injector configmap without global.network key returns empty string": {
			expectedNetwork: "",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{"global": {}}`,
				},
			},
		},
		"sidecar injector configmap with bad network key returns empty string": {
			expectedNetwork: "",
			sideCarInjectorConfigMap: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-sidecar-injector",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"values": `{"global": {"network": 1}}`,
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			conf := config.NewConfig()

			// Use default values if not specified in test case
			revision := tc.revision
			if revision == "" {
				revision = "default"
			}
			istiodName := tc.istiodName
			if istiodName == "" {
				istiodName = "istiod"
			}
			istioConfigMapName := tc.istioConfigMapName
			if istioConfigMapName == "" {
				istioConfigMapName = "istio"
			}

			istiodDeployment := &apps_v1.Deployment{
				ObjectMeta: v1.ObjectMeta{
					Name:      istiodName,
					Namespace: "istio-system",
					Labels: map[string]string{
						"app":                     "istiod",
						config.IstioRevisionLabel: revision,
					},
				},
			}
			istioConfigMap := &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      istioConfigMapName,
					Namespace: "istio-system",
					Labels:    map[string]string{config.IstioRevisionLabel: revision},
				},
				Data: map[string]string{"mesh": ""},
			}

			k8s := kubetest.NewFakeK8sClient(
				kubetest.FakeNamespace("istio-system"),
				istiodDeployment,
				istioConfigMap,
				certtest.FakeIstioCertificateConfigMap("istio-system"),
				tc.sideCarInjectorConfigMap,
			)
			cache := cache.NewTestingCache(t, k8s, *conf)

			clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
			discovery := istio.NewDiscovery(clients, cache, conf)
			mesh, err := discovery.Mesh(context.TODO())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 1)
			require.Len(mesh.ControlPlanes[0].ManagedClusters, 1)
			require.Equal(tc.expectedNetwork, mesh.ControlPlanes[0].Config.Network)
		})
	}
}

func TestGetMeshMultipleRevisions(t *testing.T) {
	istiod_1_18_Deployment := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod-1-18",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "1-18-0",
			},
		},
	}
	istiod_1_19_Deployment := &apps_v1.Deployment{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod-1-19",
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: "1-19-0",
			},
		},
	}
	const configMap_1_18_Data = `accessLogFile: /dev/stdout
enableAutoMtls: false
rootNamespace: istio-system
trustDomain: cluster.local
`
	istio_1_18_ConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio-1-18-0",
			Namespace: "istio-system",
			Labels: map[string]string{
				config.IstioRevisionLabel: "1-18-0",
			},
		},
		Data: map[string]string{"mesh": configMap_1_18_Data},
	}
	const configMap_1_19_Data = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istio_1_19_ConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio-1-19-0",
			Namespace: "istio-system",
			Labels: map[string]string{
				config.IstioRevisionLabel: "1-19-0",
			},
		},
		Data: map[string]string{"mesh": configMap_1_19_Data},
	}

	require := require.New(t)
	conf := config.NewConfig()
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiod_1_18_Deployment,
		istio_1_18_ConfigMap,
		istiod_1_19_Deployment,
		istio_1_19_ConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	discovery := istio.NewDiscovery(clients, cache.NewTestingCache(t, k8s, *conf), conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)

	controlPlane_1_18 := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Revision == "1-18-0"
	})
	require.False(controlPlane_1_18.MeshConfig.EnableAutoMtls.Value)
	require.Len(controlPlane_1_18.ManagedClusters, 1)

	controlPlane_1_19 := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Revision == "1-19-0"
	})
	require.True(controlPlane_1_19.MeshConfig.EnableAutoMtls.Value)
	require.Len(controlPlane_1_19.ManagedClusters, 1)

	// Create a new cache to clear the old mesh object.
	cache := cache.NewTestingCache(t, k8s, *conf)
	discovery = istio.NewDiscovery(clients, cache, conf)
	mesh, err = discovery.Mesh(context.TODO())
	require.NoError(err)

	require.Len(mesh.ControlPlanes, 2)
	// Both controlplanes should set this to true since both will use the 1.19 configmap.
	require.False(mesh.ControlPlanes[0].MeshConfig.EnableAutoMtls.Value)
	require.True(mesh.ControlPlanes[1].MeshConfig.EnableAutoMtls.Value)
}

func TestGetMeshRemoteClusters(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	istiodDeployment := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true)
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	remoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: conf.KubernetesConfig.ClusterName},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
	)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s, "remote": remoteClient}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 2)

	controlPlane := mesh.ControlPlanes[0]

	require.Equal(conf.KubernetesConfig.ClusterName, controlPlane.Cluster.Name)
	slicetest.FindOrFail(t, controlPlane.ManagedClusters, func(c *models.KubeCluster) bool {
		return c.Name == "remote"
	})
}

func TestGetMeshRemoteWithWildcardAnnotation(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	istiodDeployment := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true)
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	eastClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	remoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: "*"},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{"east": eastClient, "remote": remoteClient}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 2)

	controlPlane := mesh.ControlPlanes[0]

	require.Equal(conf.KubernetesConfig.ClusterName, controlPlane.Cluster.Name)
	slicetest.FindOrFail(t, controlPlane.ManagedClusters, func(c *models.KubeCluster) bool {
		return c.Name == "remote"
	})
}

func TestGetMeshPrimaryWithoutExternalEnvVar(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	istiodDeployment := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`

	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	eastClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	remoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: conf.KubernetesConfig.ClusterName},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{"east": eastClient, "remote": remoteClient}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 1)
}

func TestGetMeshMultiplePrimaries(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}

	eastClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		fakeIstiodDeployment("east", false),
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	westClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		fakeIstiodDeployment("west", false),
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: eastClient, "west": westClient}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 1)
	require.Len(mesh.ControlPlanes[1].ManagedClusters, 1)

	eastControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "east"
	})
	westControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "west"
	})

	require.Equal("east", eastControlPlane.ManagedClusters[0].Name)
	require.Equal("west", westControlPlane.ManagedClusters[0].Name)
}

func TestGetMeshMultiplePrimariesWithRemotes(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	eastClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		fakeIstiodDeployment("east", true),
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	eastRemoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: "east"},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
	)
	westClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		fakeIstiodDeployment("west", true),
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	westRemoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: "west"},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
	)

	clients := map[string]kubernetes.ClientInterface{
		"east":        eastClient,
		"east-remote": eastRemoteClient,
		"west":        westClient,
		"west-remote": westRemoteClient,
	}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)
	require.Len(mesh.ControlPlanes[0].ManagedClusters, 2)
	require.Len(mesh.ControlPlanes[1].ManagedClusters, 2)

	eastControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "east"
	})
	westControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "west"
	})

	// Sort to get consistent ordering before doing assertions.
	sortClustersByName := func(a *models.KubeCluster, b *models.KubeCluster) int {
		return strings.Compare(a.Name, b.Name)
	}
	slices.SortFunc(eastControlPlane.ManagedClusters, sortClustersByName)
	slices.SortFunc(westControlPlane.ManagedClusters, sortClustersByName)

	require.Equal(eastControlPlane.ManagedClusters[0].Name, "east")
	require.Equal(eastControlPlane.ManagedClusters[1].Name, "east-remote")
	require.Equal(westControlPlane.ManagedClusters[0].Name, "west")
	require.Equal(westControlPlane.ManagedClusters[1].Name, "west-remote")
}

func TestGetMeshWithExternalControlPlaneAndRemote(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "controlplane"

	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	istioConfigMapExternalControlPlane := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "external-istiod",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	externalControlPlane := fakeIstiodDeployment("dataplane", true)
	externalControlPlane.Namespace = "external-istiod"
	externalControlPlane.Name = "istiod"

	controlPlaneClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("external-istiod"),
		fakeIstiodDeployment("controlplane", false),
		externalControlPlane,
		istioConfigMap,
		istioConfigMapExternalControlPlane,
		certtest.FakeIstioCertificateConfigMap("external-istiod"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	dataPlaneClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("external-istiod"),
		kubetest.FakeNamespace("bookinfo"),
	)

	dataPlaneRemoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "external-istiod",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: "dataplane"},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "external-istiod"},
		}},
		kubetest.FakeNamespace("bookinfo"),
	)

	clients := map[string]kubernetes.ClientInterface{
		"controlplane":     controlPlaneClient,
		"dataplane":        dataPlaneClient,
		"dataplane-remote": dataPlaneRemoteClient,
	}

	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)

	controlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "controlplane" && c.ID == "controlplane"
	})
	extControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(c models.ControlPlane) bool {
		return c.Cluster.Name == "controlplane" && c.ID == "dataplane"
	})
	require.Len(controlPlane.ManagedClusters, 1)
	require.Len(extControlPlane.ManagedClusters, 2)

	require.Equal(controlPlane.ManagedClusters[0].Name, "controlplane")

	// Sort to get consistent ordering before doing assertions.
	sortClustersByName := func(a *models.KubeCluster, b *models.KubeCluster) int {
		return strings.Compare(a.Name, b.Name)
	}
	slices.SortFunc(extControlPlane.ManagedClusters, sortClustersByName)
	require.Equal(extControlPlane.ManagedClusters[0].Name, "dataplane")
	require.Equal(extControlPlane.ManagedClusters[1].Name, "dataplane-remote")
}

func TestGetClustersShowsConfiguredKialiInstances(t *testing.T) {
	require := require.New(t)
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.Clustering.Clusters = []config.Cluster{{
		Name: "west",
	}}
	conf.Clustering.KialiURLs = []config.KialiURL{{
		InstanceName: "kiali",
		Namespace:    "istio-system",
		ClusterName:  "west",
		URL:          "kiali.istio-system.west",
	}}

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: kubetest.NewFakeK8sClient()}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	clusters := discovery.Clusters()
	require.Len(clusters, 2)
	homeIndex := slices.IndexFunc(clusters, func(c models.KubeCluster) bool {
		return c.Name == conf.KubernetesConfig.ClusterName
	})
	westIndex := slices.IndexFunc(clusters, func(c models.KubeCluster) bool {
		return c.Name == "west"
	})
	require.True(westIndex >= 0)
	require.True(homeIndex >= 0)

	westCluster := clusters[westIndex]
	require.Len(westCluster.KialiInstances, 1)
	assert.False(westCluster.Accessible)
	kialiInstance := westCluster.KialiInstances[0]
	assert.Equal("kiali", kialiInstance.ServiceName)
	assert.Equal("istio-system", kialiInstance.Namespace)
	assert.Equal("kiali.istio-system.west", kialiInstance.Url)

	homeCluster := clusters[homeIndex]
	require.Len(homeCluster.KialiInstances, 0)
	assert.True(homeCluster.Accessible)
}

func TestGetClustersWorksWithNamespacedScope(t *testing.T) {
	require := require.New(t)
	assert := assert.New(t)

	conf := testutils.GetConfigFromYaml(t, `
deployment:
  cluster_wide_access: false
  discovery_selectors:
    default:
    - matchLabels: {"kubernetes.io/metadata.name": "istio-system" }
`)

	kialiService := &core_v1.Service{
		ObjectMeta: v1.ObjectMeta{
			Name:      "kiali",
			Namespace: "istio-system",
			Labels:    map[string]string{"app.kubernetes.io/part-of": "kiali"},
		},
	}
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kialiService,
	)
	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	inventory := discovery.ClusterInventory()
	require.Len(inventory, 1)
	require.Empty(inventory[0].KialiInstances)
	require.Nil(cache.GetClusters(), "bootstrap inventory must not populate the live discovery cache")
	clusters := discovery.Clusters()
	require.Len(clusters, 1)
	require.Len(clusters[0].KialiInstances, 1)
	kialiInstance := clusters[0].KialiInstances[0]
	assert.Equal("kiali", kialiInstance.ServiceName)
	assert.Equal("istio-system", kialiInstance.Namespace)
}

// A config-only cluster entry whose configured secret is recorded unreadable must not
// be advertised as accessible: no client was built from that secret, so every read
// through it fails, and publishing it would put the console into multicluster mode
// for a cluster Kiali cannot serve. An entry whose secret is not recorded unreadable
// keeps today's behavior.
func TestClusterInventoryMarksUnreadableSecretClusterInaccessible(t *testing.T) {
	require := require.New(t)
	assert := assert.New(t)

	conf := testutils.GetConfigFromYaml(t, `
clustering:
  clusters:
    - name: west
      secret_name: west-secret
    - name: east
      secret_name: readable-secret
`)

	k8s := kubetest.NewFakeK8sClient(kubetest.FakeNamespace("istio-system"))
	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	kialiCache, err := cache.NewKialiCache(t.Context(), clients,
		map[string]ctrlclient.Reader{conf.KubernetesConfig.ClusterName: k8s}, *conf,
		cache.WithUnreadableRemoteSecrets([]string{"west-secret"}))
	require.NoError(err)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	inventory := discovery.ClusterInventory()
	byName := map[string]models.KubeCluster{}
	for _, cluster := range inventory {
		byName[cluster.Name] = cluster
	}
	require.Len(inventory, 3)
	assert.True(byName[conf.KubernetesConfig.ClusterName].Accessible, "the home cluster is accessible")
	require.Contains(byName, "west")
	assert.False(byName["west"].Accessible, "a cluster whose configured secret is unreadable must not be advertised as accessible")
	assert.Empty(byName["west"].ApiEndpoint)
	require.Contains(byName, "east")
	assert.True(byName["east"].Accessible, "a config entry whose secret is not recorded unreadable keeps today's behavior")

	// The cluster reads agree with the inventory: no cache exists for the config-only
	// clusters, which is why accessibility must come from the clients.
	_, err = kialiCache.GetKubeCache("west")
	require.ErrorIs(err, cache.ErrClusterNotCached)
}

func TestAddingKialiInstanceToExistingClusterDoesntAddNewCluster(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	conf.Clustering.KialiURLs = []config.KialiURL{{
		InstanceName: "kiali",
		Namespace:    "istio-system",
		ClusterName:  conf.KubernetesConfig.ClusterName,
		URL:          "kiali.istio-system.west",
	}}

	k8s := kubetest.NewFakeK8sClient()
	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	clusters := discovery.Clusters()
	require.Len(clusters, 1)
}

func TestIsRemoteCluster(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	// Set to east because the default is "" which causes the check for
	// cluster name env var to fail even though it is set.
	conf.KubernetesConfig.ClusterName = "east"

	istiodDeployment := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true)
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	remoteClient := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
			Name:        "istio-system",
			Annotations: map[string]string{business.IstioControlPlaneClustersLabel: conf.KubernetesConfig.ClusterName},
			Labels:      map[string]string{"kubernetes.io/metadata.name": "istio-system"},
		}},
		kubetest.FakeNamespace("bookinfo"),
	)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s, "remote": remoteClient}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	require.True(discovery.IsRemoteCluster(context.Background(), "remote"))
	require.False(discovery.IsRemoteCluster(context.Background(), "east"))
	require.True(discovery.IsRemoteCluster(context.Background(), "non-existant"))
}

func TestIstiodResourceThresholds(t *testing.T) {
	conf := config.NewConfig()
	istiodAppLabels := map[string]string{
		"app":                     "istiod",
		config.IstioRevisionLabel: "default",
	}

	testCases := map[string]struct {
		istiodConatiner core_v1.Container
		istiodMeta      v1.ObjectMeta
		expected        *models.IstiodThresholds
	}{
		"istiod with no limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
			},
			expected: &models.IstiodThresholds{
				CPU:    0,
				Memory: 0,
			},
		},
		"istiod with limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceCPU:    resource.MustParse("1000m"),
						core_v1.ResourceMemory: resource.MustParse("1G"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				CPU:    1,
				Memory: 1000,
			},
		},
		"istiod with binary limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceCPU:    resource.MustParse("14m"),
						core_v1.ResourceMemory: resource.MustParse("1Gi"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				CPU: 0.014,
				// Rounded
				Memory: 1074,
			},
		},
		"istiod with cpu numeral": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceCPU: resource.MustParse("1.5"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				CPU: 1.5,
			},
		},
		"istiod with only cpu limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceCPU: resource.MustParse("1000m"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				CPU: 1,
			},
		},
		"istiod with only memory limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceMemory: resource.MustParse("1G"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				Memory: 1000,
			},
		},
		"istiod in a different namespace": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system-2",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
				Resources: core_v1.ResourceRequirements{
					Limits: core_v1.ResourceList{
						core_v1.ResourceMemory: resource.MustParse("1G"),
					},
				},
			},
			expected: &models.IstiodThresholds{
				Memory: 1000,
			},
		},
		"Missing limits": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name:      "istiod",
				Resources: core_v1.ResourceRequirements{},
			},
			expected: &models.IstiodThresholds{},
		},
		"Missing resources": {
			istiodMeta: v1.ObjectMeta{
				Name:      "istiod",
				Namespace: "istio-system",
				Labels:    istiodAppLabels,
			},
			istiodConatiner: core_v1.Container{
				Name: "istiod",
			},
			expected: &models.IstiodThresholds{},
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			istiodDeployment := &apps_v1.Deployment{
				ObjectMeta: testCase.istiodMeta,
				Spec: apps_v1.DeploymentSpec{
					Template: core_v1.PodTemplateSpec{
						Spec: core_v1.PodSpec{
							Containers: []core_v1.Container{
								testCase.istiodConatiner,
							},
						},
					},
				},
			}
			k8s := kubetest.NewFakeK8sClient(
				kubetest.FakeNamespace("istio-system"),
				istiodDeployment,
				certtest.FakeIstioCertificateConfigMap("istio-system"),
				&core_v1.ConfigMap{
					ObjectMeta: v1.ObjectMeta{
						Name:      "istio",
						Namespace: "istio-system",
						Labels:    map[string]string{config.IstioRevisionLabel: "default"},
					},
					Data: map[string]string{"mesh": ""},
				},
			)

			clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
			cache := cache.NewTestingCacheWithClients(t, clients, *conf)
			discovery := istio.NewDiscovery(clients, cache, conf)

			mesh, err := discovery.Mesh(context.Background())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 1)
			require.Equal(testCase.expected, mesh.ControlPlanes[0].Thresholds)
		})
	}
}

func istiodTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var file string
		switch r.URL.Path {
		case "/debug/syncz":
			file = "../tests/data/registry/registry-syncz.json"
		case "/debug":
			w.WriteHeader(http.StatusOK)
			return
		case "/ready":
			w.WriteHeader(http.StatusOK)
			return
		default:
			w.WriteHeader(http.StatusInternalServerError)
			t.Logf("Unexpected request path: %s", r.URL.Path)
			return
		}
		if _, err := w.Write(kubernetes.ReadFile(t, file)); err != nil {
			t.Fatalf("Error writing response: %s", err)
		}
	}))
	t.Cleanup(testServer.Close)
	return testServer
}

func fakeIstioConfigMap(revision string) *core_v1.ConfigMap {
	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	configMapName := "istio"
	if revision != "default" {
		configMapName = "istio-" + revision
	}
	return &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      configMapName,
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: revision},
		},
		Data: map[string]string{"mesh": configMapData},
	}
}

type fakeForwarder struct {
	kubernetes.ClientInterface
	testURL string
}

func (f *fakeForwarder) ForwardGetRequest(namespace, podName string, destinationPort int, path string) ([]byte, error) {
	url, _ := url.JoinPath(f.testURL, path)
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return body, nil
}

func runningIstiodPod(revision string) *core_v1.Pod {
	return &core_v1.Pod{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istiod-123" + "-" + revision,
			Namespace: "istio-system",
			Labels: map[string]string{
				"app":                     "istiod",
				config.IstioRevisionLabel: revision,
			},
		},
		Status: core_v1.PodStatus{
			Phase: core_v1.PodRunning,
		},
	}
}

func TestCanConnectToIstiod(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := config.NewConfig()

	testServer := istiodTestServer(t)
	fakeForwarder := &fakeForwarder{
		ClientInterface: kubetest.NewFakeK8sClient(
			runningIstiodPod("default"),
			fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
			fakeIstioConfigMap("default"),
			certtest.FakeIstioCertificateConfigMap("istio-system"),
			kubetest.FakeNamespace("istio-system"),
		),
		testURL: testServer.URL,
	}

	k8sclients := make(map[string]kubernetes.ClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cache := cache.NewTestingCacheWithClients(t, k8sclients, *conf)
	discovery := istio.NewDiscovery(k8sclients, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	assert.Equal(kubernetes.ComponentHealthy, mesh.ControlPlanes[0].Status)
}

type badForwarder struct {
	kubernetes.ClientInterface
}

func (f *badForwarder) ForwardGetRequest(namespace, podName string, destinationPort int, path string) ([]byte, error) {
	return nil, fmt.Errorf("unable to forward request")
}

func TestCanConnectToUnreachableIstiod(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := config.NewConfig()

	fakeForwarder := &badForwarder{
		ClientInterface: kubetest.NewFakeK8sClient(
			runningIstiodPod("default"),
			fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
			fakeIstioConfigMap("default"),
			certtest.FakeIstioCertificateConfigMap("istio-system"),
			kubetest.FakeNamespace("istio-system"),
		),
	}

	k8sclients := make(map[string]kubernetes.ClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cache := cache.NewTestingCacheWithClients(t, k8sclients, *conf)
	discovery := istio.NewDiscovery(k8sclients, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	assert.Equal(kubernetes.ComponentUnreachable, mesh.ControlPlanes[0].Status)
}

func fakeIstiodWithRevision(cluster string, revision string, manageExternal bool) *apps_v1.Deployment {
	deployment := fakeIstiodDeployment(cluster, manageExternal)
	deployment.Labels[config.IstioRevisionLabel] = revision
	deployment.Name = "istiod-" + revision
	return deployment
}

func TestUpdateStatusMultipleRevsWithoutHealthyPods(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	defaultIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	istiod_1_19 := fakeIstiodWithRevision(conf.KubernetesConfig.ClusterName, "1-19-0", false)

	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		defaultIstiod,
		istiod_1_19,
		fakeIstioConfigMap("default"),
		fakeIstioConfigMap("1-19-0"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	// RefreshIstioCache relies on this being set.
	k8s.KubeClusterInfo.Name = conf.KubernetesConfig.ClusterName

	testServer := istiodTestServer(t)
	fakeForwarder := &fakeForwarder{
		ClientInterface: k8s,
		testURL:         testServer.URL,
	}

	k8sclients := make(map[string]kubernetes.ClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cache := cache.NewTestingCacheWithClients(t, k8sclients, *conf)
	discovery := istio.NewDiscovery(k8sclients, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)

	require.Equal(kubernetes.ComponentNotReady, mesh.ControlPlanes[0].Status)
	require.Equal(kubernetes.ComponentNotReady, mesh.ControlPlanes[1].Status)
}

func TestUpdateStatusMultipleHealthyRevs(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	defaultIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	istiod_1_19 := fakeIstiodWithRevision(conf.KubernetesConfig.ClusterName, "1-19-0", false)
	defaultPod := runningIstiodPod("default")
	defaultPod.Labels[config.IstioRevisionLabel] = "default"
	istiod_1_19_pod := runningIstiodPod("1-19-0")
	istiod_1_19_pod.Labels[config.IstioRevisionLabel] = "1-19-0"

	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		defaultIstiod,
		istiod_1_19,
		fakeIstioConfigMap("default"),
		fakeIstioConfigMap("1-19-0"),
		defaultPod,
		istiod_1_19_pod,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	// RefreshIstioCache relies on this being set.
	k8s.KubeClusterInfo.Name = conf.KubernetesConfig.ClusterName

	testServer := istiodTestServer(t)
	fakeForwarder := &fakeForwarder{
		ClientInterface: k8s,
		testURL:         testServer.URL,
	}

	k8sclients := make(map[string]kubernetes.ClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = fakeForwarder
	cache := cache.NewTestingCacheWithClients(t, k8sclients, *conf)
	discovery := istio.NewDiscovery(k8sclients, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)

	require.Equal(kubernetes.ComponentHealthy, mesh.ControlPlanes[0].Status)
	require.Equal(kubernetes.ComponentHealthy, mesh.ControlPlanes[1].Status)
}

type accessReviewClient struct {
	kubernetes.ClientInterface
	AccessReview []*authv1.SelfSubjectAccessReview
}

func (a *accessReviewClient) GetSelfSubjectAccessReview(ctx context.Context, namespace, api, resourceType string, verbs []string) ([]*authv1.SelfSubjectAccessReview, error) {
	return a.AccessReview, nil
}

type clusterRevisionKey struct {
	Cluster              string
	ControlPlaneRevision string
}

func TestDiscoverWithTags(t *testing.T) {
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	defaultIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	defaultWebhook := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: v1.ObjectMeta{
			Name: "istio-revision-tag-default",
			Labels: map[string]string{
				config.IstioRevisionLabel: "default",
				models.IstioTagLabel:      "default",
			},
		},
	}

	allowedToListWebhookReview := &authv1.SelfSubjectAccessReview{
		Spec: authv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authv1.ResourceAttributes{
				Verb:     "list",
				Resource: "mutatingwebhookconfigurations",
				Group:    "admissionregistration.k8s.io",
			},
		},
		Status: authv1.SubjectAccessReviewStatus{
			Allowed: true,
		},
	}

	cases := map[string]struct {
		conf                    *config.Config
		setup                   func() map[string][]runtime.Object
		expectedNamespacesByRev map[clusterRevisionKey][]string
	}{
		"bookinfo with no label should not be managed": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo"}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: nil,
			},
		},
		"bookinfo with ambient should be managed by the default controlplane": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue}}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: {"bookinfo"},
			},
		},
		"bookinfo with default tag should manage one namespace": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: {"bookinfo"},
			},
		},
		"bookinfo with injection-enabled label and default tag should manage one namespace": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioInjectionLabelName: models.IstioInjectionEnabledLabelValue}}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: {"bookinfo"},
			},
		},
		"bookinfo with rev label and default tag should manage 0 namespaces": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "1.23.0"}}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: nil,
			},
		},
		"bookinfo with rev prod and tag default should manage 0 namespaces": {
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						defaultWebhook,
						defaultIstiod,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: nil,
			},
		},
		"bookinfo namespace has rev prod and tag prod with istio rev 1.23.0": {
			setup: func() map[string][]runtime.Object {
				tagProd := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-prod",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1.23.0",
							models.IstioTagLabel:      "prod",
						},
					},
				}
				// Add in another tag to add noise and ensure the proper tag gets picked up.
				tagDev := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-dev",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1.22.0",
							models.IstioTagLabel:      "dev",
						},
					},
				}
				istiod_1_22 := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
				istiod_1_22.Name = "istiod-1-22-0"
				istiod_1_22.Labels[config.IstioRevisionLabel] = "1.22.0"
				istiod_1_23 := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
				istiod_1_23.Name = "istiod-1-23-0"
				istiod_1_23.Labels[config.IstioRevisionLabel] = "1.23.0"
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						defaultWebhook,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						tagProd,
						tagDev,
						istiod_1_23,
						istiod_1_22,
						fakeIstioConfigMap("1.22.0"),
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("1.23.0"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "1.23.0"}: {"bookinfo"},
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "1.22.0"}: nil,
			},
		},
		"bookinfo namespace not selected by discovery selectors": {
			setup: func() map[string][]runtime.Object {
				istioConfigMap := fakeIstioConfigMap("default")
				istioConfigMap.Data["mesh"] = `discoverySelectors:
  - matchLabels:
      include: "true"
`
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
						defaultWebhook,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						istioConfigMap,
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: nil,
			},
		},
		"bookinfo namespace is selected by discovery selectors": {
			setup: func() map[string][]runtime.Object {
				istioConfigMap := fakeIstioConfigMap("default")
				istioConfigMap.Data["mesh"] = `discoverySelectors:
  - matchLabels:
      include: "true"
`
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
						defaultWebhook,
						&core_v1.Namespace{
							ObjectMeta: v1.ObjectMeta{
								Name: "bookinfo",
								Labels: map[string]string{
									config.IstioRevisionLabel: "default",
									"include":                 "true",
								},
							},
						},
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						istioConfigMap,
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: {"bookinfo"},
			},
		},
		"accessible namespaces specified and bookinfo included": {
			conf: func() *config.Config {
				conf := *conf
				conf.Deployment.AccessibleNamespaces = []string{"bookinfo", "istio-system"}
				conf.Deployment.ClusterWideAccess = false
				return &conf
			}(),
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
						defaultWebhook,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: {"bookinfo"},
			},
		},
		"accessible namespaces specified and bookinfo not included": {
			conf: func() *config.Config {
				conf := *conf
				conf.Deployment.AccessibleNamespaces = []string{"istio-system"}
				conf.Deployment.ClusterWideAccess = false
				return &conf
			}(),
			setup: func() map[string][]runtime.Object {
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false),
						defaultWebhook,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "default"}: nil,
			},
		},
		"namespaces with different tags and multiple istio revs each should manage 1 namespace": {
			setup: func() map[string][]runtime.Object {
				tagProd := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-prod",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1-23-0",
							models.IstioTagLabel:      "prod",
						},
					},
				}
				tagCanary := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-canary",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1-24-0",
							models.IstioTagLabel:      "canary",
						},
					},
				}
				istiod_1_23 := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
				istiod_1_23.Labels[config.IstioRevisionLabel] = "1-23-0"
				istiod_1_23.Name = "istiod-1-23-0"
				istiod_1_24 := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
				istiod_1_24.Labels[config.IstioRevisionLabel] = "1-24-0"
				istiod_1_23.Name = "istiod-1-24-0"
				return map[string][]runtime.Object{
					conf.KubernetesConfig.ClusterName: {
						defaultWebhook,
						tagProd,
						tagCanary,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "travels", Labels: map[string]string{config.IstioRevisionLabel: "canary"}}},
						istiod_1_23,
						istiod_1_24,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("1-23-0"),
						fakeIstioConfigMap("1-24-0"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "1-23-0"}: {"bookinfo"},
				{Cluster: conf.KubernetesConfig.ClusterName, ControlPlaneRevision: "1-24-0"}: {"travels"},
			},
		},
		"primary-remote with default tag should manage bookinfo on primary cluster": {
			conf: func() *config.Config {
				conf := *conf
				conf.KubernetesConfig.ClusterName = "primary"
				return &conf
			}(),
			setup: func() map[string][]runtime.Object {
				primary := fakeIstiodDeployment("primary", true)
				return map[string][]runtime.Object{
					"primary": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						defaultWebhook,
						primary,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("default"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
					"remote": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
						defaultWebhook,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system", Annotations: map[string]string{"topology.istio.io/controlPlaneClusters": "primary"}}},
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: "primary", ControlPlaneRevision: "default"}: {"bookinfo", "bookinfo"},
			},
		},
		"primary and two remotes each resolve their tagged namespaces": {
			conf: func() *config.Config {
				conf := *conf
				conf.KubernetesConfig.ClusterName = "primary"
				return &conf
			}(),
			setup: func() map[string][]runtime.Object {
				tagProd := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-prod",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1-23-0",
							models.IstioTagLabel:      "prod",
						},
					},
				}
				primary := fakeIstiodDeployment("primary", true)
				primary.Labels[config.IstioRevisionLabel] = "1-23-0"
				primary.Name = "istiod-1-23-0"
				return map[string][]runtime.Object{
					"primary": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						defaultWebhook,
						tagProd,
						primary,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("1-23-0"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
					"remote": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo-west", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						tagProd,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system", Annotations: map[string]string{"topology.istio.io/controlPlaneClusters": "primary"}}},
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
					"remote-two": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo-east", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						tagProd,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system", Annotations: map[string]string{"topology.istio.io/controlPlaneClusters": "primary"}}},
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: "primary", ControlPlaneRevision: "1-23-0"}: {"bookinfo", "bookinfo-west", "bookinfo-east"},
			},
		},
		"multi-primary with tag should only manage bookinfo on their own cluster": {
			conf: func() *config.Config {
				conf := *conf
				conf.KubernetesConfig.ClusterName = "east"
				return &conf
			}(),
			setup: func() map[string][]runtime.Object {
				tagProdEast := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-prod",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1-23-0",
							models.IstioTagLabel:      "prod",
						},
					},
				}
				east := fakeIstiodDeployment("east", true)
				east.Labels[config.IstioRevisionLabel] = "1-23-0"
				east.Name = "istiod-1-23-0"
				tagProdWest := &admissionregistrationv1.MutatingWebhookConfiguration{
					ObjectMeta: v1.ObjectMeta{
						Name: "istio-revision-tag-prod",
						Labels: map[string]string{
							config.IstioRevisionLabel: "1-23-0",
							models.IstioTagLabel:      "prod",
						},
					},
				}
				west := fakeIstiodDeployment("west", true)
				west.Labels[config.IstioRevisionLabel] = "1-23-0"
				west.Name = "istiod-1-23-0"
				return map[string][]runtime.Object{
					"east": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						defaultWebhook,
						tagProdEast,
						east,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("1-23-0"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
					"west": {
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
						defaultWebhook,
						tagProdWest,
						west,
						&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
						fakeIstioConfigMap("1-23-0"),
						certtest.FakeIstioCertificateConfigMap("istio-system"),
					},
				}
			},
			expectedNamespacesByRev: map[clusterRevisionKey][]string{
				{Cluster: "east", ControlPlaneRevision: "1-23-0"}: {"bookinfo"},
				{Cluster: "west", ControlPlaneRevision: "1-23-0"}: {"bookinfo"},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			conf := *conf
			if tc.conf != nil {
				conf = *tc.conf
			}

			clients := make(map[string]kubernetes.ClientInterface)
			for cluster, objects := range tc.setup() {
				k8s := kubetest.NewFakeK8sClient(objects...)
				client := &accessReviewClient{
					ClientInterface: k8s,
					AccessReview:    []*authv1.SelfSubjectAccessReview{allowedToListWebhookReview},
				}
				clients[cluster] = client
			}
			cache := cache.NewTestingCacheWithClients(t, clients, conf)
			discovery := istio.NewDiscovery(clients, cache, &conf)

			mesh, err := discovery.Mesh(context.Background())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, len(maps.Keys(tc.expectedNamespacesByRev)))
			for _, cp := range mesh.ControlPlanes {
				require.NotNil(cp.Tag)
				require.Equal(cp.Revision, cp.Tag.Revision)
			}
			for clusterRev, expectedNamespaces := range tc.expectedNamespacesByRev {
				controlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
					return cp.Revision == clusterRev.ControlPlaneRevision && cp.Cluster.Name == clusterRev.Cluster
				})
				require.Len(controlPlane.ManagedNamespaces, len(expectedNamespaces))
				for _, ns := range expectedNamespaces {
					require.True(slices.ContainsFunc(controlPlane.ManagedNamespaces, func(n models.Namespace) bool {
						return n.Name == ns
					}), "expected namespace %s to be managed by control plane %s", ns, clusterRev)
				}

				// Verify GetRootNamespace works for managed namespaces (tests namespace map population)
				for _, ns := range controlPlane.ManagedNamespaces {
					rootNs := discovery.GetRootNamespace(context.Background(), ns.Cluster, ns.Name)
					require.NotEmpty(rootNs, "GetRootNamespace should return a value for %s/%s", ns.Cluster, ns.Name)
				}
			}
		})
	}
}

func TestDiscoverTagsWithoutWebhookPermissions(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	istiodDeployment := fakeIstiodDeployment("Kubernetes", false)
	istioConfigMap := fakeIstioConfigMap("default")

	defaultWebhook := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: v1.ObjectMeta{
			Name: "istio-revision-tag-default",
			Labels: map[string]string{
				config.IstioRevisionLabel: "default",
				models.IstioTagLabel:      "default",
			},
		},
	}

	allowedToListWebhookReview := &authv1.SelfSubjectAccessReview{
		Spec: authv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authv1.ResourceAttributes{
				Verb:     "list",
				Resource: "mutatingwebhookconfigurations",
				Group:    "admissionregistration.k8s.io",
			},
		},
		Status: authv1.SubjectAccessReviewStatus{
			Allowed: false,
		},
	}
	k8s := kubetest.NewFakeK8sClient(
		defaultWebhook,
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	client := &accessReviewClient{
		ClientInterface: k8s,
		AccessReview:    []*authv1.SelfSubjectAccessReview{allowedToListWebhookReview},
	}
	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)
	require.False(cache.CanListWebhooks(conf.KubernetesConfig.ClusterName))

	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.Nil(mesh.ControlPlanes[0].Tag)
}

func approvingClient(client kubernetes.ClientInterface) *accessReviewClient {
	return &accessReviewClient{
		ClientInterface: client,
		AccessReview: []*authv1.SelfSubjectAccessReview{
			{
				Spec: authv1.SelfSubjectAccessReviewSpec{
					ResourceAttributes: &authv1.ResourceAttributes{
						Verb:     "list",
						Resource: "mutatingwebhookconfigurations",
						Group:    "admissionregistration.k8s.io",
					},
				},
				Status: authv1.SubjectAccessReviewStatus{
					Allowed: true,
				},
			},
		},
	}
}

func fakeDefaultWebhook() *admissionregistrationv1.MutatingWebhookConfiguration {
	return &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: v1.ObjectMeta{
			Name: "istio-revision-tag-default",
			Labels: map[string]string{
				config.IstioRevisionLabel: "default",
				models.IstioTagLabel:      "default",
			},
		},
	}
}

func TestDiscoverTagsWithExternalCluster(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "external"
	t.Cleanup(func() { config.Set(config.NewConfig()) })
	config.Set(conf)

	external := fakeIstiodDeployment("remote", true)
	external.Labels[config.IstioRevisionLabel] = "1-23-0"
	external.Name = "istiod-1-23-0"
	external.Namespace = "external"
	externalConfigMap := fakeIstioConfigMap("1-23-0")
	externalConfigMap.Namespace = "external"
	tagProdRemote := fakeDefaultWebhook()
	tagProdRemote.Labels[config.IstioRevisionLabel] = "1-23-0"
	tagProdRemote.Labels[models.IstioTagLabel] = "prod"
	clients := map[string]kubernetes.ClientInterface{
		"external": approvingClient(kubetest.NewFakeK8sClient(
			fakeDefaultWebhook(),
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external"}},
			external,
			externalConfigMap,
			fakeIstioConfigMap("default"),
			fakeIstiodDeployment("external", false),
			certtest.FakeIstioCertificateConfigMap("istio-system"),
			certtest.FakeIstioCertificateConfigMap("external"),
		)),
		"remote": approvingClient(kubetest.NewFakeK8sClient(
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
			tagProdRemote,
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external"}},
		)),
	}

	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	mesh, err := discovery.Mesh(context.TODO())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2)

	externalIstioSystem := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
		return cp.ID == "external"
	})
	externalControlPlane := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
		return cp.ID == "remote"
	})
	require.NotNil(externalIstioSystem.Tag)
	require.NotNil(externalControlPlane.Tag)

	require.Equal(externalIstioSystem.Tag.Revision, externalIstioSystem.Revision)
	require.Equal(externalIstioSystem.Tag.Cluster, externalIstioSystem.Cluster.Name)
	require.Equal(externalControlPlane.Tag.Revision, externalControlPlane.Revision)
	require.NotEqual(externalControlPlane.Tag.Cluster, externalControlPlane.Cluster.Name)
	require.Equal(externalControlPlane.Tag.Cluster, externalControlPlane.ID)

	expectedNamespaces := []models.Namespace{{Name: "bookinfo", Cluster: "remote", Labels: map[string]string{config.IstioRevisionLabel: "prod"}, Revision: "prod"}}
	require.Equal(expectedNamespaces, externalControlPlane.ManagedNamespaces)
}

func TestDiscoverWithMaistra(t *testing.T) {
	conf := config.NewConfig()

	defaultIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)

	maistraIstiod := defaultIstiod.DeepCopy()
	maistraIstiod.Name = "istiod-basic"
	maistraIstiod.Labels["maistra.io/owner"] = "basic"
	maistraIstiod.Labels[config.IstioRevisionLabel] = "basic"

	cases := map[string]struct {
		BookinfoLabels            map[string]string
		ExpectedMaistraNamespaces []string
		ExpectedIstioNamespaces   []string
	}{
		"maistra manages bookinfo": {
			BookinfoLabels:            map[string]string{"maistra.io/member-of": "istio-system", config.IstioRevisionLabel: "default"},
			ExpectedMaistraNamespaces: []string{"bookinfo"},
		},
		"istiod manages bookinfo": {
			BookinfoLabels:          map[string]string{config.IstioRevisionLabel: "default"},
			ExpectedIstioNamespaces: []string{"bookinfo"},
		},
		"maistra ignore label - istiod manages bookinfo": {
			BookinfoLabels: map[string]string{
				"maistra.io/member-of":        "istio-system",
				"maistra.io/ignore-namespace": "true",
				config.IstioRevisionLabel:     "default",
			},
			ExpectedIstioNamespaces: []string{"bookinfo"},
		},
		"no maistra label - no istiod label": {
			BookinfoLabels: map[string]string{},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			bookinfo := &core_v1.Namespace{
				ObjectMeta: v1.ObjectMeta{
					Name:   "bookinfo",
					Labels: tc.BookinfoLabels,
				},
			}

			client := kubetest.NewFakeK8sClient(
				bookinfo,
				defaultIstiod,
				maistraIstiod,
				&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
				fakeIstioConfigMap("default"),
				fakeIstioConfigMap("basic"),
				certtest.FakeIstioCertificateConfigMap("istio-system"),
			)
			cache := cache.NewTestingCache(t, client, *conf)
			discovery := istio.NewDiscovery(map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}, cache, conf)

			mesh, err := discovery.Mesh(context.TODO())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 2)

			istiod := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
				return cp.IstiodName == "istiod"
			})
			maistra := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
				return cp.IstiodName == "istiod-basic"
			})

			require.False(istiod.IsMaistra())
			require.True(maistra.IsMaistra())

			require.Len(istiod.ManagedNamespaces, len(tc.ExpectedIstioNamespaces))
			require.Len(maistra.ManagedNamespaces, len(tc.ExpectedMaistraNamespaces))
			if len(tc.ExpectedIstioNamespaces) > 0 {
				require.Equal("bookinfo", istiod.ManagedNamespaces[0].Name)
			} else if len(tc.ExpectedMaistraNamespaces) > 0 {
				require.Equal("bookinfo", maistra.ManagedNamespaces[0].Name)
			}
		})
	}
}

func TestSharedMeshConfig(t *testing.T) {
	conf := config.NewConfig()

	cases := map[string]struct {
		IstiodPodSpec      *core_v1.PodSpec
		SharedMeshConfig   *core_v1.ConfigMap
		StandardMeshConfig *core_v1.ConfigMap
		ExpectedMeshConfig *models.MeshConfig
	}{
		"outbound traffic policy added by default": {
			StandardMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": ``,
				},
			},
			ExpectedMeshConfig: models.NewMeshConfig(),
		},
		"standard mesh config": {
			StandardMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": `trustDomain: cluster.local`,
				},
			},
			ExpectedMeshConfig: func() *models.MeshConfig {
				mesh := models.NewMeshConfig()
				mesh.TrustDomain = "cluster.local"
				return mesh
			}(),
		},
		"shared mesh config sets trust domain. standard mesh config does not.": {
			IstiodPodSpec: &core_v1.PodSpec{
				Containers: []core_v1.Container{
					{
						Name: "discovery",
						Env: []core_v1.EnvVar{
							{
								Name:  "SHARED_MESH_CONFIG",
								Value: "istio-user-shared",
							},
						},
					},
				},
			},
			SharedMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-user-shared",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": `trustDomain: cluster.shared`,
				},
			},
			StandardMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": ``,
				},
			},
			ExpectedMeshConfig: func() *models.MeshConfig {
				mesh := models.NewMeshConfig()
				mesh.TrustDomain = "cluster.shared"
				return mesh
			}(),
		},
		"both standard and shared mesh config set trust domain. standard wins.": {
			IstiodPodSpec: &core_v1.PodSpec{
				Containers: []core_v1.Container{
					{
						Name: "discovery",
						Env: []core_v1.EnvVar{
							{
								Name:  "SHARED_MESH_CONFIG",
								Value: "istio-user-shared",
							},
						},
					},
				},
			},
			SharedMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio-user-shared",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": `trustDomain: cluster.shared`,
				},
			},
			StandardMeshConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{
					Name:      "istio",
					Namespace: "istio-system",
				},
				Data: map[string]string{
					"mesh": `trustDomain: cluster.local`,
				},
			},
			ExpectedMeshConfig: func() *models.MeshConfig {
				mesh := models.NewMeshConfig()
				mesh.TrustDomain = "cluster.local"
				return mesh
			}(),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)

			istiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
			if tc.IstiodPodSpec != nil {
				istiod.Spec.Template.Spec = *tc.IstiodPodSpec
			}

			objs := []runtime.Object{istiod}
			if tc.SharedMeshConfig != nil {
				objs = append(objs, tc.SharedMeshConfig)
			}
			if tc.StandardMeshConfig != nil {
				objs = append(objs, tc.StandardMeshConfig)
			}

			client := kubetest.NewFakeK8sClient(objs...)
			cache := cache.NewTestingCache(t, client, *conf)
			discovery := istio.NewDiscovery(map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}, cache, conf)

			mesh, err := discovery.Mesh(context.Background())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 1)

			controlPlane := mesh.ControlPlanes[0]
			var sharedMesh string
			if slices.ContainsFunc(istiod.Spec.Template.Spec.Containers[0].Env, func(e core_v1.EnvVar) bool {
				if e.Name == "SHARED_MESH_CONFIG" {
					sharedMesh = e.Value
					return true
				}
				return false
			}) {
				require.Equal(sharedMesh, controlPlane.SharedMeshConfig)
			}

			if diff := cmp.Diff(tc.ExpectedMeshConfig.String(), controlPlane.MeshConfig.String()); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestExternalControlPlaneMeshConfigFile(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "external"

	istiod := fakeIstiodDeployment("remote", true)
	istiod.Namespace = "external-istiod"
	istiod.Spec.Template.Spec.Containers[0].Env = append(istiod.Spec.Template.Spec.Containers[0].Env, core_v1.EnvVar{
		Name:  "SHARED_MESH_CONFIG",
		Value: "istio",
	})
	istiod.Spec.Template.Spec.Containers[0].VolumeMounts = []core_v1.VolumeMount{{
		MountPath: "/etc/istio/config",
		Name:      "config-volume",
	}}
	istiod.Spec.Template.Spec.Volumes = []core_v1.Volume{{
		Name: "config-volume",
		VolumeSource: core_v1.VolumeSource{ConfigMap: &core_v1.ConfigMapVolumeSource{
			LocalObjectReference: core_v1.LocalObjectReference{Name: "istio-custom"},
		}},
	}}

	localMeshConfig := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{Name: "istio-custom", Namespace: "external-istiod"},
		Data: map[string]string{
			"mesh": `
defaultConfig:
  holdApplicationUntilProxyStarts: true
trustDomain: external.local
`,
			"meshNetworks": `
networks:
  network1:
    endpoints:
    - fromRegistry: remote
`,
		},
	}
	sharedMeshConfig := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{Name: "istio", Namespace: "external-istiod"},
		Data: map[string]string{
			"mesh": `
defaultConfig:
  discoveryAddress: istiod.external.svc:15012
enableTracing: true
trustDomain: remote.local
`,
		},
	}

	clients := map[string]kubernetes.ClientInterface{
		"external": kubetest.NewFakeK8sClient(
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external-istiod"}},
			istiod,
			localMeshConfig,
			certtest.FakeIstioCertificateConfigMap("external-istiod"),
		),
		"remote": kubetest.NewFakeK8sClient(
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external-istiod"}},
			sharedMeshConfig,
		),
	}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)

	controlPlane := mesh.ControlPlanes[0]
	require.Nil(controlPlane.Config.StandardConfig)
	require.Equal("external", controlPlane.Config.FileConfig.Cluster)
	require.Equal("istio-custom", controlPlane.Config.FileConfig.Name)
	require.Equal("external-istiod", controlPlane.Config.FileConfig.Namespace)
	require.Equal("/etc/istio/config/mesh", controlPlane.Config.FileConfig.Path)
	require.Equal("external.local", controlPlane.Config.FileConfig.ConfigMap.Mesh.TrustDomain)
	require.Contains(controlPlane.Config.FileConfig.ConfigMap.MeshNetworks.Networks, "network1")
	require.Equal("remote", controlPlane.Config.SharedConfig.Cluster)
	require.Equal("istio", controlPlane.Config.SharedConfig.Name)
	require.Equal("external-istiod", controlPlane.Config.SharedConfig.Namespace)
	require.Equal("remote.local", controlPlane.Config.SharedConfig.ConfigMap.Mesh.TrustDomain)
	require.Equal("external.local", controlPlane.Config.EffectiveConfig.ConfigMap.Mesh.TrustDomain)
	require.Contains(controlPlane.Config.EffectiveConfig.ConfigMap.MeshNetworks.Networks, "network1")
	require.True(controlPlane.Config.EffectiveConfig.ConfigMap.Mesh.EnableTracing)
	require.Equal("istiod.external.svc:15012", controlPlane.Config.EffectiveConfig.ConfigMap.Mesh.DefaultConfig.DiscoveryAddress)
	require.True(controlPlane.Config.EffectiveConfig.ConfigMap.Mesh.DefaultConfig.HoldApplicationUntilProxyStarts.Value)
	require.Equal("external.local", controlPlane.MeshConfig.TrustDomain)
	require.True(controlPlane.MeshConfig.EnableTracing)
}

func TestExternalControlPlaneSharedAndFileConfigMerging(t *testing.T) {
	tests := map[string]struct {
		expectedAliases   []string
		expectedProviders map[string]string
		localMesh         string
		sharedMesh        string
	}{
		"file lists are used when shared lists are absent": {
			expectedAliases: []string{"file.example.com"},
			expectedProviders: map[string]string{
				"file-otel": "file-collector.istio-system.svc.cluster.local",
			},
			localMesh: `
extensionProviders:
- name: file-otel
  opentelemetry:
    port: 4317
    service: file-collector.istio-system.svc.cluster.local
trustDomainAliases:
- file.example.com
`,
			sharedMesh: "",
		},
		"shared lists are inherited when file lists are absent": {
			expectedAliases: []string{"shared.example.com"},
			expectedProviders: map[string]string{
				"shared-otel": "shared-collector.istio-system.svc.cluster.local",
			},
			localMesh: "rootNamespace: external-istiod",
			sharedMesh: `
extensionProviders:
- name: shared-otel
  opentelemetry:
    port: 4317
    service: shared-collector.istio-system.svc.cluster.local
trustDomainAliases:
- shared.example.com
`,
		},
		"shared and file trust domain aliases are combined": {
			expectedAliases:   []string{"file.example.com", "shared.example.com", "used-by-both.example.com"},
			expectedProviders: map[string]string{},
			localMesh: `
trustDomainAliases:
- file.example.com
- used-by-both.example.com
`,
			sharedMesh: `
trustDomainAliases:
- shared.example.com
- used-by-both.example.com
`,
		},
		"shared and file extension providers are merged by name": {
			expectedAliases: []string{},
			expectedProviders: map[string]string{
				"file-otel":        "file-collector.istio-system.svc.cluster.local",
				"shared-only-otel": "shared-only-collector.istio-system.svc.cluster.local",
				"shared-otel":      "file-override.istio-system.svc.cluster.local",
			},
			localMesh: `
extensionProviders:
- name: file-otel
  opentelemetry:
    port: 4317
    service: file-collector.istio-system.svc.cluster.local
- name: shared-otel
  opentelemetry:
    port: 4317
    service: file-override.istio-system.svc.cluster.local
`,
			sharedMesh: `
extensionProviders:
- name: shared-only-otel
  opentelemetry:
    port: 4317
    service: shared-only-collector.istio-system.svc.cluster.local
- name: shared-otel
  opentelemetry:
    port: 4317
    service: shared-collector.istio-system.svc.cluster.local
`,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			conf := config.NewConfig()
			conf.KubernetesConfig.ClusterName = "external"

			istiod := fakeIstiodDeployment("remote", true)
			istiod.Namespace = "external-istiod"
			istiod.Spec.Template.Spec.Containers[0].Env = append(istiod.Spec.Template.Spec.Containers[0].Env, core_v1.EnvVar{
				Name:  "SHARED_MESH_CONFIG",
				Value: "istio",
			})
			istiod.Spec.Template.Spec.Containers[0].VolumeMounts = []core_v1.VolumeMount{{
				MountPath: "/etc/istio/config",
				Name:      "config-volume",
			}}
			istiod.Spec.Template.Spec.Volumes = []core_v1.Volume{{
				Name: "config-volume",
				VolumeSource: core_v1.VolumeSource{ConfigMap: &core_v1.ConfigMapVolumeSource{
					LocalObjectReference: core_v1.LocalObjectReference{Name: "istio-custom"},
				}},
			}}

			clients := map[string]kubernetes.ClientInterface{
				"external": kubetest.NewFakeK8sClient(
					&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external-istiod"}},
					istiod,
					&core_v1.ConfigMap{
						ObjectMeta: v1.ObjectMeta{Name: "istio-custom", Namespace: "external-istiod"},
						Data: map[string]string{
							"mesh": `
defaultConfig:
  holdApplicationUntilProxyStarts: true
  proxyMetadata:
    FILE_ONLY: file
    OVERRIDDEN: file
trustDomain: file.example
` + tc.localMesh,
							"meshNetworks": `
networks:
  network1:
    endpoints:
    - fromRegistry: remote
  network2:
    gateways:
    - address: 192.0.2.1
      port: 15443
`,
						},
					},
					certtest.FakeIstioCertificateConfigMap("external-istiod"),
				),
				"remote": kubetest.NewFakeK8sClient(
					&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "external-istiod"}},
					&core_v1.ConfigMap{
						ObjectMeta: v1.ObjectMeta{Name: "istio", Namespace: "external-istiod"},
						Data: map[string]string{"mesh": `
defaultConfig:
  discoveryAddress: istiod.remote.svc:15012
  proxyMetadata:
    OVERRIDDEN: shared
    SHARED_ONLY: shared
enableTracing: true
trustDomain: shared.example
` + tc.sharedMesh},
					},
				),
			}
			kialiCache := cache.NewTestingCacheWithClients(t, clients, *conf)
			discovery := istio.NewDiscovery(clients, kialiCache, conf)

			mesh, err := discovery.Mesh(context.Background())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 1)

			effectiveMesh := mesh.ControlPlanes[0].Config.EffectiveConfig.ConfigMap.Mesh
			require.Equal("file.example", effectiveMesh.TrustDomain)
			require.True(effectiveMesh.EnableTracing)
			require.Equal("istiod.remote.svc:15012", effectiveMesh.DefaultConfig.DiscoveryAddress)
			require.True(effectiveMesh.DefaultConfig.HoldApplicationUntilProxyStarts.Value)
			require.Equal(map[string]string{
				"FILE_ONLY":   "file",
				"OVERRIDDEN":  "file",
				"SHARED_ONLY": "shared",
			}, effectiveMesh.DefaultConfig.ProxyMetadata)
			require.ElementsMatch(tc.expectedAliases, effectiveMesh.TrustDomainAliases)

			effectiveNetworks := mesh.ControlPlanes[0].Config.EffectiveConfig.ConfigMap.MeshNetworks.Networks
			require.ElementsMatch([]string{"network1", "network2"}, maps.Keys(effectiveNetworks))
			require.Equal("remote", effectiveNetworks["network1"].Endpoints[0].GetFromRegistry())
			require.Equal("192.0.2.1", effectiveNetworks["network2"].Gateways[0].GetAddress())
			require.Equal(uint32(15443), effectiveNetworks["network2"].Gateways[0].Port)

			providers := map[string]string{}
			for _, provider := range effectiveMesh.ExtensionProviders {
				providers[provider.Name] = provider.GetOpentelemetry().Service
			}
			require.Equal(tc.expectedProviders, providers)
		})
	}
}

func TestMountedStandardMeshConfigRemainsStandard(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	istiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	istiod.Spec.Template.Spec.Containers[0].VolumeMounts = []core_v1.VolumeMount{{
		MountPath: "/etc/istio/config",
		Name:      "config-volume",
	}}
	istiod.Spec.Template.Spec.Volumes = []core_v1.Volume{{
		Name: "config-volume",
		VolumeSource: core_v1.VolumeSource{ConfigMap: &core_v1.ConfigMapVolumeSource{
			LocalObjectReference: core_v1.LocalObjectReference{Name: "istio"},
		}},
	}}

	client := kubetest.NewFakeK8sClient(
		istiod,
		&core_v1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{Name: "istio", Namespace: "istio-system"},
			Data:       map[string]string{"mesh": "trustDomain: cluster.local"},
		},
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	cache := cache.NewTestingCache(t, client, *conf)
	discovery := istio.NewDiscovery(map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}, cache, conf)

	mesh, err := discovery.Mesh(context.Background())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 1)
	require.NotNil(mesh.ControlPlanes[0].Config.StandardConfig)
	require.Nil(mesh.ControlPlanes[0].Config.FileConfig)
	require.Equal("cluster.local", mesh.ControlPlanes[0].MeshConfig.TrustDomain)
}

// TestMountedMeshConfigFallsBackToStandardConfig verifies that when file-based mesh
// configuration fails to load (ConfigMap missing, key missing, or parse error), Kiali
// falls back to the standard ConfigMap and displays a warning to the user.
//
// This is important because the config precedence order is:
//  1. File config (mounted via --meshConfig flag) - HIGHEST priority
//  2. Standard ConfigMap (istio ConfigMap in control plane namespace)
//  3. Shared ConfigMap (from SHARED_MESH_CONFIG env var) - LOWEST priority
//
// When file config is attempted but fails, we don't want to show empty config - we fall
// back to the next level (standard ConfigMap) and warn the user about the failure.
func TestMountedMeshConfigFallsBackToStandardConfig(t *testing.T) {
	cases := map[string]struct {
		customConfig *core_v1.ConfigMap
		warning      string
	}{
		"ConfigMap missing key": {
			customConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{Name: "custom-config", Namespace: "istio-system"},
				Data:       map[string]string{"other": "trustDomain: ignored.local"},
			},
			warning: "unable to find key [mesh]",
		},
		"ConfigMap not found": {
			warning: "unable to get mesh configuration file ConfigMap",
		},
		"invalid YAML in mesh config file": {
			customConfig: &core_v1.ConfigMap{
				ObjectMeta: v1.ObjectMeta{Name: "custom-config", Namespace: "istio-system"},
				Data:       map[string]string{"mesh": "invalid: yaml: {{{{"},
			},
			warning: "unable to parse mesh configuration file",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			conf := config.NewConfig()
			istiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
			istiod.Spec.Template.Spec.Containers[0].VolumeMounts = []core_v1.VolumeMount{{
				MountPath: "/etc/istio/config",
				Name:      "config-volume",
			}}
			istiod.Spec.Template.Spec.Volumes = []core_v1.Volume{{
				Name: "config-volume",
				VolumeSource: core_v1.VolumeSource{ConfigMap: &core_v1.ConfigMapVolumeSource{
					LocalObjectReference: core_v1.LocalObjectReference{Name: "custom-config"},
				}},
			}}

			objects := []runtime.Object{
				istiod,
				&core_v1.ConfigMap{
					ObjectMeta: v1.ObjectMeta{Name: "istio", Namespace: "istio-system"},
					Data:       map[string]string{"mesh": "trustDomain: cluster.local"},
				},
				certtest.FakeIstioCertificateConfigMap("istio-system"),
			}
			if tc.customConfig != nil {
				objects = append(objects, tc.customConfig)
			}

			client := kubetest.NewFakeK8sClient(objects...)
			cache := cache.NewTestingCache(t, client, *conf)
			discovery := istio.NewDiscovery(map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}, cache, conf)

			mesh, err := discovery.Mesh(context.Background())
			require.NoError(err)
			require.Len(mesh.ControlPlanes, 1)
			require.NotNil(mesh.ControlPlanes[0].Config.StandardConfig)
			require.Nil(mesh.ControlPlanes[0].Config.FileConfig)
			require.Equal("cluster.local", mesh.ControlPlanes[0].MeshConfig.TrustDomain)
			require.Contains(mesh.ControlPlanes[0].ConfigWarning, tc.warning)
		})
	}
}

func TestIsControlPlane(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "cluster1"

	istiodDeployment := fakeIstiodDeployment("cluster1", false)

	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMap := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}

	// Set up client for cluster1 with control plane in istio-system
	k8sClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		kubetest.FakeNamespace("default"),
		istiodDeployment,
		istioConfigMap,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{
		"cluster1": k8sClient,
	}
	cache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cache, conf)

	ctx := context.Background()

	require.True(discovery.IsControlPlane(ctx, "cluster1", "istio-system"),
		"Should return true when namespace matches control plane namespace")

	require.False(discovery.IsControlPlane(ctx, "cluster1", "bookinfo"),
		"Should return false when namespace is not a control plane namespace")

	require.False(discovery.IsControlPlane(ctx, "cluster1", "default"),
		"Should return false when namespace is not a control plane namespace")

	require.True(discovery.IsControlPlane(ctx, "", "istio-system"),
		"Should return true when cluster is empty and namespace matches control plane")

	require.False(discovery.IsControlPlane(ctx, "", "bookinfo"),
		"Should return false when cluster is empty and namespace doesn't match control plane")

	require.False(discovery.IsControlPlane(ctx, "non-existent", "istio-system"),
		"Should return false for non-existent cluster")

	require.False(discovery.IsControlPlane(ctx, "cluster1", ""),
		"Should return false for empty namespace")
}

func TestGetControlPlaneNamespaces(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "cluster1"

	istiodDeploymentCluster1 := fakeIstiodDeployment("cluster1", false)

	const configMapData = `accessLogFile: /dev/stdout
enableAutoMtls: true
rootNamespace: istio-system
trustDomain: cluster.local
`
	istioConfigMapCluster1 := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-system",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}

	// Set up client for cluster1 with control plane in istio-system
	cluster1Client := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("bookinfo"),
		kubetest.FakeNamespace("default"),
		istiodDeploymentCluster1,
		istioConfigMapCluster1,
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	// Create istiod deployment for cluster2 with different namespace
	istiodDeploymentCluster2 := fakeIstiodDeployment("cluster2", false)
	istiodDeploymentCluster2.Namespace = "istio-control"

	istioConfigMapCluster2 := &core_v1.ConfigMap{
		ObjectMeta: v1.ObjectMeta{
			Name:      "istio",
			Namespace: "istio-control",
			Labels:    map[string]string{config.IstioRevisionLabel: "default"},
		},
		Data: map[string]string{"mesh": configMapData},
	}

	cluster2Client := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-control"),
		kubetest.FakeNamespace("production"),
		istiodDeploymentCluster2,
		istioConfigMapCluster2,
		certtest.FakeIstioCertificateConfigMap("istio-control"),
	)

	clients := map[string]kubernetes.ClientInterface{
		"cluster1": cluster1Client,
		"cluster2": cluster2Client,
	}
	cacheNotEmpty := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, cacheNotEmpty, conf)

	ctx := context.Background()

	namespaces := discovery.GetControlPlaneNamespaces(ctx, "cluster1")
	require.Len(namespaces, 1, "Should return exactly one control plane namespace for cluster1")
	require.Contains(namespaces, "istio-system", "Should contain istio-system namespace for cluster1")

	namespaces = discovery.GetControlPlaneNamespaces(ctx, "cluster2")
	require.Len(namespaces, 1, "Should return exactly one control plane namespace for cluster2")
	require.Contains(namespaces, "istio-control", "Should contain istio-control namespace for cluster2")

	namespaces = discovery.GetControlPlaneNamespaces(ctx, "")
	require.Len(namespaces, 2, "Should return control plane namespaces from all clusters")
	require.Contains(namespaces, "istio-system", "Should contain istio-system namespace from cluster1")
	require.Contains(namespaces, "istio-control", "Should contain istio-control namespace from cluster2")

	namespaces = discovery.GetControlPlaneNamespaces(ctx, "non-existent")
	require.Empty(namespaces, "Should return empty slice for non-existent cluster")

	emptyClient := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("default"),
		kubetest.FakeNamespace("kube-system"),
	)
	clientsWithEmpty := map[string]kubernetes.ClientInterface{
		"cluster1":      cluster1Client,
		"cluster2":      cluster2Client,
		"empty-cluster": emptyClient,
	}
	cacheEmpty := cache.NewTestingCacheWithClients(t, clientsWithEmpty, *conf)
	discoveryWithEmpty := istio.NewDiscovery(clientsWithEmpty, cacheEmpty, conf)

	namespaces = discoveryWithEmpty.GetControlPlaneNamespaces(ctx, "empty-cluster")
	require.Empty(namespaces, "Should return empty slice for cluster with no control plane")
}

func TestNamespaceMapWithClusterWideAccessFalse(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	conf.Deployment.AccessibleNamespaces = []string{"bookinfo", "travels", "istio-system"}
	conf.Deployment.ClusterWideAccess = false

	defaultIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	defaultWebhook := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: v1.ObjectMeta{
			Name: "istio-revision-tag-default",
			Labels: map[string]string{
				config.IstioRevisionLabel: "default",
				models.IstioTagLabel:      "default",
			},
		},
	}

	k8s := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "travels", Labels: map[string]string{config.IstioRevisionLabel: "default"}}},
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
		defaultIstiod,
		defaultWebhook,
		fakeIstioConfigMap("default"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
	kialiCache := cache.NewTestingCache(t, k8s, *conf)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	ctx := context.Background()
	mesh, err := discovery.Mesh(ctx)
	require.NoError(err)
	require.NotNil(mesh)

	// Verify control plane was discovered
	require.Len(mesh.ControlPlanes, 1, "Should have exactly one control plane")
	cp := mesh.ControlPlanes[0]
	require.Equal("default", cp.Revision)
	require.Len(cp.ManagedNamespaces, 2, "Should manage bookinfo and travels namespaces")

	// Verify GetRootNamespace works for accessible namespaces
	// This tests that the namespaceMap was populated correctly without cluster-scoped queries
	rootNs := discovery.GetRootNamespace(ctx, conf.KubernetesConfig.ClusterName, "bookinfo")
	require.Equal("istio-system", rootNs, "GetRootNamespace should work for bookinfo namespace")

	rootNs = discovery.GetRootNamespace(ctx, conf.KubernetesConfig.ClusterName, "travels")
	require.Equal("istio-system", rootNs, "GetRootNamespace should work for travels namespace")

	// Verify that control plane namespace (the root namespace) returns itself
	// Even without injection, the root namespace should be identified as such for mesh-wide policy detection
	rootNs = discovery.GetRootNamespace(ctx, conf.KubernetesConfig.ClusterName, "istio-system")
	require.Equal("istio-system", rootNs, "GetRootNamespace should return the root namespace for itself")
}

func TestNamespaceMapWithTagsAndClusterWideAccessFalse(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	conf.Deployment.AccessibleNamespaces = []string{"bookinfo", "travels", "istio-system"}
	conf.Deployment.ClusterWideAccess = false

	// Create control plane with revision 1-23-0 and tag "prod"
	istiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
	istiod.Name = "istiod-1-23-0"
	istiod.Labels[config.IstioRevisionLabel] = "1-23-0"

	tagProd := &admissionregistrationv1.MutatingWebhookConfiguration{
		ObjectMeta: v1.ObjectMeta{
			Name: "istio-revision-tag-prod",
			Labels: map[string]string{
				config.IstioRevisionLabel: "1-23-0",
				models.IstioTagLabel:      "prod",
			},
		},
	}

	allowedToListWebhookReview := &authv1.SelfSubjectAccessReview{
		Spec: authv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authv1.ResourceAttributes{
				Verb:     "list",
				Resource: "mutatingwebhookconfigurations",
				Group:    "admissionregistration.k8s.io",
			},
		},
		Status: authv1.SubjectAccessReviewStatus{
			Allowed: true,
		},
	}

	k8s := kubetest.NewFakeK8sClient(
		// Namespace labeled with tag "prod", not revision "1-23-0"
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "bookinfo", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "travels", Labels: map[string]string{config.IstioRevisionLabel: "prod"}}},
		&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-system"}},
		istiod,
		tagProd,
		fakeIstioConfigMap("1-23-0"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)

	client := &accessReviewClient{
		ClientInterface: k8s,
		AccessReview:    []*authv1.SelfSubjectAccessReview{allowedToListWebhookReview},
	}

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: client}
	kialiCache := cache.NewTestingCacheWithClients(t, clients, *conf)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	ctx := context.Background()
	mesh, err := discovery.Mesh(ctx)
	require.NoError(err)
	require.NotNil(mesh)

	// Verify control plane was discovered with correct tag
	require.Len(mesh.ControlPlanes, 1, "Should have exactly one control plane")
	cp := mesh.ControlPlanes[0]
	require.Equal("1-23-0", cp.Revision)
	require.NotNil(cp.Tag, "Control plane should have a tag")
	require.Equal("prod", cp.Tag.Name, "Tag should be named 'prod'")
	require.Len(cp.ManagedNamespaces, 2, "Should manage bookinfo and travels namespaces")

	// Verify GetRootNamespace works for namespaces labeled with tags
	// This tests that the namespaceMap correctly maps namespaces using tag names
	rootNs := discovery.GetRootNamespace(ctx, conf.KubernetesConfig.ClusterName, "bookinfo")
	require.Equal("istio-system", rootNs, "GetRootNamespace should work for namespace with tag label")

	rootNs = discovery.GetRootNamespace(ctx, conf.KubernetesConfig.ClusterName, "travels")
	require.Equal("istio-system", rootNs, "GetRootNamespace should work for namespace with tag label")
}

// newMeshClusterClient returns a fake client carrying a complete control-plane fixture
// (namespace, istiod, istio ConfigMap, certificate ConfigMap) for the named cluster.
func newMeshClusterClient(clusterName string) *kubetest.FakeK8sClient {
	return kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("istio-system"),
		fakeIstiodDeployment(clusterName, true),
		fakeIstioConfigMap("default"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
}

func TestGetMeshSkipsDegradedRemoteCluster(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	conf.ExternalServices.Istio.IstioAPIEnabled = false

	k8s := newMeshClusterClient(conf.KubernetesConfig.ClusterName)
	// The remote carries a full control plane, so with a healthy cache it contributes a
	// second control plane: the skip below is then observable, and cannot be confused
	// with "scanned and found nothing".
	remoteClient := newMeshClusterClient("remote")
	clients := map[string]kubernetes.ClientInterface{"east": k8s, "remote": remoteClient}

	newDiscovery := func(degraded string) *istio.Discovery {
		kialiCache, access, err := cachetest.NewFakeKialiCache(t.Context(), conf, clients,
			func(context.Context, string, string, string) (cache.DeniedAccess, error) {
				return cache.DeniedAccess{Cluster: true}, nil
			})
		require.NoError(err)
		if degraded != "" {
			require.True(access.ConfirmRevoked(context.Background(), degraded, "apps", "deployments"))
		}
		return istio.NewDiscovery(clients, kialiCache, conf)
	}

	// Baseline: with every cache available, both control planes are discovered.
	mesh, err := newDiscovery("").Mesh(t.Context())
	require.NoError(err)
	require.Len(mesh.ControlPlanes, 2, "baseline: the remote contributes its control plane")

	// A degraded remote is skipped: its control plane must not leak into the mesh.
	mesh, err = newDiscovery("remote").Mesh(t.Context())
	require.NoError(err, "a degraded remote cluster is skipped")
	require.Len(mesh.ControlPlanes, 1)
	for _, cp := range mesh.ControlPlanes {
		require.NotEqual("remote", cp.Cluster.Name, "the degraded cluster's control plane must be absent")
	}
	require.Equal("east", mesh.ControlPlanes[0].Cluster.Name)

	// The home cluster is not skippable.
	_, err = newDiscovery("east").Mesh(t.Context())
	require.Error(err, "the home cluster is still required")
}

func TestGetMeshSkipsRemoteClusterWithNoCache(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	conf.ExternalServices.Istio.IstioAPIEnabled = false

	k8s := newMeshClusterClient(conf.KubernetesConfig.ClusterName)
	// The ghost cluster has a client - carrying a full control-plane fixture, so any
	// code path that scanned it instead of skipping would surface its control plane -
	// but no cache reader, like a misconfigured remote.
	ghostClient := newMeshClusterClient("ghost")
	clients := map[string]kubernetes.ClientInterface{"east": k8s, "ghost": ghostClient}
	readers := map[string]ctrlclient.Reader{"east": k8s}

	kialiCache, err := cache.NewKialiCache(t.Context(), clients, readers, *conf)
	require.NoError(err)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	mesh, err := discovery.Mesh(t.Context())
	require.NoError(err, "a remote cluster with no cache configured is skipped, not fatal")
	require.Len(mesh.ControlPlanes, 1)
	for _, cp := range mesh.ControlPlanes {
		require.NotEqual("ghost", cp.Cluster.Name, "the uncached cluster's control plane must not leak into the mesh")
	}
	require.Equal("east", mesh.ControlPlanes[0].Cluster.Name)
}

func TestGetMeshToleratesWebhookListFailure(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	conf.ExternalServices.Istio.IstioAPIEnabled = false

	// Home can list webhooks and carries a revision-tag webhook, so the mesh must
	// still resolve home's tags when the remote's webhook list fails.
	k8s := kubetest.NewFakeK8sClient(
		fakeDefaultWebhook(),
		kubetest.FakeNamespace("istio-system"),
		fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, true),
		fakeIstioConfigMap("default"),
		certtest.FakeIstioCertificateConfigMap("istio-system"),
	)
	homeClient := approvingClient(k8s)

	remoteK8s := newMeshClusterClient("remote")
	// The remote's access was revoked after Kiali started: the startup SSAR said the
	// webhooks were listable, but the live list is forbidden.
	remoteK8s.KubeClientset.(*kubefake.Clientset).PrependReactor("list", "mutatingwebhookconfigurations",
		func(action k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, fmt.Errorf("mutatingwebhookconfigurations.admissionregistration.k8s.io is forbidden")
		})
	remoteClient := approvingClient(remoteK8s)

	clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: homeClient, "remote": remoteClient}
	readers := map[string]ctrlclient.Reader{conf.KubernetesConfig.ClusterName: k8s, "remote": remoteK8s}

	kialiCache, err := cache.NewKialiCache(t.Context(), clients, readers, *conf)
	require.NoError(err)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	mesh, err := discovery.Mesh(t.Context())
	require.NoError(err, "a cluster whose webhook list fails must not fail the whole mesh")
	require.NotEmpty(mesh.ControlPlanes)
	// Clusters() derives its order from a map, so the control planes' order is not
	// deterministic: locate home's entry rather than assuming index 0.
	var homeControlPlane *models.ControlPlane
	for i := range mesh.ControlPlanes {
		if mesh.ControlPlanes[i].Cluster.Name == conf.KubernetesConfig.ClusterName {
			homeControlPlane = &mesh.ControlPlanes[i]
		}
	}
	require.NotNil(homeControlPlane, "home's control plane is discovered")

	// The failing list was actually attempted on the remote, so the tolerance path ran
	// rather than the remote being skipped for some other reason.
	listed := false
	for _, action := range remoteK8s.KubeClientset.(*kubefake.Clientset).Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "mutatingwebhookconfigurations" {
			listed = true
		}
	}
	require.True(listed, "the remote's webhook list was attempted")

	// The home cluster's tags survived the skip.
	require.NotNil(homeControlPlane.Tag, "home's tags are still resolved when a remote's webhook list fails")
	require.Equal("default", homeControlPlane.Tag.Name)
}

// failingDeploymentListReader wraps a reader and fails every Deployment list, simulating
// an istiod-detection list that errors on the cache (e.g. a read timeout).
type failingDeploymentListReader struct {
	ctrlclient.Reader
}

func (f *failingDeploymentListReader) List(ctx context.Context, list ctrlclient.ObjectList, opts ...ctrlclient.ListOption) error {
	if _, isDeploymentList := list.(*apps_v1.DeploymentList); isDeploymentList {
		return fmt.Errorf("simulated list failure for %T", list)
	}
	return f.Reader.List(ctx, list, opts...)
}

// A remote cluster whose istiod-detection list fails is skipped, so one broken remote
// cannot take down the mesh; the same failure on the home cluster fails the mesh,
// because home is required.
func TestGetMeshSkipsRemoteWithFailedIstiodList(t *testing.T) {
	require := require.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	conf.ExternalServices.Istio.IstioAPIEnabled = false

	k8s := newMeshClusterClient(conf.KubernetesConfig.ClusterName)
	remoteClient := newMeshClusterClient("remote")
	clients := map[string]kubernetes.ClientInterface{"east": k8s, "remote": remoteClient}

	// The remote's reader fails every Deployment list.
	readers := map[string]ctrlclient.Reader{"east": k8s, "remote": &failingDeploymentListReader{Reader: remoteClient}}
	kialiCache, err := cache.NewKialiCache(t.Context(), clients, readers, *conf)
	require.NoError(err)
	discovery := istio.NewDiscovery(clients, kialiCache, conf)

	mesh, err := discovery.Mesh(t.Context())
	require.NoError(err, "a remote whose istiod list fails is skipped, not fatal")
	require.Len(mesh.ControlPlanes, 1)
	require.Equal("east", mesh.ControlPlanes[0].Cluster.Name, "only the home control plane is discovered")

	// The same failure on the home cluster fails the mesh.
	readers = map[string]ctrlclient.Reader{"east": &failingDeploymentListReader{Reader: k8s}, "remote": remoteClient}
	kialiCache, err = cache.NewKialiCache(t.Context(), clients, readers, *conf)
	require.NoError(err)
	discovery = istio.NewDiscovery(clients, kialiCache, conf)

	_, err = discovery.Mesh(t.Context())
	require.Error(err, "the home cluster's istiod list failing is fatal")
}

func TestDiscoverAmbientCustomIstioCRAndMultiMesh(t *testing.T) {
	t.Run("custom Sail Operator Istio CR revision manages unlabeled ambient namespaces", func(t *testing.T) {
		require := require.New(t)
		conf := config.NewConfig()
		conf.KubernetesConfig.ClusterName = "Kubernetes"
		conf.ExternalServices.Istio.IstioAPIEnabled = false

		ambientIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
		ambientIstiod.Name = "istiod-custom-mesh"
		ambientIstiod.Namespace = "istio-custom"
		ambientIstiod.Labels[config.IstioRevisionLabel] = "custom-mesh"
		ambientIstiod.Spec.Template.Spec.Containers[0].Env = append(
			ambientIstiod.Spec.Template.Spec.Containers[0].Env,
			core_v1.EnvVar{Name: "PILOT_ENABLE_AMBIENT", Value: "true"},
		)

		istioCM := &core_v1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{
				Name:      "istio-custom-mesh",
				Namespace: "istio-custom",
				Labels:    map[string]string{config.IstioRevisionLabel: "custom-mesh"},
			},
			Data: map[string]string{
				"mesh": "enableAutoMtls: true\nrootNamespace: istio-custom\ntrustDomain: cluster.local\n",
			},
		}

		objects := []runtime.Object{
			ambientIstiod,
			istioCM,
			certtest.FakeIstioCertificateConfigMap("istio-custom"),
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-custom"}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name:   "orders-ambient",
				Labels: map[string]string{config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue},
			}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name: "payments-ambient-empty-rev",
				Labels: map[string]string{
					config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue,
					config.IstioRevisionLabel:         "",
				},
			}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "outside-mesh"}},
		}

		k8s := kubetest.NewFakeK8sClient(objects...)
		clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
		kialiCache := cache.NewTestingCacheWithClients(t, clients, *conf)
		discovery := istio.NewDiscovery(clients, kialiCache, conf)

		mesh, err := discovery.Mesh(context.Background())
		require.NoError(err)
		require.Len(mesh.ControlPlanes, 1)

		cp := mesh.ControlPlanes[0]
		require.True(cp.IsAmbient)
		require.Equal("custom-mesh", cp.Revision)
		require.Len(cp.ManagedNamespaces, 2)

		ordersNS := slicetest.FindOrFail(t, cp.ManagedNamespaces, func(ns models.Namespace) bool {
			return ns.Name == "orders-ambient"
		})
		require.Equal("custom-mesh", ordersNS.Revision)

		paymentsNS := slicetest.FindOrFail(t, cp.ManagedNamespaces, func(ns models.Namespace) bool {
			return ns.Name == "payments-ambient-empty-rev"
		})
		require.Equal("custom-mesh", paymentsNS.Revision)

		owningCP, err := mesh.ControlPlaneForNamespace(conf.KubernetesConfig.ClusterName, "orders-ambient")
		require.NoError(err)
		require.Equal("istiod-custom-mesh", owningCP.IstiodName)

		owningCPPayments, err := mesh.ControlPlaneForNamespace(conf.KubernetesConfig.ClusterName, "payments-ambient-empty-rev")
		require.NoError(err)
		require.Equal("istiod-custom-mesh", owningCPPayments.IstiodName)

		require.Equal("istio-custom", discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "orders-ambient"))
		require.Equal("istio-custom", discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "payments-ambient-empty-rev"))
		require.Empty(discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "outside-mesh"))
	})

	t.Run("hybrid multi-mesh isolates sidecar and custom-named ambient control planes via discoverySelectors", func(t *testing.T) {
		require := require.New(t)
		conf := config.NewConfig()
		conf.KubernetesConfig.ClusterName = "Kubernetes"
		conf.ExternalServices.Istio.IstioAPIEnabled = false

		sidecarIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
		sidecarIstiod.Name = "istiod-sidecar-mesh"
		sidecarIstiod.Namespace = "istio-sidecar"
		sidecarIstiod.Labels[config.IstioRevisionLabel] = "sidecar-mesh"

		sidecarCM := &core_v1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{
				Name:      "istio-sidecar-mesh",
				Namespace: "istio-sidecar",
				Labels:    map[string]string{config.IstioRevisionLabel: "sidecar-mesh"},
			},
			Data: map[string]string{
				"mesh": "discoverySelectors:\n  - matchLabels:\n      mesh-tenant: legacy\nrootNamespace: istio-sidecar\n",
			},
		}

		ambientIstiod := fakeIstiodDeployment(conf.KubernetesConfig.ClusterName, false)
		ambientIstiod.Name = "istiod-ambient-mesh"
		ambientIstiod.Namespace = "istio-ambient"
		ambientIstiod.Labels[config.IstioRevisionLabel] = "ambient-mesh"
		ambientIstiod.Spec.Template.Spec.Containers[0].Env = append(
			ambientIstiod.Spec.Template.Spec.Containers[0].Env,
			core_v1.EnvVar{Name: "PILOT_ENABLE_AMBIENT", Value: "true"},
		)

		ambientCM := &core_v1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{
				Name:      "istio-ambient-mesh",
				Namespace: "istio-ambient",
				Labels:    map[string]string{config.IstioRevisionLabel: "ambient-mesh"},
			},
			Data: map[string]string{
				"mesh": "discoverySelectors:\n  - matchLabels:\n      mesh-tenant: modern\nrootNamespace: istio-ambient\n",
			},
		}

		objects := []runtime.Object{
			sidecarIstiod,
			sidecarCM,
			certtest.FakeIstioCertificateConfigMap("istio-sidecar"),
			ambientIstiod,
			ambientCM,
			certtest.FakeIstioCertificateConfigMap("istio-ambient"),
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-sidecar"}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-ambient"}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name: "legacy-app",
				Labels: map[string]string{
					config.IstioRevisionLabel: "sidecar-mesh",
					"mesh-tenant":             "legacy",
				},
			}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name: "modern-ambient-app",
				Labels: map[string]string{
					config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue,
					"mesh-tenant":                     "modern",
				},
			}},
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name: "unselected-ambient-app",
				Labels: map[string]string{
					config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue,
					"mesh-tenant":                     "other",
				},
			}},
		}

		k8s := kubetest.NewFakeK8sClient(objects...)
		clients := map[string]kubernetes.ClientInterface{conf.KubernetesConfig.ClusterName: k8s}
		kialiCache := cache.NewTestingCacheWithClients(t, clients, *conf)
		discovery := istio.NewDiscovery(clients, kialiCache, conf)

		mesh, err := discovery.Mesh(context.Background())
		require.NoError(err)
		require.Len(mesh.ControlPlanes, 2)

		sidecarCP := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
			return cp.Revision == "sidecar-mesh"
		})
		ambientCP := slicetest.FindOrFail(t, mesh.ControlPlanes, func(cp models.ControlPlane) bool {
			return cp.Revision == "ambient-mesh"
		})

		require.Len(sidecarCP.ManagedNamespaces, 1)
		require.Equal("legacy-app", sidecarCP.ManagedNamespaces[0].Name)

		require.Len(ambientCP.ManagedNamespaces, 1)
		require.Equal("modern-ambient-app", ambientCP.ManagedNamespaces[0].Name)
		require.Equal("ambient-mesh", ambientCP.ManagedNamespaces[0].Revision)

		require.Equal("istio-sidecar", discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "legacy-app"))
		require.Equal("istio-ambient", discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "modern-ambient-app"))
		require.Empty(discovery.GetRootNamespace(context.Background(), conf.KubernetesConfig.ClusterName, "unselected-ambient-app"))
	})

	t.Run("primary-remote ambient control plane scopes namespaceMap strictly by cluster", func(t *testing.T) {
		require := require.New(t)
		conf := config.NewConfig()
		conf.KubernetesConfig.ClusterName = "primary"
		conf.ExternalServices.Istio.IstioAPIEnabled = false

		primaryIstiod := fakeIstiodDeployment("primary", true)
		primaryIstiod.Name = "istiod-custom-mesh"
		primaryIstiod.Namespace = "istio-custom"
		primaryIstiod.Labels[config.IstioRevisionLabel] = "custom-mesh"
		primaryIstiod.Spec.Template.Spec.Containers[0].Env = append(
			primaryIstiod.Spec.Template.Spec.Containers[0].Env,
			core_v1.EnvVar{Name: "PILOT_ENABLE_AMBIENT", Value: "true"},
		)

		primaryCM := &core_v1.ConfigMap{
			ObjectMeta: v1.ObjectMeta{
				Name:      "istio-custom-mesh",
				Namespace: "istio-custom",
				Labels:    map[string]string{config.IstioRevisionLabel: "custom-mesh"},
			},
			Data: map[string]string{
				"mesh": "enableAutoMtls: true\nrootNamespace: istio-custom\n",
			},
		}

		primaryObjects := []runtime.Object{
			primaryIstiod,
			primaryCM,
			certtest.FakeIstioCertificateConfigMap("istio-custom"),
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "istio-custom"}},
			// Same-named namespace on primary is NOT enrolled in the mesh.
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{Name: "shared-app"}},
		}

		remoteObjects := []runtime.Object{
			certtest.FakeIstioCertificateConfigMap("istio-custom"),
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name:        "istio-custom",
				Annotations: map[string]string{"topology.istio.io/controlPlaneClusters": "primary"},
			}},
			// "shared-app" is Ambient-enrolled ONLY on the remote cluster.
			&core_v1.Namespace{ObjectMeta: v1.ObjectMeta{
				Name:   "shared-app",
				Labels: map[string]string{config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue},
			}},
		}

		clients := map[string]kubernetes.ClientInterface{
			"primary": kubetest.NewFakeK8sClient(primaryObjects...),
			"remote":  kubetest.NewFakeK8sClient(remoteObjects...),
		}
		kialiCache := cache.NewTestingCacheWithClients(t, clients, *conf)
		discovery := istio.NewDiscovery(clients, kialiCache, conf)

		mesh, err := discovery.Mesh(context.Background())
		require.NoError(err)
		require.Len(mesh.ControlPlanes, 1)
		require.Len(mesh.ControlPlanes[0].ManagedNamespaces, 1)
		require.Equal("remote", mesh.ControlPlanes[0].ManagedNamespaces[0].Cluster)
		require.Equal("shared-app", mesh.ControlPlanes[0].ManagedNamespaces[0].Name)

		require.Equal("istio-custom", discovery.GetRootNamespace(context.Background(), "remote", "shared-app"))
		require.Empty(discovery.GetRootNamespace(context.Background(), "primary", "shared-app"))
	})
}
