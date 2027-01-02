package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCompareProxyVersions(t *testing.T) {
	cases := map[string]struct {
		proxy, controlPlane string
		reason              string
		state               ProxyVersionComparisonState
	}{
		"same release":                    {proxy: "1.28.0", controlPlane: "1.28.0", state: ProxyVersionMatch},
		"leading v is ignored":            {proxy: "v1.28.0", controlPlane: "1.28.0", state: ProxyVersionMatch},
		"in-place upgrade skew":           {proxy: "1.27.3", controlPlane: "1.28.0", state: ProxyVersionSkew},
		"patch skew":                      {proxy: "1.28.0", controlPlane: "1.28.1", state: ProxyVersionSkew},
		"proxy version not reported":      {proxy: "", controlPlane: "1.28.0", state: ProxyVersionUnknown, reason: ProxyVersionReasonProxyVersionMissing},
		"control plane version not known": {proxy: "1.28.0", controlPlane: "", state: ProxyVersionUnknown, reason: ProxyVersionReasonControlPlaneVersionMissing},
		"dev build is not comparable":     {proxy: "1.29-dev", controlPlane: "1.28.0", state: ProxyVersionUnknown, reason: ProxyVersionReasonVersionsNotComparable},
		"image digest is not a version": {
			proxy: "ae0042b86a8eb4cbf5c784f24a4ddebfff23e69e972f812aa31f30e800f68954", controlPlane: "1.31.4",
			state: ProxyVersionUnknown, reason: ProxyVersionReasonVersionsNotComparable,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			state, reason := CompareProxyVersions(tc.proxy, tc.controlPlane)
			assert.Equal(t, tc.state, state)
			assert.Equal(t, tc.reason, reason)
		})
	}
}
