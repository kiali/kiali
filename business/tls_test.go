package business

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/types/known/wrapperspb"
	api_security_v1 "istio.io/api/security/v1"
	api_security_v1beta1 "istio.io/api/security/v1beta1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio/istiotest"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/data"
)

func meshConfig(automTLS bool) *models.MeshConfig {
	mesh := models.NewMeshConfig()
	mesh.EnableAutoMtls = wrapperspb.Bool(automTLS)
	return mesh
}

func nonDefaultTrustDomainMeshConfig() *models.MeshConfig {
	mesh := models.NewMeshConfig()
	mesh.TrustDomain = "example.org"
	mesh.EnableAutoMtls = wrapperspb.Bool(false)
	return mesh
}

var (
	injectionEnabledLabel          = map[string]string{config.IstioInjectionLabelName: models.IstioInjectionEnabledLabelValue}
	meshConfigWithAutomTLSDisabled = meshConfig(false)
	meshConfigWithAutomTLSEnabled  = meshConfig(true)
)

func TestMeshStatusEnabled(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	pa := fakeStrictMeshPeerAuthentication("default")
	dr := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("test", "default", "*.local")),
	}
	objs := []runtime.Object{
		kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel),
		kubetest.FakeNamespace(config.IstioNamespaceDefault),
		kubetest.FakeNamespaceWithLabels("default", injectionEnabledLabel),
	}
	objs = append(objs, kubernetes.ToRuntimeObjects(pa)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(dr)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSDisabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSEnabled, status.Status)
}

func TestMeshStatusEnabledAutoMtls(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	pa := fakeStrictMeshPeerAuthentication("default")
	dr := []*networking_v1.DestinationRule{}

	objs := []runtime.Object{
		kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel),
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespaceWithLabels("default", injectionEnabledLabel),
	}
	objs = append(objs, kubernetes.ToRuntimeObjects(pa)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(dr)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSEnabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSEnabled, status.Status)
}

func TestMeshStatusPartiallyEnabled(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	pa := fakeStrictMeshPeerAuthentication("default")
	dr := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("istio-system", "default", "sleep.foo.svc.cluster.local")),
	}

	objs := []runtime.Object{
		kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel),
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespaceWithLabels("default", injectionEnabledLabel),
	}
	objs = append(objs, kubernetes.ToRuntimeObjects(pa)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(dr)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSDisabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSPartiallyEnabled, status.Status)
}

func TestMeshStatusNotEnabled(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	ns := kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel)
	pa := []*security_v1.PeerAuthentication{}
	dr := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("istio-system", "default", "sleep.foo.svc.cluster.local")),
	}
	objs := []runtime.Object{ns}
	objs = append(objs, kubernetes.ToRuntimeObjects(pa)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(dr)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSDisabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSNotEnabled, status.Status)
}

func TestMeshStatusDisabled(t *testing.T) {
	assert := assert.New(t)

	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	pa := fakeMeshPeerAuthenticationWithMtlsMode("default", "DISABLE")
	dr := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateDisabledMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("istio-system", "default", "*.local")),
	}
	objs := []runtime.Object{
		kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel),
		kubetest.FakeNamespace("istio-system"),
		kubetest.FakeNamespaceWithLabels("default", injectionEnabledLabel),
	}
	objs = append(objs, kubernetes.ToRuntimeObjects(pa)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(dr)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSDisabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSDisabled, status.Status)
}

func TestMeshStatusNotEnabledAutoMtls(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	ns := kubetest.FakeNamespaceWithLabels("test", injectionEnabledLabel)
	k8s := kubetest.NewFakeK8sClient(ns)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSEnabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.MeshWidemTLSStatus(context.TODO(), conf.KubernetesConfig.ClusterName, "default")

	assert.NoError(err)
	assert.Equal(MTLSNotEnabled, status.Status)
}

func TestNamespaceHasMTLSEnabled(t *testing.T) {
	ps := fakeStrictPeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "allow-mtls", "*.bookinfo.svc.cluster.local")),
	}

	testNamespaceScenario(MTLSEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSEnabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasPeerAuthnDisabled(t *testing.T) {
	ps := fakePeerAuthnWithMtlsMode("default", "bookinfo", "DISABLE")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "allow-mtls", "*.bookinfo.svc.cluster.local")),
	}
	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSDisabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasDestinationRuleDisabled(t *testing.T) {
	ps := fakeStrictPeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.CreateEmptyDestinationRule("bookinfo", "dr-1", "*.bookinfo.svc.cluster.local"),
	}

	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSEnabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasNoDestinationRulesNoPolicy(t *testing.T) {
	var drs []*networking_v1.DestinationRule
	var ps []*security_v1.PeerAuthentication

	testNamespaceScenario(MTLSUnset, drs, ps, true, t)
	testNamespaceScenario(MTLSUnset, drs, ps, false, t)

	ps = fakePeerAuthnWithSelector("default", "bookinfo", "productpage")
	drs = []*networking_v1.DestinationRule{
		data.CreateEmptyDestinationRule("bookinfo", "dr-1", "*.bookinfo.svc.cluster.local"),
	}

	// A PeerAuthentication with a selector is not namespace-wide policy. Treat as "no policy" (UNSET).
	testNamespaceScenario(MTLSUnset, drs, ps, false, t)
	testNamespaceScenario(MTLSUnset, drs, ps, true, t)
	testNamespaceScenario(MTLSUnset, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceWidePeerAuthnWithUnsetMtlsIsUnset(t *testing.T) {
	// A namespace-wide PeerAuthentication with mtls unset should not force the status to PARTIALLY.
	ps := fakePeerAuthn("default", "bookinfo", nil)
	var drs []*networking_v1.DestinationRule

	testNamespaceScenario(MTLSUnset, drs, ps, true, t)
	testNamespaceScenario(MTLSUnset, drs, ps, false, t)
}

func TestNamespaceHasPermissivePeerAuthDisableDestRule(t *testing.T) {
	ps := fakePermissivePeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateDisabledMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "disable-mtls", "*.bookinfo.svc.cluster.local")),
	}

	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSPartiallyEnabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasPermissivePeerAuthStrictDestRule(t *testing.T) {
	ps := fakePermissivePeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "strict-mtls", "*.bookinfo.svc.cluster.local")),
	}

	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSPartiallyEnabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasMTLSDisabled(t *testing.T) {
	ps := fakePeerAuthnWithMtlsMode("default", "bookinfo", "DISABLE")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateDisabledMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "disable-mtls", "*.bookinfo.svc.cluster.local")),
	}

	testNamespaceScenario(MTLSDisabled, drs, ps, false, t)
	testNamespaceScenario(MTLSDisabled, drs, ps, true, t)
	testNamespaceScenario(MTLSDisabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasPeerAuthnDisabledMtlsDestRule(t *testing.T) {
	ps := fakePeerAuthnWithMtlsMode("default", "bookinfo", "DISABLE")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "disable-mtls", "*.bookinfo.svc.cluster.local")),
	}

	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, false, t)
	testNamespaceScenario(MTLSPartiallyEnabled, drs, ps, true, t)
	testNamespaceScenario(MTLSDisabled, []*networking_v1.DestinationRule{}, ps, true, t)
}

func TestNamespaceHasMTLSEnabledWithNonDefaultTrustDomain(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	ps := fakeStrictPeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("bookinfo", "allow-mtls", "*.bookinfo.svc.example.org")),
	}

	objs := []runtime.Object{}
	objs = append(objs, kubernetes.ToRuntimeObjects(ps)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(drs)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(fakeTestNamespaces())...)
	k8s := kubetest.NewFakeK8sClient(objs...)
	k8s.OpenShift = true

	k8sclients := make(map[string]kubernetes.UserClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = k8s
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				IstiodNamespace: config.IstioNamespaceDefault,
				ManagedNamespaces: []models.Namespace{
					{Name: "bookinfo", Cluster: conf.KubernetesConfig.ClusterName},
					{Name: "foo", Cluster: conf.KubernetesConfig.ClusterName},
				},
				MeshConfig:    nonDefaultTrustDomainMeshConfig(),
				Revision:      "default",
				RootNamespace: config.IstioNamespaceDefault,
			}},
		},
	}

	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.NamespaceWidemTLSStatus(context.TODO(), "bookinfo", conf.KubernetesConfig.ClusterName)
	assert.NoError(err)
	assert.Equal(MTLSEnabled, status.Status)
}

func TestNamespaceHasDestinationRuleEnabledDifferentNs(t *testing.T) {
	assert := assert.New(t)

	ps := fakeStrictPeerAuthn("default", "bookinfo")
	drs := []*networking_v1.DestinationRule{
		data.AddTrafficPolicyToDestinationRule(data.CreateMTLSTrafficPolicyForDestinationRules(),
			data.CreateEmptyDestinationRule("foo", "allow-mtls", "*.bookinfo.svc.cluster.local")),
	}

	var objs []runtime.Object
	objs = append(objs, kubernetes.ToRuntimeObjects(ps)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(drs)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(fakeTestNamespaces())...)
	k8s := kubetest.NewFakeK8sClient(objs...)
	k8s.OpenShift = true
	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				IstiodNamespace: config.IstioNamespaceDefault,
				Revision:        "default",
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				MeshConfig:      meshConfigWithAutomTLSDisabled,
			}},
		},
	}
	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.NamespaceWidemTLSStatus(context.TODO(), "bookinfo", conf.KubernetesConfig.ClusterName)

	assert.NoError(err)
	assert.Equal(MTLSEnabled, status.Status)

	statuses, err := tlsService.ClusterWideNSmTLSStatus(context.TODO(), []models.Namespace{{Name: "bookinfo", Labels: injectionEnabledLabel}}, conf.KubernetesConfig.ClusterName)
	assert.NoError(err)
	assert.NotEmpty(statuses)
	for _, status := range statuses {
		assert.Equal(MTLSEnabled, status.Status)
	}
}

func testNamespaceScenario(exStatus string, drs []*networking_v1.DestinationRule, ps []*security_v1.PeerAuthentication, autoMtls bool, t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	objs := []runtime.Object{}
	objs = append(objs, kubernetes.ToRuntimeObjects(ps)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(drs)...)
	objs = append(objs, kubernetes.ToRuntimeObjects(fakeTestNamespaces())...)
	k8s := kubetest.NewFakeK8sClient(objs...)
	k8s.OpenShift = true

	k8sclients := make(map[string]kubernetes.UserClientInterface)
	k8sclients[conf.KubernetesConfig.ClusterName] = k8s
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				IstiodNamespace: config.IstioNamespaceDefault,
				ManagedNamespaces: []models.Namespace{
					{Name: "bookinfo", Cluster: conf.KubernetesConfig.ClusterName},
					{Name: "foo", Cluster: conf.KubernetesConfig.ClusterName},
				},
				MeshConfig:    meshConfig(autoMtls),
				Revision:      "default",
				RootNamespace: config.IstioNamespaceDefault,
			}},
		},
	}

	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS
	status, err := tlsService.NamespaceWidemTLSStatus(context.TODO(), "bookinfo", conf.KubernetesConfig.ClusterName)

	assert.NoError(err)
	assert.Equal(exStatus, status.Status)

	statuses, err := tlsService.ClusterWideNSmTLSStatus(context.TODO(), []models.Namespace{{Name: "bookinfo", Labels: injectionEnabledLabel}}, conf.KubernetesConfig.ClusterName)
	assert.NoError(err)
	assert.NotEmpty(statuses)
	for _, status := range statuses {
		assert.Equal(exStatus, status.Status)
	}
}

func fakeTestNamespaces() []*core_v1.Namespace {
	return []*core_v1.Namespace{
		{
			ObjectMeta: meta_v1.ObjectMeta{
				Name:   "bookinfo",
				Labels: injectionEnabledLabel,
			},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{
				Name:   "foo",
				Labels: injectionEnabledLabel,
			},
		},
	}
}

func fakeStrictPeerAuthn(name, namespace string) []*security_v1.PeerAuthentication {
	return fakePeerAuthnWithMtlsMode(name, namespace, "STRICT")
}

func fakePeerAuthnWithSelector(name, namespace, target string) []*security_v1.PeerAuthentication {
	return []*security_v1.PeerAuthentication{data.CreateEmptyPeerAuthenticationWithSelector(name, namespace, data.CreateOneLabelSelector(target))}
}

func fakePermissivePeerAuthn(name, namespace string) []*security_v1.PeerAuthentication {
	return fakePeerAuthnWithMtlsMode(name, namespace, "PERMISSIVE")
}

func fakePeerAuthnWithMtlsMode(name, namespace, mTLSmode string) []*security_v1.PeerAuthentication {
	return fakePeerAuthn(name, namespace, data.CreateMTLS(mTLSmode))
}

func fakePeerAuthn(name, namespace string, peers *api_security_v1.PeerAuthentication_MutualTLS) []*security_v1.PeerAuthentication {
	return []*security_v1.PeerAuthentication{data.CreateEmptyPeerAuthentication(name, namespace, peers)}
}

func fakeStrictMeshPeerAuthentication(name string) []*security_v1.PeerAuthentication {
	return fakeMeshPeerAuthenticationWithMtlsMode(name, "STRICT")
}

func fakeMeshPeerAuthenticationWithMtlsMode(name, mTLSmode string) []*security_v1.PeerAuthentication {
	mtls := &api_security_v1.PeerAuthentication_MutualTLS{
		Mode: api_security_v1.PeerAuthentication_MutualTLS_Mode(api_security_v1beta1.PeerAuthentication_MutualTLS_Mode_value[mTLSmode]),
	}
	return fakeMeshPeerAuthentication(name, mtls)
}

func fakeMeshPeerAuthentication(name string, mtls *api_security_v1.PeerAuthentication_MutualTLS) []*security_v1.PeerAuthentication {
	return []*security_v1.PeerAuthentication{data.CreateEmptyMeshPeerAuthentication(name, mtls)}
}

func TestAmbientNamespaceMTLSWithCustomIstioCRRevision(t *testing.T) {
	assert := assert.New(t)
	conf := config.NewConfig()
	conf.Deployment.ClusterWideAccess = true
	kubernetes.SetConfig(t, *conf)

	ambientLabels := map[string]string{config.IstioAmbientNamespaceLabel: config.IstioAmbientNamespaceLabelValue}
	meshPA := fakeStrictPeerAuthn("default", "istio-custom")

	objs := []runtime.Object{
		kubetest.FakeNamespace("istio-custom"),
		kubetest.FakeNamespaceWithLabels("orders-ambient", ambientLabels),
	}
	objs = append(objs, kubernetes.ToRuntimeObjects(meshPA)...)

	k8s := kubetest.NewFakeK8sClient(objs...)
	discovery := &istiotest.FakeDiscovery{
		MeshReturn: models.Mesh{
			ControlPlanes: []models.ControlPlane{{
				Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
				IsAmbient:       true,
				IstiodName:      "istiod-custom-mesh",
				IstiodNamespace: "istio-custom",
				ManagedNamespaces: []models.Namespace{
					{
						Cluster:   conf.KubernetesConfig.ClusterName,
						IsAmbient: true,
						Labels:    ambientLabels,
						Name:      "orders-ambient",
						Revision:  "custom-mesh",
					},
				},
				MeshConfig:    meshConfigWithAutomTLSEnabled,
				Revision:      "custom-mesh",
				RootNamespace: "istio-custom",
			}},
		},
	}

	tlsService := NewLayerBuilder(t, conf).WithClient(k8s).WithDiscovery(discovery).Build().TLS

	meshWide, err := tlsService.MeshWidemTLSStatus(context.Background(), conf.KubernetesConfig.ClusterName, "custom-mesh")
	assert.NoError(err)
	assert.Equal(MTLSEnabled, meshWide.Status)

	nsStatus, err := tlsService.NamespaceWidemTLSStatus(context.Background(), "orders-ambient", conf.KubernetesConfig.ClusterName)
	assert.NoError(err)
	assert.Equal(MTLSUnsetInheritedStrict, nsStatus.Status)

	clusterStatuses, err := tlsService.ClusterWideNSmTLSStatus(
		context.Background(),
		[]models.Namespace{
			{Name: "istio-custom"},
			{Name: "orders-ambient", IsAmbient: true, Labels: ambientLabels},
		},
		conf.KubernetesConfig.ClusterName,
	)
	assert.NoError(err)
	assert.Len(clusterStatuses, 2)
	statusByNS := map[string]string{}
	for _, s := range clusterStatuses {
		statusByNS[s.Namespace] = s.Status
	}
	assert.Equal(MTLSEnabled, statusByNS["istio-custom"])
	assert.Equal(MTLSUnsetInheritedStrict, statusByNS["orders-ambient"])

	t.Run("falls back to ControlPlane EffectiveRevision when Tag is set and namespace Revision is empty", func(t *testing.T) {
		taggedCP := &models.ControlPlane{
			Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
			IsAmbient:       true,
			IstiodName:      "istiod-1-28-0",
			IstiodNamespace: "istio-custom",
			Revision:        "1-28-0",
			RootNamespace:   "istio-custom",
			Tag: &models.Tag{
				Cluster:  conf.KubernetesConfig.ClusterName,
				Name:     "prod",
				Revision: "1-28-0",
			},
		}
		// Unlabeled namespace (no ns.Revision and no istio.io/rev label) resolves to tag "prod" via EffectiveRevision.
		unlabeledNS := &models.Namespace{
			Cluster:   conf.KubernetesConfig.ClusterName,
			IsAmbient: true,
			Labels:    ambientLabels,
			Name:      "orders-ambient",
		}
		assert.Equal("prod", resolveNamespaceRevision(conf.KubernetesConfig.ClusterName, unlabeledNS, taggedCP))
		assert.Equal("prod", resolveNamespaceRevision(conf.KubernetesConfig.ClusterName, nil, taggedCP))
	})

	t.Run("ignores same-named managed namespaces from remote clusters in MeshWidemTLSStatus", func(t *testing.T) {
		// "shared-name" on the primary cluster is NOT part of the mesh and has a DISABLE DestinationRule,
		// while a namespace also named "shared-name" IS managed by the control plane on "cluster-remote".
		// MeshWidemTLSStatus on the primary cluster must not falsely match the local un-enrolled "shared-name".
		disabledDR := []*networking_v1.DestinationRule{
			data.AddTrafficPolicyToDestinationRule(
				data.CreateDisabledMTLSTrafficPolicyForDestinationRules(),
				data.CreateEmptyDestinationRule("shared-name", "disable-mtls", "*.local"),
			),
		}
		mcObjs := []runtime.Object{
			kubetest.FakeNamespace("istio-custom"),
			kubetest.FakeNamespaceWithLabels("orders-ambient", ambientLabels),
			kubetest.FakeNamespace("shared-name"),
		}
		mcObjs = append(mcObjs, kubernetes.ToRuntimeObjects(meshPA)...)
		mcObjs = append(mcObjs, kubernetes.ToRuntimeObjects(disabledDR)...)

		mcK8s := kubetest.NewFakeK8sClient(mcObjs...)
		mcDiscovery := &istiotest.FakeDiscovery{
			MeshReturn: models.Mesh{
				ControlPlanes: []models.ControlPlane{{
					Cluster:         &models.KubeCluster{Name: conf.KubernetesConfig.ClusterName},
					IsAmbient:       true,
					IstiodName:      "istiod-custom-mesh",
					IstiodNamespace: "istio-custom",
					ManagedClusters: []*models.KubeCluster{
						{Name: conf.KubernetesConfig.ClusterName},
						{Name: "cluster-remote"},
					},
					ManagedNamespaces: []models.Namespace{
						{
							Cluster:   conf.KubernetesConfig.ClusterName,
							IsAmbient: true,
							Labels:    ambientLabels,
							Name:      "orders-ambient",
							Revision:  "custom-mesh",
						},
						{
							Cluster:   "cluster-remote",
							IsAmbient: true,
							Labels:    ambientLabels,
							Name:      "shared-name",
							Revision:  "custom-mesh",
						},
					},
					MeshConfig:    meshConfigWithAutomTLSEnabled,
					Revision:      "custom-mesh",
					RootNamespace: "istio-custom",
				}},
			},
		}

		mcTLSService := NewLayerBuilder(t, conf).WithClient(mcK8s).WithDiscovery(mcDiscovery).Build().TLS
		status, err := mcTLSService.MeshWidemTLSStatus(context.Background(), conf.KubernetesConfig.ClusterName, "custom-mesh")
		assert.NoError(err)
		assert.Equal(MTLSEnabled, status.Status)
	})
}
