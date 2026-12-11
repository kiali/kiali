package troubleshooting

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"
	expiringcache "k8s.io/apimachinery/pkg/util/cache"

	"github.com/kiali/kiali/graph"
)

type trafficFindings struct {
	plaintext  []Problem
	promScrape []Problem
	traffic    []Problem
}

type trafficFindingsCache struct {
	builds  singleflight.Group
	entries *expiringcache.LRUExpireCache
}

// Keep recent findings even if the user leaves the page, without scheduling any graph rebuilds.
var cachedTrafficFindings = trafficFindingsCache{entries: expiringcache.NewLRUExpireCache(128)}

func trafficFindingsKey(options graph.Options, cluster, namespace string, multiCluster bool, latencyThresholdMs int) string {
	// Include all accessible cluster/namespace pairs because neighboring traffic can cross the requested scope.
	requested := slices.Sorted(maps.Keys(options.Namespaces))
	accessible := slices.Sorted(maps.Keys(options.AccessibleNamespaces))
	return fmt.Sprintf("%q/%q/%q/%t/%d/%q/%q", options.SessionID, cluster, namespace, multiCluster, latencyThresholdMs, requested, accessible)
}

func (c *trafficFindingsCache) get(ctx context.Context, key string, timeout time.Duration, analyze func() (trafficFindings, bool)) trafficFindings {
	if cached, ok := c.entries.Get(key); ok {
		return cached.(trafficFindings)
	}

	result := c.builds.DoChan(key, func() (any, error) {
		if cached, ok := c.entries.Get(key); ok {
			return cached, nil
		}
		findings, success := analyze()
		if success {
			c.entries.Add(key, findings, timeout)
		}
		return findings, nil
	})
	select {
	case <-ctx.Done():
		return trafficFindings{}
	case completed := <-result:
		return completed.Val.(trafficFindings)
	}
}
