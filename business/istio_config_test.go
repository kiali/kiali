package business

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/golang/protobuf/ptypes/wrappers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api_networking_v1 "istio.io/api/networking/v1"
	extentions_v1alpha1 "istio.io/client-go/pkg/apis/extensions/v1alpha1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"
	auth_v1 "k8s.io/api/authorization/v1"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	kubefake "k8s.io/client-go/kubernetes/fake"
	kubeclienttesting "k8s.io/client-go/testing"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/data"
	"github.com/kiali/kiali/tests/testutils"
	"github.com/kiali/kiali/tests/testutils/validations"
)

func TestParseListParams(t *testing.T) {
	objects := ""
	labelSelector := ""
	criteria := ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.True(t, criteria.IncludeVirtualServices)
	assert.True(t, criteria.IncludeDestinationRules)
	assert.True(t, criteria.IncludeServiceEntries)
	assert.True(t, criteria.IncludeTrafficExtensions)
	assert.True(t, criteria.IncludeWasmPlugins)

	objects = kubernetes.Gateways.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.True(t, criteria.IncludeGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.K8sGateways.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.True(t, criteria.IncludeK8sGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.VirtualServices.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.True(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.DestinationRules.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.True(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.ServiceEntries.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.True(t, criteria.IncludeServiceEntries)

	objects = kubernetes.VirtualServices.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.True(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.DestinationRules.String() + ";" + kubernetes.VirtualServices.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.True(t, criteria.IncludeVirtualServices)
	assert.True(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)

	objects = kubernetes.TrafficExtensions.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.True(t, criteria.IncludeTrafficExtensions)
	assert.False(t, criteria.IncludeWasmPlugins)
	assert.False(t, criteria.IncludeGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)

	objects = kubernetes.WasmPlugins.String()
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.True(t, criteria.IncludeWasmPlugins)
	assert.False(t, criteria.IncludeTrafficExtensions)
	assert.False(t, criteria.IncludeGateways)

	objects = "notsupported"
	criteria = ParseIstioConfigCriteria(objects, labelSelector, "")

	assert.False(t, criteria.IncludeGateways)
	assert.False(t, criteria.IncludeVirtualServices)
	assert.False(t, criteria.IncludeDestinationRules)
	assert.False(t, criteria.IncludeServiceEntries)
	assert.False(t, criteria.IncludeTrafficExtensions)
}

func TestGetIstioConfigList(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	criteria := IstioConfigCriteria{
		IncludeGateways:         false,
		IncludeVirtualServices:  false,
		IncludeDestinationRules: false,
		IncludeServiceEntries:   false,
	}
	cluster := conf.KubernetesConfig.ClusterName

	configService := mockGetIstioConfigList(t)

	istioconfigList, err := configService.GetIstioConfigList(context.TODO(), cluster, criteria)

	assert.Equal(0, len(istioconfigList.Gateways))
	assert.Equal(0, len(istioconfigList.VirtualServices))
	assert.Equal(0, len(istioconfigList.DestinationRules))
	assert.Equal(0, len(istioconfigList.ServiceEntries))
	assert.Nil(err)

	criteria.IncludeGateways = true

	istioconfigList, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)

	assert.Equal(2, len(istioconfigList.Gateways))
	assert.Equal(0, len(istioconfigList.VirtualServices))
	assert.Equal(0, len(istioconfigList.DestinationRules))
	assert.Equal(0, len(istioconfigList.ServiceEntries))
	assert.Nil(err)

	criteria.IncludeVirtualServices = true

	istioconfigList, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)

	assert.Equal(2, len(istioconfigList.Gateways))
	assert.Equal(2, len(istioconfigList.VirtualServices))
	assert.Equal(0, len(istioconfigList.DestinationRules))
	assert.Equal(0, len(istioconfigList.ServiceEntries))
	assert.Nil(err)

	criteria.IncludeDestinationRules = true

	istioconfigList, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)

	assert.Equal(2, len(istioconfigList.Gateways))
	assert.Equal(2, len(istioconfigList.VirtualServices))
	assert.Equal(2, len(istioconfigList.DestinationRules))
	assert.Equal(0, len(istioconfigList.ServiceEntries))
	assert.Nil(err)

	criteria.IncludeServiceEntries = true

	istioconfigList, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)

	assert.Equal(2, len(istioconfigList.Gateways))
	assert.Equal(2, len(istioconfigList.VirtualServices))
	assert.Equal(2, len(istioconfigList.DestinationRules))
	assert.Equal(1, len(istioconfigList.ServiceEntries))
	assert.Nil(err)
}

func TestGetIstioConfigDetails(t *testing.T) {
	assert := assert.New(t)

	configService := mockGetIstioConfigDetails(t)
	conf := config.Get()

	istioConfigDetails, err := configService.GetIstioConfigDetails(context.TODO(), conf.KubernetesConfig.ClusterName, "test", kubernetes.Gateways, "gw-1")
	assert.Equal("gw-1", istioConfigDetails.Gateway.Name)
	assert.True(istioConfigDetails.Permissions.Update)
	assert.False(istioConfigDetails.Permissions.Delete)
	assert.Equal(conf.KubernetesConfig.ClusterName, istioConfigDetails.Namespace.Cluster)
	assert.Nil(err)

	istioConfigDetails, err = configService.GetIstioConfigDetails(context.TODO(), conf.KubernetesConfig.ClusterName, "test", kubernetes.VirtualServices, "reviews")
	assert.Equal("reviews", istioConfigDetails.VirtualService.Name)
	assert.Equal("VirtualService", istioConfigDetails.VirtualService.Kind)
	assert.Equal("networking.istio.io/v1", istioConfigDetails.VirtualService.APIVersion)
	assert.Nil(err)

	istioConfigDetails, err = configService.GetIstioConfigDetails(context.TODO(), conf.KubernetesConfig.ClusterName, "test", kubernetes.DestinationRules, "reviews-dr")
	assert.Equal("reviews-dr", istioConfigDetails.DestinationRule.Name)
	assert.Equal("DestinationRule", istioConfigDetails.DestinationRule.Kind)
	assert.Equal("networking.istio.io/v1", istioConfigDetails.DestinationRule.APIVersion)
	assert.Nil(err)

	istioConfigDetails, err = configService.GetIstioConfigDetails(context.TODO(), conf.KubernetesConfig.ClusterName, "test", kubernetes.ServiceEntries, "googleapis")
	assert.Equal("googleapis", istioConfigDetails.ServiceEntry.Name)
	assert.Equal("ServiceEntry", istioConfigDetails.ServiceEntry.Kind)
	assert.Equal("networking.istio.io/v1", istioConfigDetails.ServiceEntry.APIVersion)
	assert.Nil(err)
}

func TestCheckMulticlusterPermissions(t *testing.T) {
	assert := assert.New(t)

	configService := mockGetIstioConfigDetailsMulticluster(t)

	istioConfigDetails, err := configService.GetIstioConfigDetails(context.TODO(), config.Get().KubernetesConfig.ClusterName, "test", kubernetes.Gateways, "gw-1")
	assert.Equal("gw-1", istioConfigDetails.Gateway.Name)
	assert.True(istioConfigDetails.Permissions.Update)
	assert.False(istioConfigDetails.Permissions.Delete)
	assert.Equal(config.Get().KubernetesConfig.ClusterName, istioConfigDetails.Namespace.Cluster)
	assert.Nil(err)

	istioConfigDetailsRemote, err := configService.GetIstioConfigDetails(context.TODO(), "east", "test", kubernetes.Gateways, "gw-1")
	assert.Equal("gw-1", istioConfigDetailsRemote.Gateway.Name)
	assert.True(istioConfigDetailsRemote.Permissions.Update)
	assert.False(istioConfigDetailsRemote.Permissions.Delete)
	assert.Equal("east", istioConfigDetailsRemote.Namespace.Cluster)
	assert.Nil(err)
}

// Regression test for https://github.com/kiali/kiali/issues/10486
// A role that names individual resources (no resources: ["*"] wildcard),
// like the OLM-generated ClusterRoles aggregated into OpenShift's admin/edit,
// must still grant permissions when checked by plural resource name.
func TestGetIstioConfigPermissionsNamedResources(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	config.Set(conf)

	verbs := map[string]bool{"create": true, "patch": true, "delete": true}
	rules := map[string]map[string]bool{
		"networking.istio.io/sidecars":             verbs,
		"networking.istio.io/gateways":             verbs,
		"networking.istio.io/serviceentries":       verbs,
		"security.istio.io/authorizationpolicies":  verbs,
		"security.istio.io/peerauthentications":    verbs,
		"security.istio.io/requestauthentications": verbs,
	}

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}})
	configService := NewLayerBuilder(t, conf).WithClient(&fakeAccessReview{k8s, rules}).Build().IstioConfig

	permissions := configService.GetIstioConfigPermissions(context.TODO(), []string{"test"}, conf.KubernetesConfig.ClusterName)
	assert.NotNil(permissions["test"])

	for _, gvk := range []schema.GroupVersionKind{
		kubernetes.Sidecars,
		kubernetes.Gateways,
		kubernetes.ServiceEntries,
		kubernetes.AuthorizationPolicies,
		kubernetes.PeerAuthentications,
		kubernetes.RequestAuthentications,
	} {
		perm := (*permissions["test"])[gvk.String()]
		if assert.NotNil(perm, gvk.String()) {
			assert.True(perm.Create, gvk.String())
			assert.True(perm.Update, gvk.String())
			assert.True(perm.Delete, gvk.String())
		}
	}

	// Types not granted by the role stay denied.
	for _, gvk := range []schema.GroupVersionKind{
		kubernetes.K8sGateways,
		kubernetes.K8sReferenceGrants,
	} {
		perm := (*permissions["test"])[gvk.String()]
		if assert.NotNil(perm, gvk.String()) {
			assert.False(perm.Create, gvk.String())
			assert.False(perm.Update, gvk.String())
			assert.False(perm.Delete, gvk.String())
		}
	}
}

// A role granting resources: ["*"] in an API group (like Kiali's own role
// template) must keep working with per-resource checks.
func TestGetIstioConfigPermissionsWildcardResources(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	config.Set(conf)

	verbs := map[string]bool{"create": true, "patch": true, "delete": true}
	rules := map[string]map[string]bool{
		"networking.istio.io/*": verbs,
		"security.istio.io/*":   verbs,
	}

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}})
	configService := NewLayerBuilder(t, conf).WithClient(&fakeAccessReview{k8s, rules}).Build().IstioConfig

	permissions := configService.GetIstioConfigPermissions(context.TODO(), []string{"test"}, conf.KubernetesConfig.ClusterName)
	assert.NotNil(permissions["test"])

	for _, gvk := range []schema.GroupVersionKind{
		kubernetes.Sidecars,
		kubernetes.Gateways,
		kubernetes.ServiceEntries,
		kubernetes.AuthorizationPolicies,
		kubernetes.PeerAuthentications,
		kubernetes.RequestAuthentications,
	} {
		perm := (*permissions["test"])[gvk.String()]
		if assert.NotNil(perm, gvk.String()) {
			assert.True(perm.Create, gvk.String())
			assert.True(perm.Update, gvk.String())
			assert.True(perm.Delete, gvk.String())
		}
	}
}

func mockGetIstioConfigList(t *testing.T) IstioConfigService {
	conf := config.NewConfig()
	return NewLayerBuilder(t, conf).WithClient(fakeIstioConfigClient(t)).Build().IstioConfig
}

// fakeIstioConfigClient builds the fake client holding the standard config
// fixtures (gateways, virtual services, destination rules, service entries).
func fakeIstioConfigClient(t *testing.T) *kubetest.FakeK8sClient {
	t.Helper()
	fakeIstioObjects := []runtime.Object{&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}}}
	for _, g := range fakeGetGateways() {
		fakeIstioObjects = append(fakeIstioObjects, g.DeepCopyObject())
	}
	for _, v := range fakeGetVirtualServices() {
		fakeIstioObjects = append(fakeIstioObjects, v.DeepCopyObject())
	}
	for _, d := range fakeGetDestinationRules() {
		fakeIstioObjects = append(fakeIstioObjects, d.DeepCopyObject())
	}
	for _, s := range fakeGetServiceEntries() {
		fakeIstioObjects = append(fakeIstioObjects, s.DeepCopyObject())
	}
	k8s := kubetest.NewFakeK8sClient(
		fakeIstioObjects...,
	)
	k8s.OpenShift = true
	k8s.AllowAllSelfSubjectAccessReviews()
	return k8s
}

// TestGetIstioConfigMapSkipsDegradedCluster pins the aggregate's degradation policy: a
// cluster whose cache cannot serve reads (here: degraded through the real public path,
// a revocation confirmed by the access check) is skipped with a warning while the healthy
// clusters' config is still returned. Before the fix, any single cluster's unavailable
// cache failed the whole aggregate, and the mesh graph's CheckError on that error failed
// the entire graph for one degraded remote.
func TestGetIstioConfigMapSkipsDegradedCluster(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	config.Set(conf)

	clients := map[string]kubernetes.UserClientInterface{
		"east": fakeIstioConfigClient(t),
		"west": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("test")),
	}

	// Degrade west through the real public path: the access check concludes a full
	// revocation, exactly as the watch-error handler would after the SA lost its roles.
	clusterAccess := cache.NewClusterAccess(func(ctx context.Context, cluster, group, resource string) (cache.DeniedAccess, error) {
		if cluster == "west" {
			return cache.DeniedAccess{Cluster: true}, nil
		}
		return cache.DeniedAccess{}, nil
	})
	assert.True(clusterAccess.ConfirmRevoked(context.TODO(), "west", "apps", "deployments"), "the check must confirm the revocation")

	readers := map[string]ctrlclient.Reader{}
	for cluster, c := range clients {
		readers[cluster] = c
	}
	kialiCache, err := cache.NewKialiCache(context.TODO(), kubernetes.ConvertFromUserClients(clients), readers, *conf, cache.WithClusterAccess(clusterAccess))
	require.NoError(t, err)

	layer := NewLayerBuilder(t, conf).WithClients(clients).WithCache(kialiCache).Build()

	configMap, err := layer.IstioConfig.GetIstioConfigMap(context.TODO(), meta_v1.NamespaceAll, IstioConfigCriteria{IncludeGateways: true})

	assert.NoError(err, "a degraded cluster must not fail the aggregate")
	assert.NotContains(configMap, "west", "the degraded cluster must be skipped")
	eastList, found := configMap["east"]
	assert.True(found, "the healthy cluster must still be served")
	assert.Equal(2, len(eastList.Gateways))
}

// failingGatewayReader delegates everything to the wrapped fake client except gateway
// lists, which fail with a plain error: neither a degraded, uncached, nor unreachable
// cluster, so the aggregate must not skip it.
type failingGatewayReader struct {
	*kubetest.FakeK8sClient
}

func (f *failingGatewayReader) List(ctx context.Context, list ctrlclient.ObjectList, opts ...ctrlclient.ListOption) error {
	if _, ok := list.(*networking_v1.GatewayList); ok {
		return errors.New("a plain read failure")
	}
	return f.FakeK8sClient.List(ctx, list, opts...)
}

// TestGetIstioConfigMapFailsOnNonSentinelError pins the skip's boundary: only a cluster
// whose cache cannot serve reads is skipped. Any other failure - here, a plain read
// error on a healthy cluster's cache - is a real error and still fails the aggregate,
// preserving the fail-loud behavior for everything that is not the degradation path.
func TestGetIstioConfigMapFailsOnNonSentinelError(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	config.Set(conf)

	east := fakeIstioConfigClient(t)
	clients := map[string]kubernetes.UserClientInterface{"east": east}

	kialiCache, err := cache.NewKialiCache(context.TODO(), kubernetes.ConvertFromUserClients(clients), map[string]ctrlclient.Reader{"east": &failingGatewayReader{FakeK8sClient: east}}, *conf)
	require.NoError(t, err)

	layer := NewLayerBuilder(t, conf).WithClients(clients).WithCache(kialiCache).Build()

	_, err = layer.IstioConfig.GetIstioConfigMap(context.TODO(), meta_v1.NamespaceAll, IstioConfigCriteria{IncludeGateways: true})

	assert.Error(err, "a non-sentinel read failure must fail the aggregate")
}

func fakeGetGateways() []*networking_v1.Gateway {
	gw1 := data.CreateEmptyGateway("gw-1", "test", map[string]string{
		"app": "my-gateway1-controller",
	})
	gw1.Spec.Servers = []*api_networking_v1.Server{
		{
			Port: &api_networking_v1.Port{
				Number:   80,
				Name:     "http",
				Protocol: "HTTP",
			},
			Hosts: []string{
				"uk.bookinfo.com",
				"eu.bookinfo.com",
			},
			Tls: &api_networking_v1.ServerTLSSettings{
				HttpsRedirect: true,
			},
		},
	}

	gw2 := data.CreateEmptyGateway("gw-2", "test", map[string]string{
		"app": "my-gateway2-controller",
	})
	gw2.Spec.Servers = []*api_networking_v1.Server{
		{
			Port: &api_networking_v1.Port{
				Number:   80,
				Name:     "http",
				Protocol: "HTTP",
			},
			Hosts: []string{
				"uk.bookinfo.com",
				"eu.bookinfo.com",
			},
			Tls: &api_networking_v1.ServerTLSSettings{
				HttpsRedirect: true,
			},
		},
	}

	return []*networking_v1.Gateway{gw1, gw2}
}

func fakeGetVirtualServices() []*networking_v1.VirtualService {
	virtualService1 := data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("reviews", "v2", 50),
		data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("reviews", "v3", 50),
			data.CreateEmptyVirtualService("reviews", "test", []string{"reviews"}),
		),
	)

	virtualService2 := data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("details", "v2", 50),
		data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("details", "v3", 50),
			data.CreateEmptyVirtualService("details", "test", []string{"details"}),
		),
	)

	return []*networking_v1.VirtualService{virtualService1, virtualService2}
}

func fakeGetDestinationRules() []*networking_v1.DestinationRule {
	destinationRule1 := data.AddSubsetToDestinationRule(data.CreateSubset("v1", "v1"),
		data.AddSubsetToDestinationRule(data.CreateSubset("v2", "v2"),
			data.CreateEmptyDestinationRule("test", "reviews-dr", "reviews")))

	errors := wrappers.UInt32Value{Value: 50}
	destinationRule1.Spec.TrafficPolicy = &api_networking_v1.TrafficPolicy{
		ConnectionPool: &api_networking_v1.ConnectionPoolSettings{
			Http: &api_networking_v1.ConnectionPoolSettings_HTTPSettings{
				MaxRequestsPerConnection: 100,
			},
		},
		OutlierDetection: &api_networking_v1.OutlierDetection{
			Consecutive_5XxErrors: &errors,
		},
	}

	destinationRule2 := data.AddSubsetToDestinationRule(data.CreateSubset("v1", "v1"),
		data.AddSubsetToDestinationRule(data.CreateSubset("v2", "v2"),
			data.CreateEmptyDestinationRule("test", "details-dr", "details")))

	destinationRule2.Spec.TrafficPolicy = &api_networking_v1.TrafficPolicy{
		ConnectionPool: &api_networking_v1.ConnectionPoolSettings{
			Http: &api_networking_v1.ConnectionPoolSettings_HTTPSettings{
				MaxRequestsPerConnection: 100,
			},
		},
		OutlierDetection: &api_networking_v1.OutlierDetection{
			Consecutive_5XxErrors: &errors,
		},
	}

	return []*networking_v1.DestinationRule{destinationRule1, destinationRule2}
}

func fakeGetServiceEntries() []*networking_v1.ServiceEntry {
	serviceEntry := networking_v1.ServiceEntry{}
	serviceEntry.Name = "googleapis"
	serviceEntry.Namespace = "test"
	serviceEntry.Spec.Hosts = []string{
		"*.googleapis.com",
	}
	serviceEntry.Spec.Ports = []*api_networking_v1.ServicePort{
		{
			Number:   443,
			Name:     "https",
			Protocol: "HTTP",
		},
	}
	return []*networking_v1.ServiceEntry{&serviceEntry}
}

func fakeGetSelfSubjectAccessReview() []*auth_v1.SelfSubjectAccessReview {
	create := auth_v1.SelfSubjectAccessReview{
		Spec: auth_v1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &auth_v1.ResourceAttributes{
				Namespace: "test",
				Verb:      "create",
				Resource:  "destinationrules",
			},
		},
		Status: auth_v1.SubjectAccessReviewStatus{
			Allowed: true,
			Reason:  "authorized",
		},
	}
	update := auth_v1.SelfSubjectAccessReview{
		Spec: auth_v1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &auth_v1.ResourceAttributes{
				Namespace: "test",
				Verb:      "patch",
				Resource:  "destinationrules",
			},
		},
		Status: auth_v1.SubjectAccessReviewStatus{
			Allowed: true,
			Reason:  "authorized",
		},
	}
	delete := auth_v1.SelfSubjectAccessReview{
		Spec: auth_v1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &auth_v1.ResourceAttributes{
				Namespace: "test",
				Verb:      "delete",
				Resource:  "destinationrules",
			},
		},
		Status: auth_v1.SubjectAccessReviewStatus{
			Allowed: false,
			Reason:  "not authorized",
		},
	}
	return []*auth_v1.SelfSubjectAccessReview{&create, &update, &delete}
}

// Need to mock out the SelfSubjectAccessReview.
type fakeAccessReview struct {
	kubernetes.UserClientInterface
	// rules emulates RBAC roles that name individual resources (like the
	// OLM-generated ClusterRoles aggregated into OpenShift's admin/edit).
	// Keyed by "api/resource" (wildcards "api/*" and "*/*" are honored) with
	// the set of allowed verbs. When nil, a legacy fixed response is returned.
	rules map[string]map[string]bool
}

func (a *fakeAccessReview) allowed(api, resourceType, verb string) bool {
	for _, key := range []string{api + "/" + resourceType, api + "/*", "*/*"} {
		if a.rules[key][verb] {
			return true
		}
	}
	return false
}

func (a *fakeAccessReview) GetSelfSubjectAccessReview(ctx context.Context, namespace, api, resourceType string, verbs []string) ([]*auth_v1.SelfSubjectAccessReview, error) {
	if a.rules == nil {
		return fakeGetSelfSubjectAccessReview(), nil
	}
	ssars := make([]*auth_v1.SelfSubjectAccessReview, 0, len(verbs))
	for _, verb := range verbs {
		ssars = append(ssars, &auth_v1.SelfSubjectAccessReview{
			Spec: auth_v1.SelfSubjectAccessReviewSpec{
				ResourceAttributes: &auth_v1.ResourceAttributes{
					Namespace: namespace,
					Verb:      verb,
					Group:     api,
					Resource:  resourceType,
				},
			},
			Status: auth_v1.SubjectAccessReviewStatus{
				Allowed: a.allowed(api, resourceType, verb),
			},
		})
	}
	return ssars, nil
}

func mockGetIstioConfigDetails(t *testing.T) IstioConfigService {
	conf := config.NewConfig()
	config.Set(conf)
	fakeIstioObjects := []runtime.Object{
		fakeGetGateways()[0],
		fakeGetVirtualServices()[0],
		fakeGetDestinationRules()[0],
		fakeGetServiceEntries()[0],
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}},
	}
	k8s := kubetest.NewFakeK8sClient(fakeIstioObjects...)
	k8s.OpenShift = true

	return NewLayerBuilder(t, conf).WithClient(&fakeAccessReview{UserClientInterface: k8s}).Build().IstioConfig
}

func mockGetIstioConfigDetailsMulticluster(t *testing.T) IstioConfigService {
	conf := config.NewConfig()
	config.Set(conf)
	fakeIstioObjects := []runtime.Object{
		fakeGetGateways()[0],
		fakeGetVirtualServices()[0],
		fakeGetDestinationRules()[0],
		fakeGetServiceEntries()[0],
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}},
	}
	k8s := kubetest.NewFakeK8sClient(fakeIstioObjects...)
	k8s.OpenShift = true

	k8sclients := make(map[string]kubernetes.UserClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = &fakeAccessReview{UserClientInterface: k8s}
	k8sclients["east"] = &fakeAccessReview{UserClientInterface: k8s}

	return NewLayerBuilder(t, conf).WithClients(k8sclients).Build().IstioConfig
}

func TestIsValidHost(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)

	vs := data.CreateEmptyVirtualService("reviews", "test", []string{"reviews"})
	vs = data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("reviews", "v2", 50), vs)
	vs = data.AddHttpRoutesToVirtualService(data.CreateHttpRouteDestination("reviews", "v3", 50), vs)

	id := config.ResolveIdentityDomain(conf.ExternalServices.Istio.IstioIdentityDomain, "")
	assert.False(t, models.IsVSValidHost(vs, "test", "", id))
	assert.False(t, models.IsVSValidHost(vs, "test", "ratings", id))
	assert.True(t, models.IsVSValidHost(vs, "test", "reviews", id))
}

func TestHasCircuitBreaker(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)

	errors := wrappers.UInt32Value{Value: 50}
	dRule1 := data.CreateEmptyDestinationRule("test", "reviews", "reviews")
	dRule1.Spec.TrafficPolicy = &api_networking_v1.TrafficPolicy{
		ConnectionPool: &api_networking_v1.ConnectionPoolSettings{
			Http: &api_networking_v1.ConnectionPoolSettings_HTTPSettings{
				MaxRequestsPerConnection: 100,
			},
		},
		OutlierDetection: &api_networking_v1.OutlierDetection{
			Consecutive_5XxErrors: &errors,
		},
	}
	dRule1 = data.AddSubsetToDestinationRule(data.CreateSubset("v1", "v1"), dRule1)
	dRule1 = data.AddSubsetToDestinationRule(data.CreateSubset("v2", "v2"), dRule1)

	id := config.ResolveIdentityDomain(conf.ExternalServices.Istio.IstioIdentityDomain, "")
	assert.False(t, models.HasDRCircuitBreaker(dRule1, "test", "", "", id))
	assert.True(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews", "", id))
	assert.False(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews-bad", "", id))
	assert.True(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews", "v1", id))
	assert.True(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews", "v2", id))
	assert.True(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews", "v3", id))
	assert.False(t, models.HasDRCircuitBreaker(dRule1, "test", "reviews-bad", "v2", id))

	dRule2 := data.CreateEmptyDestinationRule("test", "reviews", "reviews")
	dRule2 = data.AddSubsetToDestinationRule(data.CreateSubset("v1", "v1"), dRule2)
	dRule2 = data.AddSubsetToDestinationRule(data.CreateSubset("v2", "v2"), dRule2)
	dRule2.Spec.Subsets[1].TrafficPolicy = &api_networking_v1.TrafficPolicy{
		ConnectionPool: &api_networking_v1.ConnectionPoolSettings{
			Http: &api_networking_v1.ConnectionPoolSettings_HTTPSettings{
				MaxRequestsPerConnection: 100,
			},
		},
		OutlierDetection: &api_networking_v1.OutlierDetection{
			Consecutive_5XxErrors: &errors,
		},
	}

	assert.True(t, models.HasDRCircuitBreaker(dRule2, "test", "reviews", "", id))
	assert.False(t, models.HasDRCircuitBreaker(dRule2, "test", "reviews", "v1", id))
	assert.True(t, models.HasDRCircuitBreaker(dRule2, "test", "reviews", "v2", id))
	assert.False(t, models.HasDRCircuitBreaker(dRule2, "test", "reviews-bad", "v2", id))
}

func TestDeleteIstioConfigDetails(t *testing.T) {
	assert := assert.New(t)
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
		data.CreateEmptyVirtualService("reviews-to-delete", "test", []string{"reviews"}),
	)
	conf := config.NewConfig()
	config.Set(conf)

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	err := configService.DeleteIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.VirtualServices, "reviews-to-delete")
	assert.Nil(err)
}

func TestUpdateIstioConfigDetails(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
		data.CreateEmptyVirtualService("reviews-to-update", "test", []string{"reviews"}),
	)
	conf := config.NewConfig()
	config.Set(conf)

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	updatedVirtualService, err := configService.UpdateIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.VirtualServices, "reviews-to-update", "{}")
	require.NoError(err)
	assert.Equal("test", updatedVirtualService.Namespace.Name)
	assert.Equal(conf.KubernetesConfig.ClusterName, updatedVirtualService.Namespace.Cluster)
	assert.Equal(kubernetes.VirtualServices.String(), updatedVirtualService.ObjectGVK.String())
	assert.Equal("reviews-to-update", updatedVirtualService.VirtualService.Name)
}

func TestCreateIstioConfigDetails(t *testing.T) {
	assert := assert.New(t)
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
	)
	conf := config.NewConfig()
	config.Set(conf)
	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	createVirtualService, err := configService.CreateIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.VirtualServices, []byte("{}"))
	assert.Equal("test", createVirtualService.Namespace.Name)
	assert.Equal(conf.KubernetesConfig.ClusterName, createVirtualService.Namespace.Cluster)
	assert.Equal(kubernetes.VirtualServices.String(), createVirtualService.ObjectGVK.String())
	// Name is now encoded in the payload of the virtualservice so, it modifies this test
	// assert.Equal("reviews-to-update", createVirtualService.VirtualService.Name)
	assert.Nil(err)
}

func TestFilterIstioObjectsForWorkloadSelector(t *testing.T) {
	assert := assert.New(t)

	path := "../tests/data/filters/workload-selector-filter.yaml"
	loader := &validations.YamlFixtureLoader{Filename: path}
	err := loader.Load()
	if err != nil {
		t.Error("Error loading test data.")
	}

	istioConfigList := loader.GetResources()

	s := "app=my-gateway"
	gw := kubernetes.FilterGatewaysBySelector(s, istioConfigList.Gateways)
	assert.Equal(1, len(gw))
	assert.Equal("my-gateway", gw[0].Name)

	s = "app=my-envoyfilter"
	ef := kubernetes.FilterEnvoyFiltersBySelector(s, istioConfigList.EnvoyFilters)
	assert.Equal(1, len(ef))
	assert.Equal("my-envoyfilter", ef[0].Name)

	s = "app=my-sidecar"
	sc := kubernetes.FilterSidecarsBySelector(s, istioConfigList.Sidecars)
	assert.Equal(1, len(sc))
	assert.Equal("my-sidecar", sc[0].Name)

	s = "app=my-security"
	ap := kubernetes.FilterAuthorizationPoliciesBySelector(s, istioConfigList.AuthorizationPolicies)
	assert.Equal(1, len(ap))

	s = "app=my-security"
	ra := kubernetes.FilterRequestAuthenticationsBySelector(s, istioConfigList.RequestAuthentications)
	assert.Equal(1, len(ra))

	s = "app=my-security"
	pa := kubernetes.FilterPeerAuthenticationsBySelector(s, istioConfigList.PeerAuthentications)
	assert.Equal(1, len(pa))
}

func TestListWithAllNamespacesButNoAccessReturnsEmpty(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := config.NewConfig()
	conf.KubernetesConfig.CacheTokenNamespaceDuration = 10000
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	kubernetes.SetConfig(t, *conf)
	fakeIstioObjects := []runtime.Object{
		kubetest.FakeNamespace("test"),
	}
	fakeIstioObjects = append(fakeIstioObjects, kubernetes.ToRuntimeObjects(fakeGetGateways())...)
	k8s := kubetest.NewFakeK8sClient(fakeIstioObjects...)

	// Set the token and set the namespaces so that when namespace access is checked,
	// the token namespace cache will be used but will not have the "test" namespace
	// in it so the list should return empty.
	k8s.Token = "test"
	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig
	configService.kialiCache.SetClusterNamespaces("test", "Kubernetes", []models.Namespace{{Cluster: "Kubernetes", Name: "nottest"}})

	criteria := IstioConfigCriteria{
		IncludeGateways: true,
	}

	istioConfigList, err := configService.GetIstioConfigList(context.Background(), conf.KubernetesConfig.ClusterName, criteria)
	require.NoError(err)

	assert.Len(istioConfigList.Gateways, 0)
}

func TestListNamespaceScopedReturnsAllAccessibleNamespaces(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)

	conf := testutils.GetConfigFromYaml(t, `
kubernetes_config:
  cache_token_namespace_duration: 10000
deployment:
  cluster_wide_access: false
  discovery_selectors:
    default:
    - matchLabels: {"kubernetes.io/metadata.name": "test" }
    - matchLabels: {"kubernetes.io/metadata.name": "test-b" }
    - matchLabels: {"kubernetes.io/metadata.name": "istio-system" }
`)
	kubernetes.SetConfig(t, *conf)
	objects := []runtime.Object{
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespace("test"),
		kubetest.FakeNamespace("test-b"),
		kubetest.FakeNamespace("test-c"),
	}
	objects = append(objects, kubernetes.ToRuntimeObjects(fakeGetGateways())...)
	testBGateways := fakeGetGateways()
	for _, gateway := range testBGateways {
		gateway.Namespace = "test-b"
		objects = append(objects, gateway)
	}
	testCGateways := fakeGetGateways()
	for _, gateway := range testCGateways {
		gateway.Namespace = "test-c"
		objects = append(objects, gateway)
	}
	k8s := kubetest.NewFakeK8sClient(objects...)
	k8s.AllowAllSelfSubjectAccessReviews()

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	criteria := IstioConfigCriteria{
		IncludeGateways: true,
	}

	istioConfigList, err := configService.GetIstioConfigList(context.Background(), conf.KubernetesConfig.ClusterName, criteria)
	require.NoError(err)

	assert.Len(istioConfigList.Gateways, 4)
}

func fakeGetTrafficExtensions() []*extentions_v1alpha1.TrafficExtension {
	tx1 := &extentions_v1alpha1.TrafficExtension{
		ObjectMeta: meta_v1.ObjectMeta{
			Name:      "my-wasm-filter",
			Namespace: "test",
		},
	}
	tx2 := &extentions_v1alpha1.TrafficExtension{
		ObjectMeta: meta_v1.ObjectMeta{
			Name:      "my-lua-filter",
			Namespace: "test",
		},
	}
	return []*extentions_v1alpha1.TrafficExtension{tx1, tx2}
}

func TestGetIstioConfigListIncludesTrafficExtensions(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)
	cluster := conf.KubernetesConfig.ClusterName

	fakeIstioObjects := []runtime.Object{
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}},
	}
	for _, tx := range fakeGetTrafficExtensions() {
		fakeIstioObjects = append(fakeIstioObjects, tx.DeepCopyObject())
	}
	k8s := kubetest.NewFakeK8sClient(fakeIstioObjects...)
	k8s.AllowAllSelfSubjectAccessReviews()

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	// Without IncludeTrafficExtensions, list should be empty.
	criteria := IstioConfigCriteria{IncludeTrafficExtensions: false}
	list, err := configService.GetIstioConfigList(context.TODO(), cluster, criteria)
	assert.Nil(err)
	assert.Equal(0, len(list.TrafficExtensions))

	// With IncludeTrafficExtensions, both objects should be returned.
	criteria.IncludeTrafficExtensions = true
	list, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)
	assert.Nil(err)
	assert.Equal(2, len(list.TrafficExtensions))

	names := []string{list.TrafficExtensions[0].Name, list.TrafficExtensions[1].Name}
	assert.Contains(names, "my-wasm-filter")
	assert.Contains(names, "my-lua-filter")
}

func TestGetIstioConfigDetailsTrafficExtension(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	txObjects := fakeGetTrafficExtensions()
	fakeIstioObjects := []runtime.Object{
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}},
		txObjects[0],
	}
	k8s := kubetest.NewFakeK8sClient(fakeIstioObjects...)
	k8s.OpenShift = true

	configService := NewLayerBuilder(t, conf).WithClient(&fakeAccessReview{UserClientInterface: k8s}).Build().IstioConfig

	details, err := configService.GetIstioConfigDetails(context.TODO(), conf.KubernetesConfig.ClusterName, "test", kubernetes.TrafficExtensions, "my-wasm-filter")
	assert.Nil(err)
	assert.NotNil(details.TrafficExtension)
	assert.Equal("my-wasm-filter", details.TrafficExtension.Name)
	assert.Equal("test", details.TrafficExtension.Namespace)
}

func TestDeleteIstioConfigDetailsTrafficExtension(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	tx := fakeGetTrafficExtensions()[0]
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
		tx,
	)

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	err := configService.DeleteIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.TrafficExtensions, "my-wasm-filter")
	assert.Nil(err)
}

func TestCreateIstioConfigDetailsTrafficExtension(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	k8s := kubetest.NewFakeK8sClient(kubetest.FakeNamespace("test"))
	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	payload, _ := json.Marshal(map[string]any{
		"apiVersion": "extensions.istio.io/v1alpha1",
		"kind":       "TrafficExtension",
		"metadata":   map[string]string{"name": "new-filter", "namespace": "test"},
	})
	details, err := configService.CreateIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.TrafficExtensions, payload)
	assert.Nil(err)
	assert.Equal("test", details.Namespace.Name)
	assert.Equal(conf.KubernetesConfig.ClusterName, details.Namespace.Cluster)
	assert.Equal(kubernetes.TrafficExtensions.String(), details.ObjectGVK.String())
}

func TestUpdateIstioConfigDetailsTrafficExtension(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	tx := fakeGetTrafficExtensions()[0]
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
		tx,
	)
	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	updated, err := configService.UpdateIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.TrafficExtensions, "my-wasm-filter", "{}")
	require.NoError(err)
	assert.Equal("test", updated.Namespace.Name)
	assert.Equal(conf.KubernetesConfig.ClusterName, updated.Namespace.Cluster)
	assert.Equal(kubernetes.TrafficExtensions.String(), updated.ObjectGVK.String())
	assert.Equal("my-wasm-filter", updated.TrafficExtension.Name)
}

func TestGetIstioConfigListTrafficExtensionsMissingCRD(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)
	cluster := conf.KubernetesConfig.ClusterName

	// Build a client without any TrafficExtension objects - the cache will simply return empty.
	// A missing CRD is handled in GetIstioConfigList via api_meta.IsNoMatchError; here we verify
	// that when IsIstioAPI() returns true (the default for the fake client) and the list succeeds
	// with zero items, the result is an empty (non-nil) slice.
	k8s := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}},
	)
	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig

	criteria := IstioConfigCriteria{IncludeTrafficExtensions: true}
	list, err := configService.GetIstioConfigList(context.TODO(), cluster, criteria)
	assert.Nil(err)
	assert.NotNil(list.TrafficExtensions)
	assert.Equal(0, len(list.TrafficExtensions))
}

func TestUpdateIstioObjectWithoutValidations(t *testing.T) {
	assert := assert.New(t)
	require := require.New(t)
	conf := config.Get()
	istioConfigList := fakeIstioConfigList()

	// Using a mocked configuration from the validations testing
	// This configuration will result in some validations errors
	validationService := mockCombinedValidationService(t, conf, istioConfigList,
		[]string{"details.test.svc.cluster.local", "product.test.svc.cluster.local", "customer.test.svc.cluster.local"})

	// Setting the resources to the k8s client too
	k8s := kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("test"),
		istioConfigList.VirtualServices[0],
		istioConfigList.DestinationRules[0],
		istioConfigList.Gateways[0],
	)

	// Disabling validations
	duration, err := time.ParseDuration("0s")
	if err != nil {
		println("Error parsing duration:", err.Error())
		return
	}
	conf.ExternalServices.Istio.ValidationReconcileInterval = &duration

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig
	configService.businessLayer.Validations = validationService

	updatedVirtualService, err := configService.UpdateIstioConfigDetail(context.Background(), conf.KubernetesConfig.ClusterName, "test", kubernetes.VirtualServices, "product-vs", "{}")

	require.NoError(err)
	assert.Equal("product-vs", updatedVirtualService.VirtualService.Name)
	assert.Equal(0, len(configService.kialiCache.Validations().Items()))
}

// TestGetIstioConfigListNoUserClientReturnsEmpty ensures that a cluster the
// requesting user has no client for (no session on it, in non-impersonation
// mode) yields an empty list rather than a "K8s Client not found" error: the
// cluster-scoped list endpoints must degrade like their siblings
// (clusters/apps, clusters/workloads), not 500. The SA client still sees the
// cluster, so the empty result must come from the missing user client and not
// from missing data.
func TestGetIstioConfigListNoUserClientReturnsEmpty(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	home := conf.KubernetesConfig.ClusterName
	remote := "remote-cluster"

	// Both clusters hold the same fixtures: a namespace and two gateways.
	newClient := func() kubernetes.UserClientInterface {
		fakeObjects := []runtime.Object{&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}}}
		for _, g := range fakeGetGateways() {
			fakeObjects = append(fakeObjects, g.DeepCopyObject())
		}
		k8s := kubetest.NewFakeK8sClient(fakeObjects...)
		k8s.OpenShift = true
		k8s.AllowAllSelfSubjectAccessReviews()
		return k8s
	}

	layer := NewLayerBuilder(t, conf).
		WithClients(map[string]kubernetes.UserClientInterface{home: newClient(), remote: newClient()}).
		Build()
	// Drop the user's remote session: the SA clients still cover both
	// clusters, the user clients only the home cluster.
	delete(layer.IstioConfig.userClients, remote)

	criteria := IstioConfigCriteria{IncludeGateways: true}

	// The remote cluster lists nothing for the user: empty result, no error.
	list, err := layer.IstioConfig.GetIstioConfigList(context.TODO(), remote, criteria)
	assert.Nil(err)
	assert.NotNil(list)
	assert.Equal(0, len(list.Gateways))

	// The home cluster still lists normally.
	list, err = layer.IstioConfig.GetIstioConfigList(context.TODO(), home, criteria)
	assert.Nil(err)
	assert.Equal(2, len(list.Gateways))
}

// TestFilterByUserListRBACFiltersTypesUserCannotList reproduces issue #10515:
// the list is served from the SA-backed cache, so without a per-type RBAC
// filter a user without Gateway API permissions sees K8s Gateways in the
// list that then fail with 403 on the detail request. The business list
// methods return the SA-wide view; the user-facing boundaries (the API
// handler and the MCP istio-list tool) apply FilterByUserListRBAC, which is
// what this test exercises.
func TestFilterByUserListRBACFiltersTypesUserCannotList(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	fakeObjects := []runtime.Object{&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}}}
	for _, v := range fakeGetVirtualServices() {
		fakeObjects = append(fakeObjects, v.DeepCopyObject())
	}
	fakeObjects = append(fakeObjects, data.CreateEmptyK8sGateway("k8s-gw-1", "test"))
	k8s := kubetest.NewFakeK8sClient(fakeObjects...)
	k8s.GatewayAPIEnabled = true

	// Deny "list" on gateway.networking.k8s.io/gateways only; allow the rest.
	fakeKube := k8s.KubeClientset.(*kubefake.Clientset)
	fakeKube.PrependReactor("create", "selfsubjectaccessreviews", func(action kubeclienttesting.Action) (bool, runtime.Object, error) {
		review := action.(kubeclienttesting.CreateAction).GetObject().(*auth_v1.SelfSubjectAccessReview)
		if ra := review.Spec.ResourceAttributes; ra != nil && ra.Group == "gateway.networking.k8s.io" && ra.Resource == "gateways" {
			review.Status = auth_v1.SubjectAccessReviewStatus{Allowed: false, Reason: "not authorized"}
		} else {
			review.Status = auth_v1.SubjectAccessReviewStatus{Allowed: true, Reason: "authorized"}
		}
		return true, review, nil
	})

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig
	cluster := conf.KubernetesConfig.ClusterName
	criteria := IstioConfigCriteria{IncludeK8sGateways: true, IncludeVirtualServices: true}

	list, err := configService.GetIstioConfigListForNamespace(context.TODO(), cluster, "test", criteria)
	assert.Nil(err)
	// The raw list is the SA-wide view: aggregate consumers (services, apps,
	// graph, validations) keep seeing every entry.
	assert.Equal(1, len(list.K8sGateways))
	assert.Equal(2, len(list.VirtualServices))

	// The per-user filter drops what the user cannot list.
	configService.FilterByUserListRBAC(context.TODO(), cluster, list)
	assert.Equal(0, len(list.K8sGateways))
	assert.Equal(2, len(list.VirtualServices))

	// The cluster-wide list filters the same way.
	list, err = configService.GetIstioConfigList(context.TODO(), cluster, criteria)
	assert.Nil(err)
	assert.Equal(1, len(list.K8sGateways))
	configService.FilterByUserListRBAC(context.TODO(), cluster, list)
	assert.Equal(0, len(list.K8sGateways))
	assert.Equal(2, len(list.VirtualServices))
}

// TestGetIstioConfigListUsesSAClientForDiscovery is a regression test for the
// related bug in issue #10515: the discovery gates that decide which types to
// query must use the SA client, so a user without discovery access still gets
// a populated list from the SA-backed cache.
func TestGetIstioConfigListUsesSAClientForDiscovery(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	newClient := func() *kubetest.FakeK8sClient {
		fakeObjects := []runtime.Object{&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}}}
		for _, g := range fakeGetGateways() {
			fakeObjects = append(fakeObjects, g.DeepCopyObject())
		}
		return kubetest.NewFakeK8sClient(fakeObjects...)
	}

	// The user client reports no Istio API installed (e.g. a hardened cluster
	// where the user lacks discovery access); the SA client reports it fine.
	userK8s := newClient()
	userK8s.IstioAPIInstalled = false
	userK8s.AllowAllSelfSubjectAccessReviews()
	saK8s := newClient()

	layer := NewLayerBuilder(t, conf).WithClient(userK8s).Build()
	layer.IstioConfig.saClients[conf.KubernetesConfig.ClusterName] = saK8s

	criteria := IstioConfigCriteria{IncludeGateways: true}
	list, err := layer.IstioConfig.GetIstioConfigListForNamespace(context.TODO(), conf.KubernetesConfig.ClusterName, "test", criteria)
	assert.Nil(err)
	assert.Equal(2, len(list.Gateways))
}

// TestGetIstioConfigListCachesListVerdicts ensures the SSAR verdicts backing
// the per-type RBAC filter are cached per user: a second identical filtered
// list call must not issue new SelfSubjectAccessReviews.
func TestGetIstioConfigListCachesListVerdicts(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	config.Set(conf)

	fakeObjects := []runtime.Object{&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "test"}}}
	for _, g := range fakeGetGateways() {
		fakeObjects = append(fakeObjects, g.DeepCopyObject())
	}
	k8s := kubetest.NewFakeK8sClient(fakeObjects...)
	k8s.AllowAllSelfSubjectAccessReviews()

	configService := NewLayerBuilder(t, conf).WithClient(k8s).Build().IstioConfig
	cluster := conf.KubernetesConfig.ClusterName
	criteria := IstioConfigCriteria{IncludeGateways: true}

	ssarCount := func() int {
		count := 0
		for _, action := range k8s.KubeClientset.(*kubefake.Clientset).Actions() {
			if action.GetVerb() == "create" && action.GetResource().Resource == "selfsubjectaccessreviews" {
				count++
			}
		}
		return count
	}

	list, err := configService.GetIstioConfigListForNamespace(context.TODO(), cluster, "test", criteria)
	assert.Nil(err)
	configService.FilterByUserListRBAC(context.TODO(), cluster, list)
	firstCount := ssarCount()
	assert.Greater(firstCount, 0)

	list, err = configService.GetIstioConfigListForNamespace(context.TODO(), cluster, "test", criteria)
	assert.Nil(err)
	configService.FilterByUserListRBAC(context.TODO(), cluster, list)
	assert.Equal(firstCount, ssarCount())
}

// TestFilterByUserListRBACCoversAllConfigTypes guards the filter table: every
// config field of models.IstioConfigList must be pruned by the per-type RBAC
// filter. A config type added to the model but missing from
// istioConfigTypeFilters would silently skip the filter and reintroduce the
// #10515 leak for that type, so this test fails on any uncovered field.
func TestFilterByUserListRBACCoversAllConfigTypes(t *testing.T) {
	configs := &models.IstioConfigList{}
	listValue := reflect.ValueOf(configs).Elem()
	listType := listValue.Type()

	// Seed one empty entry into every slice field of runtime.Objects.
	for i := 0; i < listValue.NumField(); i++ {
		field := listType.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		elem := field.Type.Elem()
		if elem.Kind() != reflect.Ptr || !elem.Implements(reflect.TypeOf((*runtime.Object)(nil)).Elem()) {
			continue
		}
		listValue.Field(i).Set(reflect.Append(listValue.Field(i), reflect.New(elem.Elem())))
	}

	denyAll := func(namespace string, gvk schema.GroupVersionKind) bool { return false }
	for _, filter := range istioConfigTypeFilters {
		filter.apply(configs, denyAll)
	}

	for i := 0; i < listValue.NumField(); i++ {
		field := listType.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		elem := field.Type.Elem()
		if elem.Kind() != reflect.Ptr || !elem.Implements(reflect.TypeOf((*runtime.Object)(nil)).Elem()) {
			continue
		}
		assert.Empty(t, listValue.Field(i).Interface(),
			"field %s of models.IstioConfigList is not covered by istioConfigTypeFilters", field.Name)
	}
}
