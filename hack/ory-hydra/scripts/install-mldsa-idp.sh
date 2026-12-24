#!/bin/bash

# Builds, pushes and deploys the ML-DSA test OpenID provider (mldsa-idp).
#
# The provider is a tiny OpenID Connect server that signs its id_tokens with
# ML-DSA-65 and serves HTTPS with an ML-DSA-signed certificate. It is used by the
# openid-test molecule scenario to exercise Kiali's post-quantum support
# (OSSM-17295) end-to-end. It is deployed alongside Hydra - Hydra remains the IdP
# for the classical (RS256) part of the test; mldsa-idp serves the ML-DSA part on
# its own NodePort (30968).
#
# All key material (ML-DSA-65 CA, serving cert, token signing key) is generated
# at provider startup. The CA is published at https://<host>:30968/ca.pem.
#
# Supported cluster types: minikube (image pushed to the minikube insecure
# registry), kind (image loaded into the kind node) and OpenShift (image pushed
# to the internal registry, exposed through a passthrough Route).

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Default values
CLUSTER_IP=""
KUBECTL_CMD="kubectl"
CLUSTER_TYPE="minikube"
KIND_NAME="ci"
KIND_EXE="kind"
NAMESPACE="ory"
IMAGE_TAG="dev"
DORP=""

helpmsg() {
  cat <<HELP
This script deploys the mldsa-idp test OpenID provider.

Options:

-ci|--cluster-ip <ip>
    Cluster IP address (minikube or kind). Used for the certificate SAN,
    the nip.io issuer URL and the minikube registry push.
    Required.

-ce|--client-exe <path>
    The full path to the 'kubectl' command.
    Default: kubectl

-ct|--cluster-type <type>
    Cluster type: 'minikube', 'kind' or 'openshift'.
    Default: minikube

-kn|--kind-name <name>
    Kind cluster name (kind only).
    Default: ci

-ke|--kind-exe <path>
    The full path to the 'kind' command (kind only).
    Default: kind

-n|--namespace <namespace>
    Namespace to deploy the provider into.
    Default: ory

-it|--image-tag <tag>
    Tag for the built image. A unique tag avoids stale-image problems with
    imagePullPolicy=IfNotPresent on repeated runs.
    Default: dev

-d|--dorp <docker|podman>
    Container tool to use. Default: auto-detect (podman first).

-h|--help
    Show this help.
HELP
}

# Process command line arguments
while [[ $# -gt 0 ]]; do
  key="$1"
  case $key in
    -ci|--cluster-ip)        CLUSTER_IP="$2";       shift;shift; ;;
    -ce|--client-exe)        KUBECTL_CMD="$2";      shift;shift; ;;
    -ct|--cluster-type)      CLUSTER_TYPE="$2";     shift;shift; ;;
    -kn|--kind-name)         KIND_NAME="$2";        shift;shift; ;;
    -ke|--kind-exe)          KIND_EXE="$2";         shift;shift; ;;
    -n|--namespace)          NAMESPACE="$2";        shift;shift; ;;
    -it|--image-tag)         IMAGE_TAG="$2";        shift;shift; ;;
    -d|--dorp)               DORP="$2";             shift;shift; ;;
    -h|--help)               helpmsg;               exit 0       ;;
    *) echo "Unknown argument: [$1]. Aborting."; helpmsg; exit 1 ;;
  esac
done

if [[ -z "${CLUSTER_IP}" && "${CLUSTER_TYPE}" != "openshift" ]]; then
  echo "ERROR: --cluster-ip is required"
  exit 1
fi

if [[ -z "${DORP}" ]]; then
  if command -v podman &> /dev/null; then
    DORP=podman
  elif command -v docker &> /dev/null; then
    DORP=docker
  else
    echo "ERROR: neither podman nor docker found"
    exit 1
  fi
fi

if [[ "${CLUSTER_TYPE}" == "openshift" ]]; then
  # The provider is exposed through a Route with passthrough TLS (it serves its
  # own ML-DSA certificate), so the issuer URL is the route host on the
  # standard https port.
  OPENSHIFT_APPS_DOMAIN=$(${KUBECTL_CMD} get ingresses.config.openshift.io cluster -o jsonpath='{.spec.domain}' 2>/dev/null)
  if [[ -z "${OPENSHIFT_APPS_DOMAIN}" ]]; then
    echo "ERROR: cannot determine the OpenShift apps domain"
    exit 1
  fi
  MLDSA_ROUTE_HOST="mldsa-idp-${NAMESPACE}.${OPENSHIFT_APPS_DOMAIN}"
  ISSUER_URL="https://${MLDSA_ROUTE_HOST}"
elif [[ "${CLUSTER_TYPE}" == "kind" ]]; then
  NIPIP_HOSTNAME=$(echo -n "${CLUSTER_IP}" | sed 's/\./-/g')
  ISSUER_URL="https://${NIPIP_HOSTNAME}.nip.io:30968"
else
  NIPIP_HOSTNAME=$(echo -n "${CLUSTER_IP}" | sed 's/\./-/g')
  ISSUER_URL="https://${NIPIP_HOSTNAME}.nip.io:30968"
fi

if [[ "${CLUSTER_TYPE}" == "kind" ]]; then
  # Use a fully-qualified image name: an unqualified name like "mldsa-idp:tag"
  # is normalized differently by docker (docker.io/library/...) and podman
  # (localhost/...), so the name in the archive would not always match what the
  # pod references and kubelet would attempt a registry pull instead of using
  # the image loaded into the kind node. The "localhost/" prefix is stable
  # across both providers.
  IDP_IMAGE="localhost/mldsa-idp:${IMAGE_TAG}"
else
  IDP_IMAGE="mldsa-idp:${IMAGE_TAG}"
fi

echo "=== Deploying mldsa-idp (ML-DSA test OpenID provider) ==="
echo "Cluster type: ${CLUSTER_TYPE}"
echo "Issuer URL: ${ISSUER_URL}"
echo "Image: ${IDP_IMAGE}"
echo "Container tool: ${DORP}"
echo ""

# Build the image
echo "Building image..."
${DORP} build -t "${IDP_IMAGE}" "${SCRIPT_DIR}/../mldsa-idp"

# Make the image available to the cluster
if [[ "${CLUSTER_TYPE}" == "kind" ]]; then
  echo "Loading image into kind cluster ${KIND_NAME}..."
  MLDSA_IDP_TAR="$(mktemp /tmp/mldsa-idp-XXXXXX.tar)"
  ${DORP} save -o "${MLDSA_IDP_TAR}" "${IDP_IMAGE}"
  ${KIND_EXE} load image-archive "${MLDSA_IDP_TAR}" --name "${KIND_NAME}"
  rm -f "${MLDSA_IDP_TAR}"
  REGISTRY_IMAGE="${IDP_IMAGE}"
elif [[ "${CLUSTER_TYPE}" == "openshift" ]]; then
  # OpenShift: push to the internal image registry through its default route,
  # then reference the image by its in-cluster service path.
  # Create the namespace first: the image push below targets a repository in
  # this namespace, which the registry will not accept until it exists. When
  # invoked from crc-openshift.sh Hydra has already created it; standalone runs
  # need it created here.
  ${KUBECTL_CMD} create namespace ${NAMESPACE} --dry-run=client -o yaml | ${KUBECTL_CMD} apply -f -
  echo "Logging in to the OpenShift image registry..."
  ${KUBECTL_CMD} registry login
  REGISTRY_ROUTE=$(${KUBECTL_CMD} get route default-route -n openshift-image-registry -o jsonpath='{.spec.host}' 2>/dev/null)
  if [[ -z "${REGISTRY_ROUTE}" ]]; then
    echo "ERROR: cannot determine the image registry default route. Is the registry exposed? (oc patch configs.imageregistry cluster --type merge --patch '{\"spec\":{\"defaultRoute\":true}}')"
    exit 1
  fi
  echo "Pushing image to the OpenShift registry: ${REGISTRY_ROUTE}/${NAMESPACE}/mldsa-idp:${IMAGE_TAG}"
  ${DORP} tag "${IDP_IMAGE}" "${REGISTRY_ROUTE}/${NAMESPACE}/mldsa-idp:${IMAGE_TAG}"
  if [[ "${DORP}" == "docker" ]]; then
    docker push "${REGISTRY_ROUTE}/${NAMESPACE}/mldsa-idp:${IMAGE_TAG}"
  else
    podman push --tls-verify=false "${REGISTRY_ROUTE}/${NAMESPACE}/mldsa-idp:${IMAGE_TAG}"
  fi
  REGISTRY_IMAGE="image-registry.openshift-image-registry.svc:5000/${NAMESPACE}/mldsa-idp:${IMAGE_TAG}"
else
  # minikube: push to the registry addon. The push goes through the external
  # (<ip>:5000) endpoint, but the pod must reference the image as localhost:5000
  # so kubelet pulls it through the node-local registry proxy - containerd only
  # accepts plain HTTP from localhost registries.
  echo "Pushing image to the minikube registry..."
  ${DORP} tag "${IDP_IMAGE}" "${CLUSTER_IP}:5000/${IDP_IMAGE}"
  if [[ "${DORP}" == "docker" ]]; then
    docker push "${CLUSTER_IP}:5000/${IDP_IMAGE}"
  else
    podman push --tls-verify=false "${CLUSTER_IP}:5000/${IDP_IMAGE}"
  fi
  REGISTRY_IMAGE="localhost:5000/${IDP_IMAGE}"
fi

# Create the namespace if it doesn't exist
${KUBECTL_CMD} create namespace ${NAMESPACE} --dry-run=client -o yaml | ${KUBECTL_CMD} apply -f -

# Apply the manifests with the placeholders resolved
echo "Applying manifests..."
if [[ "${CLUSTER_TYPE}" == "openshift" ]]; then
  sed -e "s|__IMAGE__|${REGISTRY_IMAGE}|" \
      -e "s|__ISSUER__|${ISSUER_URL}|" \
      -e "s|__ROUTE_HOST__|${MLDSA_ROUTE_HOST}|" \
      "${SCRIPT_DIR}/../manifests/mldsa-idp-openshift.yaml" | ${KUBECTL_CMD} apply -f -
else
  sed -e "s|__IMAGE__|${REGISTRY_IMAGE}|" \
      -e "s|__ISSUER__|${ISSUER_URL}|" \
      -e "s|__CLUSTER_IP__|${CLUSTER_IP}|" \
      "${SCRIPT_DIR}/../manifests/mldsa-idp.yaml" | ${KUBECTL_CMD} apply -f -
fi

# Wait for the deployment to be ready
echo "Waiting for mldsa-idp deployment to be ready..."
${KUBECTL_CMD} rollout status deployment/mldsa-idp -n ${NAMESPACE} --timeout=180s

# Verify the OIDC endpoints are reachable.
#
# On minikube/kind the plain-HTTP NodePort (30969) is probed instead of the
# HTTPS endpoint: the provider serves ONLY an ML-DSA certificate, and a host
# whose TLS stack predates ML-DSA (OpenSSL < 3.5 - e.g. GitHub ubuntu runners)
# fails the TLS handshake itself, which curl -k cannot bypass. The plain-HTTP
# port exists for exactly this kind of harness.
#
# On OpenShift there is no plain-HTTP Route; the rollout status check above
# already gates readiness, so the HTTPS probe is informational only.
if [[ "${CLUSTER_TYPE}" == "openshift" ]]; then
  VERIFY_URL="${ISSUER_URL}/.well-known/openid-configuration"
  VERIFY_MODE="warn"
else
  VERIFY_URL="http://${NIPIP_HOSTNAME}.nip.io:30969/.well-known/openid-configuration"
  VERIFY_MODE="fail"
fi

echo "Verifying mldsa-idp endpoints are accessible (${VERIFY_URL})..."
VERIFY_OK="false"
for i in {1..30}; do
  if curl -s "${VERIFY_URL}" > /dev/null 2>&1; then
    echo "mldsa-idp OIDC endpoint is accessible!"
    VERIFY_OK="true"
    break
  fi
  echo "Waiting for mldsa-idp endpoint... (attempt $i/30)"
  sleep 2
done
if [ "${VERIFY_OK}" != "true" ]; then
  if [ "${VERIFY_MODE}" == "fail" ]; then
    echo "ERROR: mldsa-idp OIDC endpoint is not accessible!"
    exit 1
  fi
  echo "WARNING: could not verify the mldsa-idp HTTPS endpoint from this host."
  echo "This is expected on hosts whose OpenSSL does not support ML-DSA; the"
  echo "deployment readiness was already confirmed by the rollout status check."
fi

echo ""
echo "mldsa-idp deployment complete!"
echo "  Issuer URL: ${ISSUER_URL}"
echo "  CA certificate: ${ISSUER_URL}/ca.pem"
echo ""
echo "Next steps:"
echo "1. Fetch the CA certificate and distribute it to Kiali (the molecule"
echo "   openid-test scenario does this via the kiali-cabundle ConfigMap)."
