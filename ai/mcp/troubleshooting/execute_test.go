package troubleshooting

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kiali/kiali/ai/mcp/get_mesh_status"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util"
)

func TestExecuteWithApplicationNamespaceAccess(t *testing.T) {
	previousClock := util.Clock
	util.Clock = util.RealClock{}
	t.Cleanup(func() { util.Clock = previousClock })
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	conf.ExternalServices.Prometheus.Enabled = false
	conf.KialiInternal.Troubleshooting.GraphTraffic.Enabled = false
	conf.KialiInternal.HealthCache.Enabled = true
	cluster := conf.KubernetesConfig.ClusterName
	k8s := kubetest.NewFakeK8sClient(kubetest.FakeNamespace("bookinfo"), kubetest.FakeNamespace("istio-system"))
	cf := kubetest.NewFakeClientFactoryWithClient(conf, k8s)
	kialiCache := cache.NewTestingCacheWithFactory(t, cf, *conf)
	kialiCache.SetClusterNamespaces(k8s.GetCacheKey(), cluster, []models.Namespace{{Cluster: cluster, Name: "bookinfo"}})
	kialiCache.SetHealth(cluster, "bookinfo", &models.CachedHealthData{
		AppHealth:     models.NamespaceAppHealth{},
		ServiceHealth: models.NamespaceServiceHealth{},
		WorkloadHealth: models.NamespaceWorkloadHealth{
			"reviews": {WorkloadStatus: &models.WorkloadStatus{DesiredReplicas: 1}},
		},
	})
	ki := &mcputil.KialiInterface{
		BusinessLayer: business.NewLayerBuilder(t, conf).WithClient(k8s).WithCache(kialiCache).Build(),
		Conf:          conf,
		KialiCache:    kialiCache,
		Request:       httptest.NewRequest(http.MethodGet, "/", nil),
	}

	for _, namespace := range []string{"", "bookinfo"} {
		result, code := Execute(ki, map[string]any{"namespace": namespace})
		require.Equal(t, http.StatusOK, code, "%v", result)
		problems := result.([]Problem)
		require.Len(t, problems, 1)
		assert.Equal(t, RuleDataPlaneNamespaceUnhealthy, problems[0].RuleID)
		assert.Equal(t, "bookinfo", problems[0].Namespace)
		assert.Equal(t, cluster, problems[0].Cluster)
	}

	_, code := Execute(ki, map[string]any{"namespace": "istio-system"})
	assert.Equal(t, http.StatusForbidden, code)
	_, code = Execute(ki, map[string]any{"clusterName": "west"})
	assert.Equal(t, http.StatusForbidden, code)
	kialiCache.SetClusterNamespaces(k8s.GetCacheKey(), cluster, nil)
	_, code = Execute(ki, nil)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestCollectProblems_UnreachableObservabilityAndConnectivity(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{
				Status: kubernetes.ComponentHealthy,
				Nodes: []get_mesh_status.MeshSummaryControlPlaneNode{{
					Cluster: "api-crc-testing:6443", Name: "istiod", Namespace: "istio-system",
					Status: kubernetes.ComponentHealthy, Version: "1.30.5",
				}},
			},
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Grafana:    kubernetes.ComponentUnreachable,
				Jaeger:     kubernetes.ComponentUnreachable,
				Prometheus: kubernetes.ComponentHealthy,
			},
		},
		ConnectivityGraph: []get_mesh_status.MeshSummaryEdge{
			{From: "istio-system/kiali", Status: kubernetes.ComponentHealthy, To: "istio-system/istiod"},
			{From: "istio-system/kiali", Status: kubernetes.ComponentHealthy, To: "Prometheus"},
			{From: "istio-system/kiali", Status: kubernetes.ComponentUnreachable, To: "istio-system/Grafana"},
			{From: "istio-system/kiali", Status: kubernetes.ComponentUnreachable, To: "jaeger"},
		},
		CriticalAlerts: []get_mesh_status.MeshSummaryCriticalAlert{
			{Component: "jaeger", Impact: "Distributed tracing unavailable", Message: "jaeger is Unreachable"},
			{Component: "istio-system/Grafana", Impact: "Grafana dashboards unavailable", Message: "Grafana is Unreachable"},
		},
	}

	problems := collectProblems(nil, summary, "api-crc-testing:6443", "")
	require.Len(t, problems, 2)

	for _, p := range problems {
		assert.Equal(t, CategoryObservabilityStack, p.Category)
		assert.Equal(t, RuleObservabilityUnreachable, p.RuleID)
		require.NotNil(t, p.Resource)
		assert.Equal(t, ResourceTypeObservability, p.Resource.Type)
		require.NotEmpty(t, p.SuggestedPrompt)
		require.GreaterOrEqual(t, len(p.SuggestedActions), 2)
		assert.Equal(t, ActionTypeQuestion, p.SuggestedActions[0].Type)
		assert.Equal(t, ActionTypeAdvice, p.SuggestedActions[1].Type)
		assert.Contains(t, p.SuggestedActions[1].Command, "kubectl get pods -A | grep -i")
	}
}

func TestCollectProblems_ConnectivityKeepsUniqueEdges(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Grafana: kubernetes.ComponentUnreachable,
			},
		},
		ConnectivityGraph: []get_mesh_status.MeshSummaryEdge{
			{From: "istio-system/kiali", Status: kubernetes.ComponentUnreachable, To: "istio-system/Grafana"},
			{From: "istio-system/kiali", Status: kubernetes.ComponentUnreachable, To: "istio-system/istiod"},
		},
	}

	problems := collectProblems(nil, summary, "", "")
	require.Len(t, problems, 2)

	assert.Equal(t, CategoryObservabilityStack, problems[0].Category)
	assert.Equal(t, "obs-grafana", problems[0].ID)

	assert.Equal(t, CategoryConnectivity, problems[1].Category)
	assert.Equal(t, RuleConnectivityUnhealthy, problems[1].RuleID)
	assert.Equal(t, "istio-system", problems[1].Namespace)
	assert.Contains(t, problems[1].Target, "istiod")
}

func TestCollectProblems_UnhealthyNamespace(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{Status: kubernetes.ComponentHealthy},
			DataPlane: get_mesh_status.MeshSummaryDataPlane{
				MonitoredNamespaces: []get_mesh_status.MeshSummaryMonitoredNamespace{
					{Cluster: "Kubernetes", Health: "UNHEALTHY", Name: "bookinfo"},
					{Cluster: "Kubernetes", Health: "HEALTHY", Name: "istio-system"},
				},
			},
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Grafana:    kubernetes.ComponentHealthy,
				Prometheus: kubernetes.ComponentHealthy,
				Tempo:      kubernetes.ComponentHealthy,
			},
		},
	}

	problems := collectProblems(nil, summary, "Kubernetes", "")
	require.Len(t, problems, 1)
	assert.Equal(t, CategoryDataPlane, problems[0].Category)
	assert.Equal(t, RuleDataPlaneNamespaceUnhealthy, problems[0].RuleID)
	assert.Equal(t, "bookinfo", problems[0].Namespace)
	assert.Equal(t, "Kubernetes", problems[0].Cluster)
	assert.Contains(t, problems[0].Title, "bookinfo")
	assert.Contains(t, problems[0].Title, "UNHEALTHY")
	assert.Equal(t, SeverityCritical, problems[0].Severity)
	require.NotNil(t, problems[0].Resource)
	assert.Equal(t, ResourceTypeNamespace, problems[0].Resource.Type)
}

func TestCollectProblems_UnknownNamespaceHealthIsNotAProblem(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{Status: kubernetes.ComponentHealthy},
			DataPlane: get_mesh_status.MeshSummaryDataPlane{
				MonitoredNamespaces: []get_mesh_status.MeshSummaryMonitoredNamespace{
					{Cluster: "Kubernetes", Health: "UNKNOWN", Name: "bookinfo"},
					{Cluster: "Kubernetes", Health: "DEGRADED", Name: "travel-agency"},
				},
			},
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Grafana:    kubernetes.ComponentHealthy,
				Prometheus: kubernetes.ComponentHealthy,
			},
		},
	}

	problems := collectProblems(nil, summary, "Kubernetes", "")
	require.Len(t, problems, 1)
	assert.Equal(t, RuleDataPlaneNamespaceUnhealthy, problems[0].RuleID)
	assert.Equal(t, "travel-agency", problems[0].Namespace)
	assert.Contains(t, problems[0].Title, "DEGRADED")
	assert.Equal(t, SeverityWarning, problems[0].Severity)
}

func TestCollectProblems_HealthyMeshHasNoProblems(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{
				Status: kubernetes.ComponentHealthy,
				Nodes: []get_mesh_status.MeshSummaryControlPlaneNode{{
					Status: kubernetes.ComponentHealthy, Name: "istiod",
				}},
			},
			DataPlane: get_mesh_status.MeshSummaryDataPlane{
				MonitoredNamespaces: []get_mesh_status.MeshSummaryMonitoredNamespace{
					{Health: "HEALTHY", Name: "bookinfo"},
				},
			},
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Prometheus: kubernetes.ComponentHealthy,
			},
		},
		ConnectivityGraph: []get_mesh_status.MeshSummaryEdge{
			{From: "kiali", To: "istiod", Status: kubernetes.ComponentHealthy},
		},
	}
	assert.Empty(t, collectProblems(nil, summary, "", ""))
}

func TestControlPlaneProblems_UsesScopedNodeHealth(t *testing.T) {
	cp := get_mesh_status.MeshSummaryControlPlane{
		Nodes: []get_mesh_status.MeshSummaryControlPlaneNode{
			{Cluster: "east", Name: "istiod", Namespace: "istio-system", Status: "HEALTHY"},
			{Cluster: "west", Name: "istiod", Namespace: "istio-system", Status: "UNHEALTHY"},
		},
		Status: "UNHEALTHY",
	}
	assert.Empty(t, controlPlaneProblems(cp, "east", true, nil))

	west := controlPlaneProblems(cp, "west", true, nil)
	require.Len(t, west, 1)
	assert.Equal(t, "west", west[0].Cluster)
	assert.Equal(t, RuleControlPlaneUnhealthy, west[0].RuleID)

	aggregate := get_mesh_status.MeshSummaryControlPlane{Status: "UNHEALTHY"}
	assert.Empty(t, controlPlaneProblems(aggregate, "east", true, nil))
	mesh := controlPlaneProblems(aggregate, "", true, nil)
	require.Len(t, mesh, 1)
	assert.Equal(t, "cp-status", mesh[0].ID)
	assert.Empty(t, mesh[0].Cluster)
}

func TestProxyComparisonVersion_RequiresAgreementAcrossIstiods(t *testing.T) {
	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{
				Nodes: []get_mesh_status.MeshSummaryControlPlaneNode{
					{Cluster: "east", Version: "v1.29.0"},
					{Cluster: "west", Version: "1.29.0-vendor"},
					{Cluster: "west"},
				},
			},
		},
		Environment: get_mesh_status.MeshSummaryEnvironment{IstioVersion: "1.29.0-vendor"},
	}
	assert.Equal(t, "1.29.0-vendor", proxyComparisonVersion(summary))

	summary.Components.ControlPlane.Nodes[0].Version = "1.28.0"
	assert.Empty(t, proxyComparisonVersion(summary))
}

func TestGenerateSuggestions(t *testing.T) {
	prompt, actions := generateSuggestions("Grafana", "status is Unreachable")
	assert.Equal(t, "Analyze why Grafana is reporting: 'status is Unreachable'. What are the potential root causes and how can I fix it?", prompt)
	require.Len(t, actions, 2)
	assert.Equal(t, ActionTypeQuestion, actions[0].Type)
	assert.Contains(t, actions[0].Description, "Grafana")
	assert.Equal(t, ActionTypeAdvice, actions[1].Type)
	assert.Equal(t, "kubectl get pods -A | grep -i grafana", actions[1].Command)
}

func TestIsHealthyStatus(t *testing.T) {
	assert.True(t, isHealthyStatus("Healthy"))
	assert.True(t, isHealthyStatus("HEALTHY"))
	assert.True(t, isHealthyStatus(""))
	assert.True(t, isHealthyStatus("NA"))
	assert.False(t, isHealthyStatus("Unreachable"))
	assert.False(t, isHealthyStatus("UNHEALTHY"))
	assert.False(t, isHealthyStatus("DEGRADED"))
	assert.False(t, isHealthyStatus("UNKNOWN"))
}

func TestSeverityForHealth(t *testing.T) {
	assert.Equal(t, SeverityWarning, severityForHealth("DEGRADED"))
	assert.Equal(t, SeverityWarning, severityForHealth("NOT_READY"))
	assert.Equal(t, SeverityWarning, severityForHealth("NOT READY"))
	assert.Equal(t, SeverityWarning, severityForHealth("UNKNOWN"))
	assert.Equal(t, SeverityWarning, severityForHealth("unknown"))
	assert.Equal(t, SeverityCritical, severityForHealth("UNHEALTHY"))
	assert.Equal(t, SeverityCritical, severityForHealth("Unreachable"))
}

func TestIsMultiCluster(t *testing.T) {
	assert.False(t, isMultiCluster(nil))
	assert.False(t, isMultiCluster(&mcputil.KialiInterface{}))

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	config.Set(conf)

	singleClients := kubernetes.ConvertFromUserClients(map[string]kubernetes.UserClientInterface{
		"east": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("default")),
	})
	singleCache := cache.NewTestingCacheWithClients(t, singleClients, *conf)
	singleDiscovery := istio.NewDiscovery(singleClients, singleCache, conf)
	assert.False(t, isMultiCluster(&mcputil.KialiInterface{Conf: conf, Discovery: singleDiscovery}))

	multiClients := kubernetes.ConvertFromUserClients(map[string]kubernetes.UserClientInterface{
		"east": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("default")),
		"west": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("default")),
	})
	multiCache := cache.NewTestingCacheWithClients(t, multiClients, *conf)
	multiDiscovery := istio.NewDiscovery(multiClients, multiCache, conf)
	assert.True(t, isMultiCluster(&mcputil.KialiInterface{Conf: conf, Discovery: multiDiscovery}))
}

func TestMultiClusterProblems_IncludeClusterInIDs(t *testing.T) {
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "east"
	config.Set(conf)

	multiClients := kubernetes.ConvertFromUserClients(map[string]kubernetes.UserClientInterface{
		"east": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("default")),
		"west": kubetest.NewFakeK8sClient(kubetest.FakeNamespace("default")),
	})
	multiCache := cache.NewTestingCacheWithClients(t, multiClients, *conf)
	multiDiscovery := istio.NewDiscovery(multiClients, multiCache, conf)
	ki := &mcputil.KialiInterface{Conf: conf, Discovery: multiDiscovery}

	summary := get_mesh_status.MeshSummaryFormatted{
		Components: get_mesh_status.MeshSummaryComponents{
			ControlPlane: get_mesh_status.MeshSummaryControlPlane{
				Nodes: []get_mesh_status.MeshSummaryControlPlaneNode{
					{Cluster: "west", Name: "istiod", Namespace: "istio-system", Status: "DEGRADED"},
				},
				Status: "DEGRADED",
			},
			DataPlane: get_mesh_status.MeshSummaryDataPlane{
				Ztunnel: &get_mesh_status.MeshSummaryZtunnel{
					ByCluster: map[string]get_mesh_status.MeshSummaryZtunnelCluster{
						"west": {
							DaemonSet: get_mesh_status.MeshSummaryZtunnelDaemonSet{DesiredPods: 2, ReadyPods: 1, Status: "DEGRADED"},
							Pods:      []get_mesh_status.MeshSummaryZtunnelPod{{Name: "ztunnel-node2", Node: "worker-2", Phase: "CrashLoopBackOff", Ready: false}},
						},
					},
				},
			},
			ObservabilityStack: get_mesh_status.MeshSummaryObservabilityStack{
				Grafana:    kubernetes.ComponentHealthy,
				Prometheus: kubernetes.ComponentHealthy,
			},
		},
		ConnectivityGraph: []get_mesh_status.MeshSummaryEdge{
			{From: "istio-system/kiali", Status: kubernetes.ComponentUnreachable, To: "bookinfo/reviews"},
		},
	}

	problems := collectProblems(ki, summary, "west", "")
	require.Len(t, problems, 4)

	assert.Equal(t, "cp-west-istio-system-istiod", problems[0].ID)
	assert.Equal(t, "dp-west-ztunnel-ds", problems[1].ID)
	assert.Equal(t, "dp-west-ztunnel-pod-ztunnel-node2", problems[2].ID)
	assert.Equal(t, "conn-west-istio-system-kiali-bookinfo-reviews", problems[3].ID)
}
