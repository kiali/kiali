#!/bin/bash
##############################################################################
# install-myapp-canary-demo.sh
#
# Argo Rollouts-style workload: app label myapp, Services myapp-stable and
# myapp-canary. Continuous traffic hits myapp-stable so Istio stores spans
# under the destination Service FQDN (ambient waypoint tracing e2e for #10762).
#
##############################################################################

CLIENT_EXE="kubectl"
: ${ARCH:=amd64}
DELETE="false"
DEMO_NS="test-ambient-canary-service"
HACK_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "${HACK_SCRIPT_DIR}/../functions.sh"

while [ $# -gt 0 ]; do
  key="$1"
  case $key in
    -a|--arch)
      ARCH="$2"
      shift;shift
      ;;
    -c|--client)
      CLIENT_EXE="$2"
      shift;shift
      ;;
    -d|--delete)
      DELETE="$2"
      shift;shift
      ;;
    -h|--help)
      cat <<HELPMSG
Valid command line arguments:
  -a|--arch <amd64|ppc64le|s390x>: curl image arch (default: amd64).
  -c|--client: either 'oc' or 'kubectl'
  -d|--delete: either 'true' or 'false'. If 'true' remove the demo namespace.
  -h|--help: this text
HELPMSG
      exit 1
      ;;
    *)
      echo "Unknown argument [$key]. Aborting."
      exit 1
      ;;
  esac
done

CLIENT_EXE="$(which "${CLIENT_EXE}")"
if [ "$?" != "0" ]; then
  echo "You must install the cluster client in your PATH before you can continue"
  exit 1
fi

IS_OPENSHIFT="false"
if [[ "${CLIENT_EXE}" = *"oc" ]]; then
  IS_OPENSHIFT="true"
fi

if [ "${DELETE}" == "true" ]; then
  echo "Deleting myapp stable/canary ambient tracing demo ..."
  ${CLIENT_EXE} delete namespace "${DEMO_NS}" --ignore-not-found
  exit 0
fi

ensure_gateway_api_crds

if [ "${IS_OPENSHIFT}" == "true" ]; then
  ${CLIENT_EXE} new-project "${DEMO_NS}" 2>/dev/null || true
else
  ${CLIENT_EXE} create ns "${DEMO_NS}" 2>/dev/null || true
fi

${CLIENT_EXE} label ns "${DEMO_NS}" istio.io/dataplane-mode=ambient --overwrite

if [ "${ARCH}" == "ppc64le" ] || [ "${ARCH}" == "s390x" ]; then
  CURL_IMAGE="quay.io/curl/curl:8.4.0"
else
  CURL_IMAGE="quay.io/curl/curl:8.16.0"
fi

sed "s|\${CURL_IMAGE}|${CURL_IMAGE}|g" "${HACK_SCRIPT_DIR}/resources/demo-myapp-canary.yaml" | ${CLIENT_EXE} apply -f -
${CLIENT_EXE} apply -f "${HACK_SCRIPT_DIR}/resources/waypoint.yaml" -n "${DEMO_NS}"
${CLIENT_EXE} label ns "${DEMO_NS}" istio.io/use-waypoint=waypoint --overwrite

${CLIENT_EXE} rollout status deployment/myapp -n "${DEMO_NS}" --timeout=180s
${CLIENT_EXE} rollout status deployment/curl-client -n "${DEMO_NS}" --timeout=180s

echo "myapp stable/canary tracing demo ready in namespace [${DEMO_NS}] (waypoint enrolled like other hack/istio/ambient demos)"