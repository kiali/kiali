package troubleshooting

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kiali/kiali/ai/mcp/analyze_ambient_policies"
	"github.com/kiali/kiali/ai/mcp/get_mesh_status"
	"github.com/kiali/kiali/ai/mcp/get_mesh_traffic_graph"
	"github.com/kiali/kiali/ai/mcp/list_or_get_resources"
	"github.com/kiali/kiali/ai/mcp/manage_istio_config"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/graph"
	graphApi "github.com/kiali/kiali/graph/api"
	graphCommon "github.com/kiali/kiali/graph/config/common"
	"github.com/kiali/kiali/graph/telemetry/istio/appender"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util"
)

// Namespace workers do not hold a lookup slot while coordinating their resource checks.
const troubleshootingNamespaceParallelism = 8

// troubleshootingLookupParallelism bounds concurrent lookups sharing a scan's semaphore.
const troubleshootingLookupParallelism = 8

func acquireTroubleshootingLookup(ctx context.Context, sem chan struct{}) bool {
	if sem == nil {
		return ctx.Err() == nil
	}
	select {
	case <-ctx.Done():
		return false
	case sem <- struct{}{}:
		// Cancellation and a free slot can both be ready.
		if ctx.Err() != nil {
			releaseTroubleshootingLookup(sem)
			return false
		}
		return true
	}
}

func releaseTroubleshootingLookup(sem chan struct{}) {
	if sem != nil {
		<-sem
	}
}

// namespaceFindings keeps the generic namespace problem only when no critical
// cause was found. Warnings are always appended.
func namespaceFindings(namespaceProblem Problem, critical, warnings []Problem) []Problem {
	problems := make([]Problem, 0, 1+len(critical)+len(warnings))
	if len(critical) == 0 {
		problems = append(problems, namespaceProblem)
	}
	problems = append(problems, critical...)
	problems = append(problems, warnings...)
	return problems
}

// partitionFindingsBySeverity splits deep-scan findings so warning-only causes
// do not suppress the namespace-level aggregate (see namespaceFindings).
func partitionFindingsBySeverity(findings []Problem) (critical, warnings []Problem) {
	for _, p := range findings {
		if p.Severity == SeverityCritical {
			critical = append(critical, p)
			continue
		}
		warnings = append(warnings, p)
	}
	return critical, warnings
}

// unhealthyNamespace is one data-plane namespace whose services, workloads, apps, and Argo apps are listed together.
type unhealthyNamespace struct {
	Cluster          string
	InjectionEnabled bool
	IsAmbient        bool
	Name             string
}

type namespaceMetadata struct {
	InjectionEnabled bool
	MTLS             string
}

type trafficEdgeInput struct {
	Health          string
	MTLS            *bool // nil = no security-policy telemetry (unknown); false = known non-100% mTLS
	Protocol        string
	ResponseTimeMs  int
	Source          string
	SourceCluster   string
	SourceNamespace string
	Target          string
	TargetCluster   string
	TargetNamespace string
}

// mtlsFromGraphPercent maps graph edge isMTLS percentages to a tri-state pointer.
// Empty/omitted means SecurityPolicyAppender had no connection_security_policy data.
func mtlsFromGraphPercent(isMTLS string) *bool {
	if strings.TrimSpace(isMTLS) == "" {
		return nil
	}
	v := isMTLS == "100"
	return &v
}

// analyzeMonitoredNamespaces lists unhealthy or misconfigured resources for each namespace in parallel.
// Results stay in the same order as namespaces. Resource types inside a namespace are also fetched together.
func analyzeMonitoredNamespaces(ki *mcputil.KialiInterface, namespaces []unhealthyNamespace, sem chan struct{}) [][]Problem {
	results := make([][]Problem, len(namespaces))
	if ki == nil || ki.Request == nil || ki.BusinessLayer == nil || len(namespaces) == 0 {
		return results
	}
	if sem == nil {
		sem = make(chan struct{}, troubleshootingLookupParallelism)
	}
	ctx := ki.Request.Context()
	if ctx.Err() != nil {
		return results
	}
	type namespaceJob struct {
		argoLister func() list_or_get_resources.ArgoCDApplicationLister
		index      int
	}
	jobs := make(chan namespaceJob)
	var workers sync.WaitGroup
	for range min(len(namespaces), troubleshootingNamespaceParallelism) {
		workers.Go(func() {
			for job := range jobs {
				if ctx.Err() != nil {
					return
				}
				results[job.index] = analyzeNamespaceResources(ki, namespaces[job.index], sem, job.argoLister)
			}
		})
	}

	argoListers := make(map[string]func() list_or_get_resources.ArgoCDApplicationLister)
schedule:
	for i, ns := range namespaces {
		if ctx.Err() != nil {
			break
		}
		cluster := ns.Cluster
		if cluster == "" {
			cluster = ki.Conf.KubernetesConfig.ClusterName
		}
		argoLister := argoListers[cluster]
		if argoLister == nil {
			argoLister = sync.OnceValue(func() list_or_get_resources.ArgoCDApplicationLister {
				if ki.ClientFactory == nil || !acquireTroubleshootingLookup(ctx, sem) {
					return nil
				}
				defer releaseTroubleshootingLookup(sem)
				return list_or_get_resources.NewArgoCDApplicationLister(ctx, ki.ClientFactory, cluster)
			})
			argoListers[cluster] = argoLister
		}

		select {
		case <-ctx.Done():
			break schedule
		case jobs <- namespaceJob{argoLister: argoLister, index: i}:
		}
	}
	close(jobs)
	workers.Wait()
	return results
}

func fetchNamespaceMetadata(ki *mcputil.KialiInterface, cluster, namespace string) map[string]namespaceMetadata {
	out := make(map[string]namespaceMetadata)
	if ki == nil || ki.BusinessLayer == nil || ki.Request == nil {
		return out
	}
	ctx := ki.Request.Context()
	allNamespaces, err := ki.BusinessLayer.Namespace.GetNamespaces(ctx)
	if err != nil {
		return out
	}

	var filtered []models.Namespace
	for _, ns := range allNamespaces {
		if cluster != "" && ns.Cluster != cluster {
			continue
		}
		if namespace != "" && ns.Name != namespace {
			continue
		}
		filtered = append(filtered, ns)
		out[ns.Name] = namespaceMetadata{
			InjectionEnabled: istioInjectionEnabled(ns.Labels),
		}
	}
	if len(filtered) == 0 {
		return out
	}

	tlsStatuses, err := ki.BusinessLayer.TLS.ClusterWideNSmTLSStatus(ctx, filtered, cluster)
	if err != nil {
		return out
	}
	for _, status := range tlsStatuses {
		meta := out[status.Namespace]
		if status.Status != "" && status.Status != "UNSET" {
			meta.MTLS = status.Status
		}
		out[status.Namespace] = meta
	}
	return out
}

func istioInjectionEnabled(labels map[string]string) bool {
	if labels == nil {
		return false
	}
	if val, ok := labels["istio-injection"]; ok {
		return strings.EqualFold(val, "enabled")
	}
	_, ok := labels["istio.io/rev"]
	return ok
}

func namespaceMTLSProblems(
	monitored []get_mesh_status.MeshSummaryMonitoredNamespace,
	nsMeta map[string]namespaceMetadata,
	cluster, namespace string,
) []Problem {
	var problems []Problem
	for _, ns := range monitored {
		if cluster != "" && ns.Cluster != "" && ns.Cluster != cluster {
			continue
		}
		if namespace != "" && ns.Name != namespace {
			continue
		}
		meta, ok := nsMeta[ns.Name]
		if !ok {
			continue
		}
		mtls := strings.ToUpper(strings.TrimSpace(meta.MTLS))
		if mtls != "PARTIALLY" && mtls != "DISABLED" {
			continue
		}
		nsCluster := ns.Cluster
		if nsCluster == "" {
			nsCluster = cluster
		}
		p := newProblemWithSeverity(
			securityNamespaceMTLSID(nsCluster, ns.Name),
			CategorySecurity,
			RuleSecurityNamespaceMTLS,
			fmt.Sprintf("Namespace mTLS is %s", meta.MTLS),
			"Namespace: "+ns.Name,
			fmt.Sprintf("mTLS status is %s", meta.MTLS),
			fmt.Sprintf("Namespace %q has %s mTLS status. Mixed PeerAuthentication / DestinationRule TLS settings may cause mTLS lockouts or allow plaintext traffic.", ns.Name, meta.MTLS),
			SeverityWarning,
		)
		p.Cluster = nsCluster
		p.Namespace = ns.Name
		p.Resource = &ResourceRef{
			Kind:      "Namespace",
			Name:      ns.Name,
			Namespace: ns.Name,
			Type:      ResourceTypeNamespace,
		}
		p.SuggestedPrompt = fmt.Sprintf(
			"Analyze why namespace %q has mTLS status %q. Use manage_istio_config_read (action=\"list\", namespace=%q) to inspect PeerAuthentication and DestinationRule objects for mTLS conflicts or lockouts.",
			ns.Name, meta.MTLS, ns.Name,
		)
		problems = append(problems, p)
	}
	return problems
}

// istioProblems lists Istio objects that fail validation, were not validated, or are valid but still have checks.
// It queries IstioConfigList and Validations once per scan instead of fetching per-object details.
func istioProblems(ki *mcputil.KialiInterface, cluster, namespace string, multiCluster bool) []Problem {
	if ki == nil || ki.BusinessLayer == nil || ki.Request == nil {
		return nil
	}
	ctx := ki.Request.Context()
	if cluster == "" && ki.Conf != nil {
		cluster = ki.Conf.KubernetesConfig.ClusterName
	}

	var saClient kubernetes.ClientInterface
	if ki.ClientFactory != nil {
		if cluster == "" {
			saClient = ki.ClientFactory.GetSAHomeClusterClient()
		} else {
			saClient = ki.ClientFactory.GetSAClient(cluster)
		}
	}
	isGatewayAPI := saClient != nil && saClient.IsGatewayAPI()
	isInferenceAPI := saClient != nil && saClient.IsInferenceAPI()

	criteria := manage_istio_config.DefaultIstioConfigCriteria(isGatewayAPI, isInferenceAPI)

	var istioConfig *models.IstioConfigList
	var err error
	if namespace == "" {
		istioConfig, err = ki.BusinessLayer.IstioConfig.GetIstioConfigList(ctx, cluster, criteria)
	} else {
		istioConfig, err = ki.BusinessLayer.IstioConfig.GetIstioConfigListForNamespace(ctx, cluster, namespace, criteria)
	}
	if err != nil {
		log.Debugf("troubleshooting: failed to list Istio config (cluster=%q, namespace=%q): %v", cluster, namespace, err)
		return nil
	}
	ki.BusinessLayer.IstioConfig.FilterByUserListRBAC(ctx, cluster, istioConfig)

	var validations models.IstioValidations
	if namespace == "" {
		validations, err = ki.BusinessLayer.Validations.GetValidations(ctx, cluster)
	} else {
		validations, err = ki.BusinessLayer.Validations.GetValidationsForNamespace(ctx, cluster, namespace)
	}
	if err != nil {
		log.Debugf("troubleshooting: failed to get Istio validations (cluster=%q, namespace=%q): %v", cluster, namespace, err)
		validations = models.IstioValidations{}
	}

	targets := collectIstioTargets(istioConfig)
	problems := istioProblemsFromTargets(cluster, multiCluster, targets, validations)
	return problems
}

type istioObjectTarget struct {
	Group     string
	Kind      string
	Name      string
	Namespace string
	Version   string
}

func collectIstioTargets(cfg *models.IstioConfigList) []istioObjectTarget {
	if cfg == nil {
		return nil
	}
	var targets []istioObjectTarget
	addRuntime := func(obj runtime.Object, fallbackGVK schema.GroupVersionKind) {
		if obj == nil {
			return
		}
		typeAcc, _ := meta.TypeAccessor(obj)
		objAcc, _ := meta.Accessor(obj)
		if objAcc == nil {
			return
		}
		name := objAcc.GetName()
		ns := objAcc.GetNamespace()
		if name == "" {
			return
		}
		gvk := fallbackGVK
		if typeAcc != nil && typeAcc.GetAPIVersion() != "" && typeAcc.GetKind() != "" {
			if gv, err := schema.ParseGroupVersion(typeAcc.GetAPIVersion()); err == nil {
				gvk = schema.GroupVersionKind{Group: gv.Group, Version: gv.Version, Kind: typeAcc.GetKind()}
			}
		}
		targets = append(targets, istioObjectTarget{
			Group:     gvk.Group,
			Kind:      gvk.Kind,
			Name:      name,
			Namespace: ns,
			Version:   gvk.Version,
		})
	}

	for _, o := range cfg.VirtualServices {
		addRuntime(o, kubernetes.VirtualServices)
	}
	for _, o := range cfg.DestinationRules {
		addRuntime(o, kubernetes.DestinationRules)
	}
	for _, o := range cfg.Gateways {
		addRuntime(o, kubernetes.Gateways)
	}
	for _, o := range cfg.ServiceEntries {
		addRuntime(o, kubernetes.ServiceEntries)
	}
	for _, o := range cfg.Sidecars {
		addRuntime(o, kubernetes.Sidecars)
	}
	for _, o := range cfg.EnvoyFilters {
		addRuntime(o, kubernetes.EnvoyFilters)
	}
	for _, o := range cfg.WorkloadEntries {
		addRuntime(o, kubernetes.WorkloadEntries)
	}
	for _, o := range cfg.WorkloadGroups {
		addRuntime(o, kubernetes.WorkloadGroups)
	}
	for _, o := range cfg.TrafficExtensions {
		addRuntime(o, kubernetes.TrafficExtensions)
	}
	for _, o := range cfg.WasmPlugins {
		addRuntime(o, kubernetes.WasmPlugins)
	}
	for _, o := range cfg.Telemetries {
		addRuntime(o, kubernetes.Telemetries)
	}
	for _, o := range cfg.AuthorizationPolicies {
		addRuntime(o, kubernetes.AuthorizationPolicies)
	}
	for _, o := range cfg.PeerAuthentications {
		addRuntime(o, kubernetes.PeerAuthentications)
	}
	for _, o := range cfg.RequestAuthentications {
		addRuntime(o, kubernetes.RequestAuthentications)
	}
	for _, o := range cfg.K8sGateways {
		addRuntime(o, kubernetes.K8sGateways)
	}
	for _, o := range cfg.K8sHTTPRoutes {
		addRuntime(o, kubernetes.K8sHTTPRoutes)
	}
	for _, o := range cfg.K8sGRPCRoutes {
		addRuntime(o, kubernetes.K8sGRPCRoutes)
	}
	for _, o := range cfg.K8sTCPRoutes {
		addRuntime(o, kubernetes.K8sTCPRoutes)
	}
	for _, o := range cfg.K8sTLSRoutes {
		addRuntime(o, kubernetes.K8sTLSRoutes)
	}
	for _, o := range cfg.K8sUDPRoutes {
		addRuntime(o, kubernetes.K8sUDPRoutes)
	}
	for _, o := range cfg.K8sReferenceGrants {
		addRuntime(o, kubernetes.K8sReferenceGrants)
	}
	for _, o := range cfg.K8sInferencePools {
		addRuntime(o, kubernetes.K8sInferencePools)
	}

	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Namespace != targets[j].Namespace {
			return targets[i].Namespace < targets[j].Namespace
		}
		if targets[i].Kind != targets[j].Kind {
			return targets[i].Kind < targets[j].Kind
		}
		if targets[i].Group != targets[j].Group {
			return targets[i].Group < targets[j].Group
		}
		return targets[i].Name < targets[j].Name
	})
	return targets
}

func istioProblemsFromTargets(cluster string, multiCluster bool, targets []istioObjectTarget, validations models.IstioValidations) []Problem {
	var critical []Problem
	var warnings []Problem
	clusterID := idCluster(multiCluster, cluster)

	for _, target := range targets {
		key := models.IstioValidationKey{
			ObjectGVK: schema.GroupVersionKind{Group: target.Group, Version: target.Version, Kind: target.Kind},
			Name:      target.Name,
			Namespace: target.Namespace,
			Cluster:   cluster,
		}
		validation, ok := validations[key]
		objRef := &IstioObjectRef{
			Group:     target.Group,
			Kind:      target.Kind,
			Name:      target.Name,
			Namespace: target.Namespace,
			Version:   target.Version,
		}
		resRef := &ResourceRef{
			Group:     target.Group,
			Kind:      target.Kind,
			Name:      target.Name,
			Namespace: target.Namespace,
			Type:      ResourceTypeIstio,
			Version:   target.Version,
		}

		if !ok || validation == nil {
			p := istioNotValidatedProblem(cluster, target.Namespace, target.Kind, target.Name, istioObjectID(clusterID, target.Namespace, target.Group, target.Kind, target.Name))
			p.IstioObject = objRef
			p.Resource = resRef
			attachIstioAnalyzeAction(&p)
			warnings = append(warnings, p)
			continue
		}

		checks := validationChecks(target.Namespace, target.Kind, target.Name, validation)
		if validation.Valid {
			if len(checks) == 0 {
				continue
			}
			p := validIstioObjectProblem(cluster, clusterID, target.Namespace, target.Group, target.Kind, target.Name, checks)
			p.IstioObject = objRef
			p.Resource = resRef
			attachIstioAnalyzeAction(&p)
			warnings = append(warnings, p)
			continue
		}

		// The validation marks the object invalid, so the problem is critical even when every check is a warning.
		p := istioObjectProblem(cluster, clusterID, target.Namespace, target.Group, target.Kind, target.Name, checks)
		p.IstioObject = objRef
		p.Resource = resRef
		attachIstioAnalyzeAction(&p)
		critical = append(critical, p)
	}

	return append(critical, warnings...)
}

func analyzeNamespaceResources(
	ki *mcputil.KialiInterface,
	ns unhealthyNamespace,
	sem chan struct{},
	argoLister func() list_or_get_resources.ArgoCDApplicationLister,
) []Problem {
	ctx := ki.Request.Context()
	if ns.Name == "" || !acquireTroubleshootingLookup(ctx, sem) {
		return nil
	}
	queryTime := util.Clock.Now()
	rateInterval := resolveNamespaceRateInterval(ctx, ki.BusinessLayer, ns.Cluster, ns.Name, queryTime)
	releaseTroubleshootingLookup(sem)
	if ctx.Err() != nil {
		return nil
	}

	var (
		appList                models.AppList
		argoApps               list_or_get_resources.ArgoCDAppListResponse
		svcList                *models.ServiceList
		wlList                 models.WorkloadList
		workloadDetailProblems []Problem
	)

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		if !acquireTroubleshootingLookup(ctx, sem) {
			return
		}
		defer releaseTroubleshootingLookup(sem)
		res, err := ki.BusinessLayer.Svc.GetServiceList(ctx, business.ServiceCriteria{
			Cluster:                ns.Cluster,
			IncludeHealth:          true,
			IncludeIstioResources:  true,
			IncludeOnlyDefinitions: true,
			Namespace:              ns.Name,
			QueryTime:              queryTime,
			RateInterval:           rateInterval,
		})
		if err != nil {
			log.Debugf("troubleshooting: GetServiceList %s/%s failed: %v", ns.Cluster, ns.Name, err)
			return
		}
		svcList = res
	}()
	go func() {
		defer wg.Done()
		if !acquireTroubleshootingLookup(ctx, sem) {
			return
		}
		defer releaseTroubleshootingLookup(sem)
		res, workloads, err := ki.BusinessLayer.Workload.GetWorkloadListWithDetails(ctx, business.WorkloadCriteria{
			Cluster:               ns.Cluster,
			IncludeHealth:         true,
			IncludeIstioResources: true,
			Namespace:             ns.Name,
			QueryTime:             queryTime,
			RateInterval:          rateInterval,
		})
		if err != nil {
			log.Debugf("troubleshooting: GetWorkloadList %s/%s failed: %v", ns.Cluster, ns.Name, err)
			return
		}
		wlList = res
		workloadDetailProblems = inspectNamespaceWorkloads(ns.Cluster, ns.Name, workloads)
	}()
	go func() {
		defer wg.Done()
		if !acquireTroubleshootingLookup(ctx, sem) {
			return
		}
		defer releaseTroubleshootingLookup(sem)
		res, err := ki.BusinessLayer.App.GetAppList(ctx, business.AppCriteria{
			Cluster:               ns.Cluster,
			IncludeHealth:         true,
			IncludeIstioResources: true,
			Namespace:             ns.Name,
			QueryTime:             queryTime,
			RateInterval:          rateInterval,
		})
		if err != nil {
			log.Debugf("troubleshooting: GetAppList %s/%s failed: %v", ns.Cluster, ns.Name, err)
			return
		}
		appList = res
	}()
	go func() {
		defer wg.Done()
		listApps := argoLister()
		if listApps == nil || !acquireTroubleshootingLookup(ctx, sem) {
			return
		}
		defer releaseTroubleshootingLookup(sem)
		argoApps = listApps(ns.Name)
	}()
	wg.Wait()
	if ctx.Err() != nil {
		return nil
	}

	var svcResult any
	if svcList != nil {
		svcResult = list_or_get_resources.TransformServiceList(&models.ClusterServices{
			Cluster:     ns.Cluster,
			Services:    svcList.Services,
			Validations: svcList.Validations,
		})
	}
	wlResult := list_or_get_resources.TransformWorkloadList(&models.ClusterWorkloads{
		Cluster:     ns.Cluster,
		Validations: wlList.Validations,
		Workloads:   wlList.Workloads,
	})
	appResult := list_or_get_resources.TransformAppList(&models.ClusterApps{
		Apps:    appList.Apps,
		Cluster: ns.Cluster,
	})

	svcProblems := problemsFromResourceListWithContext(ns.Cluster, ns.Name, "service", svcResult, ns.InjectionEnabled, ns.IsAmbient)
	wlProblems := problemsFromResourceListWithContext(ns.Cluster, ns.Name, "workload", wlResult, ns.InjectionEnabled, ns.IsAmbient)
	appProblems := problemsFromResourceListWithContext(ns.Cluster, ns.Name, "app", appResult, ns.InjectionEnabled, ns.IsAmbient)
	argoProblems := problemsFromResourceList(ns.Cluster, ns.Name, ResourceTypeArgoApp, argoApps)

	// Deep-inspect unhealthy services for 0 active endpoints.
	serviceDetailProblems := inspectNamespaceServices(ki, ns.Cluster, ns.Name, rateInterval, queryTime, svcResult, sem)

	// Avoid duplicating App and Workload problems when an unhealthy workload already explains the App's status.
	if len(appProblems) > 0 {
		coveredApps := appsCoveredByWorkloadIssues(ns.Name, wlResult, wlProblems, workloadDetailProblems)
		appProblems = filterRedundantAppProblems(ns.Name, appProblems, coveredApps)
	}

	var problems []Problem
	problems = append(problems, svcProblems...)
	problems = append(problems, wlProblems...)
	problems = append(problems, appProblems...)
	problems = append(problems, argoProblems...)
	problems = append(problems, serviceDetailProblems...)
	problems = append(problems, workloadDetailProblems...)

	sortProblemsBySeverity(problems)
	return problems
}

func resolveNamespaceRateInterval(ctx context.Context, businessLayer *business.Layer, cluster, namespace string, queryTime time.Time) string {
	nsInfo, err := businessLayer.Namespace.GetClusterNamespace(ctx, namespace, cluster)
	if err != nil {
		return list_or_get_resources.DefaultRateInterval
	}
	interval, err := util.AdjustRateInterval(nsInfo.CreationTimestamp, queryTime, list_or_get_resources.DefaultRateInterval)
	if err != nil {
		return list_or_get_resources.DefaultRateInterval
	}
	return interval
}

func sortProblemsBySeverity(problems []Problem) {
	sort.SliceStable(problems, func(i, j int) bool {
		return (problems[i].Severity == SeverityCritical) && (problems[j].Severity != SeverityCritical)
	})
}

type namedHealth struct {
	appLabel      string
	configuration string
	details       string
	health        string
	istio         *list_or_get_resources.ResourceListIstioFlags
	kind          string
	name          string
	syncStatus    string
}

func problemsFromResourceList(cluster, namespace, resourceType string, result any) []Problem {
	return problemsFromResourceListWithContext(cluster, namespace, resourceType, result, false, false)
}

func problemsFromResourceListWithContext(
	cluster, namespace, resourceType string,
	result any,
	nsInjectionEnabled, nsIsAmbient bool,
) []Problem {
	var found []namedHealth
	switch typed := result.(type) {
	case map[string][]list_or_get_resources.ResourceListItem:
		for _, items := range typed {
			for _, item := range items {
				found = append(found, namedHealth{
					appLabel:      extractAppFromLabelsString(item.Labels),
					configuration: item.Configuration,
					details:       item.Details,
					health:        item.Health,
					istio:         item.Istio,
					kind:          item.Type,
					name:          item.Name,
				})
			}
		}
	case list_or_get_resources.AppListResponse:
		for _, app := range typed.Applications {
			found = append(found, namedHealth{health: app.Health, name: app.Name})
		}
	case list_or_get_resources.ArgoCDAppListResponse:
		for _, app := range typed.Applications {
			found = append(found, namedHealth{
				health:     app.Health,
				name:       app.Name,
				syncStatus: app.SyncStatus,
			})
		}
	default:
		return nil
	}
	sort.Slice(found, func(i, j int) bool { return found[i].name < found[j].name })

	var problems []Problem
	for _, item := range found {
		if item.name == "" {
			continue
		}
		label := resourceLabel(resourceType, item.kind)
		target := fmt.Sprintf("%s: %s/%s", label, namespace, item.name)
		resKind := item.kind
		if resKind == "" {
			resKind = label
		}
		resRef := &ResourceRef{
			Kind:      resKind,
			Name:      item.name,
			Namespace: namespace,
			Type:      resourceType,
		}

		if !isHealthyStatus(item.health) {
			impact := formatResourceImpact(label, item.name, namespace, item.appLabel, item.details, item.istio)
			p := newProblemWithSeverity(
				dataPlaneResourceID(cluster, namespace, resourceType, item.name),
				CategoryDataPlane,
				RuleDataPlaneResourceUnhealthy,
				fmt.Sprintf("%s is %s", label, item.health),
				target,
				fmt.Sprintf("health is %s", item.health),
				impact,
				severityForHealth(item.health),
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = resRef
			attachResourceAnalyzeAction(&p, cluster, namespace, resourceType, item.name, item.health, item.details)
			problems = append(problems, p)
		} else if strings.EqualFold(item.configuration, "false") {
			issueText := "configuration validation failed"
			if item.details != "" {
				issueText = fmt.Sprintf("configuration validation failed (%s)", item.details)
			}
			impact := formatResourceImpact(label, item.name, namespace, item.appLabel, item.details, item.istio)
			p := newProblemWithSeverity(
				dataPlaneConfigID(cluster, namespace, resourceType, item.name),
				CategoryDataPlane,
				RuleDataPlaneConfigInvalid,
				fmt.Sprintf("%s configuration invalid", label),
				target,
				issueText,
				impact,
				SeverityWarning,
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = resRef
			attachResourceAnalyzeAction(&p, cluster, namespace, resourceType, item.name, "configuration invalid", item.details)
			problems = append(problems, p)
		} else if resourceType == "argoapp" && strings.EqualFold(item.syncStatus, "OutOfSync") {
			p := newProblemWithSeverity(
				dataPlaneResourceID(cluster, namespace, resourceType, item.name),
				CategoryDataPlane,
				RuleDataPlaneArgoOutOfSync,
				"ArgoCD Application is OutOfSync",
				target,
				"sync status is OutOfSync",
				fmt.Sprintf("ArgoCD Application %q in namespace %q is OutOfSync with its target Git revision.", item.name, namespace),
				SeverityWarning,
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = resRef
			attachResourceAnalyzeAction(&p, cluster, namespace, resourceType, item.name, "OutOfSync", "")
			problems = append(problems, p)
		}

		if resourceType == "workload" && isMissingExpectedSidecar(item.istio, nsInjectionEnabled, nsIsAmbient) {
			p := newProblemWithSeverity(
				meshSidecarInjectionID(cluster, namespace, item.name),
				CategoryDataPlane,
				RuleMeshMissingSidecar,
				"Missing Istio sidecar",
				target,
				"missing Istio sidecar in injection-enabled namespace",
				fmt.Sprintf("%s %q in namespace %q is running without an Istio sidecar proxy despite namespace injection being enabled. mTLS and mesh policies will not apply.", label, item.name, namespace),
				SeverityWarning,
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = resRef
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze why workload %q in namespace %q is missing an Istio sidecar proxy even though istio-injection is enabled. Use list_or_get_resources (resourceType=\"workload\", namespace=%q, resourceName=%q) to inspect pod labels, annotations, and init containers.",
				item.name, namespace, namespace, item.name,
			)
			problems = append(problems, p)
		}
	}
	return problems
}

func isMissingExpectedSidecar(istio *list_or_get_resources.ResourceListIstioFlags, nsInjectionEnabled, nsIsAmbient bool) bool {
	if !nsInjectionEnabled || nsIsAmbient || istio == nil {
		return false
	}
	if istio.IstioSidecar || istio.IsAmbient || istio.IsGateway || istio.IsWaypoint || istio.IsZtunnel {
		return false
	}
	if istio.IstioInjectionAnnotation != nil && !*istio.IstioInjectionAnnotation {
		return false
	}
	return true
}

func formatResourceImpact(label, name, namespace, appLabel, details string, istio *list_or_get_resources.ResourceListIstioFlags) string {
	base := fmt.Sprintf("%s %q in namespace %q is not healthy.", label, name, namespace)
	if appLabel != "" {
		base = fmt.Sprintf("%s %q (app %q) in namespace %q is not healthy.", label, name, appLabel, namespace)
	}
	var extra []string
	if mode := describeIstioFlags(istio); mode != "" {
		extra = append(extra, "mesh mode: "+mode)
	}
	if strings.TrimSpace(details) != "" {
		extra = append(extra, "details: "+details)
	}
	if len(extra) == 0 {
		return base
	}
	return fmt.Sprintf("%s (%s)", base, strings.Join(extra, "; "))
}

func extractAppFromLabelsString(labels string) string {
	if labels == "" || labels == "None" {
		return ""
	}
	for _, part := range strings.Split(labels, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(kv[1])
		if (key == "app" || key == "app.kubernetes.io/name") && val != "" {
			return val
		}
	}
	return ""
}

// appsCoveredByWorkloadIssues returns the set of application names in namespace that already have
// at least one workload or pod problem reported, so redundant App problems can be omitted.
func appsCoveredByWorkloadIssues(namespace string, workloadListResult any, workloadListProblems, workloadDetailProblems []Problem) map[string]bool {
	covered := make(map[string]bool)
	unhealthyWorkloads := make(map[string]bool)

	prefix := "/" + namespace + "/"
	for _, p := range append(append([]Problem(nil), workloadListProblems...), workloadDetailProblems...) {
		if i := strings.Index(p.Target, ": "+namespace+"/"); i >= 0 {
			wlName := strings.TrimSpace(p.Target[i+len(": "+namespace+"/"):])
			if wlName != "" {
				unhealthyWorkloads[wlName] = true
			}
		} else if i := strings.Index(p.Target, prefix); i >= 0 {
			wlName := strings.TrimSpace(p.Target[i+len(prefix):])
			if wlName != "" {
				unhealthyWorkloads[wlName] = true
			}
		}
	}

	if typed, ok := workloadListResult.(map[string][]list_or_get_resources.ResourceListItem); ok {
		for _, items := range typed {
			for _, item := range items {
				if item.Name == "" {
					continue
				}
				if !isHealthyStatus(item.Health) || strings.EqualFold(item.Configuration, "false") || unhealthyWorkloads[item.Name] {
					unhealthyWorkloads[item.Name] = true
					if app := extractAppFromLabelsString(item.Labels); app != "" {
						covered[app] = true
					}
				}
			}
		}
	}

	for wlName := range unhealthyWorkloads {
		covered[wlName] = true
	}
	return covered
}

func filterRedundantAppProblems(namespace string, appProblems []Problem, coveredApps map[string]bool) []Problem {
	if len(appProblems) == 0 || len(coveredApps) == 0 {
		return appProblems
	}
	prefix := "App: " + namespace + "/"
	out := make([]Problem, 0, len(appProblems))
	for _, p := range appProblems {
		appName := strings.TrimSpace(strings.TrimPrefix(p.Target, prefix))
		if appName != "" && isAppCovered(appName, coveredApps) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func isAppCovered(appName string, coveredApps map[string]bool) bool {
	if coveredApps[appName] {
		return true
	}
	for key := range coveredApps {
		if strings.HasPrefix(key, appName+"-") {
			return true
		}
	}
	return false
}

func describeIstioFlags(istio *list_or_get_resources.ResourceListIstioFlags) string {
	if istio == nil {
		return ""
	}
	switch {
	case istio.IsWaypoint:
		return "Waypoint"
	case istio.IsZtunnel:
		return "Ztunnel"
	case istio.IsGateway:
		return "Gateway"
	case istio.IsAmbient:
		return "Ambient"
	case istio.IstioSidecar:
		return "Sidecar"
	default:
		return "No sidecar"
	}
}

func attachResourceAnalyzeAction(p *Problem, cluster, namespace, resourceType, name, status, details string) {
	if p == nil {
		return
	}
	prompt := resourceAnalyzePrompt(cluster, namespace, resourceType, name, status, details)
	p.SuggestedPrompt = prompt
	if len(p.SuggestedActions) > 0 && p.SuggestedActions[0].Type == ActionTypeQuestion {
		p.SuggestedActions[0].Prompt = prompt
	}
}

func resourceAnalyzePrompt(cluster, namespace, resourceType, name, status, details string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Analyze %s %q in namespace %q", resourceType, name, namespace)
	if cluster != "" {
		fmt.Fprintf(&b, " (cluster %q)", cluster)
	}
	fmt.Fprintf(&b, " reporting %q.", status)
	if details != "" {
		fmt.Fprintf(&b, " Reported details: %s.", details)
	}
	switch resourceType {
	case "workload":
		fmt.Fprintf(&b, " Fetch workload details with list_or_get_resources (resourceType=\"workload\", namespace=%q, resourceName=%q), check error/warn logs with get_logs (namespace=%q, workload=%q, severity=\"ERROR,WARN\"), check CPU/memory usage against limits with get_pod_performance (namespace=%q, workloadName=%q), and inspect traffic metrics with get_metrics (resourceType=\"workload\", namespace=%q, resourceName=%q).",
			namespace, name, namespace, name, namespace, name, namespace, name)
	case "service":
		fmt.Fprintf(&b, " Fetch service details and endpoints with list_or_get_resources (resourceType=\"service\", namespace=%q, resourceName=%q), inspect request error rates and latency with get_metrics (resourceType=\"service\", namespace=%q, resourceName=%q), and check error traces with list_traces (namespace=%q, serviceName=%q, errorOnly=true).",
			namespace, name, namespace, name, namespace, name)
	case "app":
		fmt.Fprintf(&b, " Fetch application details with list_or_get_resources (resourceType=\"app\", namespace=%q, resourceName=%q), inspect traffic topology with get_mesh_traffic_graph (namespaces=%q), and check metrics with get_metrics (resourceType=\"app\", namespace=%q, resourceName=%q).",
			namespace, name, namespace, namespace, name)
	case "argoapp":
		fmt.Fprintf(&b, " Fetch ArgoCD Application details and sync status with list_or_get_resources (resourceType=\"argoapp\", namespace=%q, resourceName=%q).",
			namespace, name)
	}
	return b.String()
}

func inspectNamespaceServices(ki *mcputil.KialiInterface, cluster, namespace, rateInterval string, queryTime time.Time, listResult any, sem chan struct{}) []Problem {
	if ki == nil || ki.BusinessLayer == nil || ki.Request == nil || listResult == nil {
		return nil
	}
	typed, ok := listResult.(map[string][]list_or_get_resources.ResourceListItem)
	if !ok {
		return nil
	}
	var candidates []string
	for _, items := range typed {
		for _, item := range items {
			if item.Name == "" {
				continue
			}
			// Check service details when unhealthy or when configuration validation failed.
			if !isHealthyStatus(item.Health) || strings.EqualFold(item.Configuration, "false") {
				candidates = append(candidates, item.Name)
			}
		}
	}
	sort.Strings(candidates)
	if len(candidates) == 0 {
		return nil
	}

	ctx := ki.Request.Context()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var problems []Problem
	for _, svcName := range candidates {
		if !acquireTroubleshootingLookup(ctx, sem) {
			break
		}
		wg.Go(func() {
			defer releaseTroubleshootingLookup(sem)
			if ctx.Err() != nil {
				return
			}
			serviceDetails, err := ki.BusinessLayer.Svc.GetServiceDetails(ctx, cluster, namespace, svcName, rateInterval, queryTime)
			if err != nil {
				return
			}
			detail := list_or_get_resources.TransformServiceDetail(serviceDetails)
			found := inspectServiceDetail(cluster, namespace, detail)
			if len(found) > 0 {
				mu.Lock()
				problems = append(problems, found...)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	sort.Slice(problems, func(i, j int) bool { return problems[i].ID < problems[j].ID })
	return problems
}

func inspectServiceDetail(cluster, namespace string, detail list_or_get_resources.ServiceDetailResponse) []Problem {
	svcName := detail.Service.Name
	if svcName == "" {
		return nil
	}
	if len(detail.Endpoints) == 0 && !strings.EqualFold(detail.Service.Type, "ExternalName") && len(detail.Service.Selectors) > 0 {
		p := newProblemWithSeverity(
			k8sServiceEndpointsID(cluster, namespace, svcName),
			CategoryDataPlane,
			RuleK8sZeroEndpoints,
			"Service has 0 active endpoints",
			fmt.Sprintf("Service: %s/%s", namespace, svcName),
			"service has 0 active endpoints",
			fmt.Sprintf("Service %q in namespace %q has 0 ready endpoints matching selector %v. Traffic to this service will fail with HTTP 503 (NR/UH).", svcName, namespace, detail.Service.Selectors),
			SeverityCritical,
		)
		p.Cluster = cluster
		p.Namespace = namespace
		p.Resource = &ResourceRef{
			Kind:      "Service",
			Name:      svcName,
			Namespace: namespace,
			Type:      ResourceTypeService,
		}
		p.SuggestedPrompt = fmt.Sprintf(
			"Analyze why Service %q in namespace %q has 0 active endpoints for selector %v. Use list_or_get_resources (resourceType=\"workload\", namespace=%q) to check if matching workloads exist and why their pods are not ready.",
			svcName, namespace, detail.Service.Selectors, namespace,
		)
		return []Problem{p}
	}
	return nil
}

func inspectNamespaceWorkloads(cluster, namespace string, workloads models.Workloads) []Problem {
	var problems []Problem
	for _, workload := range workloads {
		if workload.Name == "" || len(workload.Pods) == 0 {
			continue
		}
		problems = append(problems, inspectWorkloadDetail(cluster, namespace, workload)...)
	}
	sort.Slice(problems, func(i, j int) bool { return problems[i].ID < problems[j].ID })
	return problems
}

func inspectWorkloadDetail(cluster, namespace string, workload *models.Workload) []Problem {
	detail := list_or_get_resources.TransformWorkloadDetail(workload, nil, nil)
	wlName := workload.Name
	label := resourceLabel("workload", detail.Workload.Kind)
	target := fmt.Sprintf("%s: %s/%s", label, namespace, wlName)
	wlKind := detail.Workload.Kind
	if wlKind == "" {
		wlKind = "Workload"
	}
	wlRes := &ResourceRef{
		Kind:      wlKind,
		Name:      wlName,
		Namespace: namespace,
		Type:      ResourceTypeWorkload,
	}
	var problems []Problem

	// The workload detail summarizes one proxy. A healthy replica can coexist with a stale one.
	var affectedPods []string
	for _, pod := range workload.Pods {
		if issues := unsyncedXDS(pod.ProxyStatus); len(issues) > 0 {
			affectedPods = append(affectedPods, fmt.Sprintf("%s (%s)", pod.Name, strings.Join(issues, ", ")))
		}
	}
	if len(affectedPods) > 0 {
		sort.Strings(affectedPods)
		summary := strings.Join(affectedPods, ", ")
		p := newProblemWithSeverity(
			meshSyncID(cluster, namespace, wlName),
			CategoryDataPlane,
			RuleMeshXDSSync,
			"Envoy xDS sync status is desynchronized",
			target,
			fmt.Sprintf("Envoy xDS is out of sync on %s", summary),
			"Affected proxies may use stale routing rules or endpoints until they synchronize with istiod.",
			SeverityCritical,
		)
		p.Cluster = cluster
		p.Namespace = namespace
		p.Resource = wlRes
		p.SuggestedPrompt = fmt.Sprintf(
			"Investigate xDS synchronization for %s in workload %q in namespace %q. Use list_or_get_resources (resourceType=\"workload\", namespace=%q, resourceName=%q) and get_logs to check proxy and istiod connectivity.",
			summary, wlName, namespace, namespace, wlName,
		)
		problems = append(problems, p)
	}

	// Istio proxy version skew, from the per-pod comparison shared with Workload Details.
	if p, ok := proxyVersionSkewProblem(cluster, namespace, wlName, label, target, wlRes, workload.Pods); ok {
		problems = append(problems, p)
	}

	// Pod Lifecycle & Sidecar Readiness Failures
	for _, pod := range detail.Pods {
		if pod.Name == "" {
			continue
		}
		podRes := &ResourceRef{
			Kind:      "Pod",
			Name:      pod.Name,
			Namespace: namespace,
			Type:      ResourceTypePod,
		}
		if title, issue, severity := podLifecycleIssue(pod, detail.Istio.IstioSidecar); issue != "" {
			p := newProblemWithSeverity(
				k8sPodLifecycleID(cluster, namespace, wlName, pod.Name),
				CategoryDataPlane,
				RuleK8sPodLifecycle,
				title,
				fmt.Sprintf("Pod: %s/%s", namespace, pod.Name),
				issue,
				fmt.Sprintf("Check container logs and resource limits for pod %q of workload %q in namespace %q.", pod.Name, wlName, namespace),
				severity,
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = podRes
			p.SuggestedPrompt = fmt.Sprintf(
				"Investigate %q for pod %q (workload %q in namespace %q). Use get_logs (namespace=%q, name=%q, severity=\"ERROR,WARN\") and get_pod_performance (namespace=%q, podName=%q) to check for crashes or OOMKilled containers.",
				issue, pod.Name, wlName, namespace, namespace, pod.Name, namespace, pod.Name,
			)
			problems = append(problems, p)
			continue
		}
		if detail.Istio.IstioSidecar && pod.IstioProxy != "" && !strings.EqualFold(pod.IstioProxy, "Ready") {
			p := newProblemWithSeverity(
				k8sPodLifecycleID(cluster, namespace, wlName, pod.Name),
				CategoryDataPlane,
				RuleK8sSidecarNotReady,
				"istio-proxy sidecar is not ready",
				fmt.Sprintf("Pod: %s/%s", namespace, pod.Name),
				fmt.Sprintf("istio-proxy sidecar is %s", pod.IstioProxy),
				fmt.Sprintf("Sidecar container istio-proxy in pod %q (workload %q, namespace %q) is not ready (%s). Check istio-proxy logs and memory limits.", pod.Name, wlName, namespace, pod.IstioProxy),
				SeverityCritical,
			)
			p.Cluster = cluster
			p.Namespace = namespace
			p.Resource = podRes
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze why the istio-proxy container in pod %q (workload %q, namespace %q) is not ready (%s). Use get_logs (namespace=%q, name=%q, container=\"istio-proxy\") and get_pod_performance (namespace=%q, podName=%q).",
				pod.Name, wlName, namespace, pod.IstioProxy, namespace, pod.Name, namespace, pod.Name,
			)
			problems = append(problems, p)
		}
	}

	return problems
}

func podLifecycleIssue(pod list_or_get_resources.PodInfo, hasSidecar bool) (title, issue, severity string) {
	var failures []string
	for _, c := range pod.ContainerFailures {
		// The sidecar readiness rule already diagnoses an unready Istio proxy.
		if hasSidecar && c.Name == models.IstioProxy {
			continue
		}
		failures = append(failures, fmt.Sprintf("%s: %s", c.Name, c.Reason))
	}
	if len(failures) > 0 {
		return "Pod container failure", strings.Join(failures, ", "), SeverityCritical
	}

	status := strings.TrimSpace(pod.Status)
	if status == "" || strings.EqualFold(status, "Running") || strings.EqualFold(status, "Succeeded") {
		return "", "", ""
	}
	severity = SeverityCritical
	if strings.EqualFold(status, "Pending") {
		severity = SeverityWarning
	}
	return fmt.Sprintf("Pod is %s", status), fmt.Sprintf("pod status is %s (istio-proxy=%s)", status, pod.IstioProxy), severity
}

func unsyncedXDS(syncStatus *models.ProxyStatus) []string {
	if syncStatus == nil {
		return nil
	}
	type pair struct {
		name, val string
	}
	fields := []pair{
		{"CDS", syncStatus.CDS},
		{"EDS", syncStatus.EDS},
		{"LDS", syncStatus.LDS},
		{"RDS", syncStatus.RDS},
	}
	var out []string
	for _, f := range fields {
		v := strings.TrimSpace(f.val)
		if v == "" || strings.EqualFold(v, "Synced") || strings.EqualFold(v, "Ignored") || v == "100%" {
			continue
		}
		out = append(out, fmt.Sprintf("%s=%s", f.name, v))
	}
	return out
}

// proxyVersionSkewProblem reports pods of a workload whose proxy reports a different Istio version than
// the control plane serving it. It uses the per-pod comparison computed by the business layer, which is the
// same result shown in Workload Details. The denominator counts completed version comparisons.
func proxyVersionSkewProblem(cluster, namespace, wlName, label, target string, wlRes *ResourceRef, pods models.Pods) (Problem, bool) {
	comparedPods := 0
	var skewed []string
	for _, pod := range pods {
		comparison := pod.ProxyVersion
		if comparison == nil {
			continue
		}
		switch comparison.State {
		case models.ProxyVersionMatch:
			comparedPods++
		case models.ProxyVersionSkew:
			comparedPods++
			cp := comparison.ControlPlaneVersion
			if rev := comparison.ControlPlaneRevision; rev != "" {
				cp = fmt.Sprintf("%s (revision %s)", cp, rev)
			}
			skewed = append(skewed, fmt.Sprintf("%s: proxy %s, control plane %s", pod.Name, comparison.ProxyVersion, cp))
		}
	}
	if len(skewed) == 0 {
		return Problem{}, false
	}
	sort.Strings(skewed)
	summary := strings.Join(skewed, "; ")

	p := newProblemWithSeverity(
		meshProxyVersionID(cluster, namespace, wlName),
		CategoryDataPlane,
		RuleMeshProxyVersion,
		"Istio proxy version skew",
		target,
		fmt.Sprintf("%d of %d pods with comparable versions report an Istio proxy version different from their control plane: %s", len(skewed), comparedPods, summary),
		fmt.Sprintf("%s %q in namespace %q has Istio version skew between its proxies and the control plane serving them. "+
			"Skew within Istio's supported range is expected after an in-place control plane upgrade and does not mean the proxies are out of sync.", label, wlName, namespace),
		SeverityWarning,
	)
	p.Cluster = cluster
	p.Namespace = namespace
	p.Resource = wlRes
	p.SuggestedPrompt = fmt.Sprintf(
		"Analyze the Istio proxy version skew on workload %q in namespace %q (%s). Check whether the skew is within Istio's supported range. "+
			"Before suggesting a restart, check which proxy version the current injector configuration and any workload image override would inject.",
		wlName, namespace, summary,
	)
	return p, true
}

// ambientPolicyProblems calls analyze_ambient_policies for Ambient namespaces and converts
// un-enforced L7 policies (missing waypoint) or selector warnings into Problems.
func ambientPolicyProblems(
	ki *mcputil.KialiInterface,
	monitored []get_mesh_status.MeshSummaryMonitoredNamespace,
	cluster, namespace string,
	multiCluster bool,
	sem chan struct{},
) []Problem {
	if ki == nil || ki.Request == nil {
		return nil
	}
	hasAmbient := false
	for _, ns := range monitored {
		if cluster != "" && ns.Cluster != "" && ns.Cluster != cluster {
			continue
		}
		if namespace != "" && ns.Name != namespace {
			continue
		}
		if ns.IsAmbient {
			hasAmbient = true
			break
		}
	}
	if !hasAmbient && namespace == "" {
		return nil
	}
	if !acquireTroubleshootingLookup(ki.Request.Context(), sem) {
		return nil
	}
	defer releaseTroubleshootingLookup(sem)
	args := map[string]any{}
	if cluster != "" {
		args["clusterName"] = cluster
	}
	if namespace != "" {
		args["namespace"] = namespace
	}
	res, code := analyze_ambient_policies.Execute(ki, args)
	if code != http.StatusOK {
		return nil
	}
	typed, ok := res.(analyze_ambient_policies.PolicyAnalysisResponse)
	if !ok {
		return nil
	}
	return problemsFromAmbientAnalysis(cluster, multiCluster, typed)
}

func problemsFromAmbientAnalysis(cluster string, multiCluster bool, analysis analyze_ambient_policies.PolicyAnalysisResponse) []Problem {
	var problems []Problem
	for _, nsAnalysis := range analysis.Namespaces {
		if !nsAnalysis.NamespaceStatus.IsAmbient {
			continue
		}
		ns := nsAnalysis.NamespaceStatus.Name
		nsCluster := nsAnalysis.NamespaceStatus.Cluster
		if nsCluster == "" {
			nsCluster = cluster
		}
		for _, policy := range nsAnalysis.Policies {
			if !policy.NeedsWaypoint && strings.TrimSpace(policy.Warning) == "" {
				continue
			}
			target := fmt.Sprintf("%s: %s/%s", policy.ConfigType, ns, policy.Name)
			id := securityAmbientPolicyID(idCluster(multiCluster, nsCluster), ns, policy.ConfigType, policy.Name)
			sev := SeverityWarning
			ruleID := RuleSecurityAmbientWarning
			title := fmt.Sprintf("Ambient policy warning on %s", policy.ConfigType)
			issue := fmt.Sprintf("Ambient policy warning on %s %q", policy.ConfigType, policy.Name)
			impact := policy.Warning
			if policy.NeedsWaypoint {
				sev = SeverityCritical
				ruleID = RuleSecurityAmbientWaypoint
				title = fmt.Sprintf("L7 %s requires a waypoint proxy", policy.ConfigType)
				issue = fmt.Sprintf("L7 %s %q requires a waypoint proxy but namespace has none", policy.ConfigType, policy.Name)
				if impact == "" {
					impact = fmt.Sprintf("%s %q in Ambient namespace %q uses L7 features (%s) and will NOT be enforced without a waypoint proxy.", policy.ConfigType, policy.Name, ns, policy.Reason)
				}
			}
			objRef := ambientPolicyObjectRef(ns, policy.ConfigType, policy.Name)
			p := newProblemWithSeverity(id, CategorySecurity, ruleID, title, target, issue, impact, sev)
			p.Cluster = nsCluster
			p.IstioObject = objRef
			p.Namespace = ns
			if objRef != nil {
				p.Resource = &ResourceRef{
					Group:     objRef.Group,
					Kind:      objRef.Kind,
					Name:      objRef.Name,
					Namespace: objRef.Namespace,
					Type:      ResourceTypeIstio,
					Version:   objRef.Version,
				}
			}
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze Ambient policy %s %q in namespace %q (%s). Use analyze_ambient_policies (namespace=%q) and manage_istio_config_read to explain how to deploy a waypoint or update targetRefs so this policy is enforced.",
				policy.ConfigType, policy.Name, ns, impact, ns,
			)
			attachIstioAnalyzeAction(&p)
			problems = append(problems, p)
		}
	}
	return problems
}

func ambientPolicyObjectRef(namespace, kind, name string) *IstioObjectRef {
	if namespace == "" || kind == "" || name == "" {
		return nil
	}
	group := "networking.istio.io"
	version := "v1"
	switch kind {
	case "AuthorizationPolicy", "PeerAuthentication", "RequestAuthentication":
		group = "security.istio.io"
	case "WasmPlugin":
		group = "extensions.istio.io"
		version = "v1alpha1"
	case "Telemetry":
		group = "telemetry.istio.io"
	}
	return &IstioObjectRef{
		Group:     group,
		Kind:      kind,
		Name:      name,
		Namespace: namespace,
		Version:   version,
	}
}

func trafficGraphProblems(
	ki *mcputil.KialiInterface,
	monitored []get_mesh_status.MeshSummaryMonitoredNamespace,
	cluster, namespace string,
	multiCluster bool,
	sem chan struct{},
) (trafficProblems, plaintextProblems, promScrapeProblems []Problem) {
	if ki == nil || ki.BusinessLayer == nil || ki.Conf == nil || ki.Request == nil {
		return nil, nil, nil
	}
	trafficConfig := ki.Conf.KialiInternal.Troubleshooting.GraphTraffic
	if !trafficConfig.Enabled || !ki.Conf.ExternalServices.Prometheus.Enabled {
		return nil, nil, nil
	}
	var nsNames []string
	if namespace != "" {
		nsNames = []string{namespace}
	} else {
		for _, ns := range monitored {
			if cluster != "" && ns.Cluster != "" && ns.Cluster != cluster {
				continue
			}
			if ns.Name != "" {
				nsNames = append(nsNames, ns.Name)
			}
		}
	}
	if len(nsNames) == 0 {
		return nil, nil, nil
	}
	sort.Strings(nsNames)

	ctx := ki.Request.Context()
	if !acquireTroubleshootingLookup(ctx, sem) {
		return nil, nil, nil
	}
	defer releaseTroubleshootingLookup(sem)
	graphReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/ai/graph/namespaces", nil)
	q := graphReq.URL.Query()
	q.Set("namespaces", strings.Join(nsNames, ","))
	q.Set("graphType", mcputil.DefaultGraphType)
	q.Set("duration", mcputil.DefaultRateInterval)
	appenders := []string{
		appender.ServiceEntryAppenderName,
		appender.DeadNodeAppenderName,
		appender.WorkloadEntryAppenderName,
		appender.SecurityPolicyAppenderName,
		appender.AmbientAppenderName,
		appender.HealthAppenderName,
	}
	if trafficConfig.LatencyThresholdMs > 0 {
		appenders = append(appenders, appender.ResponseTimeAppenderName)
	}
	q.Set("appenders", strings.Join(appenders, ","))
	graphReq.URL.RawQuery = q.Encode()

	// Option construction checks current namespace access and can panic on an invalid scope.
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("troubleshooting: unable to prepare traffic graph: %v", r)
		}
	}()
	options := graph.NewOptions(graphReq, ki.BusinessLayer, ki.Conf)
	scopeLabel := namespace
	if scopeLabel == "" {
		scopeLabel = "mesh"
	}
	analyze := func() (trafficFindings, bool) {
		if ctx.Err() != nil {
			return trafficFindings{}, false
		}
		edges, graphErrs, success := fetchTrafficGraphEdges(ctx, ki, options)
		traffic, plaintext, promScrape := problemsFromTrafficEdges(scopeLabel, cluster, multiCluster, trafficConfig.LatencyThresholdMs, edges, graphErrs)
		return trafficFindings{plaintext: plaintext, promScrape: promScrape, traffic: traffic}, success && ctx.Err() == nil
	}

	timeout := trafficConfig.CacheTimeout
	if options.SessionID == "" || timeout <= 0 {
		findings, _ := analyze()
		return findings.traffic, findings.plaintext, findings.promScrape
	}
	key := trafficFindingsKey(options, cluster, namespace, multiCluster, trafficConfig.LatencyThresholdMs)
	findings := cachedTrafficFindings.get(ctx, key, timeout, analyze)
	return findings.traffic, findings.plaintext, findings.promScrape
}

func fetchTrafficGraphEdges(ctx context.Context, ki *mcputil.KialiInterface, options graph.Options) (edges []trafficEdgeInput, errors map[string]string, success bool) {
	errors = make(map[string]string)
	defer func() {
		if r := recover(); r != nil {
			var msg string
			switch v := r.(type) {
			case graph.Response:
				msg = v.Message
			case error:
				msg = v.Error()
			case string:
				msg = v
			default:
				msg = fmt.Sprintf("%v", v)
			}
			log.Errorf("troubleshooting: traffic graph recovered from panic: %s", msg)
			errors["health"] = msg
		}
	}()

	code, payload, _ := graphApi.GraphNamespaces(ctx, ki.BusinessLayer, ki.Prom, options)
	if code != http.StatusOK {
		if msg, ok := payload.(string); ok && strings.TrimSpace(msg) != "" {
			errors["health"] = msg
		}
		return nil, errors, false
	}
	cfg, ok := payload.(graphCommon.Config)
	if !ok {
		log.Debugf("troubleshooting: unexpected traffic graph payload type %T", payload)
		return nil, errors, false
	}

	return trafficEdgesFromGraph(cfg), errors, true
}

func trafficEdgesFromGraph(cfg graphCommon.Config) []trafficEdgeInput {
	nodeIndex := make(map[string]*graphCommon.NodeData, len(cfg.Elements.Nodes))
	for _, nw := range cfg.Elements.Nodes {
		if nw.Data != nil {
			nodeIndex[nw.Data.ID] = nw.Data
		}
	}

	edges := make([]trafficEdgeInput, 0, len(cfg.Elements.Edges))
	for _, ew := range cfg.Elements.Edges {
		e := ew.Data
		if e == nil {
			continue
		}
		srcNode := nodeIndex[e.Source]
		dstNode := nodeIndex[e.Target]
		sourceName := graphNodeLabel(srcNode, e.Source)
		targetName := graphNodeLabel(dstNode, e.Target)
		var srcCluster, srcNS, dstCluster, dstNS string
		if srcNode != nil {
			srcCluster, srcNS = srcNode.Cluster, srcNode.Namespace
		}
		if dstNode != nil {
			dstCluster, dstNS = dstNode.Cluster, dstNode.Namespace
		}
		responseTime := 0
		if e.ResponseTime != "" {
			if v, convErr := strconv.Atoi(e.ResponseTime); convErr == nil {
				responseTime = v
			}
		}
		edges = append(edges, trafficEdgeInput{
			Health:          e.HealthStatus,
			MTLS:            mtlsFromGraphPercent(e.IsMTLS),
			Protocol:        e.Traffic.Protocol,
			ResponseTimeMs:  responseTime,
			Source:          sourceName,
			SourceCluster:   srcCluster,
			SourceNamespace: srcNS,
			Target:          targetName,
			TargetCluster:   dstCluster,
			TargetNamespace: dstNS,
		})
	}
	return edges
}

func graphNodeLabel(n *graphCommon.NodeData, fallback string) string {
	if n == nil {
		return fallback
	}
	name := n.ID
	switch {
	case n.App != "":
		name = n.App
	case n.Workload != "":
		name = n.Workload
	case n.Service != "":
		name = n.Service
	}
	if n.Version != "" && n.Version != "unknown" {
		return fmt.Sprintf("%s (%s)", name, n.Version)
	}
	return name
}

func problemsFromTrafficGraph(scopeLabel string, latencyThresholdMs int, graphResp get_mesh_traffic_graph.CompactGraphResponse) (trafficProblems, plaintextProblems, promScrapeProblems []Problem) {
	edges := make([]trafficEdgeInput, 0, len(graphResp.Traffic))
	for _, edge := range graphResp.Traffic {
		edges = append(edges, trafficEdgeInput{
			Health:         edge.Health,
			MTLS:           edge.MTLS,
			Protocol:       edge.Protocol,
			ResponseTimeMs: edge.ResponseTimeMs,
			Source:         edge.Source,
			Target:         edge.Target,
		})
	}
	return problemsFromTrafficEdges(scopeLabel, "", false, latencyThresholdMs, edges, graphResp.Errors)
}

func problemsFromTrafficEdges(scopeLabel, cluster string, multiCluster bool, latencyThresholdMs int, edges []trafficEdgeInput, errs map[string]string) (trafficProblems, plaintextProblems, promScrapeProblems []Problem) {
	if errMsg, ok := errs["health"]; ok && strings.TrimSpace(errMsg) != "" {
		p := newProblemWithSeverity(
			prometheusHealthID(idCluster(multiCluster, cluster)),
			CategoryObservabilityStack,
			RuleObservabilityPromHealth,
			"Prometheus health query failed",
			"Prometheus (health metrics)",
			errMsg,
			"Health calculation queries to Prometheus failed; traffic health or Envoy stats may be missing or delayed.",
			SeverityWarning,
		)
		p.Cluster = cluster
		p.Resource = &ResourceRef{
			Kind: "ObservabilityComponent",
			Name: "Prometheus",
			Type: ResourceTypeObservability,
		}
		promScrapeProblems = append(promScrapeProblems, p)
	}

	latencyEnabled := latencyThresholdMs > 0
	seenEdge := make(map[[6]string]bool)
	for _, edge := range edges {
		if edge.Source == "" || edge.Target == "" {
			continue
		}
		sourceCluster, targetCluster := edge.SourceCluster, edge.TargetCluster
		if !graph.IsOK(sourceCluster) {
			sourceCluster = ""
		}
		if !graph.IsOK(targetCluster) {
			targetCluster = ""
		}
		edgeKey := [6]string{
			sourceCluster, edge.SourceNamespace, edge.Source,
			targetCluster, edge.TargetNamespace, edge.Target,
		}
		if seenEdge[edgeKey] {
			continue
		}
		seenEdge[edgeKey] = true
		sourceLabel, targetLabel := edge.Source, edge.Target
		if edge.SourceNamespace != edge.TargetNamespace && graph.IsOK(edge.SourceNamespace) && graph.IsOK(edge.TargetNamespace) {
			sourceLabel = edge.SourceNamespace + "/" + sourceLabel
			targetLabel = edge.TargetNamespace + "/" + targetLabel
		}
		edgeTarget := fmt.Sprintf("%s → %s", sourceLabel, targetLabel)
		edgeCluster := cmp.Or(sourceCluster, targetCluster, cluster)
		edgeNS := edge.SourceNamespace
		if edgeNS == "" || (sourceCluster == "" && targetCluster != "") {
			edgeNS = edge.TargetNamespace
		}
		clusterID := idCluster(multiCluster, edgeCluster)
		var targetClusterID, promptContext string
		if sourceCluster != "" && targetCluster != "" && sourceCluster != targetCluster {
			targetClusterID = idCluster(multiCluster, targetCluster)
			promptContext = fmt.Sprintf("Traffic goes from cluster %q to cluster %q. ", sourceCluster, targetCluster)
			edgeTarget = fmt.Sprintf("%s (cluster %s) → %s (cluster %s)", sourceLabel, sourceCluster, targetLabel, targetCluster)
		}
		edgeScope := cmp.Or(edge.SourceNamespace, edgeNS, scopeLabel, "mesh")
		edgeRes := &ResourceRef{
			Kind:      "TrafficEdge",
			Name:      edgeTarget,
			Namespace: edgeNS,
			Type:      ResourceTypeTrafficEdge,
		}

		// 1. BlackHoleCluster / PassthroughCluster egress calls
		if strings.EqualFold(edge.Target, "BlackHoleCluster") {
			p := newProblemWithSeverity(
				trafficEgressID(clusterID, edgeScope, edge.Source, "BlackHoleCluster", targetClusterID, edge.TargetNamespace),
				CategoryTraffic,
				RuleTrafficBlackHole,
				"Outbound traffic blocked by BlackHoleCluster",
				edgeTarget,
				"outbound traffic blocked by BlackHoleCluster",
				fmt.Sprintf("Traffic from %q is targeting BlackHoleCluster (unregistered external host while outbound traffic policy is REGISTRY_ONLY). Define a ServiceEntry to allow this traffic.", edge.Source),
				SeverityCritical,
			)
			p.Cluster = edgeCluster
			p.Namespace = edgeNS
			p.Resource = edgeRes
			p.SuggestedPrompt = promptContext + fmt.Sprintf(
				"Analyze why %q is sending traffic to BlackHoleCluster. Use get_mesh_traffic_graph and get_logs (for %q) to identify the target external hostname and create the required ServiceEntry.",
				edge.Source, edge.Source,
			)
			trafficProblems = append(trafficProblems, p)
			continue
		}
		if strings.EqualFold(edge.Target, "PassthroughCluster") {
			p := newProblemWithSeverity(
				trafficEgressID(clusterID, edgeScope, edge.Source, "PassthroughCluster", targetClusterID, edge.TargetNamespace),
				CategoryTraffic,
				RuleTrafficPassthrough,
				"Unregistered outbound traffic (PassthroughCluster)",
				edgeTarget,
				"outbound traffic to unregistered external host (PassthroughCluster)",
				fmt.Sprintf("Traffic from %q is routed through PassthroughCluster without a matching ServiceEntry. Register a ServiceEntry to apply Istio policies and telemetry.", edge.Source),
				SeverityWarning,
			)
			p.Cluster = edgeCluster
			p.Namespace = edgeNS
			p.Resource = edgeRes
			p.SuggestedPrompt = promptContext + fmt.Sprintf(
				"Analyze outbound traffic from %q to PassthroughCluster. Explain how to identify the external host and register a ServiceEntry.",
				edge.Source,
			)
			trafficProblems = append(trafficProblems, p)
			continue
		}

		// 2. Failing or Degraded traffic edges (Golden Signals: HTTP 5xx / gRPC error rate)
		if !isHealthyStatus(edge.Health) {
			proto := strings.ToUpper(edge.Protocol)
			if proto == "" {
				proto = "Traffic"
			}
			impact := fmt.Sprintf("Traffic edge %s (%s) is reporting %s status", edgeTarget, proto, edge.Health)
			if latencyEnabled && edge.ResponseTimeMs > 0 {
				impact += fmt.Sprintf(" (response time: %d ms)", edge.ResponseTimeMs)
			}
			p := newProblemWithSeverity(
				trafficEdgeID(clusterID, edgeScope, edge.Source, edge.Target, targetClusterID, edge.TargetNamespace),
				CategoryTraffic,
				RuleTrafficEdgeUnhealthy,
				fmt.Sprintf("%s traffic is %s", proto, edge.Health),
				edgeTarget,
				fmt.Sprintf("%s traffic is %s", proto, edge.Health),
				impact+".",
				severityForHealth(edge.Health),
			)
			p.Cluster = edgeCluster
			p.Namespace = edgeNS
			p.Resource = edgeRes
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze why traffic on edge %s (%s) is %s. Use get_mesh_traffic_graph, get_metrics, and list_traces (errorOnly=true) to identify whether the errors are HTTP 5xx, 403 RBAC access denied, or upstream circuit breaker / outlier detection ejections.",
				edgeTarget, proto, edge.Health,
			)
			trafficProblems = append(trafficProblems, p)
		} else if latencyEnabled && edge.ResponseTimeMs >= latencyThresholdMs {
			// 3. High latency spike on otherwise healthy edge
			p := newProblemWithSeverity(
				trafficLatencyID(clusterID, edgeScope, edge.Source, edge.Target, targetClusterID, edge.TargetNamespace),
				CategoryTraffic,
				RuleTrafficHighLatency,
				"High response latency",
				edgeTarget,
				fmt.Sprintf("high response latency (%d ms)", edge.ResponseTimeMs),
				fmt.Sprintf("Traffic on edge %s has high response time (%d ms).", edgeTarget, edge.ResponseTimeMs),
				SeverityWarning,
			)
			p.Cluster = edgeCluster
			p.Namespace = edgeNS
			p.Resource = edgeRes
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze high latency (%d ms) on traffic edge %s. Use get_metrics and list_traces to find the slowest spans and bottleneck service.",
				edge.ResponseTimeMs, edgeTarget,
			)
			trafficProblems = append(trafficProblems, p)
		}

		// 4. Plaintext traffic between internal mesh nodes (only when mTLS telemetry is present).
		if edge.MTLS != nil && !*edge.MTLS && !strings.EqualFold(edge.Source, "unknown") && !strings.EqualFold(edge.Target, "unknown") {
			p := newProblemWithSeverity(
				securityPlaintextEdgeID(clusterID, edgeScope, edge.Source, edge.Target, targetClusterID, edge.TargetNamespace),
				CategorySecurity,
				RuleSecurityPlaintextEdge,
				"Plaintext traffic detected",
				edgeTarget,
				"plaintext traffic detected (mTLS disabled)",
				fmt.Sprintf("Traffic between %q and %q is not encrypted with mTLS. Check PeerAuthentication, DestinationRule TLS mode, or missing sidecars.", sourceLabel, targetLabel),
				SeverityWarning,
			)
			p.Cluster = edgeCluster
			p.Namespace = edgeNS
			p.Resource = edgeRes
			p.SuggestedPrompt = fmt.Sprintf(
				"Analyze why traffic on %s is sent in plaintext without mTLS. Check PeerAuthentication, DestinationRule TLS settings, and sidecar injection status.",
				edgeTarget,
			)
			plaintextProblems = append(plaintextProblems, p)
		}
	}
	return trafficProblems, plaintextProblems, promScrapeProblems
}

func resourceLabel(resourceType, kind string) string {
	switch resourceType {
	case "service":
		return "Service"
	case "workload":
		if kind != "" {
			return "Workload (" + kind + ")"
		}
		return "Workload"
	case "app":
		return "App"
	case "argoapp":
		return "ArgoCD Application"
	default:
		return resourceType
	}
}

func istioObjectProblem(cluster, idClusterName, namespace, group, kind, name string, checks []ValidationCheck) Problem {
	target := fmt.Sprintf("%s: %s/%s", kind, namespace, name)
	return Problem{
		Category:  CategoryIstioObjects,
		Checks:    checks,
		Cluster:   cluster,
		ID:        istioObjectID(idClusterName, namespace, group, kind, name),
		Impact:    fmt.Sprintf("%s %q in namespace %q fails validation.", kind, name, namespace),
		Namespace: namespace,
		Problem:   fmt.Sprintf("%s %q fails validation", kind, name),
		RuleID:    RuleIstioValidationFailed,
		Severity:  SeverityCritical,
		SuggestedActions: []SuggestedAction{
			{
				Type:        ActionTypeAdvice,
				Description: fmt.Sprintf("Inspect %s %s", kind, name),
				Command:     fmt.Sprintf("kubectl get %s %s -n %s -o yaml", strings.ToLower(kind), name, namespace),
			},
		},
		Target: target,
		Title:  fmt.Sprintf("%s validation failed", kind),
	}
}

func validIstioObjectProblem(cluster, idClusterName, namespace, group, kind, name string, checks []ValidationCheck) Problem {
	p := istioObjectProblem(cluster, idClusterName, namespace, group, kind, name, checks)
	p.Impact = fmt.Sprintf("%s %q in namespace %q is valid but has warning validation checks.", kind, name, namespace)
	p.Problem = fmt.Sprintf("%s %q has validation checks", kind, name)
	p.RuleID = RuleIstioValidationWarning
	p.Severity = SeverityWarning
	p.Title = fmt.Sprintf("%s has validation checks", kind)
	return p
}

func validationChecks(namespace, kind, name string, validation *models.IstioValidation) []ValidationCheck {
	if validation == nil {
		return nil
	}
	checks := make([]ValidationCheck, 0, len(validation.Checks))
	for _, check := range validation.Checks {
		if check == nil || check.Code == "" {
			continue
		}
		checks = append(checks, ValidationCheck{
			Code:            check.Code,
			Message:         check.Message,
			Path:            check.Path,
			Severity:        checkDisplaySeverity(check.Severity),
			SuggestedPrompt: checkPrompt(namespace, kind, name, check),
		})
	}
	return checks
}

func checkDisplaySeverity(level models.SeverityLevel) string {
	switch strings.ToLower(string(level)) {
	case string(models.ErrorSeverity), SeverityCritical:
		return SeverityCritical
	default:
		return SeverityWarning
	}
}

func checkPrompt(namespace, kind, name string, check *models.IstioCheck) string {
	if check.Path != "" {
		return fmt.Sprintf("Analyze why %s %s/%s fails check %s at %s: %s. What change fixes it?", kind, namespace, name, check.Code, check.Path, check.Message)
	}
	return fmt.Sprintf("Analyze why %s %s/%s fails check %s: %s. What change fixes it?", kind, namespace, name, check.Code, check.Message)
}

func istioNotValidatedProblem(cluster, namespace, kind, name, id string) Problem {
	target := fmt.Sprintf("%s: %s/%s", kind, namespace, name)
	return Problem{
		Category:  CategoryIstioObjects,
		Cluster:   cluster,
		ID:        id,
		Impact:    fmt.Sprintf("%s %q in namespace %q was not validated.", kind, name, namespace),
		Namespace: namespace,
		Problem:   "validation is not available",
		RuleID:    RuleIstioNotValidated,
		Severity:  SeverityWarning,
		SuggestedActions: []SuggestedAction{
			{
				Type:        ActionTypeAdvice,
				Description: fmt.Sprintf("Inspect %s %s", kind, name),
				Command:     fmt.Sprintf("kubectl get %s %s -n %s -o yaml", strings.ToLower(kind), name, namespace),
			},
		},
		SuggestedPrompt: fmt.Sprintf("Analyze %s %s/%s. Kiali did not validate this object. Is the configuration safe, and what should be checked?", kind, namespace, name),
		Target:          target,
		Title:           fmt.Sprintf("%s not validated", kind),
	}
}

// attachIstioAnalyzeAction asks the troubleshooter to fetch this object's YAML.
// The prompt carries the object path and the manage_istio_config_read get parameters.
func attachIstioAnalyzeAction(p *Problem) {
	if p == nil || p.IstioObject == nil {
		return
	}
	obj := p.IstioObject
	action := SuggestedAction{
		Description: fmt.Sprintf("Analyze the YAML of %s %s", obj.Kind, obj.Name),
		Prompt:      istioAnalyzePrompt(p),
		Type:        ActionTypeAnalyze,
	}
	p.SuggestedActions = append([]SuggestedAction{action}, p.SuggestedActions...)
}

func istioObjectPath(obj *IstioObjectRef) string {
	return fmt.Sprintf("istio/%s/%s/%s/%s", obj.Group, obj.Version, obj.Kind, obj.Name)
}

func istioAnalyzePrompt(p *Problem) string {
	obj := p.IstioObject
	var b strings.Builder
	fmt.Fprintf(&b, "Analyze the YAML of Istio object %s in namespace %s. ", istioObjectPath(obj), obj.Namespace)
	fmt.Fprintf(&b, "Fetch it with the manage_istio_config_read tool, action get, using namespace=%q, group=%q, version=%q, kind=%q, object=%q. ", obj.Namespace, obj.Group, obj.Version, obj.Kind, obj.Name)
	if len(p.Checks) == 0 {
		b.WriteString("Kiali did not report validation checks. Inspect the YAML and say whether the configuration is safe.")
		return b.String()
	}
	b.WriteString("Kiali reported these validation checks:\n")
	for _, check := range p.Checks {
		if check.Path != "" {
			fmt.Fprintf(&b, "- [%s] %s at %s: %s\n", check.Code, check.Severity, check.Path, check.Message)
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s: %s\n", check.Code, check.Severity, check.Message)
	}
	b.WriteString("Explain the root cause from the YAML and the minimal change that fixes the checks.")
	return b.String()
}
