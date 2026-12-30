package get_logs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"time"

	core_v1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/util"
)

const (
	defaultTailLines    = 50
	maxTailLinesReturn  = 200
	maxTailLinesFetch   = 500
	defaultMaxFetchByte = int64(256 * 1024) // hard cap to avoid context/memory blowups
	// defaultRangeWithoutSince is how far back a range starts when only `to` is given.
	defaultRangeWithoutSince = 30 * time.Minute
	// rawLineOverhead is what each line has besides its message: an RFC3339Nano timestamp, a space and a newline.
	rawLineOverhead = int64(len("2006-01-02T15:04:05.000000000Z") + 2)
)

type podLogJSON struct {
	Entries []podLogEntry `json:"entries,omitempty"`
}

type podLogEntry struct {
	Message   string `json:"message,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

func Execute(
	kialiInterface *mcputil.KialiInterface,
	args map[string]any,
) (any, int) {
	if config.IsFeatureDisabled(config.FeatureLogView) {
		return "Pod Logs access is disabled", http.StatusForbidden
	}

	parsed, errMsg, code := parseArgs(args, kialiInterface.Conf)
	if code != http.StatusOK {
		return errMsg, code
	}
	if nsErrMsg, nsCode := mcputil.ValidateNamespaceAccess(kialiInterface.Request.Context(), kialiInterface.BusinessLayer, parsed.Namespace, parsed.ClusterName); nsErrMsg != "" {
		return nsErrMsg + " Cannot retrieve logs.", nsCode
	}

	log.Debugf("[Chat AI][get_logs] ns=%s requested=%s workload=%s pod=%s container=%s tail=%d severity=%v previous=%t cluster=%s",
		parsed.Namespace, parsed.Requested, parsed.Workload, parsed.Pod, parsed.Container, parsed.TailLines, parsed.Severities, parsed.Previous, parsed.ClusterName)

	warnings := []string{}

	// Resolve the input name into an actual pod.
	// FIRST: treat the name as a workload and pick a Running pod that is not "proxy-only".
	// SECOND: if it is not a workload, treat it as a Pod name.
	podName := parsed.Pod
	podModel := (*models.Pod)(nil)

	workloadName := strings.TrimSpace(parsed.Workload)
	if workloadName == "" {
		workloadName = strings.TrimSpace(parsed.Requested)
	}
	if workloadName == "" {
		workloadName = strings.TrimSpace(podName)
	}

	if workloadName != "" {
		res, err := mcputil.ResolvePodFromWorkloadOrPod(
			kialiInterface.Request.Context(),
			kialiInterface.BusinessLayer,
			parsed.ClusterName,
			parsed.Namespace,
			workloadName,
			podName,
			util.Clock.Now(),
			mcputil.ResolvePodOptions{
				PreferRunning:        true,
				PreferNonProxyOnly:   true,
				RequirePods:          false,
				FallbackToPodOnError: false,
			},
		)
		if err != nil {
			return err.Error(), http.StatusInternalServerError
		}
		if res.ResolvedFrom == "workload" && res.Pod != nil && res.PodName != "" {
			warnings = append(warnings, "Resolved input as workload and selected pod: "+res.PodName)
			podName = res.PodName
			podModel = res.Pod
		}
	}

	if podModel == nil {
		podModelResolved, err := kialiInterface.BusinessLayer.Workload.GetPod(parsed.ClusterName, parsed.Namespace, podName)
		if err != nil {
			if k8serrors.IsNotFound(err) {
				return fmt.Sprintf("failed to get pod %s log in namespace %s: %v", podName, parsed.Namespace, err), http.StatusNotFound
			}
			return fmt.Sprintf("failed to get pod %s log in namespace %s: %v", podName, parsed.Namespace, err), http.StatusInternalServerError
		}
		podModel = podModelResolved
	}

	parsed.Pod = podName

	// Determine container candidates. If the first candidate yields no logs, we can try another non-proxy container.
	containerCandidates, cwarnings, code := containerCandidates(parsed.Container, podModel)
	if code != http.StatusOK {
		if len(cwarnings) > 0 {
			// Match kubernetes-mcp-server error style.
			// Example: "failed to get pod a-pod log in namespace ns: container X is not valid for pod a-pod"
			if parsed.Container != "" {
				return fmt.Sprintf("failed to get pod %s log in namespace %s: container %s is not valid for pod %s", parsed.Pod, parsed.Namespace, parsed.Container, parsed.Pod), http.StatusBadRequest
			}
			return fmt.Sprintf("failed to get pod %s log in namespace %s: %s", parsed.Pod, parsed.Namespace, cwarnings[0]), code
		}
		return "invalid container selection", code
	}
	warnings = append(warnings, cwarnings...)

	// If we are filtering, we may want to fetch a little more than we return so we can still provide
	// "last N matching lines" without returning unbounded output.
	fetchTail := parsed.TailLines
	if len(parsed.Severities) > 0 {
		fetchTail = min(maxTailLinesFetch, max(parsed.TailLines*4, parsed.TailLines))
	}

	var fetched []podLogEntry
	truncatedByBytes := false
	// Try containers in order until we get at least one log entry (or run out of candidates).
	for i, c := range containerCandidates {
		parsed.Container = c

		tail := int64(fetchTail)
		limit := defaultMaxFetchByte
		opts := &business.LogOptions{
			LogType: models.LogTypeApp,
			PodLogOptions: core_v1.PodLogOptions{
				Timestamps: true,
				Container:  parsed.Container,
				Previous:   parsed.Previous,
				TailLines:  &tail,
				LimitBytes: &limit,
			},
		}
		if parsed.Since != nil {
			opts.SinceTime = &meta_v1.Time{Time: *parsed.Since}
		}
		if parsed.To != nil {
			// The Kubernetes API has no end time, so the business layer stops reading at
			// since+duration. The tail is applied below instead: a Kubernetes tail would return
			// the newest lines of the whole log, which can all be later than `to`.
			duration := parsed.To.Sub(*parsed.Since)
			opts.Duration = &duration
			opts.TailLines = nil
		}

		rec := httptest.NewRecorder()
		// `workload` and `service` are only needed for waypoint/ztunnel log types. For app logs they are ignored.
		if err := kialiInterface.BusinessLayer.Workload.StreamPodLogs(kialiInterface.Request.Context(), parsed.ClusterName, parsed.Namespace, workloadName, "", parsed.Pod, opts, rec); err != nil {
			// Match kubernetes-mcp-server error style.
			if k8serrors.IsNotFound(err) {
				return fmt.Sprintf("failed to get pod %s log in namespace %s: %v", parsed.Pod, parsed.Namespace, err), http.StatusNotFound
			}
			return fmt.Sprintf("failed to get pod %s log in namespace %s: %v", parsed.Pod, parsed.Namespace, err), http.StatusInternalServerError
		}

		var pl podLogJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &pl); err != nil {
			return fmt.Sprintf("failed to get pod %s log in namespace %s: %v", parsed.Pod, parsed.Namespace, err), http.StatusInternalServerError
		}

		fetched = pl.Entries
		truncatedByBytes = reachedByteCap(fetched, limit)
		if len(fetched) > 0 || i == len(containerCandidates)-1 {
			if i > 0 {
				warnings = append(warnings, "No logs returned for the first selected container; tried another non-proxy container: "+c)
			}
			break
		}
	}

	unfiltered := fetched
	filtered := unfiltered
	if len(parsed.Severities) > 0 {
		filtered = filterEntriesBySeverity(unfiltered, parsed.Severities)
	}
	if len(filtered) > parsed.TailLines {
		filtered = filtered[len(filtered)-parsed.TailLines:]
	}

	// The cap cuts off the newest lines, so the result does not reach the end of what was asked for.
	truncationNote := ""
	if truncatedByBytes {
		truncationNote = fmt.Sprintf("At most the first %d KiB of logs were read", defaultMaxFetchByte/1024)
		if len(unfiltered) > 0 && unfiltered[len(unfiltered)-1].Timestamp != "" {
			truncationNote += ", up to " + unfiltered[len(unfiltered)-1].Timestamp
		}
		truncationNote += ". Later lines may be missing. Use a later since or a shorter range to see them."
	}

	// Match kubernetes-mcp-server `pods_log` output shape: plain text logs.
	// (ToolCallResult content is a single text blob.)
	if len(filtered) == 0 {
		// An empty result from a capped read says nothing about the lines that were not read.
		if truncatedByBytes {
			return LogsResult{LineCount: 0, Logs: "No matching log lines in the part of the log that was read.", RequestedLines: parsed.TailLines, TruncatedByBytes: truncatedByBytes, TruncationNote: truncationNote}, http.StatusOK
		}
		// If there were logs but they didn't match the severity filter, return a truthful message.
		if len(parsed.Severities) > 0 && len(unfiltered) > 0 {
			return LogsResult{LineCount: 0, Logs: "No log lines matched the requested severities within the fetched tail window.", RequestedLines: parsed.TailLines, TruncatedByBytes: truncatedByBytes, TruncationNote: truncationNote}, http.StatusOK
		}
		if parsed.Since != nil {
			return LogsResult{LineCount: 0, Logs: fmt.Sprintf("The pod %s in namespace %s has no log lines in the requested time range", parsed.Pod, parsed.Namespace), RequestedLines: parsed.TailLines, TruncatedByBytes: truncatedByBytes, TruncationNote: truncationNote}, http.StatusOK
		}
		// Keep message aligned with kubernetes-mcp-server core/pods.go behavior.
		return LogsResult{LineCount: 0, Logs: fmt.Sprintf("The pod %s in namespace %s has not logged any message yet", parsed.Pod, parsed.Namespace), RequestedLines: parsed.TailLines, TruncatedByBytes: truncatedByBytes, TruncationNote: truncationNote}, http.StatusOK
	}

	lines := entriesToLines(filtered)
	out := strings.Join(lines, "\n")
	if out != "" {
		out += "\n"
	}
	// If we had warnings (e.g. workload resolution), we keep them in server logs only to preserve the exact pods_log output format.
	_ = warnings

	// Defensive: It's possible to get entries that have neither timestamp nor message (or are whitespace-only),
	// which would render as an empty code block in chat ("no output").
	if strings.TrimSpace(out) == "" {
		return LogsResult{LineCount: 0, Logs: fmt.Sprintf("No log content was returned for pod %s in namespace %s (empty log entries).", parsed.Pod, parsed.Namespace), RequestedLines: parsed.TailLines}, http.StatusOK
	}

	lineCount := len(lines)
	result := LogsResult{LineCount: lineCount, RequestedLines: parsed.TailLines, TruncatedByBytes: truncatedByBytes, TruncationNote: truncationNote}

	if parsed.Format == "plain" {
		result.Logs = out
		return result, http.StatusOK
	}
	// Default: wrap in code block so chat preserves line breaks.
	// Use ~~~ per Kiali prompt requirements.
	result.Logs = "~~~\n" + out + "~~~\n"
	return result, http.StatusOK
}

// reachedByteCap estimates whether the read stopped at limit bytes, from the size the entries had
// in the log. Blank lines and surrounding whitespace are dropped when the log is parsed, so the
// estimate can be somewhat low and a read within 10% of the limit counts as cut off.
func reachedByteCap(entries []podLogEntry, limit int64) bool {
	size := int64(0)
	for _, e := range entries {
		size += int64(len(e.Message)) + rawLineOverhead
	}
	return size >= limit-limit/10
}

func parseArgs(args map[string]any, conf *config.Config) (GetLogsArgs, string, int) {
	out := GetLogsArgs{}

	out.Namespace = mcputil.GetStringArg(args, "namespace")
	// Align with kubernetes-mcp-server `pods_log` naming: `name` + `tail`.
	out.Pod = mcputil.GetStringArg(args, "name")
	out.Workload = mcputil.GetStringArg(args, "workload")
	out.Container = mcputil.GetStringArg(args, "container")
	out.ClusterName = mcputil.GetStringArg(args, "clusterName")
	out.Previous = mcputil.AsBool(args["previous"])
	out.Format = strings.ToLower(mcputil.GetStringArg(args, "format"))
	if out.Format == "" || (out.Format != "plain" && out.Format != "codeblock") {
		out.Format = "codeblock"
	}

	tailLines, tailPresent, tailErr := parseTailArg(args)
	if tailErr != "" {
		// Match kubernetes-mcp-server error shape.
		return out, tailErr, http.StatusBadRequest
	}
	if !tailPresent {
		tailLines = defaultTailLines
	}
	if tailLines > maxTailLinesReturn {
		tailLines = maxTailLinesReturn
	}
	out.TailLines = tailLines

	since, to, err := mcputil.ParseSinceTo(args, util.Clock.Now())
	if err != nil {
		return out, err.Error(), http.StatusBadRequest
	}
	if to != nil && since == nil {
		start := to.Add(-defaultRangeWithoutSince)
		since = &start
	}
	out.Since = since
	out.To = to

	rawSeverity := mcputil.GetStringArg(args, "severity", "severities", "level")
	out.Severities = normalizeSeverities(rawSeverity)

	if out.Namespace == "" {
		return out, "failed to get pod log, missing argument namespace", http.StatusBadRequest
	}

	// Accept either pod or workload. If only workload is provided, treat it as the input name
	// and allow the resolver to pick a concrete pod from that workload.
	if out.Pod == "" && out.Workload != "" {
		out.Pod = out.Workload
	}
	if out.Pod == "" {
		return out, "failed to get pod log, missing argument name", http.StatusBadRequest
	}

	out.Requested = out.Pod
	if out.ClusterName == "" && conf != nil {
		out.ClusterName = conf.KubernetesConfig.ClusterName
	}
	if out.ClusterName == "" {
		return out, "clusterName is required", http.StatusBadRequest
	}

	return out, "", http.StatusOK
}

func parseTailArg(args map[string]any) (int, bool, string) {
	v, ok := args["tail"]
	if !ok || v == nil {
		return 0, false, ""
	}
	var parsed int
	switch t := v.(type) {
	case float64:
		parsed = int(t)
	case int:
		parsed = t
	case int64:
		parsed = int(t)
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return 0, true, "failed to parse tail parameter: expected integer"
		}
		parsed = i
	default:
		return 0, true, fmt.Sprintf("failed to parse tail parameter: expected integer, got %T", v)
	}
	if parsed <= 0 {
		return 0, true, "failed to parse tail parameter: must be a positive integer"
	}
	return parsed, true, ""
}

func containerCandidates(requested string, pod *models.Pod) ([]string, []string, int) {
	containers := allContainerNames(pod)
	if requested != "" {
		for _, c := range containers {
			if c == requested {
				return []string{requested}, nil, http.StatusOK
			}
		}
		return nil, []string{"container not found in pod. available containers: " + strings.Join(containers, ", ")}, http.StatusBadRequest
	}

	// Prefer application containers (non-proxy) by default.
	appContainers := make([]string, 0, len(pod.Containers))
	for _, c := range pod.Containers {
		if c != nil && c.Name != "" {
			appContainers = append(appContainers, c.Name)
		}
	}
	if len(appContainers) == 1 {
		return appContainers, nil, http.StatusOK
	}
	if len(appContainers) > 1 {
		// Return all as candidates (deterministic order) but warn so the model can request a specific one next time.
		return appContainers,
			[]string{"Multiple non-proxy containers found; trying them in order. Available non-proxy containers: " + strings.Join(appContainers, ", ") + ". Provide `container` to choose a specific one."},
			http.StatusOK
	}

	// No non-proxy containers; fall back to istio containers only if unambiguous.
	if len(pod.IstioContainers) == 1 {
		return []string{pod.IstioContainers[0].Name}, []string{"Defaulted to istio container because the pod has no non-istio containers."}, http.StatusOK
	}
	if len(containers) == 1 {
		return []string{containers[0]}, nil, http.StatusOK
	}
	return nil, []string{"container is required when a pod has multiple containers. available containers: " + strings.Join(containers, ", ")}, http.StatusBadRequest
}

func filterEntriesBySeverity(entries []podLogEntry, severities []string) []podLogEntry {
	wantError := slices.Contains(severities, "ERROR")
	wantWarn := slices.Contains(severities, "WARN")

	out := make([]podLogEntry, 0, len(entries))
	for _, e := range entries {
		sev := strings.ToUpper(strings.TrimSpace(e.Severity))
		if wantError && sev == "ERROR" {
			out = append(out, e)
			continue
		}
		if wantWarn && (sev == "WARN" || sev == "WARNING") {
			out = append(out, e)
			continue
		}
	}
	return out
}

func entriesToLines(entries []podLogEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		msg := strings.TrimRight(e.Message, " \t")
		ts := strings.TrimSpace(e.Timestamp)
		switch {
		case ts != "" && msg != "":
			out = append(out, ts+" "+msg)
		case msg != "":
			out = append(out, msg)
		case ts != "":
			out = append(out, ts)
		}
	}
	return out
}

func normalizeSeverities(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '|' || r == ' ' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		up := strings.ToUpper(strings.TrimSpace(p))
		switch up {
		case "ERROR", "ERR":
			up = "ERROR"
		case "WARN", "WARNING":
			up = "WARN"
		default:
			continue
		}
		if !slices.Contains(out, up) {
			out = append(out, up)
		}
	}
	slices.Sort(out)
	return out
}

func allContainerNames(pod *models.Pod) []string {
	out := make([]string, 0, len(pod.Containers)+len(pod.IstioContainers)+len(pod.IstioInitContainers))
	for _, c := range pod.Containers {
		if c != nil && c.Name != "" {
			out = append(out, c.Name)
		}
	}
	for _, c := range pod.IstioContainers {
		if c != nil && c.Name != "" {
			out = append(out, c.Name)
		}
	}
	for _, c := range pod.IstioInitContainers {
		if c != nil && c.Name != "" {
			out = append(out, c.Name)
		}
	}
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
