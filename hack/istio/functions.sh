#!/bin/bash
# shellcheck disable=SC2155

# This file contains useful functions which are used in other hack scripts in this dirrectory.

# ensure_gateway_api_crds [version] [context_args]
# Installs Gateway API CRDs if not already present.
# Uses K8S_GATEWAY_API_VERSION if set, else defaults to v1.6.0.
# Uses CLIENT_EXE (kubectl/oc) for cluster operations.
# Optional: version - override (e.g. v1.6.0); context_args - for multicluster (e.g. "--context=kind-dataplane")
ensure_gateway_api_crds() {
  local version="${1:-${K8S_GATEWAY_API_VERSION:-v1.6.0}}"
  local context_args="${2:-}"
  local client="${CLIENT_EXE:-kubectl}"

  if [ -z "${version}" ]; then
    version=$(curl --head --silent "https://github.com/kubernetes-sigs/gateway-api/releases/latest" 2>/dev/null | grep "location: " | awk '{print $2}' | sed "s/.*tag\///g" | tr -d '\r' || echo "v1.5.0")
  fi

  echo "Verifying that Gateway API is installed; if it is not then Gateway API version ${version} will be installed now."
  ${client} get crd gateways.gateway.networking.k8s.io ${context_args} &> /dev/null || \
    { ${client} kustomize "github.com/kubernetes-sigs/gateway-api/config/crd?ref=${version}" | ${client} apply -f - ${context_args}; }
}

# reduce_addon_resources <addon>
# Reads an Istio sample addon manifest (multi-doc YAML stream) on stdin and
# rewrites it on stdout with footprints suited to CI-sized clusters:
#   - prometheus: 15d retention is far more than a CI test run needs (the
#     longest test lookback is 6h); cut it to 6h, cap tsdb size at 1GB, and
#     give the server modest requests plus a memory limit so it cannot grow
#     unbounded on a small runner (multicluster federation on the east
#     cluster doubles its series count).
#   - jaeger: set modest requests and a memory limit — the sample stores
#     traces in badger on an emptyDir with no retention, so over a full test
#     run (100% sampling of continuous demo traffic) its disk and memory
#     grow without bound until the node is pressured.
# All other addons pass through unchanged.
reduce_addon_resources() {
  local addon="$1"
  case "${addon}" in
    prometheus)
      yq 'with(select(.kind == "Deployment" and .metadata.name == "prometheus");
          (.spec.template.spec.containers[] | select(.name == "prometheus-server").args) |=
            (map(sub("--storage\.tsdb\.retention\.time=.*"; "--storage.tsdb.retention.time=6h"))
             + ["--storage.tsdb.retention.size=1GB"]),
          (.spec.template.spec.containers[] | select(.name == "prometheus-server").resources) |=
            {"requests": {"cpu": "100m", "memory": "256Mi"}, "limits": {"memory": "2Gi"}})' -
      ;;
    jaeger)
      yq 'with(select(.kind == "Deployment" and .metadata.name == "jaeger");
          (.spec.template.spec.containers[] | select(.name == "jaeger").resources) |=
            {"requests": {"cpu": "10m", "memory": "128Mi"}, "limits": {"memory": "1Gi"}})' -
      ;;
    *)
      cat
      ;;
  esac
}

# sail_needs_quay_image_hub_override [version]
# True when Sail charts for this Istio version still pin digests at registry.istio.io
# (anonymous pull tokens return 403). Optional version defaults to ISTIO_VERSION.
sail_needs_quay_image_hub_override() {
  local version="${1:-${ISTIO_VERSION:-}}"
  local minor
  minor=$(echo "${version}" | cut -d. -f1-2)
  [[ "${minor}" =~ ^1\.(2[89]|30)$ ]] && [[ "${version}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]]
}

# sail_effective_istio_version_for_images <spec.version from Istio CR>
# Resolves the Istio tag to use for Sail global.hub/tag overrides from the CR version
# Sail will apply. Echoes empty when spec.version is unset (operator default) so callers
# must not pin images from the CLI ISTIO_VERSION alone.
sail_effective_istio_version_for_images() {
  local final_version="$1"
  local cr_minor cli_minor

  if [ -z "${final_version}" ]; then
    return 0
  fi
  if [[ "${final_version}" =~ ^v([0-9]+\.[0-9]+)-latest$ ]]; then
    cr_minor="${BASH_REMATCH[1]}"
    if [[ "${ISTIO_VERSION:-}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]]; then
      cli_minor=$(echo "${ISTIO_VERSION}" | cut -d. -f1-2)
      if [ "${cr_minor}" = "${cli_minor}" ]; then
        echo "${ISTIO_VERSION}"
        return 0
      fi
    fi
    echo "${cr_minor}.0"
    return 0
  fi
  if [[ "${final_version}" =~ ^v([0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?)$ ]]; then
    echo "${BASH_REMATCH[1]}"
  fi
}

# rewrite_registry_istio_images <yaml>
# Istio 1.28-1.31 bookinfo samples pin images to registry.istio.io, which no longer
# issues anonymous pull tokens (403). Mirror to quay.io/sail-dev (same hub as the
# Sail component override in install-istio-via-sail.sh). Echoes the path to apply
# (rewritten copy, or the original when no rewrite is needed). Status messages go
# to stderr so callers can safely capture the path via command substitution.
rewrite_registry_istio_images() {
  local src="$1"
  if [ ! -f "${src}" ]; then
    echo "ERROR: manifest not found: ${src}" >&2
    return 1
  fi
  if grep -q 'registry\.istio\.io/release/' "${src}"; then
    local dest
    dest="$(mktemp "${TMPDIR:-/tmp}/bookinfo-quay.XXXXXX.yaml")"
    if ! sed 's|registry\.istio\.io/release/|quay.io/sail-dev/|g' "${src}" > "${dest}"; then
      rm -f "${dest}"
      echo "ERROR: failed to rewrite ${src}" >&2
      return 1
    fi
    echo "Images in ${src} use registry.istio.io; rewriting hub to quay.io/sail-dev (${dest})" >&2
    echo "${dest}"
  else
    echo "${src}"
  fi
}

# Returns 0 if a smcp in given namespaces contains .spec.mode=ClusterWide, 1 otherwise.
is_cluster_wide() {
  local mode=$(${CLIENT_EXE} get smcp -n ${ISTIO_NAMESPACE} -o=jsonpath='{.items[0].spec.mode}' 2> /dev/null || true)
  if [ "${mode}" = "ClusterWide" ]
    then
      # 0 = true
      return 0
    else
      # 1 = false
      return 1
  fi
}

# Returns 0 if the istio version is greater than specified, 0 otherwise.
is_istio_version_eq_greater_than() {
  local expected_version=$1
  local istio_version=$(${ISTIOCTL} version)
  istio_parsed_version=$(echo "$istio_version" | grep "client version" | awk '{print $3}' | cut -d'-' -f1)

  istio_expected_version=$(echo "$expected_version" | cut -d'-' -f1)

  IFS='.' read -r major minor _patch <<< "$istio_parsed_version"
  IFS='.' read -r major_expected minor_expected _patch_expected <<< "$istio_expected_version"
  IFS=' '
  if [ "${major}" -lt "${major_expected}" ]; then
    return 1
  else
    if [ "${major}" -eq "${major_expected}" ]; then
      if [ "${minor}" -lt "${minor_expected}" ]; then
        return 0
      else
        return 1
      fi
    else
      return 0
    fi
  fi

}
