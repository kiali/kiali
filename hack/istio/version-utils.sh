#!/bin/bash

# Normalizes an Istio version string into "MAJOR.MINOR.PATCH".
# Accepts: "1.28.1", "v1.28.1", "1.28", "1.28-dev", "1.28.1-dev", "1.28.1+meta".
# Returns normalized version on stdout; returns non-zero on failure.
kiali_istio_normalize_version() {
  local raw="${1:-}"
  if [ -z "${raw}" ]; then
    return 1
  fi

  # Strip leading "v" and build metadata suffix.
  local v="${raw#v}"
  v="${v%%+*}"

  # Prefer a strict semver match first.
  if [[ "${v}" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
    printf "%s.%s.%s" "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}"
    return 0
  fi

  # Allow "MAJOR.MINOR" (including "MAJOR.MINOR-dev") and normalize to ".0" patch.
  if [[ "${v}" =~ ^([0-9]+)\.([0-9]+) ]]; then
    printf "%s.%s.0" "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}"
    return 0
  fi

  return 1
}

# Returns 0 if version A is strictly less than version B; 1 if not; 2 on parse error.
kiali_istio_version_lt() {
  local a b
  a="$(kiali_istio_normalize_version "${1:-}")" || return 2
  b="$(kiali_istio_normalize_version "${2:-}")" || return 2

  local a_major a_minor a_patch
  local b_major b_minor b_patch
  IFS='.' read -r a_major a_minor a_patch <<<"${a}"
  IFS='.' read -r b_major b_minor b_patch <<<"${b}"
  IFS=' '

  if (( a_major != b_major )); then
    (( a_major < b_major ))
    return
  fi
  if (( a_minor != b_minor )); then
    (( a_minor < b_minor ))
    return
  fi
  (( a_patch < b_patch ))
}

# Attempts to detect the installed Istio version in the cluster by inspecting the istiod deployment image.
# Prints normalized version (MAJOR.MINOR.PATCH) to stdout.
# Returns non-zero if the version cannot be detected.
kiali_istio_detect_installed_version_from_istiod() {
  local namespace="${1:-istio-system}"

  local image=""
  # Prefer the discovery container, but fall back to the first container.
  image="$(kubectl -n "${namespace}" get deploy istiod -o jsonpath='{.spec.template.spec.containers[?(@.name=="discovery")].image}' 2>/dev/null || true)"
  if [ -z "${image}" ]; then
    image="$(kubectl -n "${namespace}" get deploy istiod -o jsonpath='{.spec.template.spec.containers[0].image}' 2>/dev/null || true)"
  fi
  if [ -z "${image}" ]; then
    return 1
  fi

  # If the image is pinned by digest, we likely don't have a tag to parse.
  if [[ "${image}" == *@sha256:* ]]; then
    return 1
  fi

  # Extract tag (part after last ':'). If no tag, fail.
  local tag="${image##*:}"
  if [ "${tag}" = "${image}" ]; then
    return 1
  fi

  kiali_istio_normalize_version "${tag}"
}

# Resolves the Istio version used for tracing.use_waypoint_name.
# Prefer the installed control plane (istiod image tag). Sail maps a pinned patch
# (e.g. v1.31.4) to v1.31-latest, which may install a newer patch (e.g. 1.31.5).
# Falls back to ISTIO_VERSION when istiod cannot be read. Prints version on stdout.
kiali_istio_resolve_version_for_tracing() {
  local namespace="${1:-istio-system}"
  local detected=""
  if detected="$(kiali_istio_detect_installed_version_from_istiod "${namespace}" 2>/dev/null)"; then
    if [ -n "${ISTIO_VERSION:-}" ]; then
      local pinned=""
      pinned="$(kiali_istio_normalize_version "${ISTIO_VERSION}" 2>/dev/null || true)"
      if [ -n "${pinned}" ] && [ "${pinned}" != "${detected}" ]; then
        echo "INFO: Using installed Istio version ${detected} for tracing config (ISTIO_VERSION=${pinned} differs, e.g. Sail vMINOR-latest)" >&2
      fi
    fi
    echo "${detected}"
    return 0
  fi

  if [ -n "${ISTIO_VERSION:-}" ]; then
    kiali_istio_normalize_version "${ISTIO_VERSION}"
    return $?
  fi

  echo "ERROR: Unable to detect Istio from istiod and ISTIO_VERSION is not set." >&2
  return 1
}

# Returns 0 if version is within [min, max) i.e. min <= version < max.
kiali_istio_version_in_range() {
  ! kiali_istio_version_lt "${1}" "${2}" && kiali_istio_version_lt "${1}" "${3}"
}

# Returns "true" or "false" for whether Kiali should set
# external_services.tracing.use_waypoint_name for the given Istio version.
#
# Ambient waypoint span attribution history:
# - < 1.28: attributed to the waypoint proxy name
# - 1.28.x / 1.29.x: destination service FQHN (istio/istio#57024)
# - 1.30.0–1.30.8, 1.31.0–1.31.4, 1.32.0: regression back to waypoint name (#58688)
# - >= 1.30.9 / 1.31.5 / 1.32.1 (and later minors): destination service FQHN again (#62981)
#
# Prints true|false on stdout. Returns 2 on parse error.
kiali_istio_tracing_use_waypoint_name() {
  local version
  version="$(kiali_istio_normalize_version "${1:-}")" || return 2

  # Pre-1.28: traces attributed to waypoint proxy name.
  if kiali_istio_version_lt "${version}" "1.28.0"; then
    echo "true"
    return 0
  fi

  # Regression window (#58688), fixed by #62981 in patch releases below.
  local range
  for range in "1.30.0 1.30.9" "1.31.0 1.31.5" "1.32.0 1.32.1"; do
    if kiali_istio_version_in_range "${version}" ${range}; then
      echo "true"
      return 0
    fi
  done

  echo "false"
}

_kiali_istio_assert_eq() {
  local got="${1}"
  local want="${2}"
  local msg="${3:-}"
  if [ "${got}" != "${want}" ]; then
    echo "ASSERT FAILED: ${msg} got='${got}' want='${want}'" >&2
    return 1
  fi
}

_kiali_istio_assert_true() {
  local rc="${1}"
  local msg="${2:-}"
  if [ "${rc}" -ne 0 ]; then
    echo "ASSERT FAILED: ${msg} (expected true)" >&2
    return 1
  fi
}

_kiali_istio_assert_false() {
  local rc="${1}"
  local msg="${2:-}"
  if [ "${rc}" -eq 0 ]; then
    echo "ASSERT FAILED: ${msg} (expected false)" >&2
    return 1
  fi
}

# Self-test when executed directly:
#   hack/istio/version-utils.sh
if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  set -euo pipefail

  _kiali_istio_assert_eq "$(kiali_istio_normalize_version "v1.27.3")" "1.27.3" "normalize v-prefixed"
  _kiali_istio_assert_eq "$(kiali_istio_normalize_version "1.27-dev")" "1.27.0" "normalize dev minor"
  _kiali_istio_assert_eq "$(kiali_istio_normalize_version "1.28")" "1.28.0" "normalize major.minor"
  _kiali_istio_assert_eq "$(kiali_istio_normalize_version "1.28.1+meta")" "1.28.1" "normalize build metadata"

  rc=0
  kiali_istio_version_lt "1.27.9" "1.28.0" || rc=$?
  _kiali_istio_assert_true "$rc" "1.27.9 < 1.28.0"
  rc=0
  kiali_istio_version_lt "1.28.0" "1.28.0" || rc=$?
  _kiali_istio_assert_false "$rc" "1.28.0 < 1.28.0"
  rc=0
  kiali_istio_version_lt "1.29.0" "1.28.0" || rc=$?
  _kiali_istio_assert_false "$rc" "1.29.0 < 1.28.0"

  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.27.9")" "true" "pre-1.28 needs waypoint name"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.28.0")" "false" "1.28 uses service FQHN"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.29.1")" "false" "1.29 uses service FQHN"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.30.0")" "true" "1.30.0 regression"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.30.8")" "true" "1.30.8 still regression"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.30.9")" "false" "1.30.9 fixed (#62981)"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.31.4")" "true" "1.31.4 still regression"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.31.5")" "false" "1.31.5 fixed (#62981)"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.32.0")" "true" "1.32.0 still regression"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.32.1")" "false" "1.32.1 fixed (#62981)"
  _kiali_istio_assert_eq "$(kiali_istio_tracing_use_waypoint_name "1.33.0")" "false" "1.33+ uses service FQHN"

  echo "OK"
fi

