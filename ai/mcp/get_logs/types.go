package get_logs

import "time"

// LogsResult wraps log output in a JSON object so the MCP structuredContent
// requirement (must be a JSON object/record) is satisfied.
// LineCount and RequestedLines give the model explicit signals about how many
// lines are included so it reproduces all of them in the final answer.
type LogsResult struct {
	LineCount      int    `json:"line_count"`
	Logs           string `json:"logs"`
	RequestedLines int    `json:"requested_lines"`
	// TruncatedByBytes and TruncationNote tell the model that newer lines were not read.
	TruncatedByBytes bool   `json:"truncated_by_bytes,omitempty"`
	TruncationNote   string `json:"truncation_note,omitempty"`
}

// GetLogsArgs are the supported input parameters. This is echoed back in the response for transparency.
type GetLogsArgs struct {
	ClusterName string `json:"cluster_name,omitempty"`
	Container   string `json:"container,omitempty"`
	// Format controls how logs are returned. "plain" matches kubernetes-mcp-server pods_log (raw text)
	// "codeblock" wraps output in ~~~ fences for readable chat rendering
	Format    string `json:"format,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Pod       string `json:"pod,omitempty"`
	Previous  bool   `json:"previous,omitempty"`
	// Requested is the user-provided name, which can be a Pod name or a Workload name.
	Requested  string   `json:"requested,omitempty"`
	Severities []string `json:"severities,omitempty"`
	// Since and To bound the logs to a time range. Both are nil when no range was requested.
	Since     *time.Time `json:"since,omitempty"`
	TailLines int        `json:"tail_lines,omitempty"`
	To        *time.Time `json:"to,omitempty"`
	Workload  string     `json:"workload,omitempty"`
}

type GetLogsResponse struct {
	Query            GetLogsArgs `json:"query"`
	Lines            []string    `json:"lines,omitempty"`
	ReturnedLines    int         `json:"returned_lines,omitempty"`
	MatchedLines     int         `json:"matched_lines,omitempty"`
	TruncatedByBytes bool        `json:"truncated_by_bytes,omitempty"`
	Warnings         []string    `json:"warnings,omitempty"`
}
