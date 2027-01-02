package troubleshooting

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/kiali/kiali/ai/mcp/analyze_ambient_policies"
	"github.com/kiali/kiali/ai/mcp/get_mesh_status"
	"github.com/kiali/kiali/ai/mcp/get_mesh_traffic_graph"
	"github.com/kiali/kiali/ai/mcp/list_or_get_resources"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/graph"
	graphAPI "github.com/kiali/kiali/graph/api"
	graphCommon "github.com/kiali/kiali/graph/config/common"
	"github.com/kiali/kiali/handlers/authentication"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/prometheus/prometheustest"
	"github.com/kiali/kiali/util"
)

type blockingNamespaceCache struct {
	cache.KialiCache
	done    <-chan struct{}
	started chan struct{}
}

func (c *blockingNamespaceCache) ResolveClusterNamespace(_, _, _ string) (models.Namespace, bool, bool) {
	c.started <- struct{}{}
	<-c.done
	return models.Namespace{}, false, true
}

func TestAnalyzeMonitoredNamespacesBoundsWorkersAndStopsOnCancellation(t *testing.T) {
	previousClock := util.Clock
	util.Clock = util.RealClock{}
	t.Cleanup(func() { util.Clock = previousClock })

	synctest.Test(t, func(t *testing.T) {
		const namespaceCount = 700
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		conf := config.NewConfig()
		cluster := conf.KubernetesConfig.ClusterName
		namespaceCache := &blockingNamespaceCache{
			done:    ctx.Done(),
			started: make(chan struct{}, namespaceCount),
		}
		layer := &business.Layer{
			Namespace: business.NewNamespaceService(namespaceCache, conf, nil, nil, map[string]kubernetes.UserClientInterface{
				cluster: kubetest.NewFakeK8sClient(),
			}),
		}
		ki := &mcputil.KialiInterface{
			BusinessLayer: layer,
			Conf:          conf,
			Request:       httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil),
		}
		namespaces := make([]unhealthyNamespace, namespaceCount)
		for i := range namespaces {
			namespaces[i] = unhealthyNamespace{Cluster: cluster, Name: "namespace"}
		}

		// Give every namespace a lookup slot so the worker limit is exercised independently.
		sem := make(chan struct{}, namespaceCount)
		done := make(chan [][]Problem, 1)
		go func() { done <- analyzeMonitoredNamespaces(ki, namespaces, sem) }()
		synctest.Wait()
		assert.Len(t, namespaceCache.started, troubleshootingNamespaceParallelism)

		cancel()
		synctest.Wait()
		assert.Len(t, namespaceCache.started, troubleshootingNamespaceParallelism)
		assert.Empty(t, sem)
		select {
		case results := <-done:
			assert.Len(t, results, namespaceCount)
		default:
			t.Fatal("namespace scan did not finish after cancellation")
		}
	})
}

func TestAcquireTroubleshootingLookupCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		sem := make(chan struct{}, 1)
		sem <- struct{}{}

		waiter := make(chan bool, 1)
		go func() { waiter <- acquireTroubleshootingLookup(ctx, sem) }()
		synctest.Wait()

		cancel()
		synctest.Wait()
		select {
		case acquired := <-waiter:
			assert.False(t, acquired)
		default:
			t.Error("lookup still waiting for a slot after cancellation")
		}
		assert.Len(t, sem, 1)
		releaseTroubleshootingLookup(sem)

		assert.False(t, acquireTroubleshootingLookup(ctx, sem))
		assert.Empty(t, sem)
	})
}

func TestProblemsFromResourceList(t *testing.T) {
	services := map[string][]list_or_get_resources.ResourceListItem{
		"Kubernetes": {
			{Name: "details", Namespace: "bookinfo", Health: "Healthy"},
			{Name: "ratings", Namespace: "bookinfo", Health: "Failure"},
		},
	}
	problems := problemsFromResourceList("Kubernetes", "bookinfo", "service", services)
	require.Len(t, problems, 1)
	assert.Equal(t, "dp-kubernetes-bookinfo-service-ratings", problems[0].ID)
	assert.Equal(t, RuleDataPlaneResourceUnhealthy, problems[0].RuleID)
	assert.Equal(t, "bookinfo", problems[0].Namespace)
	assert.Equal(t, "Kubernetes", problems[0].Cluster)
	assert.Equal(t, "Service: bookinfo/ratings", problems[0].Target)
	assert.Equal(t, "health is Failure", problems[0].Problem)
	assert.Equal(t, SeverityCritical, problems[0].Severity)
	require.NotNil(t, problems[0].Resource)
	assert.Equal(t, ResourceRef{Kind: "Service", Name: "ratings", Namespace: "bookinfo", Type: ResourceTypeService}, *problems[0].Resource)

	workloads := map[string][]list_or_get_resources.ResourceListItem{
		"Kubernetes": {
			{Name: "reviews-v2", Namespace: "bookinfo", Health: "DEGRADED", Type: "Deployment"},
			{Name: "reviews-v1", Namespace: "bookinfo", Health: "NA"},
		},
	}
	problems = problemsFromResourceList("Kubernetes", "bookinfo", "workload", workloads)
	require.Len(t, problems, 1)
	assert.Equal(t, "Workload (Deployment): bookinfo/reviews-v2", problems[0].Target)
	require.NotNil(t, problems[0].Resource)
	assert.Equal(t, "Deployment", problems[0].Resource.Kind)
	assert.Equal(t, ResourceTypeWorkload, problems[0].Resource.Type)

	apps := list_or_get_resources.AppListResponse{Applications: []list_or_get_resources.AppListItem{
		{Name: "productpage", Health: "DEGRADED"},
		{Name: "reviews", Health: "NA"},
	}}
	problems = problemsFromResourceList("Kubernetes", "bookinfo", "app", apps)
	require.Len(t, problems, 1)
	assert.Equal(t, "dp-kubernetes-bookinfo-app-productpage", problems[0].ID)

	argo := list_or_get_resources.ArgoCDAppListResponse{Applications: []list_or_get_resources.ArgoCDAppListItem{
		{Name: "bookinfo", Health: "Healthy"},
		{Name: "bookinfo-dev", Health: "Degraded"},
	}}
	problems = problemsFromResourceList("Kubernetes", "bookinfo", "argoapp", argo)
	require.Len(t, problems, 1)
	assert.Contains(t, problems[0].Target, "ArgoCD Application")
	assert.Contains(t, problems[0].Target, "bookinfo-dev")

	assert.Empty(t, problemsFromResourceList("Kubernetes", "bookinfo", "argoapp", "ArgoCD is not installed"))
}

func TestNamespaceFindings(t *testing.T) {
	namespaceProb := newProblem("dp-kubernetes-bookinfo-ns", CategoryDataPlane, RuleDataPlaneNamespaceUnhealthy, "Namespace is NOT_READY", "Namespace: bookinfo", "health is NOT_READY", "namespace is not ready")
	workload := newProblem("dp-kubernetes-bookinfo-workload-ratings-v1", CategoryDataPlane, RuleDataPlaneResourceUnhealthy, "Workload is Not Ready", "Workload: bookinfo/ratings-v1", "health is Not Ready", "workload is not healthy")
	warning := istioNotValidatedProblem("Kubernetes", "bookinfo", "VirtualService", "details", "istio-bookinfo-networking.istio.io-virtualservice-details")

	onlyNamespace := namespaceFindings(namespaceProb, nil, nil)
	require.Len(t, onlyNamespace, 1)
	assert.Equal(t, "dp-kubernetes-bookinfo-ns", onlyNamespace[0].ID)

	withCause := namespaceFindings(namespaceProb, []Problem{workload}, []Problem{warning})
	require.Len(t, withCause, 2)
	assert.Equal(t, workload.ID, withCause[0].ID)
	assert.Equal(t, SeverityWarning, withCause[1].Severity)
	assert.NotEqual(t, namespaceProb.ID, withCause[0].ID)

	warningsOnly := namespaceFindings(namespaceProb, nil, []Problem{warning})
	require.Len(t, warningsOnly, 2)
	assert.Equal(t, namespaceProb.ID, warningsOnly[0].ID)
	assert.Equal(t, SeverityWarning, warningsOnly[1].Severity)
}

func TestPartitionFindingsBySeverity_KeepsNamespaceWhenOnlyWarnings(t *testing.T) {
	namespaceProb := newProblemWithSeverity(
		"dp-kubernetes-bookinfo-ns",
		CategoryDataPlane,
		RuleDataPlaneNamespaceUnhealthy,
		`Namespace "bookinfo" is DEGRADED`,
		"Namespace: bookinfo",
		"health is DEGRADED",
		"namespace is degraded",
		SeverityWarning,
	)
	warning := newProblemWithSeverity(
		"dp-kubernetes-bookinfo-workload-ratings-v1-proxy",
		CategoryDataPlane,
		RuleMeshProxyVersion,
		"Proxy version differs from control plane",
		"Workload: bookinfo/ratings-v1",
		"proxy version mismatch",
		"proxy may be outdated",
		SeverityWarning,
	)
	critical := newProblem(
		"dp-kubernetes-bookinfo-workload-ratings-v1",
		CategoryDataPlane,
		RuleDataPlaneResourceUnhealthy,
		"Workload is Unhealthy",
		"Workload: bookinfo/ratings-v1",
		"health is Unhealthy",
		"workload is not healthy",
	)

	// Mixed findings must be split — stuffing warnings into the critical slot
	// would suppress the namespace DEGRADED aggregate.
	crit, warns := partitionFindingsBySeverity([]Problem{warning})
	assert.Empty(t, crit)
	require.Len(t, warns, 1)
	kept := namespaceFindings(namespaceProb, crit, warns)
	require.Len(t, kept, 2)
	assert.Equal(t, namespaceProb.ID, kept[0].ID)
	assert.Equal(t, warning.ID, kept[1].ID)

	crit, warns = partitionFindingsBySeverity([]Problem{critical, warning})
	require.Len(t, crit, 1)
	require.Len(t, warns, 1)
	replaced := namespaceFindings(namespaceProb, crit, warns)
	require.Len(t, replaced, 2)
	assert.Equal(t, critical.ID, replaced[0].ID)
	assert.Equal(t, warning.ID, replaced[1].ID)
	assert.NotEqual(t, namespaceProb.ID, replaced[0].ID)
}

func TestIstioProblemsFromTargets(t *testing.T) {
	targets := []istioObjectTarget{
		{Group: "networking.istio.io", Kind: "DestinationRule", Name: "details", Namespace: "bookinfo", Version: "v1"},
		{Group: "networking.istio.io", Kind: "DestinationRule", Name: "productpage", Namespace: "bookinfo", Version: "v1"},
		{Group: "networking.istio.io", Kind: "DestinationRule", Name: "ratings", Namespace: "bookinfo", Version: "v1"},
		{Group: "networking.istio.io", Kind: "VirtualService", Name: "reviews", Namespace: "bookinfo", Version: "v1"},
	}

	drGVK := schema.GroupVersionKind{Group: "networking.istio.io", Version: "v1", Kind: "DestinationRule"}
	validations := models.IstioValidations{
		{ObjectGVK: drGVK, Name: "details", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: false,
			Checks: []*models.IstioCheck{{
				Code:     "KIA0203",
				Message:  "This subset's labels are not found in any matching host",
				Path:     "spec/subsets[0]",
				Severity: models.ErrorSeverity,
			}},
		},
		{ObjectGVK: drGVK, Name: "productpage", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: true,
			Checks: []*models.IstioCheck{{
				Code:     "KIA0201",
				Message:  "More than one DestinationRules for the same host subset combination",
				Path:     "spec/host",
				Severity: models.WarningSeverity,
			}},
		},
		{ObjectGVK: drGVK, Name: "ratings", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: true,
		},
	}

	problems := istioProblemsFromTargets("Kubernetes", false, targets, validations)
	require.Len(t, problems, 3)

	// Invalid object is ordered first (critical)
	detailsProb := problems[0]
	assert.Equal(t, "istio-bookinfo-networking.istio.io-destinationrule-details", detailsProb.ID)
	assert.Equal(t, RuleIstioValidationFailed, detailsProb.RuleID)
	assert.Equal(t, SeverityCritical, detailsProb.Severity)
	assert.Equal(t, "bookinfo", detailsProb.Namespace)
	assert.Equal(t, "Kubernetes", detailsProb.Cluster)
	assert.Equal(t, "DestinationRule: bookinfo/details", detailsProb.Target)
	assert.Equal(t, `DestinationRule "details" fails validation`, detailsProb.Problem)
	require.Len(t, detailsProb.Checks, 1)
	assert.Equal(t, "KIA0203", detailsProb.Checks[0].Code)
	assert.Equal(t, SeverityCritical, detailsProb.Checks[0].Severity)
	assert.Equal(t, "spec/subsets[0]", detailsProb.Checks[0].Path)
	require.NotNil(t, detailsProb.IstioObject)
	assert.Equal(t, IstioObjectRef{Group: "networking.istio.io", Kind: "DestinationRule", Name: "details", Namespace: "bookinfo", Version: "v1"}, *detailsProb.IstioObject)
	require.NotNil(t, detailsProb.Resource)
	assert.Equal(t, ResourceTypeIstio, detailsProb.Resource.Type)
	assert.Contains(t, detailsProb.Checks[0].Message, "This subset's labels are not found in any matching host")
	assert.Contains(t, detailsProb.Checks[0].SuggestedPrompt, "KIA0203")
	require.GreaterOrEqual(t, len(detailsProb.SuggestedActions), 2)
	assert.Equal(t, ActionTypeAnalyze, detailsProb.SuggestedActions[0].Type)
	assert.Contains(t, detailsProb.SuggestedActions[0].Prompt, "istio/networking.istio.io/v1/DestinationRule/details")
	assert.Contains(t, detailsProb.SuggestedActions[0].Prompt, `namespace="bookinfo"`)
	assert.Contains(t, detailsProb.SuggestedActions[0].Prompt, `object="details"`)
	assert.Contains(t, detailsProb.SuggestedActions[0].Prompt, "manage_istio_config_read")
	assert.Contains(t, detailsProb.SuggestedActions[1].Command, "kubectl get destinationrule details -n bookinfo")

	// Valid object with warning checks
	ppProb := problems[1]
	assert.Equal(t, "istio-bookinfo-networking.istio.io-destinationrule-productpage", ppProb.ID)
	assert.Equal(t, RuleIstioValidationWarning, ppProb.RuleID)
	assert.Equal(t, SeverityWarning, ppProb.Severity)
	assert.Equal(t, `DestinationRule "productpage" has validation checks`, ppProb.Problem)
	assert.Contains(t, ppProb.Impact, "is valid but has warning validation checks")
	require.NotNil(t, ppProb.IstioObject)
	assert.Equal(t, "productpage", ppProb.IstioObject.Name)
	require.Len(t, ppProb.Checks, 1)
	assert.Equal(t, "KIA0201", ppProb.Checks[0].Code)

	// Not validated object
	vsProb := problems[2]
	assert.Equal(t, SeverityWarning, vsProb.Severity)
	assert.Equal(t, RuleIstioNotValidated, vsProb.RuleID)
	assert.Equal(t, "istio-bookinfo-networking.istio.io-virtualservice-reviews", vsProb.ID)
	assert.Equal(t, "validation is not available", vsProb.Problem)
	require.NotNil(t, vsProb.IstioObject)
	assert.Equal(t, IstioObjectRef{Group: "networking.istio.io", Kind: "VirtualService", Name: "reviews", Namespace: "bookinfo", Version: "v1"}, *vsProb.IstioObject)
}

func TestIstioProblems_ValidObjectStaysWarningEvenWithAnErrorCheck(t *testing.T) {
	targets := []istioObjectTarget{
		{Group: "networking.istio.io", Kind: "DestinationRule", Name: "details", Namespace: "bookinfo", Version: "v1"},
	}
	drGVK := schema.GroupVersionKind{Group: "networking.istio.io", Version: "v1", Kind: "DestinationRule"}
	validations := models.IstioValidations{
		{ObjectGVK: drGVK, Name: "details", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: true,
			Checks: []*models.IstioCheck{{
				Code:     "KIA0203",
				Message:  "This subset's labels are not found in any matching host",
				Severity: models.ErrorSeverity,
			}},
		},
	}

	problems := istioProblemsFromTargets("Kubernetes", false, targets, validations)
	require.Len(t, problems, 1)
	assert.Equal(t, SeverityWarning, problems[0].Severity)
	assert.Equal(t, SeverityCritical, problems[0].Checks[0].Severity)
}

func TestIstioProblems_InvalidObjectIsCriticalEvenWhenChecksAreWarnings(t *testing.T) {
	targets := []istioObjectTarget{
		{Group: "networking.istio.io", Kind: "VirtualService", Name: "reviews", Namespace: "bookinfo", Version: "v1"},
	}
	vsGVK := schema.GroupVersionKind{Group: "networking.istio.io", Version: "v1", Kind: "VirtualService"}
	validations := models.IstioValidations{
		{ObjectGVK: vsGVK, Name: "reviews", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: false,
			Checks: []*models.IstioCheck{
				{Code: "KIA1101", Message: "DestinationWeight on route doesn't have a valid service (host not found)", Path: "spec/http[0]/route[2]/destination/host", Severity: models.WarningSeverity},
				{Code: "KIA1107", Message: "Subset not found", Path: "spec/http[0]/route[1]/destination", Severity: models.WarningSeverity},
				{Code: "KIA1107", Message: "Subset not found", Path: "spec/http[0]/route[2]/destination", Severity: models.WarningSeverity},
			},
		},
	}

	problems := istioProblemsFromTargets("Kubernetes", false, targets, validations)
	require.Len(t, problems, 1)
	p := problems[0]
	assert.Equal(t, "istio-bookinfo-networking.istio.io-virtualservice-reviews", p.ID)
	assert.Equal(t, SeverityCritical, p.Severity)
	assert.Contains(t, p.Impact, "fails validation")
	require.NotNil(t, p.IstioObject)
	assert.Equal(t, IstioObjectRef{Group: "networking.istio.io", Kind: "VirtualService", Name: "reviews", Namespace: "bookinfo", Version: "v1"}, *p.IstioObject)
	require.Len(t, p.Checks, 3)
	assert.Equal(t, "KIA1101", p.Checks[0].Code)
	assert.Equal(t, SeverityWarning, p.Checks[0].Severity)
	assert.Equal(t, "KIA1107", p.Checks[1].Code)
	assert.Equal(t, "spec/http[0]/route[1]/destination", p.Checks[1].Path)
	assert.Equal(t, "spec/http[0]/route[2]/destination", p.Checks[2].Path)
	assert.Contains(t, p.Checks[1].SuggestedPrompt, "spec/http[0]/route[1]/destination")
	assert.Contains(t, p.Checks[2].SuggestedPrompt, "spec/http[0]/route[2]/destination")
	require.NotEmpty(t, p.SuggestedActions)
	assert.Equal(t, ActionTypeAnalyze, p.SuggestedActions[0].Type)
	assert.Contains(t, p.SuggestedActions[0].Prompt, "istio/networking.istio.io/v1/VirtualService/reviews")
	assert.Contains(t, p.SuggestedActions[0].Prompt, `group="networking.istio.io"`)
	assert.Contains(t, p.SuggestedActions[0].Prompt, `version="v1"`)
	assert.Contains(t, p.SuggestedActions[0].Prompt, `kind="VirtualService"`)
	assert.Contains(t, p.SuggestedActions[0].Prompt, `object="reviews"`)
	assert.Contains(t, p.SuggestedActions[0].Prompt, "KIA1101")
	assert.Contains(t, p.SuggestedActions[0].Prompt, "spec/http[0]/route[2]/destination/host")
}

func TestProblemsFromResourceListWithContext_SidecarConfigAndArgoSync(t *testing.T) {
	services := map[string][]list_or_get_resources.ResourceListItem{
		"Kubernetes": {
			{
				Configuration: "False",
				Details:       "KIA0701: Port name must follow <protocol>[-<suffix>] form (warning)",
				Health:        "Healthy",
				Name:          "reviews",
				Namespace:     "bookinfo",
			},
		},
	}
	svcProblems := problemsFromResourceListWithContext("Kubernetes", "bookinfo", "service", services, true, false)
	require.Len(t, svcProblems, 1)
	assert.Equal(t, "dp-kubernetes-bookinfo-config-service-reviews", svcProblems[0].ID)
	assert.Equal(t, RuleDataPlaneConfigInvalid, svcProblems[0].RuleID)
	assert.Equal(t, SeverityWarning, svcProblems[0].Severity)
	assert.Contains(t, svcProblems[0].Problem, "KIA0701")

	workloads := map[string][]list_or_get_resources.ResourceListItem{
		"Kubernetes": {
			{
				Health:    "Healthy",
				Istio:     &list_or_get_resources.ResourceListIstioFlags{IstioSidecar: false},
				Name:      "productpage-v1",
				Namespace: "bookinfo",
				Type:      "Deployment",
			},
		},
	}
	wlProblems := problemsFromResourceListWithContext("Kubernetes", "bookinfo", "workload", workloads, true, false)
	require.Len(t, wlProblems, 1)
	assert.Equal(t, "mesh-kubernetes-bookinfo-sidecar-productpage-v1", wlProblems[0].ID)
	assert.Equal(t, RuleMeshMissingSidecar, wlProblems[0].RuleID)
	assert.Equal(t, SeverityWarning, wlProblems[0].Severity)
	assert.Contains(t, wlProblems[0].Problem, "missing Istio sidecar")

	argo := list_or_get_resources.ArgoCDAppListResponse{Applications: []list_or_get_resources.ArgoCDAppListItem{
		{Name: "bookinfo-prod", Health: "Healthy", SyncStatus: "OutOfSync"},
	}}
	argoProblems := problemsFromResourceListWithContext("Kubernetes", "bookinfo", "argoapp", argo, false, false)
	require.Len(t, argoProblems, 1)
	assert.Equal(t, "dp-kubernetes-bookinfo-argoapp-bookinfo-prod", argoProblems[0].ID)
	assert.Equal(t, RuleDataPlaneArgoOutOfSync, argoProblems[0].RuleID)
	assert.Equal(t, SeverityWarning, argoProblems[0].Severity)
	assert.Equal(t, "sync status is OutOfSync", argoProblems[0].Problem)
}

func TestInspectNamespaceWorkloads_XDSSyncProxyVersionAndPodLifecycle(t *testing.T) {
	workload := &models.Workload{
		Pods: models.Pods{
			{
				IstioContainers: []*models.ContainerInfo{{Name: "istio-proxy", Image: "proxyv2:1.28.0"}},
				Name:            "reviews-v1-6f8b9c-crash",
				ProxyStatus:     &models.ProxyStatus{CDS: "SYNCED", EDS: "STALE", LDS: "SYNCED", RDS: "NOT_SENT"},
				ProxyVersion: &models.ProxyVersionComparison{
					State: models.ProxyVersionSkew, ProxyVersion: "1.28.0", ControlPlaneVersion: "1.30.5", ControlPlaneRevision: "default",
				},
				Status: "Failed",
			},
			{
				ContainerFailures: []models.ContainerFailure{{Name: models.IstioProxy, Reason: "CrashLoopBackOff"}},
				IstioContainers:   []*models.ContainerInfo{{Name: "istio-proxy", Image: "proxyv2:1.28.0"}},
				Name:              "reviews-v1-6f8b9c-unready",
				ProxyVersion:      models.UnknownProxyVersion(models.ProxyVersionReasonProxyNotConnected),
				Status:            "Running",
			},
		},
		WorkloadListItem: models.WorkloadListItem{
			IstioSidecar: true,
			Name:         "reviews-v1",
			Namespace:    "bookinfo",
			WorkloadGVK:  schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"},
		},
	}

	problems := inspectNamespaceWorkloads("Kubernetes", "bookinfo", models.Workloads{workload})
	require.Len(t, problems, 4)

	assert.Equal(t, "k8s-kubernetes-bookinfo-reviews-v1-reviews-v1-6f8b9c-crash", problems[0].ID)
	assert.Equal(t, RuleK8sPodLifecycle, problems[0].RuleID)
	assert.Equal(t, SeverityCritical, problems[0].Severity)
	assert.Contains(t, problems[0].Problem, "Failed")
	assert.Contains(t, problems[0].SuggestedPrompt, "get_pod_performance")
	require.NotNil(t, problems[0].Resource)
	assert.Equal(t, ResourceTypePod, problems[0].Resource.Type)

	assert.Equal(t, "k8s-kubernetes-bookinfo-reviews-v1-reviews-v1-6f8b9c-unready", problems[1].ID)
	assert.Equal(t, RuleK8sSidecarNotReady, problems[1].RuleID)

	assert.Equal(t, "mesh-kubernetes-bookinfo-version-reviews-v1", problems[2].ID)
	assert.Equal(t, RuleMeshProxyVersion, problems[2].RuleID)
	assert.Equal(t, SeverityWarning, problems[2].Severity)
	assert.Equal(t, "Istio proxy version skew", problems[2].Title)
	assert.Contains(t, problems[2].Problem, "1 of 1 pods with comparable versions")
	assert.Contains(t, problems[2].Problem, "reviews-v1-6f8b9c-crash: proxy 1.28.0, control plane 1.30.5 (revision default)")
	assert.NotContains(t, problems[2].Problem, "reviews-v1-6f8b9c-unready")
	assert.NotContains(t, problems[2].Impact, "Restart")

	assert.Equal(t, "mesh-kubernetes-bookinfo-xds-reviews-v1", problems[3].ID)
	assert.Equal(t, RuleMeshXDSSync, problems[3].RuleID)
	assert.Equal(t, SeverityCritical, problems[3].Severity)
	assert.Contains(t, problems[3].Problem, "EDS=STALE")
	assert.Contains(t, problems[3].Problem, "RDS=NOT_SENT")
}

func TestInspectNamespaceWorkloads_XDSSyncAcrossReplicas(t *testing.T) {
	stale := &models.Pod{Name: "reviews-a", ProxyStatus: &models.ProxyStatus{EDS: "Stale"}}
	notSent := &models.Pod{Name: "reviews-b", ProxyStatus: &models.ProxyStatus{RDS: "NOT_SENT"}}
	synced := &models.Pod{Name: "reviews-c", ProxyStatus: &models.ProxyStatus{CDS: "Synced", EDS: "100%", LDS: "IGNORED"}}
	unknown := &models.Pod{Name: "reviews-d"}
	workload := &models.Workload{WorkloadListItem: models.WorkloadListItem{Name: "reviews"}}

	for _, pods := range []models.Pods{{notSent, stale, synced, unknown}, {unknown, synced, stale, notSent}} {
		workload.Pods = pods
		findings := inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{workload})
		require.Len(t, findings, 1)
		finding := findings[0]
		assert.Equal(t, meshSyncID("east", "bookinfo", "reviews"), finding.ID)
		assert.Equal(t, RuleMeshXDSSync, finding.RuleID)
		assert.Equal(t, SeverityCritical, finding.Severity)
		assert.Contains(t, finding.Problem, "reviews-a (EDS=Stale), reviews-b (RDS=NOT_SENT)")
		assert.NotContains(t, finding.Problem, synced.Name)
		assert.NotContains(t, finding.Problem, unknown.Name)
	}

	workload.Pods = models.Pods{synced, unknown}
	assert.Empty(t, inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{workload}))
}

func TestInspectNamespaceWorkloads_ContainerLifecycle(t *testing.T) {
	crashLoop := corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}
	oom := corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}}
	running := corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}
	for _, tc := range []struct {
		name                string
		phase               corev1.PodPhase
		app, previous, init corev1.ContainerState
		want                string
	}{
		{name: "app crash with ready proxy", phase: corev1.PodRunning, app: crashLoop, want: "reviews: CrashLoopBackOff"},
		{name: "current OOM", phase: corev1.PodRunning, app: oom, want: "reviews: OOMKilled"},
		{name: "recovered after OOM", phase: corev1.PodRunning, app: running, previous: oom},
		{name: "app starting", phase: corev1.PodRunning, app: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}},
		{name: "init crash while pending", phase: corev1.PodPending, init: crashLoop, want: "setup: CrashLoopBackOff"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pod := corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "reviews-pod",
					Namespace:   "bookinfo",
					Annotations: map[string]string{config.IstioSidecarAnnotation: `{"containers":["istio-proxy"]}`},
				},
				Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "reviews"}, {Name: "istio-proxy"}}},
				Status: corev1.PodStatus{Phase: tc.phase},
			}
			if tc.init.Waiting != nil {
				pod.Spec.InitContainers = []corev1.Container{{Name: "setup"}}
				pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "setup", State: tc.init}}
			} else {
				pod.Status.ContainerStatuses = []corev1.ContainerStatus{
					{Name: "reviews", State: tc.app, LastTerminationState: tc.previous, Ready: tc.app.Running != nil},
					{Name: "istio-proxy", State: running, Ready: true},
				}
			}
			workload := &models.Workload{WorkloadListItem: models.WorkloadListItem{Name: "reviews"}}
			workload.SetPods([]corev1.Pod{pod}, func(context.Context, string, string) bool { return false })
			problems := inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{workload})
			if tc.want == "" {
				require.Empty(t, problems)
				return
			}
			require.Len(t, problems, 1)
			assert.Equal(t, RuleK8sPodLifecycle, problems[0].RuleID)
			assert.Equal(t, SeverityCritical, problems[0].Severity)
			assert.Contains(t, problems[0].Problem, tc.want)
		})
	}
}

func TestInspectServiceDetail_ZeroEndpoints(t *testing.T) {
	detail := list_or_get_resources.ServiceDetailResponse{
		Endpoints: []list_or_get_resources.EndpointInfo{},
		Service: list_or_get_resources.ServiceInfo{
			Name:      "ratings",
			Namespace: "bookinfo",
			Selectors: map[string]string{"app": "ratings"},
			Type:      "ClusterIP",
		},
	}

	problems := inspectServiceDetail("Kubernetes", "bookinfo", detail)
	require.Len(t, problems, 1)
	assert.Equal(t, "k8s-kubernetes-bookinfo-endpoints-ratings", problems[0].ID)
	assert.Equal(t, RuleK8sZeroEndpoints, problems[0].RuleID)
	assert.Equal(t, SeverityCritical, problems[0].Severity)
	assert.Equal(t, "service has 0 active endpoints", problems[0].Problem)
}

func TestProblemsFromAmbientAnalysis(t *testing.T) {
	analysis := analyze_ambient_policies.PolicyAnalysisResponse{
		Namespaces: []analyze_ambient_policies.NamespaceAnalysis{
			{
				NamespaceStatus: analyze_ambient_policies.NamespaceAmbientStatus{
					Cluster:     "Kubernetes",
					HasWaypoint: false,
					IsAmbient:   true,
					Name:        "bookinfo",
				},
				Policies: []analyze_ambient_policies.AnalyzedPolicy{
					{
						ConfigType:    "AuthorizationPolicy",
						Layer:         "L7",
						Name:          "allow-get",
						NeedsWaypoint: true,
						Reason:        "uses HTTP methods",
						Warning:       "Namespace has no waypoint proxy. This L7 policy will NOT be enforced.",
					},
					{
						ConfigType:    "WasmPlugin",
						Layer:         "L7",
						Name:          "header-plugin",
						NeedsWaypoint: false,
						Warning:       "WasmPlugin in Ambient mode should use targetRefs instead of workload selector.",
					},
				},
			},
		},
	}

	problems := problemsFromAmbientAnalysis("Kubernetes", false, analysis)
	require.Len(t, problems, 2)

	assert.Equal(t, "sec-ambient-bookinfo-authorizationpolicy-allow-get", problems[0].ID)
	assert.Equal(t, RuleSecurityAmbientWaypoint, problems[0].RuleID)
	assert.Equal(t, SeverityCritical, problems[0].Severity)
	assert.Equal(t, "bookinfo", problems[0].Namespace)
	require.NotNil(t, problems[0].IstioObject)
	assert.Equal(t, "security.istio.io", problems[0].IstioObject.Group)
	assert.Equal(t, "AuthorizationPolicy", problems[0].IstioObject.Kind)
	assert.Equal(t, ActionTypeAnalyze, problems[0].SuggestedActions[0].Type)

	assert.Equal(t, "sec-ambient-bookinfo-wasmplugin-header-plugin", problems[1].ID)
	assert.Equal(t, RuleSecurityAmbientWarning, problems[1].RuleID)
	assert.Equal(t, SeverityWarning, problems[1].Severity)
	require.NotNil(t, problems[1].IstioObject)
	assert.Equal(t, "extensions.istio.io", problems[1].IstioObject.Group)
}

func boolPtr(v bool) *bool { return &v }

func TestProblemsFromTrafficGraph(t *testing.T) {
	graphResp := get_mesh_traffic_graph.CompactGraphResponse{
		Errors: map[string]string{
			"health": "prometheus query timeout",
		},
		Traffic: []get_mesh_traffic_graph.CompactEdge{
			{
				Health:         "Failure",
				MTLS:           boolPtr(false),
				Protocol:       "http",
				ResponseTimeMs: 240,
				Source:         "productpage (v1)",
				Target:         "reviews (v2)",
				Throughput:     "12.5rps",
			},
			{
				Health:         "Healthy",
				MTLS:           boolPtr(true),
				Protocol:       "http",
				ResponseTimeMs: 1450,
				Source:         "reviews (v3)",
				Target:         "ratings (v1)",
			},
			{
				Health:   "Healthy",
				MTLS:     boolPtr(false),
				Protocol: "tcp",
				Source:   "ratings (v1)",
				Target:   "BlackHoleCluster",
			},
			{
				Health:   "Healthy",
				MTLS:     boolPtr(false),
				Protocol: "http",
				Source:   "details (v1)",
				Target:   "PassthroughCluster",
			},
		},
	}

	trafficProblems, plaintextProblems, promScrapeProblems := problemsFromTrafficGraph("bookinfo", 1450, graphResp)

	require.Len(t, promScrapeProblems, 1)
	assert.Equal(t, "obs-prometheus-health", promScrapeProblems[0].ID)
	assert.Equal(t, RuleObservabilityPromHealth, promScrapeProblems[0].RuleID)

	require.Len(t, plaintextProblems, 1)
	assert.Equal(t, "sec-plaintext-bookinfo-productpage-v1-reviews-v2", plaintextProblems[0].ID)
	assert.Equal(t, RuleSecurityPlaintextEdge, plaintextProblems[0].RuleID)
	assert.Equal(t, SeverityWarning, plaintextProblems[0].Severity)

	require.Len(t, trafficProblems, 4)
	assert.Equal(t, "traffic-edge-bookinfo-productpage-v1-reviews-v2", trafficProblems[0].ID)
	assert.Equal(t, RuleTrafficEdgeUnhealthy, trafficProblems[0].RuleID)
	assert.Equal(t, SeverityCritical, trafficProblems[0].Severity)
	assert.Equal(t, "Traffic edge productpage (v1) → reviews (v2) (HTTP) is reporting Failure status (response time: 240 ms).", trafficProblems[0].Impact)

	assert.Equal(t, "traffic-latency-bookinfo-reviews-v3-ratings-v1", trafficProblems[1].ID)
	assert.Equal(t, RuleTrafficHighLatency, trafficProblems[1].RuleID)
	assert.Equal(t, SeverityWarning, trafficProblems[1].Severity)

	assert.Equal(t, "traffic-egress-bookinfo-ratings-v1-blackholecluster", trafficProblems[2].ID)
	assert.Equal(t, RuleTrafficBlackHole, trafficProblems[2].RuleID)
	assert.Equal(t, SeverityCritical, trafficProblems[2].Severity)

	assert.Equal(t, "traffic-egress-bookinfo-details-v1-passthroughcluster", trafficProblems[3].ID)
	assert.Equal(t, RuleTrafficPassthrough, trafficProblems[3].RuleID)
	assert.Equal(t, SeverityWarning, trafficProblems[3].Severity)

	trafficProblems, _, _ = problemsFromTrafficGraph("bookinfo", 1451, graphResp)
	require.Len(t, trafficProblems, 3, "the same edge is below the higher threshold")

	trafficProblems, plaintextProblems, _ = problemsFromTrafficGraph("bookinfo", 0, graphResp)
	require.Len(t, trafficProblems, 3)
	require.Len(t, plaintextProblems, 1)
	assert.Equal(t, RuleTrafficEdgeUnhealthy, trafficProblems[0].RuleID)
	assert.Equal(t, "Traffic edge productpage (v1) → reviews (v2) (HTTP) is reporting Failure status.", trafficProblems[0].Impact)
}

func TestProblemsFromTrafficEdges_PreservesSourceNamespace(t *testing.T) {
	edges := []trafficEdgeInput{
		{
			Health:          "Failure",
			MTLS:            boolPtr(false),
			Protocol:        "http",
			Source:          "productpage (v1)",
			SourceCluster:   "Kubernetes",
			SourceNamespace: "bookinfo",
			Target:          "reviews (v2)",
			TargetCluster:   "Kubernetes",
			TargetNamespace: "bookinfo",
		},
	}
	traffic, plaintext, _ := problemsFromTrafficEdges("mesh", "Kubernetes", false, 1000, edges, nil)
	require.Len(t, traffic, 1)
	assert.Equal(t, "traffic-edge-bookinfo-productpage-v1-reviews-v2", traffic[0].ID)
	assert.Equal(t, "bookinfo", traffic[0].Namespace)
	assert.Equal(t, "Kubernetes", traffic[0].Cluster)
	require.NotNil(t, traffic[0].Resource)
	assert.Equal(t, ResourceTypeTrafficEdge, traffic[0].Resource.Type)
	assert.Equal(t, "bookinfo", traffic[0].Resource.Namespace)

	require.Len(t, plaintext, 1)
	assert.Equal(t, "bookinfo", plaintext[0].Namespace)
}

func TestProblemsFromTrafficEdges_SeparatesSameNamesAcrossClusters(t *testing.T) {
	node := func(id, cluster, app string) *graphCommon.NodeWrapper {
		return &graphCommon.NodeWrapper{
			Data: &graphCommon.NodeData{App: app, Cluster: cluster, ID: id, Namespace: "bookinfo"},
		}
	}
	edge := func(source, target string) *graphCommon.EdgeWrapper {
		return &graphCommon.EdgeWrapper{
			Data: &graphCommon.EdgeData{HealthStatus: "Failure", IsMTLS: "0", Source: source, Target: target},
		}
	}
	cfg := graphCommon.Config{Elements: graphCommon.Elements{
		Nodes: []*graphCommon.NodeWrapper{
			node("east-productpage", "east", "productpage"),
			node("east-reviews", "east", "reviews"),
			node("east-reviews-west", "east", "reviews-west"),
			node("west-productpage", "west", "productpage"),
			node("west-reviews", "west", "reviews"),
		},
		Edges: []*graphCommon.EdgeWrapper{
			edge("east-productpage", "east-reviews"),
			edge("west-productpage", "west-reviews"),
			edge("east-productpage", "west-reviews"),
			edge("west-productpage", "east-reviews"),
			edge("east-productpage", "east-reviews-west"),
			edge("east-productpage", "east-reviews"),
		},
	}}

	traffic, plaintext, _ := problemsFromTrafficEdges("mesh", "east", true, 0, trafficEdgesFromGraph(cfg), nil)
	require.Len(t, traffic, 5)
	require.Len(t, plaintext, 5)

	for i, expected := range []struct {
		cluster string
		suffix  string
	}{
		{cluster: "east", suffix: "east-bookinfo-productpage-reviews"},
		{cluster: "west", suffix: "west-bookinfo-productpage-reviews"},
		{cluster: "east", suffix: "east-bookinfo-productpage-reviews~west"},
		{cluster: "west", suffix: "west-bookinfo-productpage-reviews~east"},
		{cluster: "east", suffix: "east-bookinfo-productpage-reviews-west"},
	} {
		assert.Equal(t, "traffic-edge-"+expected.suffix, traffic[i].ID)
		assert.Equal(t, "sec-plaintext-"+expected.suffix, plaintext[i].ID)
		assert.Equal(t, expected.cluster, traffic[i].Cluster)
		assert.Equal(t, expected.cluster, plaintext[i].Cluster)
	}
	assert.Equal(t, "productpage (cluster east) → reviews (cluster west)", traffic[2].Target)
	assert.Contains(t, traffic[2].SuggestedPrompt, traffic[2].Target)
	assert.Equal(t, "productpage (cluster west) → reviews (cluster east)", plaintext[3].Target)
	assert.Contains(t, plaintext[3].SuggestedPrompt, plaintext[3].Target)
}

func TestProblemsFromTrafficEdges_SeparatesEndpointNamespaces(t *testing.T) {
	payments := trafficEdgeInput{
		Health:          "Failure",
		MTLS:            boolPtr(false),
		Source:          "frontend",
		SourceCluster:   "east",
		SourceNamespace: "prod",
		Target:          "reviews",
		TargetCluster:   "west",
		TargetNamespace: "payments",
	}
	search := payments
	search.TargetNamespace = "search"
	staging := payments
	staging.SourceNamespace = "staging"

	traffic, plaintext, _ := problemsFromTrafficEdges("mesh", "east", true, 0, []trafficEdgeInput{payments, search, staging}, nil)
	require.Len(t, traffic, 3)
	require.Len(t, plaintext, 3)
	assert.Equal(t, "traffic-edge-east-prod-frontend-reviews~west~ns~payments", traffic[0].ID)
	assert.Equal(t, "traffic-edge-east-prod-frontend-reviews~west~ns~search", traffic[1].ID)
	assert.Equal(t, "traffic-edge-east-staging-frontend-reviews~west~ns~payments", traffic[2].ID)
	assert.NotEqual(t, plaintext[0].ID, plaintext[1].ID)
	assert.Contains(t, traffic[0].Target, "payments/reviews")
	assert.Contains(t, traffic[1].Target, "search/reviews")

	scoped, _, _ := problemsFromTrafficEdges("payments", "east", true, 0, []trafficEdgeInput{payments}, nil)
	require.Len(t, scoped, 1)
	assert.Equal(t, traffic[0].ID, scoped[0].ID)

	slow := payments
	slow.Health = "Healthy"
	slow.ResponseTimeMs = 1500
	slowEdges := []trafficEdgeInput{slow}
	latency, _, _ := problemsFromTrafficEdges("mesh", "east", true, 0, slowEdges, nil)
	assert.Empty(t, latency)
	latency, _, _ = problemsFromTrafficEdges("mesh", "east", true, 1500, slowEdges, nil)
	require.Len(t, latency, 1)
	assert.Equal(t, RuleTrafficHighLatency, latency[0].RuleID)
	assert.Equal(t, "traffic-latency-east-prod-frontend-reviews~west~ns~payments", latency[0].ID)
}

func TestProblemsFromTrafficEdges_UsesDestinationWhenSourceClusterIsUnknown(t *testing.T) {
	edges := []trafficEdgeInput{{
		Health:          "Failure",
		MTLS:            boolPtr(true),
		Source:          "productpage",
		SourceCluster:   graph.Unknown,
		SourceNamespace: "frontend",
		Target:          "reviews",
		TargetCluster:   "west",
		TargetNamespace: "bookinfo",
	}}

	traffic, _, _ := problemsFromTrafficEdges("mesh", "east", true, 0, edges, nil)
	require.Len(t, traffic, 1)
	assert.Equal(t, "west", traffic[0].Cluster)
	assert.Equal(t, "bookinfo", traffic[0].Namespace)
}

func TestProblemsFromTrafficEdges_UnknownMTLSIsNotPlaintext(t *testing.T) {
	edges := []trafficEdgeInput{
		{
			Health:          "Healthy",
			MTLS:            nil, // no security-policy telemetry
			Protocol:        "http",
			Source:          "productpage (v1)",
			SourceNamespace: "bookinfo",
			Target:          "reviews (v2)",
			TargetNamespace: "bookinfo",
		},
		{
			Health:          "Healthy",
			MTLS:            boolPtr(false),
			Protocol:        "http",
			Source:          "reviews (v2)",
			SourceNamespace: "bookinfo",
			Target:          "ratings (v1)",
			TargetNamespace: "bookinfo",
		},
	}
	_, plaintext, _ := problemsFromTrafficEdges("mesh", "Kubernetes", false, 0, edges, nil)
	require.Len(t, plaintext, 1)
	assert.Equal(t, RuleSecurityPlaintextEdge, plaintext[0].RuleID)
	assert.Contains(t, plaintext[0].Target, "reviews (v2)")
	assert.Contains(t, plaintext[0].Target, "ratings (v1)")
}

func TestBuildZtunnelProblems_IncludesUnreadyPods(t *testing.T) {
	clusterStatus := get_mesh_status.MeshSummaryZtunnelCluster{
		DaemonSet: get_mesh_status.MeshSummaryZtunnelDaemonSet{
			DesiredPods: 2,
			ReadyPods:   1,
			Status:      "DEGRADED",
		},
		Pods: []get_mesh_status.MeshSummaryZtunnelPod{
			{Name: "ztunnel-node1", Node: "worker-1", Phase: "Running", Ready: true},
			{Name: "ztunnel-node2", Node: "worker-2", Phase: "CrashLoopBackOff", Ready: false},
		},
	}

	ztunnel := &get_mesh_status.MeshSummaryZtunnel{
		ByCluster: map[string]get_mesh_status.MeshSummaryZtunnelCluster{
			"Kubernetes": clusterStatus,
			"west":       clusterStatus,
		},
	}

	problems := buildZtunnelProblems(ztunnel, "Kubernetes", false, map[string]bool{})
	require.Len(t, problems, 2)
	assert.Equal(t, "dp-ztunnel-ds", problems[0].ID)
	assert.Equal(t, RuleDataPlaneZtunnelDS, problems[0].RuleID)
	assert.Equal(t, SeverityWarning, problems[0].Severity)
	assert.Equal(t, "dp-ztunnel-pod-ztunnel-node2", problems[1].ID)
	assert.Equal(t, RuleDataPlaneZtunnelPod, problems[1].RuleID)
	assert.Equal(t, SeverityCritical, problems[1].Severity)
	assert.Contains(t, problems[1].Target, "worker-2")

	mcProblems := buildZtunnelProblems(ztunnel, "west", true, map[string]bool{})
	require.Len(t, mcProblems, 2)
	assert.Equal(t, "dp-west-ztunnel-ds", mcProblems[0].ID)
	assert.Equal(t, "dp-west-ztunnel-pod-ztunnel-node2", mcProblems[1].ID)
}

func TestBuildZtunnelProblems_UsesSelectedClusterHealth(t *testing.T) {
	eastPod := get_mesh_status.MeshSummaryZtunnelPod{Name: "ztunnel-node1", Node: "east-worker", Phase: "Running", Ready: true}
	westPod := get_mesh_status.MeshSummaryZtunnelPod{Name: "ztunnel-node1", Node: "west-worker", Phase: "Pending"}
	ztunnel := &get_mesh_status.MeshSummaryZtunnel{
		ByCluster: map[string]get_mesh_status.MeshSummaryZtunnelCluster{
			"east": {
				DaemonSet: get_mesh_status.MeshSummaryZtunnelDaemonSet{DesiredPods: 1, ReadyPods: 1, Status: "HEALTHY"},
				Pods:      []get_mesh_status.MeshSummaryZtunnelPod{eastPod},
			},
			"west": {
				DaemonSet: get_mesh_status.MeshSummaryZtunnelDaemonSet{DesiredPods: 1, Status: "UNHEALTHY"},
				Pods:      []get_mesh_status.MeshSummaryZtunnelPod{westPod},
			},
		},
		DaemonSet: get_mesh_status.MeshSummaryZtunnelDaemonSet{DesiredPods: 2, ReadyPods: 1, Status: "DEGRADED"},
		Pods:      []get_mesh_status.MeshSummaryZtunnelPod{eastPod, westPod},
	}

	assert.Empty(t, buildZtunnelProblems(ztunnel, "east", true, nil))
	assert.Empty(t, buildZtunnelProblems(ztunnel, "south", true, nil))

	west := buildZtunnelProblems(ztunnel, "west", true, nil)
	require.Len(t, west, 2)
	assert.Equal(t, "west", west[0].Cluster)
	assert.Equal(t, "dp-west-ztunnel-ds", west[0].ID)
	assert.Equal(t, SeverityCritical, west[0].Severity)
	assert.Contains(t, west[0].Problem, "0/1 pods ready")
	assert.Equal(t, "west", west[1].Cluster)
	assert.Equal(t, "dp-west-ztunnel-pod-ztunnel-node1", west[1].ID)
	assert.Contains(t, west[1].Target, "west-worker")
	assert.Equal(t, west, buildZtunnelProblems(ztunnel, "", true, nil))
}

func TestFilterRedundantAppProblems(t *testing.T) {
	workloadList := map[string][]list_or_get_resources.ResourceListItem{
		"Kubernetes": {
			{
				Health:    "DEGRADED",
				Labels:    "app=reviews, version=v2",
				Name:      "reviews-v2",
				Namespace: "bookinfo",
				Type:      "Deployment",
			},
		},
	}
	wlProblems := problemsFromResourceList("Kubernetes", "bookinfo", "workload", workloadList)
	require.Len(t, wlProblems, 1)
	assert.Contains(t, wlProblems[0].Impact, `(app "reviews")`)

	appList := list_or_get_resources.AppListResponse{
		Applications: []list_or_get_resources.AppListItem{
			{Name: "reviews", Health: "DEGRADED"},
			{Name: "productpage", Health: "DEGRADED"},
		},
	}
	appProblems := problemsFromResourceList("Kubernetes", "bookinfo", "app", appList)
	require.Len(t, appProblems, 2)

	covered := appsCoveredByWorkloadIssues("bookinfo", workloadList, wlProblems, nil)
	filtered := filterRedundantAppProblems("bookinfo", appProblems, covered)
	require.Len(t, filtered, 1)
	assert.Equal(t, "App: bookinfo/productpage", filtered[0].Target)
}

func TestIstioProblems_DistinctIDsForSameNamedIstioAndK8sGateway(t *testing.T) {
	targets := []istioObjectTarget{
		{Group: "gateway.networking.k8s.io", Kind: "Gateway", Name: "bookinfo-gateway", Namespace: "bookinfo", Version: "v1"},
		{Group: "networking.istio.io", Kind: "Gateway", Name: "bookinfo-gateway", Namespace: "bookinfo", Version: "v1"},
	}

	k8sGwGVK := schema.GroupVersionKind{Group: "gateway.networking.k8s.io", Version: "v1", Kind: "Gateway"}
	istioGwGVK := schema.GroupVersionKind{Group: "networking.istio.io", Version: "v1", Kind: "Gateway"}
	validations := models.IstioValidations{
		{ObjectGVK: k8sGwGVK, Name: "bookinfo-gateway", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: false,
			Checks: []*models.IstioCheck{{
				Code:     "KIA1501",
				Message:  "Listener port conflict",
				Severity: models.ErrorSeverity,
			}},
		},
		{ObjectGVK: istioGwGVK, Name: "bookinfo-gateway", Namespace: "bookinfo", Cluster: "Kubernetes"}: {
			Valid: false,
			Checks: []*models.IstioCheck{{
				Code:     "KIA0301",
				Message:  "More than one Gateway for the same host port combination",
				Severity: models.ErrorSeverity,
			}},
		},
	}

	problems := istioProblemsFromTargets("Kubernetes", false, targets, validations)
	require.Len(t, problems, 2)
	assert.Equal(t, "istio-bookinfo-gateway.networking.k8s.io-gateway-bookinfo-gateway", problems[0].ID)
	assert.Equal(t, "istio-bookinfo-networking.istio.io-gateway-bookinfo-gateway", problems[1].ID)
	assert.NotEqual(t, problems[0].ID, problems[1].ID)

	mcProblems := istioProblemsFromTargets("west", true, targets, models.IstioValidations{})
	require.Len(t, mcProblems, 2)
	assert.Equal(t, "istio-west-bookinfo-gateway.networking.k8s.io-gateway-bookinfo-gateway", mcProblems[0].ID)
	assert.Equal(t, "istio-west-bookinfo-networking.istio.io-gateway-bookinfo-gateway", mcProblems[1].ID)
}

func TestTrafficGraphProblems_ToggleAndCache(t *testing.T) {
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	conf.KialiInternal.Troubleshooting.GraphTraffic.Enabled = false
	config.Set(conf)

	k8s := kubetest.NewFakeK8sClient(kubetest.FakeNamespace("bookinfo"))
	businessLayer := business.NewLayerBuilder(t, conf).WithClient(k8s).Build()
	promAPI := &prometheustest.PromAPIMock{}
	requests := model.Vector{{
		Metric: model.Metric{
			"destination_canonical_revision": "v1",
			"destination_canonical_service":  "reviews",
			"destination_cluster":            "Kubernetes",
			"destination_service":            "reviews.bookinfo.svc.cluster.local",
			"destination_service_name":       "reviews",
			"destination_service_namespace":  "bookinfo",
			"destination_workload":           "reviews-v1",
			"destination_workload_namespace": "bookinfo",
			"request_protocol":               "http",
			"response_code":                  "200",
			"response_flags":                 "-",
			"source_canonical_revision":      "v1",
			"source_canonical_service":       "productpage",
			"source_cluster":                 "Kubernetes",
			"source_workload":                "productpage-v1",
			"source_workload_namespace":      "bookinfo",
		},
		Value: 1,
	}}
	promAPI.On("Query", mock.Anything, mock.MatchedBy(func(query string) bool {
		return strings.Contains(query, "istio_requests_total{") &&
			strings.Contains(query, `source_workload_namespace="bookinfo"`) &&
			strings.Contains(query, "grpc_response_status,response_flags")
	}), mock.Anything).Return(requests)
	policyMetric := requests[0].Metric.Clone()
	policyMetric["source_principal"] = "unknown"
	policyMetric["destination_principal"] = "unknown"
	promAPI.On("Query", mock.Anything, mock.MatchedBy(func(query string) bool {
		return strings.Contains(query, "connection_security_policy") && strings.Contains(query, `source_workload_namespace="bookinfo"`)
	}), mock.Anything).Return(model.Vector{{Metric: policyMetric, Value: 1}})
	promAPI.On("Query", mock.Anything, mock.Anything, mock.Anything).Return(model.Vector{})
	prom := &prometheustest.PromClientMock{}
	prom.On("API").Return(promAPI)

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	authInfo := map[string]*api.AuthInfo{conf.KubernetesConfig.ClusterName: {Token: k8s.GetToken()}}
	ctx := authentication.SetAuthInfoContext(req.Context(), authInfo)
	ki := &mcputil.KialiInterface{
		BusinessLayer: businessLayer,
		Conf:          conf,
		Prom:          prom,
		Request:       req.WithContext(authentication.SetSessionIDContext(ctx, t.Name())),
	}
	monitored := []get_mesh_status.MeshSummaryMonitoredNamespace{{Cluster: "Kubernetes", Name: "bookinfo"}}
	scan := func() []Problem {
		_, plaintext, promScrape := trafficGraphProblems(ki, monitored, "Kubernetes", "", false, nil)
		require.Empty(t, promScrape)
		return plaintext
	}

	require.Empty(t, scan())
	promAPI.AssertNumberOfCalls(t, "Query", 0)

	conf.KialiInternal.Troubleshooting.GraphTraffic.Enabled = true
	// Request metrics without connection_security_policy leave IsMTLS unset → unknown, not plaintext.
	plaintext := scan()
	require.Empty(t, plaintext)
	queryCount := len(promAPI.Calls)
	require.Positive(t, queryCount)
	for _, query := range promAPI.Calls {
		assert.NotContains(t, query.Arguments.String(1), "istio_request_duration_milliseconds_bucket")
	}
	scan()
	promAPI.AssertNumberOfCalls(t, "Query", queryCount)

	conf.KialiInternal.Troubleshooting.GraphTraffic.LatencyThresholdMs = 1000
	scan()
	withLatency := len(promAPI.Calls) - queryCount
	histogramQueries := 0
	for _, query := range promAPI.Calls[queryCount:] {
		if strings.Contains(query.Arguments.String(1), "istio_request_duration_milliseconds_bucket") {
			histogramQueries++
		}
	}
	require.Equal(t, 2, histogramQueries)
	require.Equal(t, queryCount+histogramQueries, withLatency)

	conf.KialiInternal.Troubleshooting.GraphTraffic.CacheTimeout = 0
	policyMetric["connection_security_policy"] = "none"
	plaintext = scan()
	require.Len(t, plaintext, 1)
	require.Equal(t, RuleSecurityPlaintextEdge, plaintext[0].RuleID)
	assert.Contains(t, plaintext[0].Target, "productpage")
	assert.Contains(t, plaintext[0].Target, "reviews")
	promAPI.AssertNumberOfCalls(t, "Query", queryCount+2*withLatency)

	// A regular graph request reports the same measured plaintext on the productpage → reviews edge.
	graphReq := httptest.NewRequest(http.MethodGet, "/api/namespaces/graph?namespaces=bookinfo&graphType=versionedApp&appenders=securityPolicy", nil).WithContext(ki.Request.Context())
	graphOpts := graph.NewOptions(graphReq, businessLayer, conf)
	code, payload, _ := graphAPI.GraphNamespaces(graphReq.Context(), businessLayer, prom, graphOpts)
	require.Equal(t, http.StatusOK, code)
	edges := payload.(graphCommon.Config).Elements.Edges
	require.Len(t, edges, 1)
	assert.Equal(t, "0", edges[0].Data.IsMTLS)

	for _, label := range []model.LabelName{"source_principal", "destination_principal"} {
		delete(policyMetric, label)
		require.Empty(t, scan(), "a policy sample missing %s must be skipped", label)
		policyMetric[label] = "unknown"
	}
}

func TestTrafficGraphProblems_RecoversFromNewOptionsPanic(t *testing.T) {
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	conf.ExternalServices.Prometheus.Enabled = true
	config.Set(conf)

	k8s := kubetest.NewFakeK8sClient(kubetest.FakeNamespace("bookinfo"))
	businessLayer := business.NewLayerBuilder(t, conf).WithClient(k8s).Build()

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	authInfo := map[string]*api.AuthInfo{conf.KubernetesConfig.ClusterName: {Token: k8s.GetToken()}}
	req = req.WithContext(authentication.SetAuthInfoContext(req.Context(), authInfo))

	ki := &mcputil.KialiInterface{
		BusinessLayer: businessLayer,
		Conf:          conf,
		Request:       req,
	}

	var traffic, plaintext, promScrape []Problem
	assert.NotPanics(t, func() {
		traffic, plaintext, promScrape = trafficGraphProblems(
			ki,
			[]get_mesh_status.MeshSummaryMonitoredNamespace{{Cluster: "Kubernetes", Name: "missing-namespace"}},
			"Kubernetes",
			"",
			false,
			nil,
		)
	})
	assert.Empty(t, traffic)
	assert.Empty(t, plaintext)
	assert.Empty(t, promScrape)
}

func TestMultiClusterIDs_IncludeClusterName(t *testing.T) {
	edges := []trafficEdgeInput{
		{
			Health:          "Failure",
			MTLS:            boolPtr(false),
			Protocol:        "http",
			Source:          "productpage (v1)",
			SourceNamespace: "bookinfo",
			Target:          "reviews (v2)",
			TargetNamespace: "bookinfo",
		},
	}
	traffic, plaintext, prom := problemsFromTrafficEdges("mesh", "west", true, 1000, edges, map[string]string{"health": "timeout"})
	require.Len(t, traffic, 1)
	assert.Equal(t, "traffic-edge-west-bookinfo-productpage-v1-reviews-v2", traffic[0].ID)
	require.Len(t, plaintext, 1)
	assert.Equal(t, "sec-plaintext-west-bookinfo-productpage-v1-reviews-v2", plaintext[0].ID)
	require.Len(t, prom, 1)
	assert.Equal(t, "obs-west-prometheus-health", prom[0].ID)

	ambient := problemsFromAmbientAnalysis("west", true, analyze_ambient_policies.PolicyAnalysisResponse{
		Namespaces: []analyze_ambient_policies.NamespaceAnalysis{{
			NamespaceStatus: analyze_ambient_policies.NamespaceAmbientStatus{
				Cluster:   "west",
				IsAmbient: true,
				Name:      "bookinfo",
			},
			Policies: []analyze_ambient_policies.AnalyzedPolicy{{
				ConfigType:    "AuthorizationPolicy",
				Name:          "allow-get",
				NeedsWaypoint: true,
			}},
		}},
	})
	require.Len(t, ambient, 1)
	assert.Equal(t, "sec-ambient-west-bookinfo-authorizationpolicy-allow-get", ambient[0].ID)
}

func TestInspectNamespaceWorkloads_ProxyVersionSkewPerPod(t *testing.T) {
	pod := func(name string, pv *models.ProxyVersionComparison) *models.Pod {
		return &models.Pod{
			IstioContainers: []*models.ContainerInfo{{Name: "istio-proxy", Image: "proxyv2@sha256:abc", IsProxy: true, IsReady: true}},
			Name:            name,
			ProxyStatus:     &models.ProxyStatus{CDS: "Synced", EDS: "Synced", LDS: "Synced", RDS: "Synced"},
			ProxyVersion:    pv,
			Status:          "Running",
		}
	}
	workload := func(pods ...*models.Pod) *models.Workload {
		return &models.Workload{
			Pods: models.Pods(pods),
			WorkloadListItem: models.WorkloadListItem{
				IstioSidecar: true,
				Name:         "reviews-v1",
				Namespace:    "bookinfo",
				WorkloadGVK:  schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"},
			},
		}
	}

	t.Run("mixed proxy versions within a workload name only the skewed pods", func(t *testing.T) {
		wl := workload(
			pod("reviews-v1-a", &models.ProxyVersionComparison{State: models.ProxyVersionSkew, ProxyVersion: "1.27.3", ControlPlaneVersion: "1.28.0", ControlPlaneRevision: "default"}),
			pod("reviews-v1-b", &models.ProxyVersionComparison{State: models.ProxyVersionMatch, ProxyVersion: "1.28.0", ControlPlaneVersion: "1.28.0", ControlPlaneRevision: "default"}),
			pod("reviews-v1-c", &models.ProxyVersionComparison{State: models.ProxyVersionSkew, ProxyVersion: "1.26.5", ControlPlaneVersion: "1.28.0", ControlPlaneRevision: "default"}),
		)
		problems := inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{wl})
		require.Len(t, problems, 1)
		assert.Equal(t, RuleMeshProxyVersion, problems[0].RuleID)
		assert.Contains(t, problems[0].Problem, "2 of 3 pods")
		assert.Contains(t, problems[0].Problem, "reviews-v1-a: proxy 1.27.3")
		assert.Contains(t, problems[0].Problem, "reviews-v1-c: proxy 1.26.5")
		assert.NotContains(t, problems[0].Problem, "reviews-v1-b")
	})

	t.Run("denominator counts only pods with comparable versions", func(t *testing.T) {
		pods := models.Pods{
			pod("reviews-v1-skewed", &models.ProxyVersionComparison{State: models.ProxyVersionSkew, ProxyVersion: "1.27.3", ControlPlaneVersion: "1.28.0"}),
			pod("reviews-v1-unknown", models.UnknownProxyVersion(models.ProxyVersionReasonControlPlaneVersionMissing)),
			{Name: "reviews-v1-without-proxy", Status: "Running"},
		}
		problem, ok := proxyVersionSkewProblem("east", "bookinfo", "reviews-v1", "Deployment", "Deployment: bookinfo/reviews-v1", nil, pods)
		require.True(t, ok)
		assert.Contains(t, problem.Problem, "1 of 1 pods with comparable versions")
		assert.Contains(t, problem.Problem, "reviews-v1-skewed: proxy 1.27.3")
	})

	t.Run("pods matching their own canary revision are not reported", func(t *testing.T) {
		wl := workload(
			pod("reviews-v1-a", &models.ProxyVersionComparison{State: models.ProxyVersionMatch, ProxyVersion: "1.27.3", ControlPlaneVersion: "1.27.3", ControlPlaneRevision: "canary"}),
			pod("reviews-v1-b", &models.ProxyVersionComparison{State: models.ProxyVersionMatch, ProxyVersion: "1.28.0", ControlPlaneVersion: "1.28.0", ControlPlaneRevision: "default"}),
		)
		assert.Empty(t, inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{wl}))
	})

	t.Run("missing status with the Istio API disabled is not reported", func(t *testing.T) {
		wl := workload(pod("reviews-v1-a", models.UnknownProxyVersion(models.ProxyVersionReasonIstioAPIDisabled)))
		wl.Pods[0].ProxyStatus = nil
		assert.Empty(t, inspectNamespaceWorkloads("east", "bookinfo", models.Workloads{wl}))
	})
}
