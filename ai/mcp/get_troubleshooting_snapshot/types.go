package get_troubleshooting_snapshot

import (
	"time"

	"github.com/kiali/kiali/ai/mcp/get_mesh_traffic_graph"
	"github.com/kiali/kiali/ai/mcp/get_metrics"
	"github.com/kiali/kiali/ai/mcp/get_pod_performance"
	"github.com/kiali/kiali/models"
)

type TroubleshootingSnapshotArgs struct {
	ClusterName            string    `json:"clusterName,omitempty"`
	Direction              string    `json:"direction,omitempty"`
	DurationSeconds        int       `json:"-"`
	GraphType              string    `json:"graphType,omitempty"`
	IsExternalService      bool      `json:"-"`
	IsObservabilityOnly    bool      `json:"-"`
	ReporterExplicit       bool      `json:"-"`
	IncludeEnvoyConfigDump bool      `json:"includeEnvoyConfigDump"`
	IncludeGraph           bool      `json:"includeGraph"`
	IncludeHealth          bool      `json:"includeHealth"`
	IncludeLogs            bool      `json:"includeLogs"`
	IncludeMetrics         bool      `json:"includeMetrics"`
	IncludePodPerformance  bool      `json:"includePodPerformance"`
	IncludeTraces          bool      `json:"includeTraces"`
	IncludeValidations     bool      `json:"includeValidations"`
	MaxEnvoyConfigDumps    int       `json:"maxEnvoyConfigDumps"`
	MaxLogPods             int       `json:"maxLogPods"`
	Namespace              string    `json:"namespace"`
	Reporter               string    `json:"reporter,omitempty"`
	ServiceName            string    `json:"serviceName,omitempty"`
	Since                  string    `json:"since"`
	SinceTime              time.Time `json:"-"`
	To                     string    `json:"to"`
	ToTime                 time.Time `json:"-"`
	WorkloadName           string    `json:"workloadName,omitempty"`
}

type SourceStatus struct {
	Enabled  bool   `json:"enabled"`
	Included bool   `json:"included"`
	Reason   string `json:"reason,omitempty"`
}

type PodPerformanceSource struct {
	Cluster   string                                     `json:"cluster"`
	Data      get_pod_performance.PodPerformanceResponse `json:"data,omitempty"`
	Error     string                                     `json:"error,omitempty"`
	Kind      string                                     `json:"kind"`
	Name      string                                     `json:"name"`
	Namespace string                                     `json:"namespace"`
	Workload  string                                     `json:"workload,omitempty"`
}

type PodLogSource struct {
	Cluster   string     `json:"cluster"`
	Data      LogsResult `json:"data,omitempty"`
	Error     string     `json:"error,omitempty"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	Namespace string     `json:"namespace"`
}

type EnvoyConfigDumpSource struct {
	Cluster   string                `json:"cluster"`
	Data      models.EnvoyProxyDump `json:"data,omitempty"`
	Error     string                `json:"error,omitempty"`
	Kind      string                `json:"kind"`
	Name      string                `json:"name"`
	Namespace string                `json:"namespace"`
}

type TargetSummary struct {
	Cluster      string            `json:"cluster"`
	Kind         string            `json:"kind"`
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	ServiceEntry *ServiceEntryInfo `json:"serviceEntry,omitempty"`
	Workloads    []string          `json:"workloads,omitempty"`
}

// ServiceEntryInfo describes the ServiceEntry backing an external service.
// External services have no pods of their own, so this definition is the
// main configuration to inspect when troubleshooting them.
type ServiceEntryInfo struct {
	Hosts      []string `json:"hosts"`
	Location   string   `json:"location,omitempty"`
	Name       string   `json:"name"`
	Namespace  string   `json:"namespace"`
	Resolution string   `json:"resolution,omitempty"`
}

type LogEntry struct {
	Message   string `json:"message,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

type LogsResult struct {
	Entries        []LogEntry `json:"entries,omitempty"`
	LinesTruncated bool       `json:"linesTruncated,omitempty"`
}

type TraceSummary struct {
	DurationMs    float64 `json:"durationMs"`
	HasErrors     bool    `json:"hasErrors"`
	ID            string  `json:"id"`
	RootOperation string  `json:"rootOperation,omitempty"`
	SpansCount    int     `json:"spansCount"`
}

type TracesResult struct {
	Service    string         `json:"service"`
	TotalFound int            `json:"totalFound"`
	Traces     []TraceSummary `json:"traces"`
}

type IstioValidationCheckSummary struct {
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

type IstioObjectValidationSummary struct {
	Checks []IstioValidationCheckSummary `json:"checks,omitempty"`
	Kind   string                        `json:"kind"`
	Name   string                        `json:"name"`
	Valid  bool                          `json:"valid"`
}

type TargetValidationsSummary struct {
	Objects []IstioObjectValidationSummary `json:"objects"`
	Summary string                         `json:"summary,omitempty"`
}

type TargetHealthSummary struct {
	HealthStatus           string `json:"health_status"`
	InboundSuccessRate2xx  string `json:"inbound_success_rate_2xx,omitempty"`
	OutboundSuccessRate2xx string `json:"outbound_success_rate_2xx,omitempty"`
	ReplicasAvailable      *int32 `json:"replicas_available,omitempty"`
	ReplicasDesired        *int32 `json:"replicas_desired,omitempty"`
}

type ObservabilityStackSource struct {
	Component      string `json:"component"`
	ConfigKey      string `json:"configKey"`
	Health         string `json:"health"`
	HealthCheckURL string `json:"healthCheckUrl,omitempty"`
	Error          string `json:"error,omitempty"`
	StatusCode     int    `json:"statusCode,omitempty"`
	URL            string `json:"url,omitempty"`
}

type TroubleshootingSnapshotResponse struct {
	EnvoyConfigDumps   []EnvoyConfigDumpSource                      `json:"envoyConfigDumps,omitempty"`
	Errors             map[string]string                            `json:"errors,omitempty"`
	Graph              *get_mesh_traffic_graph.CompactGraphResponse `json:"graph,omitempty"`
	Health             *TargetHealthSummary                         `json:"health,omitempty"`
	IstioValidations   *TargetValidationsSummary                    `json:"istioValidations,omitempty"`
	Logs               []PodLogSource                               `json:"logs,omitempty"`
	Metrics            *get_metrics.LLMMetricsSummary               `json:"metrics,omitempty"`
	ObservabilityStack *ObservabilityStackSource                    `json:"observabilityStack,omitempty"`
	PodPerformance     []PodPerformanceSource                       `json:"podPerformance,omitempty"`
	Query              TroubleshootingSnapshotArgs                  `json:"query"`
	Sources            map[string]SourceStatus                      `json:"sources"`
	Target             TargetSummary                                `json:"target"`
	Traces             *TracesResult                                `json:"traces,omitempty"`
	Warnings           []string                                     `json:"warnings,omitempty"`
}
