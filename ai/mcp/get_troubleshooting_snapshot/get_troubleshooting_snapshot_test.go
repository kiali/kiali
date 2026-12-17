package get_troubleshooting_snapshot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kiali/kiali/ai/mcp/get_mesh_traffic_graph"
	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/models"
	jaegerModel "github.com/kiali/kiali/tracing/jaeger/model"
	jaegerModels "github.com/kiali/kiali/tracing/jaeger/model/json"
)

type stubSnapshotTracing struct {
	serviceCalls  int
	workloadCalls int
}

func (s *stubSnapshotTracing) GetServiceTraces(_ context.Context, _, _ string, _ models.TracingQuery) (*jaegerModel.TracingResponse, error) {
	s.serviceCalls++
	return &jaegerModel.TracingResponse{}, nil
}

func (s *stubSnapshotTracing) GetWorkloadTraces(_ context.Context, _, _ string, _ models.TracingQuery) (*jaegerModel.TracingResponse, error) {
	s.workloadCalls++
	return &jaegerModel.TracingResponse{}, nil
}

func testKialiInterface() *mcputil.KialiInterface {
	conf := config.NewConfig()
	conf.ExternalServices.Prometheus.Enabled = true
	conf.ExternalServices.Tracing.Enabled = true
	return &mcputil.KialiInterface{Conf: conf}
}

func TestParseArgs_ValidWorkload(t *testing.T) {
	args, errMsg, code := parseArgs(map[string]interface{}{
		"clusterName":  "east",
		"namespace":    "bookinfo",
		"since":        "2026-01-01T10:00:00Z",
		"to":           "2026-01-01T11:00:00Z",
		"workloadName": "productpage-v1",
	}, testKialiInterface())

	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "east", args.ClusterName)
	assert.Equal(t, "bookinfo", args.Namespace)
	assert.Equal(t, "productpage-v1", args.WorkloadName)
	assert.True(t, args.SinceTime.Equal(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)))
	assert.True(t, args.ToTime.Equal(time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)))
	assert.True(t, args.IncludeLogs)
	assert.True(t, args.IncludeMetrics)
	assert.True(t, args.IncludeTraces)
	assert.Equal(t, defaultMaxLogPods, args.MaxLogPods)
}

func TestParseArgs_DefaultCurrentWindow(t *testing.T) {
	before := time.Now().UTC()
	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":    "bookinfo",
		"workloadName": "details-v1",
	}, testKialiInterface())
	after := time.Now().UTC()

	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, defaultSnapshotSeconds, args.DurationSeconds)
	assert.False(t, args.SinceTime.Before(before.Add(-time.Duration(defaultSnapshotSeconds)*time.Second)))
	assert.False(t, args.ToTime.After(after))
	assert.True(t, args.ToTime.Sub(args.SinceTime) == time.Duration(defaultSnapshotSeconds)*time.Second)
}

func TestParseArgs_ExplicitWindowWinsOverDurationSeconds(t *testing.T) {
	base := map[string]interface{}{
		"namespace":       "bookinfo",
		"serviceName":     "details",
		"since":           "2026-01-01T10:00:00Z",
		"to":              "2026-01-01T11:00:00Z",
		"durationSeconds": 900,
	}

	args, errMsg, code := parseArgs(base, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "2026-01-01T10:00:00Z", args.Since)
	assert.Equal(t, "2026-01-01T11:00:00Z", args.To)

	partial := map[string]interface{}{
		"namespace":   "bookinfo",
		"serviceName": "details",
		"since":       "2026-01-01T10:00:00Z",
	}
	_, errMsg, code = parseArgs(partial, testKialiInterface())
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "provide both since and to")
}

func TestParseArgs_RequiresExactlyOneTarget(t *testing.T) {
	base := map[string]interface{}{
		"namespace": "bookinfo",
		"since":     "2026-01-01T10:00:00Z",
		"to":        "2026-01-01T11:00:00Z",
	}

	_, errMsg, code := parseArgs(base, testKialiInterface())
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "workloadName or serviceName is required")

	both := map[string]interface{}{
		"namespace":    "bookinfo",
		"since":        "2026-01-01T10:00:00Z",
		"to":           "2026-01-01T11:00:00Z",
		"serviceName":  "productpage",
		"workloadName": "productpage-v1",
	}
	_, errMsg, code = parseArgs(both, testKialiInterface())
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "not both")
}

func TestParseArgs_RejectsInvalidWindow(t *testing.T) {
	_, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":   "bookinfo",
		"since":       "not-a-timestamp",
		"to":          "2026-01-01T11:00:00Z",
		"serviceName": "productpage",
	}, testKialiInterface())

	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "invalid since timestamp")

	_, errMsg, code = parseArgs(map[string]interface{}{
		"namespace":   "bookinfo",
		"since":       "2026-01-01T11:00:00Z",
		"to":          "2026-01-01T10:00:00Z",
		"serviceName": "productpage",
	}, testKialiInterface())

	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "to must be later than since")
}

func TestBuildTraceSummary(t *testing.T) {
	traces := &jaegerModel.TracingResponse{
		Data: []jaegerModels.Trace{{
			TraceID: "trace-1",
			Spans: []jaegerModels.Span{
				{OperationName: "root", StartTime: 1_000_000, Duration: 1_000_000},
				{
					OperationName: "child",
					ParentSpanID:  "parent",
					StartTime:     3_000_000,
					Duration:      1_000_000,
					Tags:          []jaegerModels.KeyValue{{Key: "error", Value: true}},
				},
			},
		}},
	}

	summary := buildTraceSummary("productpage", traces)
	require.Len(t, summary.Traces, 1)
	assert.Equal(t, "productpage", summary.Service)
	assert.Equal(t, 1, summary.TotalFound)
	assert.Equal(t, "trace-1", summary.Traces[0].ID)
	assert.Equal(t, "root", summary.Traces[0].RootOperation)
	assert.Equal(t, 2, summary.Traces[0].SpansCount)
	assert.Equal(t, 3000.0, summary.Traces[0].DurationMs)
	assert.True(t, summary.Traces[0].HasErrors)
}

func TestSummarizeLogs_KeepsErrorsAndWarnings(t *testing.T) {
	logs := LogsResult{Entries: []LogEntry{
		{Message: "started", Severity: "INFO"},
		{Message: "boom", Severity: "ERROR"},
		{Message: "careful", Severity: "WARN"},
		{Message: "done", Severity: "INFO"},
	}}

	summary := summarizeLogs(logs)

	assert.Equal(t, 4, summary.TotalLines)
	assert.Equal(t, 1, summary.ErrorCount)
	assert.Equal(t, 1, summary.WarningCount)
	require.Len(t, summary.Entries, 2)
	assert.Equal(t, "boom", summary.Entries[0].Message)
	assert.Equal(t, "careful", summary.Entries[1].Message)
}

func TestSummarizeLogs_RecentTailWhenClean(t *testing.T) {
	logs := LogsResult{Entries: []LogEntry{
		{Message: "one", Severity: "INFO"},
		{Message: "two", Severity: "INFO"},
		{Message: "three", Severity: "INFO"},
	}}

	summary := summarizeLogs(logs)

	assert.Equal(t, 0, summary.ErrorCount)
	assert.Equal(t, 0, summary.WarningCount)
	require.Len(t, summary.Entries, 3)
	assert.Equal(t, "three", summary.Entries[len(summary.Entries)-1].Message)
}

func TestSummarizeLogs_CapsEntries(t *testing.T) {
	entries := make([]LogEntry, 0, maxSummarizedLogEntries+10)
	for i := 0; i < maxSummarizedLogEntries+10; i++ {
		entries = append(entries, LogEntry{Message: fmt.Sprintf("err-%d", i), Severity: "ERROR"})
	}

	summary := summarizeLogs(LogsResult{Entries: entries})

	assert.Equal(t, maxSummarizedLogEntries+10, summary.TotalLines)
	assert.Equal(t, maxSummarizedLogEntries+10, summary.ErrorCount)
	require.Len(t, summary.Entries, maxSummarizedLogEntries)
	assert.Equal(t, fmt.Sprintf("err-%d", maxSummarizedLogEntries+9), summary.Entries[len(summary.Entries)-1].Message)
}

func TestContainerCandidatesForPod(t *testing.T) {
	pod := &models.Pod{
		Containers:      []*models.ContainerInfo{{Name: "istio-proxy"}},
		IstioContainers: []*models.ContainerInfo{{Name: "istio-proxy"}},
	}
	assert.Equal(t, []string{"istio-proxy"}, containerCandidatesForPod(pod))

	pod.Containers = []*models.ContainerInfo{{Name: "productpage"}, {Name: "istio-proxy"}}
	assert.Equal(t, []string{"productpage"}, containerCandidatesForPod(pod))

	pod.Containers = []*models.ContainerInfo{{Name: "app"}, {Name: "auth-proxy"}, {Name: "istio-proxy"}}
	assert.Equal(t, []string{"app", "auth-proxy"}, containerCandidatesForPod(pod))

	pod.Containers = nil
	assert.Equal(t, []string{"istio-proxy"}, containerCandidatesForPod(pod))
}

func TestFetchSnapshotTraces_RoutesByTarget(t *testing.T) {
	query := models.TracingQuery{Cluster: "east"}
	stub := &stubSnapshotTracing{}

	_, err := fetchSnapshotTraces(context.Background(), stub, TroubleshootingSnapshotArgs{
		Namespace:    "bookinfo",
		ServiceName:  "productpage",
		WorkloadName: "",
	}, query)
	require.NoError(t, err)
	assert.Equal(t, 1, stub.serviceCalls)
	assert.Equal(t, 0, stub.workloadCalls)

	stub = &stubSnapshotTracing{}
	_, err = fetchSnapshotTraces(context.Background(), stub, TroubleshootingSnapshotArgs{
		Namespace:    "bookinfo",
		WorkloadName: "productpage-v1",
	}, query)
	require.NoError(t, err)
	assert.Equal(t, 0, stub.serviceCalls)
	assert.Equal(t, 1, stub.workloadCalls)
}

func TestParseArgs_RejectsInvalidLimits(t *testing.T) {
	base := map[string]any{
		"namespace":    "bookinfo",
		"workloadName": "details-v1",
	}

	_, errMsg, code := parseArgs(map[string]any{
		"namespace":    "bookinfo",
		"workloadName": "details-v1",
		"maxLogPods":   0,
	}, testKialiInterface())
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "maxLogPods")

	_, errMsg, code = parseArgs(mergeArgs(base, map[string]any{"durationSeconds": maxSnapshotDurationSeconds + 1}), testKialiInterface())
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, errMsg, "durationSeconds")
}

func mergeArgs(base, extra map[string]any) map[string]any {
	merged := map[string]any{}
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range extra {
		merged[key] = value
	}
	return merged
}

func TestParseArgs_KeepsIncludeFlagsWhenBackendsDisabled(t *testing.T) {
	conf := config.NewConfig()
	conf.ExternalServices.Tracing.Enabled = false
	conf.ExternalServices.Prometheus.Enabled = false

	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":    "bookinfo",
		"workloadName": "details-v1",
	}, &mcputil.KialiInterface{Conf: conf})

	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.True(t, args.IncludeTraces)
	assert.True(t, args.IncludeMetrics)
	assert.True(t, args.IncludeGraph)
	assert.True(t, args.IncludePodPerformance)
	assert.True(t, args.IncludeLogs)
}

func TestParseArgs_RecordsExplicitDirectionAndReporter(t *testing.T) {
	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":   "bookinfo",
		"serviceName": "productpage",
		"reporter":    "destination",
	}, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.True(t, args.ReporterExplicit)

	args, errMsg, code = parseArgs(map[string]interface{}{
		"namespace":   "bookinfo",
		"serviceName": "productpage",
	}, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.False(t, args.ReporterExplicit)
}

func TestCollectPodSources_SkippedForExternalService(t *testing.T) {
	args := TroubleshootingSnapshotArgs{
		IncludeLogs:           true,
		IncludePodPerformance: true,
		IsExternalService:     true,
	}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}

	collectLogs(testKialiInterface(), args, nil, response)
	collectPodPerformance(testKialiInterface(), args, "", nil, response)

	for _, source := range []string{"logs", "podPerformance"} {
		status, ok := response.Sources[source]
		require.True(t, ok, "expected status for %s", source)
		assert.False(t, status.Included)
		assert.Contains(t, status.Reason, "external services")
	}
	assert.Empty(t, response.Logs)
	assert.Empty(t, response.PodPerformance)
}

func TestSnapshotPerformanceTimeRange(t *testing.T) {
	args := TroubleshootingSnapshotArgs{
		SinceTime: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		ToTime:    time.Date(2026, 1, 1, 10, 5, 0, 0, time.UTC),
	}
	assert.Equal(t, "300s", snapshotPerformanceTimeRange(args))
}

func TestDefaultWindowHelpers(t *testing.T) {
	args := TroubleshootingSnapshotArgs{
		SinceTime: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		ToTime:    time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC),
	}
	assert.Equal(t, "10m0s", defaultRateInterval(args))
	assert.Equal(t, 36, defaultStepSeconds(args))

	args.ToTime = args.SinceTime.Add(5 * time.Minute)
	assert.Equal(t, "5m0s", defaultRateInterval(args))
	assert.Equal(t, 15, defaultStepSeconds(args))
}

func TestParseArgs_DirectionDefaultsByTarget(t *testing.T) {
	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":   "bookinfo",
		"serviceName": "productpage",
	}, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "inbound", args.Direction)
	assert.Equal(t, "destination", args.Reporter)

	args, errMsg, code = parseArgs(map[string]interface{}{
		"namespace":    "bookinfo",
		"workloadName": "productpage-v1",
	}, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "outbound", args.Direction)
	assert.Equal(t, "source", args.Reporter)

	args, errMsg, code = parseArgs(map[string]interface{}{
		"namespace":    "bookinfo",
		"workloadName": "productpage-v1",
		"direction":    "inbound",
		"reporter":     "destination",
	}, testKialiInterface())
	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "inbound", args.Direction)
	assert.Equal(t, "destination", args.Reporter)
}

func TestSpanHasError(t *testing.T) {
	tests := []struct {
		name  string
		tags  []jaegerModels.KeyValue
		isErr bool
	}{
		{
			name:  "no tags",
			tags:  nil,
			isErr: false,
		},
		{
			name:  "error tag true",
			tags:  []jaegerModels.KeyValue{{Key: "error", Value: true}},
			isErr: true,
		},
		{
			name:  "error tag false alone",
			tags:  []jaegerModels.KeyValue{{Key: "error", Value: false}},
			isErr: false,
		},
		{
			name: "error tag false does not hide http 500",
			tags: []jaegerModels.KeyValue{
				{Key: "error", Value: false},
				{Key: "http.status_code", Value: 500},
			},
			isErr: true,
		},
		{
			name:  "http 4xx is an error",
			tags:  []jaegerModels.KeyValue{{Key: "http.status_code", Value: 404}},
			isErr: true,
		},
		{
			name:  "http 200 is not an error",
			tags:  []jaegerModels.KeyValue{{Key: "http.status_code", Value: 200}},
			isErr: false,
		},
		{
			name:  "grpc non-zero code is an error",
			tags:  []jaegerModels.KeyValue{{Key: "grpc.status_code", Value: 13}},
			isErr: true,
		},
		{
			name:  "grpc ok code is not an error",
			tags:  []jaegerModels.KeyValue{{Key: "grpc.status_code", Value: 0}},
			isErr: false,
		},
		{
			name:  "status tag error",
			tags:  []jaegerModels.KeyValue{{Key: "status", Value: "error"}},
			isErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			span := &jaegerModels.Span{Tags: tt.tags}
			assert.Equal(t, tt.isErr, spanHasError(span))
		})
	}
}

func testConfForObservabilityMatch() *config.Config {
	conf := config.NewConfig()
	conf.ExternalServices.Prometheus.Enabled = true
	conf.ExternalServices.Prometheus.URL = "http://prometheus.istio-system:9090"
	conf.ExternalServices.Grafana.Enabled = true
	conf.ExternalServices.Grafana.InternalURL = "http://grafana.istio-system:3000"
	conf.ExternalServices.Perses.Enabled = true
	conf.ExternalServices.Perses.InternalURL = "http://perses.perf-test"
	conf.ExternalServices.Tracing.Enabled = true
	conf.ExternalServices.Tracing.Provider = config.TempoProvider
	conf.ExternalServices.Tracing.InternalURL = "http://tracing.istio-system:16685/jaeger"
	return conf
}

func TestMatchObservabilityTarget_ConfiguredIntegration(t *testing.T) {
	conf := testConfForObservabilityMatch()

	cases := []struct {
		name       string
		service    string
		namespace  string
		wantConfig string
	}{
		{"prometheus service in its namespace", "prometheus", "istio-system", "prometheus"},
		{"prometheus workload in its namespace", "prometheus", "istio-system", "prometheus"},
		{"grafana in its namespace", "grafana", "istio-system", "grafana"},
		{"tracing in its namespace", "tracing", "istio-system", "tracing"},
		{"full host as service name", "prometheus.istio-system", "bookinfo", "prometheus"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workload := ""
			if tc.name == "prometheus workload in its namespace" {
				workload = tc.service
			}
			match := matchObservabilityTarget(conf, workload, tc.service, tc.namespace)
			require.NotNil(t, match)
			assert.Equal(t, tc.wantConfig, match.configKey)
		})
	}

	t.Run("full host with svc suffix", func(t *testing.T) {
		conf := testConfForObservabilityMatch()
		conf.ExternalServices.Prometheus.URL = "http://custom-prom.monitoring.svc:9090"
		match := matchObservabilityTarget(conf, "", "custom-prom", "monitoring")
		require.NotNil(t, match)
		assert.Equal(t, "prometheus", match.configKey)
	})
}

func TestMatchObservabilityTarget_UnrelatedMeshTargets(t *testing.T) {
	conf := testConfForObservabilityMatch()

	cases := []struct {
		name      string
		workload  string
		service   string
		namespace string
	}{
		{"same service name in another namespace", "", "prometheus", "team-a"},
		{"same workload name in another namespace", "grafana", "", "bookinfo"},
		{"other name in integration namespace", "", "productpage", "istio-system"},
		{"external host", "", "grafana.corp.com", "bookinfo"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			match := matchObservabilityTarget(conf, tc.workload, tc.service, tc.namespace)
			assert.Nil(t, match)
		})
	}
}

func TestMatchObservabilityTargetByName_ConfiguredComponent(t *testing.T) {
	conf := testConfForObservabilityMatch()
	// The configured URL does not match name.namespace: only the component
	// name identifies the target (e.g. Perses with an external URL and no
	// in-cluster deployment).
	conf.ExternalServices.Perses.InternalURL = "https://dashboards.corp.com/perses"

	match := matchObservabilityTargetByName(conf, "", "perses")
	require.NotNil(t, match)
	assert.Equal(t, "perses", match.configKey)
	assert.Equal(t, "Perses", match.component)

	match = matchObservabilityTargetByName(conf, "", "tempo")
	require.NotNil(t, match)
	assert.Equal(t, "tracing", match.configKey)

	assert.Nil(t, matchObservabilityTargetByName(conf, "", "productpage"))
}

func TestMatchObservabilityTargetByName_DisabledNotMatched(t *testing.T) {
	conf := testConfForObservabilityMatch()
	conf.ExternalServices.Perses.Enabled = false

	assert.Nil(t, matchObservabilityTargetByName(conf, "", "perses"))
}

func TestMatchObservabilityTarget_DisabledNotMatched(t *testing.T) {
	conf := config.NewConfig()
	conf.ExternalServices.Prometheus.Enabled = false

	assert.Nil(t, matchObservabilityTarget(conf, "", "prometheus", "istio-system"))
}

type stubIstioStatusProber struct {
	health string
	errMsg string
	calls  int
}

func (s *stubIstioStatusProber) ProbeAddon(_ context.Context, _, _ string) (string, string) {
	s.calls++
	return s.health, s.errMsg
}

func withIstioStatusProber(t *testing.T, stub istioStatusProber) {
	t.Helper()
	prev := istioStatusProberFromKI
	istioStatusProberFromKI = func(*mcputil.KialiInterface) istioStatusProber {
		return stub
	}
	t.Cleanup(func() { istioStatusProberFromKI = prev })
}

func TestObservabilityHealth(t *testing.T) {
	ki := testKialiInterface()
	target := &observabilityTarget{component: "Prometheus", configKey: "prometheus"}

	withIstioStatusProber(t, &stubIstioStatusProber{health: "Healthy"})
	health, errMsg := observabilityHealth(ki, target, "east")
	assert.Equal(t, "Healthy", health)
	assert.Empty(t, errMsg)

	withIstioStatusProber(t, &stubIstioStatusProber{health: "Unreachable", errMsg: "connection refused"})
	health, errMsg = observabilityHealth(ki, target, "east")
	assert.Equal(t, "Unreachable", health)
	assert.Contains(t, errMsg, "connection refused")

	health, errMsg = observabilityHealth(ki, nil, "east")
	assert.Equal(t, "Unknown", health)
	assert.Contains(t, errMsg, "no observability target")

	withIstioStatusProber(t, nil)
	health, errMsg = observabilityHealth(ki, target, "east")
	assert.Equal(t, "Unknown", health)
	assert.Contains(t, errMsg, "Istio status service is unavailable")
}

func TestCollectObservabilityStack_HealthCheck(t *testing.T) {
	conf := config.NewConfig()
	conf.ExternalServices.Prometheus.Enabled = true
	conf.ExternalServices.Prometheus.HealthCheckUrl = "http://prometheus.istio-system:9090/-/healthy"
	ki := testKialiInterface()
	ki.Conf = conf

	withIstioStatusProber(t, &stubIstioStatusProber{health: "Healthy"})

	target := &observabilityTarget{component: "Prometheus", configKey: "prometheus"}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	collectObservabilityStack(ki, TroubleshootingSnapshotArgs{Namespace: "istio-system"}, target, "", "", response)

	require.NotNil(t, response.ObservabilityStack)
	assert.Equal(t, "Healthy", response.ObservabilityStack.Health)
	assert.Empty(t, response.ObservabilityStack.Error)
	assert.Equal(t, "http://prometheus.istio-system:9090/-/healthy", response.ObservabilityStack.HealthCheckURL)
	status, ok := response.Sources["observabilityStack"]
	require.True(t, ok)
	assert.True(t, status.Included)
}

func TestCollectObservabilityStack_Unreachable(t *testing.T) {
	ki := testKialiInterface()
	withIstioStatusProber(t, &stubIstioStatusProber{health: "Unreachable", errMsg: "connection refused"})

	target := &observabilityTarget{component: "Prometheus", configKey: "prometheus"}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	collectObservabilityStack(ki, TroubleshootingSnapshotArgs{Namespace: "istio-system"}, target, "", "", response)

	require.NotNil(t, response.ObservabilityStack)
	assert.Equal(t, "Unreachable", response.ObservabilityStack.Health)
	assert.Contains(t, response.ObservabilityStack.Error, "connection refused")
}

func TestCollectObservabilityStack_ReusesPrometheusProbe(t *testing.T) {
	ki := testKialiInterface()
	prober := &stubIstioStatusProber{}
	withIstioStatusProber(t, prober)

	target := &observabilityTarget{component: "Prometheus", configKey: "prometheus"}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	collectObservabilityStack(ki, TroubleshootingSnapshotArgs{Namespace: "istio-system"}, target, "Unreachable", "connection refused", response)

	require.NotNil(t, response.ObservabilityStack)
	assert.Equal(t, "Unreachable", response.ObservabilityStack.Health)
	assert.Contains(t, response.ObservabilityStack.Error, "connection refused")
	assert.Zero(t, prober.calls, "the up-front Prometheus probe result must be reused without probing again")
}

func TestCollectObservabilityStack_NilTargetNoop(t *testing.T) {
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	collectObservabilityStack(testKialiInterface(), TroubleshootingSnapshotArgs{}, nil, "", "", response)
	assert.Nil(t, response.ObservabilityStack)
	assert.NotContains(t, response.Sources, "observabilityStack")
}

func TestSnapshotTargetSummary_CopiesServiceEntry(t *testing.T) {
	entry := &ServiceEntryInfo{Name: "external-api", Namespace: "bookinfo", Hosts: []string{"api.example.com"}}
	parsed := TroubleshootingSnapshotArgs{ClusterName: "east", Namespace: "bookinfo"}
	target := TargetSummary{Kind: "externalService", Name: "api.example.com", ServiceEntry: entry}
	summary := snapshotTargetSummary(parsed, target)
	assert.Equal(t, entry, summary.ServiceEntry)
	assert.Equal(t, "east", summary.Cluster)
	assert.Equal(t, "externalService", summary.Kind)
}

func TestCollectMeshSources_SkippedForObservabilityOnly(t *testing.T) {
	args := TroubleshootingSnapshotArgs{
		IncludeLogs:           true,
		IncludeMetrics:        true,
		IncludeGraph:          true,
		IncludeTraces:         true,
		IncludePodPerformance: true,
		IsObservabilityOnly:   true,
	}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	ki := testKialiInterface()

	collectMetrics(ki, args, "", response)
	collectGraph(ki, args, "", response)
	collectTraces(ki, args, nil, response)
	collectLogs(ki, args, nil, response)
	collectPodPerformance(ki, args, "", nil, response)

	for _, source := range []string{"metrics", "graph", "traces", "logs", "podPerformance"} {
		status, ok := response.Sources[source]
		require.True(t, ok, "expected status for %s", source)
		assert.False(t, status.Included)
		assert.Contains(t, status.Reason, "observabilityStack")
	}
}

func TestCollectMeshSources_PrometheusUnreachable(t *testing.T) {
	args := TroubleshootingSnapshotArgs{
		IncludeHealth:         true,
		IncludeMetrics:        true,
		IncludeGraph:          true,
		IncludePodPerformance: true,
	}
	response := &TroubleshootingSnapshotResponse{Sources: map[string]SourceStatus{}}
	ki := testKialiInterface()
	promErr := "Prometheus health check failed at http://prometheus:9090/-/healthy: connection refused"

	serviceDetails := &serviceDetailsResult{}
	collectHealth(ki, args, promErr, response, serviceDetails)
	collectMetrics(ki, args, promErr, response)
	collectGraph(ki, args, promErr, response)
	collectPodPerformance(ki, args, promErr, nil, response)

	for _, source := range []string{"health", "metrics", "graph", "podPerformance"} {
		status, ok := response.Sources[source]
		require.True(t, ok, "expected status for %s", source)
		assert.False(t, status.Included)
		assert.Equal(t, "Prometheus is unreachable", status.Reason)
		assert.Contains(t, response.Errors[source], "connection refused")
	}
}

func TestTrimGraphToTarget_Neighborhood(t *testing.T) {
	graph := get_mesh_traffic_graph.CompactGraphResponse{
		GraphType:  "workload",
		Namespaces: []string{"bookinfo"},
		Nodes: []get_mesh_traffic_graph.CompactNode{
			{Name: "productpage"},
			{Name: "reviews"},
			{Name: "ratings"},
			{Name: "unrelated"},
		},
		Traffic: []get_mesh_traffic_graph.CompactEdge{
			{Source: "productpage", Target: "reviews", Protocol: "http"},
			{Source: "reviews", Target: "ratings", Protocol: "http"},
			{Source: "unrelated", Target: "ratings", Protocol: "http"},
		},
	}

	warning := trimGraphToTarget(&graph, TroubleshootingSnapshotArgs{Namespace: "bookinfo", WorkloadName: "productpage"})

	assert.NotEmpty(t, warning)
	assert.ElementsMatch(t,
		[]string{"productpage", "reviews"},
		nodeNames(graph.Nodes),
	)
	assert.Len(t, graph.Traffic, 1)
	assert.Equal(t, "reviews", graph.Traffic[0].Target)
}

func TestTrimGraphToTarget_VersionedEdges(t *testing.T) {
	graph := get_mesh_traffic_graph.CompactGraphResponse{
		GraphType:  "versionedApp",
		Namespaces: []string{"bookinfo"},
		Nodes: []get_mesh_traffic_graph.CompactNode{
			{Name: "productpage", Version: "v1"},
			{Name: "details", Version: "v1"},
			{Name: "unrelated", Version: "v1"},
		},
		Traffic: []get_mesh_traffic_graph.CompactEdge{
			{Source: "productpage (v1)", Target: "details (v1)", Protocol: "http"},
			{Source: "unrelated (v1)", Target: "details (v1)", Protocol: "http"},
		},
	}

	warning := trimGraphToTarget(&graph, TroubleshootingSnapshotArgs{Namespace: "bookinfo", WorkloadName: "productpage-v1"})

	assert.NotEmpty(t, warning)
	assert.ElementsMatch(t,
		[]string{"productpage", "details"},
		nodeNames(graph.Nodes),
	)
	assert.Len(t, graph.Traffic, 1)
}

func TestTrimGraphToTarget_CapsLargeGraph(t *testing.T) {
	nodes := make([]get_mesh_traffic_graph.CompactNode, 0, maxGraphNodes+10)
	traffic := make([]get_mesh_traffic_graph.CompactEdge, 0, maxGraphNodes+10)
	for i := 0; i < maxGraphNodes+10; i++ {
		name := fmt.Sprintf("node-%d", i)
		nodes = append(nodes, get_mesh_traffic_graph.CompactNode{Name: name})
		traffic = append(traffic, get_mesh_traffic_graph.CompactEdge{Source: "productpage", Target: name, Protocol: "http"})
	}
	nodes = append(nodes, get_mesh_traffic_graph.CompactNode{Name: "productpage"})
	graph := get_mesh_traffic_graph.CompactGraphResponse{Nodes: nodes, Traffic: traffic}

	warning := trimGraphToTarget(&graph, TroubleshootingSnapshotArgs{Namespace: "bookinfo", WorkloadName: "productpage"})

	assert.Contains(t, warning, "capped")
	assert.Len(t, graph.Nodes, maxGraphNodes)
	assert.Contains(t, nodeNames(graph.Nodes), "productpage")
	for _, edge := range graph.Traffic {
		assert.Equal(t, "productpage", edge.Source)
	}
}

func TestTrimGraphToTarget_TargetAbsentKeepsGraph(t *testing.T) {
	graph := get_mesh_traffic_graph.CompactGraphResponse{
		Nodes: []get_mesh_traffic_graph.CompactNode{{Name: "productpage"}},
		Traffic: []get_mesh_traffic_graph.CompactEdge{
			{Source: "productpage", Target: "reviews", Protocol: "http"},
		},
	}

	warning := trimGraphToTarget(&graph, TroubleshootingSnapshotArgs{Namespace: "bookinfo", ServiceName: "api.example.com"})

	assert.Empty(t, warning)
	assert.Len(t, graph.Nodes, 1)
	assert.Len(t, graph.Traffic, 1)
}

func nodeNames(nodes []get_mesh_traffic_graph.CompactNode) []string {
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.Name)
	}
	return names
}

func TestHostnameMatchesObservabilityTarget(t *testing.T) {
	assert.True(t, hostnameMatchesObservabilityTarget("prometheus.istio-system", "prometheus", "prometheus.istio-system"))
	assert.True(t, hostnameMatchesObservabilityTarget("prometheus.istio-system", "prometheus.istio-system", "bookinfo"))
	assert.False(t, hostnameMatchesObservabilityTarget("prometheus", "prometheus", "prometheus.team-a"))
}

func TestMatchObservabilityTarget_SingleLabelURLDoesNotMatchWrongNamespace(t *testing.T) {
	conf := config.NewConfig()
	conf.ExternalServices.Prometheus.Enabled = true
	conf.ExternalServices.Prometheus.URL = "http://prometheus:9090"
	assert.Nil(t, matchObservabilityTarget(conf, "", "prometheus", "team-a"))
	assert.Nil(t, matchObservabilityTarget(conf, "", "prometheus", "istio-system"))
}

func TestResourceError_Forbidden(t *testing.T) {
	errMsg, code := resourceError("service", "bookinfo", "productpage", k8serrors.NewForbidden(schema.GroupResource{}, "", errors.New("denied")))
	assert.Equal(t, http.StatusForbidden, code)
	assert.Contains(t, errMsg, "productpage")
}
