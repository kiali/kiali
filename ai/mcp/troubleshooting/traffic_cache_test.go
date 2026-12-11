package troubleshooting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	expiringcache "k8s.io/apimachinery/pkg/util/cache"
	clocktesting "k8s.io/utils/clock/testing"

	"github.com/kiali/kiali/graph"
)

func TestTrafficFindingsCache(t *testing.T) {
	clock := clocktesting.NewFakeClock(time.Now())
	cache := trafficFindingsCache{entries: expiringcache.NewLRUExpireCacheWithClock(8, clock)}
	options := graph.Options{
		TelemetryOptions: graph.TelemetryOptions{
			AccessibleNamespaces: graph.AccessibleNamespaces{"east:bookinfo": {}, "west:bookinfo": {}},
			Namespaces:           graph.NamespaceInfoMap{"bookinfo": {}},
			SessionID:            "session-one",
		},
	}
	key := trafficFindingsKey(options, "east", "", true, 1000)
	findings := trafficFindings{traffic: []Problem{{ID: "slow-traffic"}}}
	builds := 0
	build := func() (trafficFindings, bool) {
		builds++
		return findings, builds > 1
	}

	require.Equal(t, findings, cache.get(t.Context(), key, time.Minute, build))
	require.Equal(t, findings, cache.get(t.Context(), key, time.Minute, build))
	require.Equal(t, findings, cache.get(t.Context(), key, time.Minute, build))
	require.Equal(t, 2, builds, "a failed build is retried, then the successful result is reused")

	clock.Step(time.Minute + time.Second)
	require.Equal(t, findings, cache.get(t.Context(), key, time.Minute, build))
	require.Equal(t, 3, builds, "an expired result is rebuilt on demand")

	options.SessionID = "session-two"
	otherSession := trafficFindingsKey(options, "east", "", true, 1000)
	require.Equal(t, findings, cache.get(t.Context(), otherSession, time.Minute, build))
	require.Equal(t, 4, builds, "a different session cannot reuse the result")

	delete(options.AccessibleNamespaces, "west:bookinfo")
	reducedAccess := trafficFindingsKey(options, "east", "", true, 1000)
	require.Equal(t, findings, cache.get(t.Context(), reducedAccess, time.Minute, build))
	require.Equal(t, 5, builds, "a change in namespace access invalidates the result")

	namespaceScan := trafficFindingsKey(options, "east", "bookinfo", true, 1000)
	require.NotEqual(t, reducedAccess, namespaceScan)
	require.NotEqual(t, reducedAccess, trafficFindingsKey(options, "west", "", true, 1000))
}
