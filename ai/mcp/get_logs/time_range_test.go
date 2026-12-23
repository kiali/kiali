package get_logs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	core_v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/handlers/authentication"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
)

// logsStart is the time of the first line served by fakeK8sWithTimedLogs.
var logsStart = time.Date(2026, time.March, 9, 8, 0, 0, 0, time.UTC)

// fakeK8sWithTimedLogs serves one line per minute for two hours from logsStart, applying
// SinceTime, TailLines and LimitBytes the way the Kubernetes API does, and records the options it got.
type fakeK8sWithTimedLogs struct {
	*kubetest.FakeK8sClient
	opts    *core_v1.PodLogOptions
	padding string
}

func (c *fakeK8sWithTimedLogs) StreamPodLogs(_ context.Context, namespace, name string, opts *core_v1.PodLogOptions) (io.ReadCloser, error) {
	copied := *opts
	c.opts = &copied

	var lines []string
	for i := 0; i < 120; i++ {
		at := logsStart.Add(time.Duration(i) * time.Minute)
		if opts.SinceTime != nil && at.Before(opts.SinceTime.Time) {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s INFO line at %s%s\n", at.Format(time.RFC3339Nano), at.Format("15:04"), c.padding))
	}
	if opts.TailLines != nil && int(*opts.TailLines) < len(lines) {
		lines = lines[len(lines)-int(*opts.TailLines):]
	}
	out := strings.Join(lines, "")
	if opts.LimitBytes != nil && int64(len(out)) > *opts.LimitBytes {
		out = out[:*opts.LimitBytes]
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func executeWithTimedLogs(t *testing.T, args map[string]any) (*fakeK8sWithTimedLogs, any, int) {
	t.Helper()
	return executeWithPaddedLogs(t, "", args)
}

// executeWithPaddedLogs appends padding to every line, to make the log exceed the byte cap.
func executeWithPaddedLogs(t *testing.T, padding string, args map[string]any) (*fakeK8sWithTimedLogs, any, int) {
	t.Helper()
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"
	config.Set(conf)

	k8s := &fakeK8sWithTimedLogs{padding: padding, FakeK8sClient: kubetest.NewFakeK8sClient(
		kubetest.FakeNamespace("bookinfo"),
		fakePod("bookinfo", "my-pod", "reviews"),
	)}
	businessLayer := buildGetLogsBusinessLayer(t, conf, k8s)
	kialiCache := cache.NewTestingCacheWithClients(t, kubernetes.ConvertFromUserClients(map[string]kubernetes.UserClientInterface{conf.KubernetesConfig.ClusterName: k8s}), *conf)
	clientFactory := kubetest.NewFakeClientFactoryWithClient(conf, k8s)

	req := httptest.NewRequest(http.MethodPost, "http://kiali/api/chat/mcp/get_logs", nil)
	authInfo := map[string]*api.AuthInfo{conf.KubernetesConfig.ClusterName: {Token: k8s.GetToken()}}
	req = req.WithContext(authentication.SetAuthInfoContext(req.Context(), authInfo))

	base := map[string]any{"namespace": "bookinfo", "name": "my-pod", "clusterName": "Kubernetes", "format": "plain"}
	for k, v := range args {
		base[k] = v
	}
	res, code := Execute(&mcputil.KialiInterface{Request: req, BusinessLayer: businessLayer, ClientFactory: clientFactory, KialiCache: kialiCache, Conf: conf}, base)
	return k8s, res, code
}

func TestExecute_SinceAndToReturnTheEndOfTheRange(t *testing.T) {
	k8s, res, code := executeWithTimedLogs(t, map[string]any{
		"since": "2026-03-09T08:10:00Z",
		"to":    "2026-03-09T08:40:00Z",
		"tail":  5,
	})
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.Equal(t, 5, lr.LineCount)
	// The newest lines of the whole log are from 09:59, so a Kubernetes-side tail would
	// have returned nothing in range. The last 5 lines up to 08:40 must come back.
	for _, want := range []string{"08:36", "08:37", "08:38", "08:39", "08:40"} {
		assert.Contains(t, lr.Logs, "line at "+want)
	}
	assert.NotContains(t, lr.Logs, "line at 08:35")
	assert.NotContains(t, lr.Logs, "line at 08:41")

	require.NotNil(t, k8s.opts.SinceTime)
	assert.Equal(t, time.Date(2026, time.March, 9, 8, 10, 0, 0, time.UTC), k8s.opts.SinceTime.UTC())
	assert.Nil(t, k8s.opts.TailLines, "the tail must be applied after the range, not by Kubernetes")
	require.NotNil(t, k8s.opts.LimitBytes, "the byte cap must still apply")
}

func TestExecute_SinceAloneKeepsTheKubernetesTail(t *testing.T) {
	k8s, res, code := executeWithTimedLogs(t, map[string]any{
		"since": "2026-03-09T09:50:00Z",
		"tail":  3,
	})
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.Equal(t, 3, lr.LineCount)
	assert.Contains(t, lr.Logs, "line at 09:59")
	assert.NotContains(t, lr.Logs, "line at 09:56")

	require.NotNil(t, k8s.opts.SinceTime)
	assert.Equal(t, time.Date(2026, time.March, 9, 9, 50, 0, 0, time.UTC), k8s.opts.SinceTime.UTC())
	require.NotNil(t, k8s.opts.TailLines)
	assert.Equal(t, int64(3), *k8s.opts.TailLines)
}

func TestExecute_ToAloneStartsThirtyMinutesEarlier(t *testing.T) {
	k8s, res, code := executeWithTimedLogs(t, map[string]any{
		"to":   "2026-03-09T09:00:00Z",
		"tail": 200,
	})
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.Equal(t, 31, lr.LineCount, "08:30 through 09:00")
	assert.Contains(t, lr.Logs, "line at 08:30")
	assert.Contains(t, lr.Logs, "line at 09:00")
	assert.NotContains(t, lr.Logs, "line at 08:29")
	assert.NotContains(t, lr.Logs, "line at 09:01")
	require.NotNil(t, k8s.opts.SinceTime)
	assert.Equal(t, time.Date(2026, time.March, 9, 8, 30, 0, 0, time.UTC), k8s.opts.SinceTime.UTC())
}

func TestExecute_RangeWithoutLines(t *testing.T) {
	_, res, code := executeWithTimedLogs(t, map[string]any{
		"since": "2026-03-09T07:00:00Z",
		"to":    "2026-03-09T07:30:00Z",
	})
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.Equal(t, 0, lr.LineCount)
	assert.Contains(t, lr.Logs, "no log lines in the requested time range")
}

func TestExecute_InvalidRangeReturnsBadRequest(t *testing.T) {
	cases := map[string]map[string]any{
		"since after to": {"since": "2026-03-09T09:00:00Z", "to": "2026-03-09T08:00:00Z"},
		"invalid to":     {"to": "tomorrow"},
		"invalid since":  {"since": "recently"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, res, code := executeWithTimedLogs(t, args)
			require.Equal(t, http.StatusBadRequest, code)
			assert.Contains(t, res, "bad request")
		})
	}
}

func TestExecute_ByteCapIsReported(t *testing.T) {
	// About 10 KiB a line, so the cap is reached after some 25 of the 61 lines in range.
	padding := " " + strings.Repeat("x", 10*1024)
	args := map[string]any{"since": "2026-03-09T08:00:00Z", "to": "2026-03-09T09:00:00Z", "tail": 1}

	_, res, code := executeWithPaddedLogs(t, padding, args)
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.True(t, lr.TruncatedByBytes)
	assert.Contains(t, lr.TruncationNote, "At most the first 256 KiB")
	assert.NotContains(t, lr.Logs, "line at 09:00")

	args["severity"] = "ERROR"
	_, res, code = executeWithPaddedLogs(t, padding, args)
	require.Equal(t, http.StatusOK, code, res)
	lr = res.(LogsResult)
	assert.True(t, lr.TruncatedByBytes)
	assert.Contains(t, lr.Logs, "in the part of the log that was read")
}

func TestExecute_RangeEndingBeforeTheByteCapIsNotTruncated(t *testing.T) {
	// The whole log exceeds the cap, but the range ends well before it.
	_, res, code := executeWithPaddedLogs(t, " "+strings.Repeat("x", 10*1024), map[string]any{
		"since": "2026-03-09T08:00:00Z",
		"to":    "2026-03-09T08:05:00Z",
	})
	require.Equal(t, http.StatusOK, code, res)
	lr := res.(LogsResult)
	assert.Equal(t, 6, lr.LineCount)
	assert.False(t, lr.TruncatedByBytes)
	assert.Empty(t, lr.TruncationNote)
}

func TestReachedByteCap(t *testing.T) {
	const limit = int64(256 * 1024)
	entries := func(count, messageLength int) []podLogEntry {
		out := make([]podLogEntry, count)
		for i := range out {
			out[i] = podLogEntry{Message: strings.Repeat("x", messageLength), Severity: "INFO", Timestamp: "2026-03-09 08:00:00.000"}
		}
		return out
	}

	assert.False(t, reachedByteCap(nil, limit))
	// 2000 short lines are about 160 KiB in the log, although their JSON is larger than the cap.
	assert.False(t, reachedByteCap(entries(2000, 50), limit))
	// 3190 of these lines fill the cap. Some of them can be blank lines that were dropped.
	assert.True(t, reachedByteCap(entries(3190, 50), limit))
	assert.True(t, reachedByteCap(entries(3000, 50), limit))
	// A single line longer than the cap.
	assert.True(t, reachedByteCap(entries(1, int(limit)-int(rawLineOverhead)), limit))
}

func TestParseSinceToDuration(t *testing.T) {
	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "Kubernetes"

	before := time.Now()
	parsed, msg, code := parseArgs(map[string]any{"namespace": "ns", "name": "pod", "since": "2h"}, conf)
	require.Equal(t, http.StatusOK, code, msg)
	require.NotNil(t, parsed.Since)
	assert.Nil(t, parsed.To)
	assert.WithinDuration(t, before.Add(-2*time.Hour), *parsed.Since, 5*time.Second)
}
