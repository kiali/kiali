package models

import (
	"regexp"
	"strings"
)

// ProxyVersionComparisonState describes how the reported proxy version compares to its serving control plane.
type ProxyVersionComparisonState string

const (
	// ProxyVersionMatch means the proxy and the control plane serving it report the same Istio version.
	ProxyVersionMatch ProxyVersionComparisonState = "match"
	// ProxyVersionSkew means the proxy and the control plane serving it report different Istio versions.
	// Skew can be supported (for example after an in-place control plane upgrade) and does not by itself
	// mean the proxy is out of sync.
	ProxyVersionSkew ProxyVersionComparisonState = "skew"
	// ProxyVersionUnknown means the versions cannot be compared. Reason says why.
	ProxyVersionUnknown ProxyVersionComparisonState = "unknown"
)

// Reasons why a proxy version comparison is unknown.
const (
	ProxyVersionReasonConflictingIstiodReports   = "conflicting_istiod_reports"
	ProxyVersionReasonIstioAPIDisabled           = "istio_api_disabled"
	ProxyVersionReasonProxyNotConnected          = "proxy_not_connected"
	ProxyVersionReasonProxyVersionMissing        = "proxy_version_unavailable"
	ProxyVersionReasonControlPlaneVersionMissing = "control_plane_version_unavailable"
	ProxyVersionReasonVersionsNotComparable      = "versions_not_comparable"
)

// ProxyVersionComparison compares the Istio version a proxy reports to istiod with the version of the
// control plane that serves it. It is computed once per pod in the backend so that every view agrees.
type ProxyVersionComparison struct {
	// State is one of ProxyVersionMatch, ProxyVersionSkew or ProxyVersionUnknown.
	State ProxyVersionComparisonState `json:"state"`
	// Reason explains an unknown state.
	Reason string `json:"reason,omitempty"`
	// ProxyVersion is the Istio version reported by the proxy (the pilot-agent build), not the image tag.
	ProxyVersion string `json:"proxyVersion,omitempty"`
	// ControlPlaneVersion is the Istio version of the control plane serving the proxy.
	ControlPlaneVersion string `json:"controlPlaneVersion,omitempty"`
	// ControlPlaneRevision is the revision of the control plane serving the proxy.
	ControlPlaneRevision string `json:"controlPlaneRevision,omitempty"`
	// ControlPlaneCluster is the cluster where the control plane serving the proxy runs.
	ControlPlaneCluster string `json:"controlPlaneCluster,omitempty"`
}

// UnknownProxyVersion returns an unknown comparison with the given reason.
func UnknownProxyVersion(reason string) *ProxyVersionComparison {
	return &ProxyVersionComparison{State: ProxyVersionUnknown, Reason: reason}
}

var istioReleaseVersionExpr = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

// releaseVersion returns the "#.#.#" form of an Istio release version, or "" when the
// version is not a plain release (dev, alpha, RC builds or a vendor product version).
func releaseVersion(v string) string {
	m := istioReleaseVersionExpr.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return ""
	}
	return m[1]
}

// CompareProxyVersions returns the comparison state and, when unknown, the reason.
// It compares all three components of plain Istio release versions. A patch difference counts as
// skew, even when Istio supports that skew during an upgrade.
func CompareProxyVersions(proxyVersion, controlPlaneVersion string) (state ProxyVersionComparisonState, reason string) {
	if strings.TrimSpace(proxyVersion) == "" {
		return ProxyVersionUnknown, ProxyVersionReasonProxyVersionMissing
	}
	if strings.TrimSpace(controlPlaneVersion) == "" {
		return ProxyVersionUnknown, ProxyVersionReasonControlPlaneVersionMissing
	}
	proxy, cp := releaseVersion(proxyVersion), releaseVersion(controlPlaneVersion)
	if proxy == "" || cp == "" {
		return ProxyVersionUnknown, ProxyVersionReasonVersionsNotComparable
	}
	if proxy == cp {
		return ProxyVersionMatch, ""
	}
	return ProxyVersionSkew, ""
}
