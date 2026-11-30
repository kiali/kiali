#!/bin/bash

#
# Refer to the --help output for a description of this script and its available options.
#

# Get the directory where this script is located
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

infomsg() {
  if [ -z "${1}" ]; then
    echo
  else
    if [ "${1}" == "-n" ]; then
      echo -n "[INFO] ${2}"
    else
      echo "[INFO] ${1}"
    fi
  fi
}

helpmsg() {
  cat <<HELP
This script will run the Kiali molecule tests within a KinD cluster.
It tests the latest published images, but has options to allow you to test dev images
built from specified branches, thus allowing you to test PRs and other dev builds.
These require both podman and docker installed on your local system to run since
the molecule tests do not support docker and support for podman in kind is
experimental. The molecule tests will run with podman against the kind cluster
running with docker.

You can use this as a cronjob to test Kiali periodically.

Options:

-at|--all-tests <tests>
    Space-separated list of all the molecule tests to be run.
    Note that this list may not be the tests that are actually run - see --skip-tests.
    Default: <all tests in kiali-operator repo /molecule directory>

-ce <path to kubectl>
    The full path to the 'kubectl' command. If relative path, assumes it is in PATH.
    Default: kubectl

-ci <true|false>
    Run in continuous-integration mode. Verbose logs will be printed to stdout. (default: false).
    Default: false

-dorp|--docker-or-podman <docker|podman>
    What to use when building images.
    Default: docker

-gcp|--git-clone-protocol <git|https>
    Determine what protocol to use when git cloning the repos.
    If you want to upload logs (-ul true), you must set this to "git".
    Default: git

-hb|--helm-branch <branch name>
    The helm-chart branch to clone.
    Default: master

-he|--hydra-enabled <true|false>
    If true, install Ory Hydra for OpenID Connect support in the KinD cluster.
    If not explicitly set, this will be automatically set to false if neither
    openid-test nor header-auth-test will be run (based on --all-tests and --skip-tests).
    Default: false (or auto-determined based on tests to run)

-hf|--helm-fork <name>
    The helm-chart fork to clone.
    Default: kiali/helm-charts

-ii|--install-istio <true|false>
    If true, an Istio control plane will be installed
    in 'istio-system' namespace if one does not already exist.
    If false, and no Istio is installed, this script aborts.
    If you elect to install Istio, you can indicate which
    Istio version you want via -iv option.
    Default: true

-ir|--irc-room <irc room name>
    The libera IRC room to send the results message.
    Set to "" to not send any message.
    Default: kiali-molecule-tests

-iv|--istio-version <#.#.#>
    The version of Istio you want to install.
    This option is ignored if -ii is false.
    If not specified, the latest version of Istio is installed.
    Default: <the latest release>

-ke|--kind-exe <path to KinD executable>
    The full path to the 'kind' command. If relative path, assumes it is in PATH.
    Default: kind

-kb|--kiali-branch <branch name>
    The kiali branch to clone.
    Default: master

-kf|--kiali-fork <name>
    The kiali fork to clone.
    Default: kiali/kiali

-kob|--kiali-operator-branch <branch name>
    The kiali-operator branch to clone.
    Default: master

-kof|--kiali-operator-fork <name>
    The kiali-operator fork to clone.
    Default: kiali/kiali-operator

-lb|--logs-branch <branch name>
    The logs branch to clone.
    Default: kind

-lf|--logs-fork <name>
    The logs fork/org to clone.
    Default: jmazzitelli

-lpn|--logs-project-name <name>
    The project name within the logs fork/org to clone.
    Default: kiali-molecule-test-logs

-oe|--olm-enabled <true|false>
    If true, install OLM into the cluster. If true, this will also force --operator-installer
    to a value of "skip" and the latest Kiali Operator will be installed via OLM.
    Default: false

-oi|--operator-installer <helm|skip>
    How the operator is to be installed by the molecule tests. It is either installed
    via helm or the installation is skipped entirely. Use "skip" if you installed the
    operator yourself (say, via OLM) and you want the molecule tests to use it rather
    than to install its own operator.
    Default: helm

-ov|--olm-version <version>
    Defines the version of OLM to test with. This is ignored if --olm-enabled=false.
    Default: latest

-rc|--rebuild-cluster <true|false>
    If true, any existing cluster will be destroyed and a new one will be rebuilt.
    Default: false

-rt|--run-tests <true|false>
    If true, molecule tests will be executed after setup is complete.
    If false, the script will only set up the environment (cluster, images, etc.) but skip test execution.
    Default: true

-sd|--src-dir <directory>
    Where the git source repositories will be cloned.
    Default: /tmp/KIALI-GIT-KIND

-st|--skip-tests <tests>
    Space-separated list of all the molecule tests to be skipped.
    Default: <tests that are unable to be run>

-sv|--spec-version <version>
    When the molecule tests create Kiali CR resources, this will be the value of
    the spec.version field. This effectively is how you can test different
    playbooks in the operator.

-udi|--use-dev-images <true|false>
    If true, the tests will use locally built dev images of Kiali and the operator.
    When using dev images, this script will attempt to build and push dev images
    into your cluster. If your environment is not set up for development
    (e.g. you do not have Go installed), then this script will fail.
    If false, the cluster will simply pull the 'latest' images published on quay.io.
    Default: false

-ul|--upload-logs <true|false>
    If you want to upload the logs to the git repo, set this to true.
    Otherwise, set this to false. The logs will remain on the local machine,
    but will not be committed to the remote git repo.
    If the IRC message will be sent, you can at least be told if there were
    failures during any one of the tests.
    Default: false
HELP
}

# process command line arguments
while [[ $# -gt 0 ]]; do
  key="$1"
  case $key in
    -at|--all-tests)              ALL_TESTS="$2";             shift;shift; ;;
    -ce|--client-exe)             CLIENT_EXE="$2";            shift;shift; ;;
    -ci)                          CI="$2";                    shift;shift; ;;
    -dorp|--docker-or-podman)     DORP="$2";                  shift;shift; ;;
    -gcp|--git-clone-protocol)    GIT_CLONE_PROTOCOL="$2";    shift;shift; ;;
    -hb|--helm-branch)            HELM_BRANCH="$2";           shift;shift; ;;
    -h|--help)                    helpmsg;                    exit 1       ;;
    -he|--hydra-enabled)          HYDRA_ENABLED="$2"; HYDRA_ENABLED_USER_SET="true"; shift;shift; ;;
    -hf|--helm-fork)              HELM_FORK="$2";             shift;shift; ;;
    -ii|--install-istio)          INSTALL_ISTIO="$2";         shift;shift; ;;
    -ir|--irc-room)               IRC_ROOM="$2";              shift;shift; ;;
    -iv|--istio-version)          ISTIO_VERSION="$2";         shift;shift; ;;
    -ke|--kind-exe)               KIND_EXE="$2";              shift;shift; ;;
    -kb|--kiali-branch)           KIALI_BRANCH="$2";          shift;shift; ;;
    -kf|--kiali-fork)             KIALI_FORK="$2";            shift;shift; ;;
    -kob|--kiali-operator-branch) KIALI_OPERATOR_BRANCH="$2"; shift;shift; ;;
    -kof|--kiali-operator-fork)   KIALI_OPERATOR_FORK="$2";   shift;shift; ;;
    -lb|--logs-branch)            LOGS_BRANCH="$2";           shift;shift; ;;
    -lf|--logs-fork)              LOGS_FORK="$2";             shift;shift; ;;
    -lpn|--logs-project-name)     LOGS_PROJECT_NAME="$2";     shift;shift; ;;
    -oe|--olm-enabled)            OLM_ENABLED="$2";           shift;shift; ;;
    -oi|--operator-installer)     OPERATOR_INSTALLER="$2";    shift;shift; ;;
    -ov|--olm-version)            OLM_VERSION="$2";           shift;shift; ;;
    -rc|--rebuild-cluster)        REBUILD_CLUSTER="$2";       shift;shift; ;;
    -rt|--run-tests)              RUN_TESTS="$2";             shift;shift; ;;
    -sd|--src-dir)                SRC="$2";                   shift;shift; ;;
    -st|--skip-tests)             SKIP_TESTS="$2";            shift;shift; ;;
    -sv|--spec-version)           SPEC_VERSION="$2";          shift;shift; ;;
    -udi|--use-dev-images)        USE_DEV_IMAGES="$2";        shift;shift; ;;
    -ul|--upload-logs)            UPLOAD_LOGS="$2";           shift;shift; ;;
    *) echo "Unknown argument: [$key]. Aborting."; helpmsg; exit 1 ;;
  esac
done

# abort on any error
set -e

# set up some of our defaults
CLIENT_EXE=${CLIENT_EXE:-kubectl}
KIND_EXE=${KIND_EXE:-kind}
SRC="${SRC:-/tmp/KIALI-GIT-KIND}"
# Force DORP to docker for KinD (KinD only works with Docker, not Podman)
DORP="docker"
GIT_CLONE_PROTOCOL="${GIT_CLONE_PROTOCOL:-git}"
OLM_ENABLED="${OLM_ENABLED:-false}"
OLM_VERSION="${OLM_VERSION:-latest}"
REBUILD_CLUSTER="${REBUILD_CLUSTER:-false}"

CLIENT_EXE="$(which ${CLIENT_EXE} 2>/dev/null || echo "invalid kubectl: ${CLIENT_EXE}")"
KIND_EXE="$(which ${KIND_EXE} 2>/dev/null || echo "invalid kind: ${KIND_EXE}")"

KIND_NAME="${KIND_NAME:-ci}"
CI="${CI:-false}"

if [ "${OLM_ENABLED}" == "true" ] && [ "${OPERATOR_INSTALLER}" != "skip" ]; then
  infomsg "OLM is enabled; forcing --operator-installer to 'skip' so the operator installed via OLM is used."
  OPERATOR_INSTALLER="skip"
fi

# if you want to test code from different forks and/or branches, set them here
HELM_FORK="${HELM_FORK:-kiali/helm-charts}"
HELM_BRANCH="${HELM_BRANCH:-master}"
KIALI_FORK="${KIALI_FORK:-kiali/kiali}"
KIALI_BRANCH="${KIALI_BRANCH:-master}"
KIALI_OPERATOR_FORK="${KIALI_OPERATOR_FORK:-kiali/kiali-operator}"
KIALI_OPERATOR_BRANCH="${KIALI_OPERATOR_BRANCH:-master}"

# details about the github repo where the logs are to be stored
LOGS_PROJECT_NAME="${LOGS_PROJECT_NAME:-kiali-molecule-test-logs}"
LOGS_FORK="${LOGS_FORK:-jmazzitelli}"
LOGS_BRANCH="${LOGS_BRANCH:-kind}"

LOGS_LOCAL_DIRNAME="${LOGS_PROJECT_NAME}"
LOGS_LOCAL_DIRNAME_ABS="${SRC}/${LOGS_LOCAL_DIRNAME}"
LOGS_LOCAL_SUBDIR="molecule-tests-$(date +'%Y-%m-%d_%H-%M-%S')"
LOGS_LOCAL_SUBDIR_ABS="${LOGS_LOCAL_DIRNAME_ABS}/${LOGS_LOCAL_SUBDIR}"
LOGS_LOCAL_RESULTS="${LOGS_LOCAL_SUBDIR_ABS}/results.log"
LOGS_GITHUB_HTTPS_BASE="https://github.com/${LOGS_FORK}/${LOGS_PROJECT_NAME}/tree/${LOGS_BRANCH}"
LOGS_GITHUB_HTTPS_SUBDIR="${LOGS_GITHUB_HTTPS_BASE}/${LOGS_LOCAL_SUBDIR}"
LOGS_GITHUB_HTTPS_RESULTS="${LOGS_GITHUB_HTTPS_SUBDIR}/results.log"

# The github git clone locations
GITHUB_PROTOCOL_GIT="git@github.com:"
GITHUB_PROTOCOL_HTTPS="https://github.com/"
HELM_GITHUB_GITCLONE_GIT="${GITHUB_PROTOCOL_GIT}${HELM_FORK}.git"
HELM_GITHUB_GITCLONE_HTTPS="${GITHUB_PROTOCOL_HTTPS}${HELM_FORK}.git"
KIALI_GITHUB_GITCLONE_GIT="${GITHUB_PROTOCOL_GIT}${KIALI_FORK}.git"
KIALI_GITHUB_GITCLONE_HTTPS="${GITHUB_PROTOCOL_HTTPS}${KIALI_FORK}.git"
KIALI_OPERATOR_GITHUB_GITCLONE_GIT="${GITHUB_PROTOCOL_GIT}${KIALI_OPERATOR_FORK}.git"
KIALI_OPERATOR_GITHUB_GITCLONE_HTTPS="${GITHUB_PROTOCOL_HTTPS}${KIALI_OPERATOR_FORK}.git"
LOGS_GITHUB_GITCLONE_GIT="${GITHUB_PROTOCOL_GIT}${LOGS_FORK}/${LOGS_PROJECT_NAME}.git"
LOGS_GITHUB_GITCLONE_HTTPS="${GITHUB_PROTOCOL_HTTPS}${LOGS_FORK}/${LOGS_PROJECT_NAME}.git"

# the libera IRC room where notifications are to be sent (allow the user to set this to "" via -ir option)
IRC_ROOM="${IRC_ROOM-kiali-molecule-tests}"

# Only if this is set to "true" will the logs be committed and pushed to the git repo
UPLOAD_LOGS="${UPLOAD_LOGS:-false}"

# Only if this is set to "true" will Istio be installed if it is missing
INSTALL_ISTIO="${INSTALL_ISTIO:-true}"

# Only if this is set to "true" will Hydra be installed for OIDC support
HYDRA_ENABLED="${HYDRA_ENABLED:-false}"

# Determines if we should build and push dev images
USE_DEV_IMAGES="${USE_DEV_IMAGES:-false}"

# Determines what Kiali CR spec.version the tests should use
SPEC_VERSION="${SPEC_VERSION:-default}"

# Determines whether to run molecule tests or just do setup
RUN_TESTS="${RUN_TESTS:-true}"

# Auto-disable Hydra if neither openid-test nor header-auth-test will run
# Only do this if HYDRA_ENABLED was not explicitly set by the user
if [ -z "${HYDRA_ENABLED_USER_SET}" ]; then
  HYDRA_NEEDED="false"

  # Check if either openid-test or header-auth-test is in ALL_TESTS (if ALL_TESTS is specified)
  if [ ! -z "${ALL_TESTS}" ]; then
    if echo "${ALL_TESTS}" | grep -qE "(^|[[:space:]])(openid-test|header-auth-test)([[:space:]]|$)"; then
      HYDRA_NEEDED="true"
    fi
  else
    # If ALL_TESTS is not specified, all tests will run by default, so Hydra is needed
    HYDRA_NEEDED="true"
  fi

  # Check if both openid-test and header-auth-test are in SKIP_TESTS
  if [ ! -z "${SKIP_TESTS}" ]; then
    OPENID_SKIPPED="false"
    HEADER_AUTH_SKIPPED="false"
    if echo "${SKIP_TESTS}" | grep -qE "(^|[[:space:]])openid-test([[:space:]]|$)"; then
      OPENID_SKIPPED="true"
    fi
    if echo "${SKIP_TESTS}" | grep -qE "(^|[[:space:]])header-auth-test([[:space:]]|$)"; then
      HEADER_AUTH_SKIPPED="true"
    fi
    # If both tests are skipped, Hydra is not needed
    if [ "${OPENID_SKIPPED}" == "true" ] && [ "${HEADER_AUTH_SKIPPED}" == "true" ]; then
      HYDRA_NEEDED="false"
    fi
  fi

  # Set HYDRA_ENABLED based on whether Hydra is needed
  if [ "${HYDRA_NEEDED}" == "false" ]; then
    HYDRA_ENABLED="false"
  else
    HYDRA_ENABLED="true"
  fi
fi

# print out our settings for debug purposes
cat <<EOM
=== SETTINGS ===
ALL_TESTS=$ALL_TESTS
CLIENT_EXE=$CLIENT_EXE
DORP=$DORP
GIT_CLONE_PROTOCOL=$GIT_CLONE_PROTOCOL
HELM_BRANCH=$HELM_BRANCH
HELM_FORK=$HELM_FORK
HYDRA_ENABLED=$HYDRA_ENABLED
INSTALL_ISTIO=$INSTALL_ISTIO
IRC_ROOM=$IRC_ROOM
ISTIO_VERSION=$ISTIO_VERSION
KIALI_BRANCH=$KIALI_BRANCH
KIALI_FORK=$KIALI_FORK
KIALI_OPERATOR_BRANCH=$KIALI_OPERATOR_BRANCH
KIALI_OPERATOR_FORK=$KIALI_OPERATOR_FORK
KIND_EXE=$KIND_EXE
KIND_NAME=$KIND_NAME
LOGS_GITHUB_GITCLONE_GIT=$LOGS_GITHUB_GITCLONE_GIT
LOGS_GITHUB_GITCLONE_HTTPS=$LOGS_GITHUB_GITCLONE_HTTPS
LOGS_GITHUB_HTTPS_RESULTS=$LOGS_GITHUB_HTTPS_RESULTS
LOGS_GITHUB_HTTPS_SUBDIR=$LOGS_GITHUB_HTTPS_SUBDIR
LOGS_LOCAL_RESULTS=$LOGS_LOCAL_RESULTS
LOGS_LOCAL_SUBDIR=$LOGS_LOCAL_SUBDIR
LOGS_LOCAL_SUBDIR_ABS=$LOGS_LOCAL_SUBDIR_ABS
LOGS_PROJECT_NAME=$LOGS_PROJECT_NAME
OLM_ENABLED=$OLM_ENABLED
OLM_VERSION=$OLM_VERSION
OPERATOR_INSTALLER=$OPERATOR_INSTALLER
REBUILD_CLUSTER=$REBUILD_CLUSTER
RUN_TESTS=$RUN_TESTS
SKIP_TESTS=$SKIP_TESTS
SPEC_VERSION=$SPEC_VERSION
SRC=$SRC
UPLOAD_LOGS=$UPLOAD_LOGS
USE_DEV_IMAGES=$USE_DEV_IMAGES
CI=$CI
=== SETTINGS ===
EOM

if [ "${GIT_CLONE_PROTOCOL}" == "git" ]; then
  HELM_GITHUB_GITCLONE="${HELM_GITHUB_GITCLONE_GIT}"
  KIALI_GITHUB_GITCLONE="${KIALI_GITHUB_GITCLONE_GIT}"
  KIALI_OPERATOR_GITHUB_GITCLONE="${KIALI_OPERATOR_GITHUB_GITCLONE_GIT}"
  LOGS_GITHUB_GITCLONE="${LOGS_GITHUB_GITCLONE_GIT}"
elif [ "${GIT_CLONE_PROTOCOL}" == "https" ]; then
  HELM_GITHUB_GITCLONE="${HELM_GITHUB_GITCLONE_HTTPS}"
  KIALI_GITHUB_GITCLONE="${KIALI_GITHUB_GITCLONE_HTTPS}"
  KIALI_OPERATOR_GITHUB_GITCLONE="${KIALI_OPERATOR_GITHUB_GITCLONE_HTTPS}"
  LOGS_GITHUB_GITCLONE="${LOGS_GITHUB_GITCLONE_HTTPS}"
  if [ "${UPLOAD_LOGS}" == "true" ]; then
    infomsg "The git clone protocol (-gcp) must be 'git' when upload logs is enabled (-ul true)."
    exit 1
  fi
else
  infomsg "The git clone protocol must be one of 'git' or 'https'. It was [${GIT_CLONE_PROTOCOL}]"
  exit 1
fi

infomsg "Create a clean github repo location"
if [ "${SRC}" == "" ]; then
  infomsg "SRC is empty - aborting"
  exit 1
fi
if [ "${LOGS_PROJECT_NAME}" == "" ]; then
  infomsg "LOGS_PROJECT_NAME is empty - aborting"
  exit 1
fi
# Fix permissions on any root-owned or read-only files before cleanup
if [ -d "${SRC}" ]; then
  infomsg "Fixing permissions on ${SRC} to allow cleanup..."
  docker run --rm -v ${SRC}:/data alpine sh -c "chmod -R u+w /data 2>/dev/null; chown -R $(id -u):$(id -g) /data 2>/dev/null" || true
fi
test -d ${SRC}/helm-charts && rm -rf ${SRC}/helm-charts
test -d ${SRC}/kiali-operator && rm -rf ${SRC}/kiali-operator
test -d ${SRC}/kiali && rm -rf ${SRC}/kiali
test -d ${SRC}/${LOGS_PROJECT_NAME:-invalid} && [ "${SRC}/${LOGS_PROJECT_NAME}" != "/" ] && rm -rf ${SRC}/${LOGS_PROJECT_NAME:-invalid}
mkdir -p ${SRC}

infomsg "Make sure everything exists"
test -x $CLIENT_EXE || (infomsg "kubectl executable [$CLIENT_EXE] is missing"; exit 1)
test -x $KIND_EXE || (infomsg "kind executable [$KIND_EXE] is missing"; exit 1)
test -d $SRC || (infomsg "Directory to git clone the repos [$SRC] is missing"; exit 1)
which $DORP > /dev/null || (infomsg "[$DORP] is not in the PATH"; exit 1)

infomsg "Clone github repos in [$SRC] to make sure we have the latest tests and scripts"

cd ${SRC} || exit

if [ "$CI" != "true" ]; then
  infomsg "Cloning logs repo [${LOGS_FORK}/${LOGS_PROJECT_NAME}:${LOGS_BRANCH}] from [${LOGS_GITHUB_GITCLONE}]..."
  git clone --single-branch --branch ${LOGS_BRANCH} ${LOGS_GITHUB_GITCLONE} ${LOGS_PROJECT_NAME}
fi

infomsg "Cloning helm-charts [${HELM_FORK}:${HELM_BRANCH}] from [${HELM_GITHUB_GITCLONE}]..."
git clone --single-branch --branch ${HELM_BRANCH} ${HELM_GITHUB_GITCLONE} helm-charts

infomsg "Cloning kiali [${KIALI_FORK}:${KIALI_BRANCH}] from [${KIALI_GITHUB_GITCLONE}]..."
git clone --single-branch --branch ${KIALI_BRANCH} ${KIALI_GITHUB_GITCLONE} kiali

infomsg "Cloning kiali-operator [${KIALI_OPERATOR_FORK}:${KIALI_OPERATOR_BRANCH}] from [${KIALI_OPERATOR_GITHUB_GITCLONE}]..."
git clone --single-branch --branch ${KIALI_OPERATOR_BRANCH} ${KIALI_OPERATOR_GITHUB_GITCLONE} kiali-operator

ln -s ${SRC}/kiali-operator kiali/operator
cd kiali || exit

# TODO kind doesn't work with podman
#if [ "${DORP}" == "podman" ]; then
#  export KIND_EXPERIMENTAL_PROVIDER=podman
#fi

if [ "${REBUILD_CLUSTER}" == "true" ]; then
  infomsg "Destroying any existing cluster to ensure a new one will be rebuilt."
  ${KIND_EXE} delete cluster --name ${KIND_NAME}

  # Stop and remove kind-registry if it exists
  if docker ps -a --format '{{.Names}}' | grep -q '^kind-registry$'; then
    infomsg "Removing kind-registry container..."
    docker kill kind-registry 2>/dev/null || true
    docker rm kind-registry 2>/dev/null || true
  fi

  # Force disconnect all containers from the kind network and delete it
  infomsg "Cleaning up docker network 'kind'..."
  for container in $(docker network inspect kind -f '{{range .Containers}}{{.Name}} {{end}}' 2>/dev/null); do
    infomsg "Disconnecting container ${container} from kind network"
    docker network disconnect -f kind ${container} 2>/dev/null || true
  done
  docker network rm kind 2>/dev/null || true
  infomsg "Docker network 'kind' removed for clean rebuild"

  # Clean up temp directories to ensure fresh state
  if [ -d "${SRC}" ]; then
    infomsg "Cleaning up temp directories in ${SRC}..."
    docker run --rm -v ${SRC}:/data alpine sh -c "chmod -R u+w /data 2>/dev/null; chown -R $(id -u):$(id -g) /data 2>/dev/null" || true
    rm -rf ${SRC}/kiali/_output 2>/dev/null || true
    rm -rf ${SRC}/kiali-operator/_output 2>/dev/null || true
  fi
  infomsg "Clean rebuild environment ready"
fi

if ${KIND_EXE} get kubeconfig --name ${KIND_NAME} > /dev/null 2>&1; then
  infomsg "Kind cluster named [${KIND_NAME}] already exists - it will be used as-is"
  # If Hydra is enabled and cluster exists, we need to determine the certs path
  if [ "${HYDRA_ENABLED}" == "true" ]; then
    # Use deterministic IP selection (lowest cluster node IP) to match certificate generation logic
    KIND_CLUSTER_IP=$(docker network inspect kind | jq -r '.[0].Containers | to_entries | map(select(.value.Name | test("-(control-plane|worker)$"))) | map(.value.IPv4Address | split("/")[0]) | sort | .[0]')
    KIND_CLUSTER_IP_DASHED=$(echo -n ${KIND_CLUSTER_IP} | sed 's/\./-/g')
    KUBE_HOSTNAME="${KIND_CLUSTER_IP_DASHED}.nip.io"
    CERTS_PATH="${SRC}/kiali/_output/hydra/ssl_${KUBE_HOSTNAME}"
    infomsg "Will use certificates from: ${CERTS_PATH}/ssl"
  fi
else
  infomsg "Kind cluster to be created with name [${KIND_NAME}]"
  if [ "${HYDRA_ENABLED}" == "true" ]; then
    # KinD requires OIDC config at cluster creation, but we need actual IP for certificates.
    # Solution: create cluster twice - first to get IP, second with proper OIDC config.
    infomsg "Creating initial cluster to determine actual cluster IP..."
    hack/start-kind.sh --name ${KIND_NAME} --enable-image-registry true --enable-keycloak false --enable-hydra false

    # Extract actual cluster IP and create nip.io hostname for certificates
    # Use the lowest cluster node IP (control-plane or worker) to avoid race condition where
    # they may get assigned IPs non-deterministically. Exclude registry container.
    KIND_CLUSTER_IP=$(docker network inspect kind | jq -r '.[0].Containers | to_entries | map(select(.value.Name | test("-(control-plane|worker)$"))) | map(.value.IPv4Address | split("/")[0]) | sort | .[0]')
    KIND_CLUSTER_IP_DASHED=$(echo -n ${KIND_CLUSTER_IP} | sed 's/\./-/g')
    KUBE_HOSTNAME="${KIND_CLUSTER_IP_DASHED}.nip.io"

    HYDRA_PATH="${SRC}/kiali/_output/hydra"
    CERTS_PATH="${HYDRA_PATH}/ssl_${KUBE_HOSTNAME}"
    mkdir -p ${CERTS_PATH}

    # Generate certificates for nip.io hostname (matches test expectations)
    infomsg "Generating Hydra certificates for actual cluster IP: ${KIND_CLUSTER_IP} (${KUBE_HOSTNAME})"
    bash hack/ory-hydra/scripts/gencert.sh --hostname "${KUBE_HOSTNAME}" --cluster-ip "${KIND_CLUSTER_IP}" --cert-dir "${CERTS_PATH}/ssl"
    [ "$?" != "0" ] && infomsg "ERROR: Failed to generate certificates for Hydra" && exit 1
    openssl x509 -in ${CERTS_PATH}/ssl/cert.pem -out ${CERTS_PATH}/ssl/hydra-ca.pem 2>/dev/null || cp ${CERTS_PATH}/ssl/cert.pem ${CERTS_PATH}/ssl/hydra-ca.pem
    HYDRA_ISSUER_URI="https://${KUBE_HOSTNAME}:30967"
    infomsg "Hydra certificates generated. Issuer URI: ${HYDRA_ISSUER_URI}"

    # Recreate cluster with OIDC configuration using the generated certificates
    infomsg "Recreating cluster with OIDC configuration for Hydra..."
    ${KIND_EXE} delete cluster --name ${KIND_NAME}
    hack/start-kind.sh --name ${KIND_NAME} --enable-image-registry true --enable-keycloak false --enable-hydra true --hydra-certs-dir "${CERTS_PATH}/ssl" --hydra-issuer-uri "${HYDRA_ISSUER_URI}"

    # Validate that the predicted cluster IP matches the actual cluster IP
    infomsg "Validating that predicted cluster IP matches actual cluster IP..."
    # Use same logic as prediction: lowest cluster node IP (control-plane or worker)
    ACTUAL_CLUSTER_IP=$(docker network inspect kind | jq -r '.[0].Containers | to_entries | map(select(.value.Name | test("-(control-plane|worker)$"))) | map(.value.IPv4Address | split("/")[0]) | sort | .[0]')
    infomsg "Predicted cluster IP: ${KIND_CLUSTER_IP}"
    infomsg "Actual cluster IP: ${ACTUAL_CLUSTER_IP}"

    if [ "${KIND_CLUSTER_IP}" != "${ACTUAL_CLUSTER_IP}" ]; then
      infomsg "ERROR: IP mismatch! Predicted [${KIND_CLUSTER_IP}] but actual [${ACTUAL_CLUSTER_IP}]"
      infomsg "This will cause OIDC authentication to fail since certificates were generated for the wrong IP."
      infomsg "The molecule test would fail, so stopping here to save time."
      exit 1
    else
      infomsg "SUCCESS: IP prediction is correct! Both predicted and actual IPs are [${KIND_CLUSTER_IP}]"
    fi
  else
    hack/start-kind.sh --name ${KIND_NAME} --enable-image-registry true --enable-keycloak false --enable-hydra false
  fi
fi

# Install Hydra with pre-generated certificates (API server already configured for OIDC)
# Only install if Hydra is not already installed (to support cluster reuse)
if [ "${HYDRA_ENABLED}" == "true" ]; then
  HYDRA_DEPLOYMENT_COUNT=$(${CLIENT_EXE} get deployment -n ory -l app.kubernetes.io/name=hydra --ignore-not-found -o name 2>/dev/null | wc -l)
  if [ "${HYDRA_DEPLOYMENT_COUNT}" -gt 0 ]; then
    infomsg "Hydra deployment already exists - skipping installation"
  else
    infomsg "Installing Ory Hydra for OpenID Connect support..."
    ${SCRIPT_DIR}/install-hydra-kind.sh --kind-exe "${KIND_EXE}" --kind-name "${KIND_NAME}" --client-exe "${CLIENT_EXE}" --certs-dir "${CERTS_PATH}/ssl"
    [ "$?" != "0" ] && infomsg "ERROR: Failed to install Hydra" && exit 1
  fi
else
  infomsg "Hydra installation is disabled."
fi

if [ "${USE_DEV_IMAGES}" == "true" ]; then
  infomsg "Dev images are to be tested. Will prepare them now."

  infomsg "Building dev image (backend and frontend)..."
  make -e CLIENT_EXE="${CLIENT_EXE}" -e DORP="${DORP}" clean build-ui build test

  infomsg "Pushing the images into the cluster..."
  make -e CLIENT_EXE="${CLIENT_EXE}" -e DORP="${DORP}" -e CLUSTER_TYPE="kind" -e KIND="${KIND_EXE}" -e KIND_NAME="${KIND_NAME}" cluster-push
else
  infomsg "Will test the latest published images"
fi

# if requested, install OLM and the Kiali Operator via OLM
if [ "${OLM_ENABLED}" == "true" ]; then
  if [ "${OLM_VERSION}" == "latest" ]; then
    # Try for 2 hours (120 attempts * 60 seconds)
    curl_output=""
    OLM_VERSION=""
    for i in {1..120}; do
      infomsg "Attempt $i/120: Attempting to get the latest OLM version from GitHub..."

      # Try to get the releases from GitHub
      curl_output=$(curl -s https://api.github.com/repos/operator-framework/operator-lifecycle-manager/releases 2>/dev/null)
      curl_exit_code=$?

      # Check if curl succeeded
      if [ $curl_exit_code -ne 0 ]; then
        if [ $i -lt 120 ]; then
          infomsg "Retry $i/120: curl command failed with exit code [$curl_exit_code], retrying in 60 seconds..."
          sleep 60
        fi
        continue
      fi

      # Check if we got a non-empty response
      if [ -z "$curl_output" ]; then
        if [ $i -lt 120 ]; then
          infomsg "Retry $i/120: curl returned empty response, retrying in 60 seconds..."
          sleep 60
        fi
        continue
      fi

      # Check if the response looks like valid JSON (basic check)
      if ! echo "$curl_output" | grep -q '"tag_name"'; then
        if [ $i -lt 120 ]; then
          infomsg "Retry $i/120: curl response does not contain expected JSON structure, retrying in 60 seconds..."
          sleep 60
        fi
        continue
      fi

      # Try to extract the OLM version
      OLM_VERSION_TEMP="$(echo "$curl_output" | grep "tag_name" | sed -e 's/.*://' -e 's/ *"//' -e 's/",//' | grep -v "snapshot" | sort -t "." -k 1.2g,1 -k 2g,2 -k 3g | tail -n 1)"

      # Check if version extraction succeeded
      if [ -z "${OLM_VERSION_TEMP}" ]; then
        if [ $i -lt 120 ]; then
          infomsg "Retry $i/120: failed to extract latest OLM version from GitHub response, retrying in 60 seconds..."
          sleep 60
        fi
        continue
      fi

      # If we got here, everything worked
      OLM_VERSION="${OLM_VERSION_TEMP}"
      infomsg "Successfully obtained latest OLM version from GitHub: ${OLM_VERSION}"
      break
    done

    # Final check - if we still don't have a version after all retries, fail
    if [ -z "${OLM_VERSION}" ]; then
      infomsg "Failed to obtain the latest OLM version from GitHub after 120 attempts over 2 hours."
      exit 1
    else
      infomsg "Github reports the latest OLM version is: ${OLM_VERSION}"
    fi
  else
      infomsg "Using the specified OLM version: ${OLM_VERSION}"
  fi

  # Download the OLM install script with retry logic (2 hours, 60 seconds between retries)
  infomsg "Downloading OLM install script..."
  for i in {1..120}; do
    olm_install_script=""
    infomsg "Attempt $i/120: Downloading OLM install script from GitHub..."

    # Try to download the OLM install script
    olm_install_script=$(curl -sL https://github.com/operator-framework/operator-lifecycle-manager/releases/download/${OLM_VERSION}/install.sh 2>/dev/null)
    curl_exit_code=$?

    # Check if curl succeeded
    if [ $curl_exit_code -ne 0 ]; then
      if [ $i -lt 120 ]; then
        infomsg "Retry $i/120: curl command failed with exit code [$curl_exit_code], retrying in 60 seconds..."
        sleep 60
      fi
      continue
    fi

    # Check if we got a non-empty response
    if [ -z "$olm_install_script" ]; then
      if [ $i -lt 120 ]; then
        infomsg "Retry $i/120: curl returned empty response, retrying in 60 seconds..."
        sleep 60
      fi
      continue
    fi

    # Check if the response looks like a valid shell script (basic check)
    if ! echo "$olm_install_script" | grep -q "#!/bin/bash\|#!/bin/sh\|bash\|kubectl"; then
      if [ $i -lt 120 ]; then
        infomsg "Retry $i/120: downloaded content does not appear to be a valid shell script, retrying in 60 seconds..."
        sleep 60
      fi
      continue
    fi

    # If we got here, everything worked
    infomsg "Successfully downloaded OLM install script from GitHub"
    break
  done

  # Final check - if we still don't have the script after all retries, fail
  if [ -z "${olm_install_script:-}" ]; then
    infomsg "Failed to download OLM install script from GitHub after 120 attempts over 2 hours."
    exit 1
  fi

  # Install cert-manager (required by OLM v0.36.0+ for metrics TLS certificates)
  if ! ${CLIENT_EXE} get crd certificates.cert-manager.io > /dev/null 2>&1; then
    infomsg "Installing cert-manager (required by OLM for TLS certificate management)..."
    CERT_MANAGER_VERSION="v1.19.1"
    ${CLIENT_EXE} apply -f https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml
    [ "$?" != "0" ] && infomsg "ERROR: Failed to install cert-manager" && exit 1

    infomsg "Waiting for cert-manager CRDs to be established..."
    ${CLIENT_EXE} wait --for condition=established --timeout=300s crd certificates.cert-manager.io
    ${CLIENT_EXE} wait --for condition=established --timeout=300s crd issuers.cert-manager.io

    infomsg "Waiting for cert-manager deployments to be ready..."
    ${CLIENT_EXE} wait --for condition=available --timeout=300s --all --namespace cert-manager deployments

    infomsg "cert-manager ${CERT_MANAGER_VERSION} is installed."
  else
    infomsg "cert-manager is already installed - skipping installation"
  fi

  # force the install.sh script to go through our client executable when it executes kubectl commands
  kubectl() {
    ${CLIENT_EXE} "$@"
  }
  export CLIENT_EXE
  export -f kubectl

  # Run the downloaded script (no retry - fail immediately if it fails)
  infomsg "Running OLM install script..."
  echo "$olm_install_script" | bash -s ${OLM_VERSION}
  [ "$?" != "0" ] && infomsg "ERROR: Failed to install OLM" && exit 1
  unset -f kubectl

  infomsg "OLM ${OLM_VERSION} is installed."

  infomsg "Installing Kiali Operator via OLM"
  for i in {1..60}; do ${CLIENT_EXE} create -f https://operatorhub.io/install/stable/kiali.yaml && break || { [ "$i" -lt 60 ] && infomsg "Retry $i/60: Attempting to install Kiali Operator subscription, retrying in 60 seconds..." && sleep 60; }; done || { infomsg "Error: Cannot install Kiali Operator subscription."; exit 1; }

  infomsg -n "Waiting for Kiali CRD to be created."
  timeout 1h bash -c "until ${CLIENT_EXE} get crd kialis.kiali.io >& /dev/null; do echo -n '.' ; sleep 3; done"
  infomsg

  infomsg "Waiting for Kiali CRD to be established."
  ${CLIENT_EXE} wait --for condition=established --timeout=300s crd kialis.kiali.io

  infomsg -n "Waiting for operator to be created."
  timeout 1h bash -c 'until [ -n "$(${CLIENT_EXE} get --namespace operators -o name deployments)" ]; do echo -n "." ; sleep 2; done'
  infomsg

  infomsg "Waiting for deployments to start up in the operators namespace."
  ${CLIENT_EXE} wait --for condition=available --timeout=300s --all --namespace operators deployments

  infomsg "Configuring the Kiali operator to allow ad hoc images, ad hoc namespaces, and changes to security context."
  operator_namespace="$(${CLIENT_EXE} get deployments --all-namespaces  | grep kiali-operator | cut -d ' ' -f 1)"
  infomsg "Kiali operator namespace: [${operator_namespace}]"
  csv_name="$(${CLIENT_EXE} -n ${operator_namespace} get csv -o name | grep kiali)"
  if [ -z "${csv_name}" ]; then
    infomsg "ERROR: Kiali CSV not found in namespace [${operator_namespace}]"
    exit 1
  fi
  csv_env_names="$(${CLIENT_EXE} -n ${operator_namespace} get ${csv_name} -o jsonpath='{.spec.install.spec.deployments[0].spec.template.spec.containers[0].env[*].name}')"
  for env_name in ALLOW_AD_HOC_KIALI_NAMESPACE ALLOW_AD_HOC_KIALI_IMAGE ALLOW_AD_HOC_CONTAINERS ALLOW_SECURITY_CONTEXT_OVERRIDE; do
    env_index="$(echo "${csv_env_names}" | tr ' ' '\n' | nl -ba | awk -v name="${env_name}" '$2 == name {print $1; exit}')"
    if [ -n "${env_index}" ]; then
      env_index=$((env_index - 1))
      ${CLIENT_EXE} -n ${operator_namespace} patch "${csv_name}" --type=json -p "[{\"op\":\"replace\",\"path\":\"/spec/install/spec/deployments/0/spec/template/spec/containers/0/env/${env_index}/value\",\"value\":\"true\"}]"
    fi
  done

  # Configure the CR namespace allow-list for the external-operator molecule tests:
  # istio-system is approved (the external-mode CR namespace) and everything else -
  # including the rejection fixture namespace (default) - is not. Set the value by
  # name: the CSV already declares this env var (with an empty value, which approves
  # only the operator namespace), so adding it only when absent would change nothing.
  infomsg "Configuring the Kiali operator allow-list (KIALI_CR_ALLOWED_NAMESPACES=istio-system)."
  allowlist_env_index="$(echo "${csv_env_names}" | tr ' ' '\n' | nl -ba | awk -v name="KIALI_CR_ALLOWED_NAMESPACES" '$2 == name {print $1; exit}')"
  if [ -n "${allowlist_env_index}" ]; then
    allowlist_env_index=$((allowlist_env_index - 1))
    ${CLIENT_EXE} -n ${operator_namespace} patch "${csv_name}" --type=json -p "[{\"op\":\"replace\",\"path\":\"/spec/install/spec/deployments/0/spec/template/spec/containers/0/env/${allowlist_env_index}/value\",\"value\":\"istio-system\"}]"
  else
    ${CLIENT_EXE} -n ${operator_namespace} patch "${csv_name}" --type=json -p "[{\"op\":\"add\",\"path\":\"/spec/install/spec/deployments/0/spec/template/spec/containers/0/env/-\",\"value\":{\"name\":\"KIALI_CR_ALLOWED_NAMESPACES\",\"value\":\"istio-system\"}}]"
  fi

  # The published CSV runs the released operator; when testing dev images, point the
  # CSV at the dev operator image pushed to the cluster registry by cluster-push so
  # the operator under test (the one with the allow-list support) is exercised.
  intended_operator_image="$(${CLIENT_EXE} -n ${operator_namespace} get "${csv_name}" -o jsonpath='{.spec.install.spec.deployments[0].spec.template.spec.containers[0].image}')"
  if [ "${USE_DEV_IMAGES}" == "true" ]; then
    infomsg "Pointing the operator CSV at the dev operator image."
    intended_operator_image="localhost:5000/kiali/kiali-operator:dev"
    ${CLIENT_EXE} -n ${operator_namespace} patch "${csv_name}" --type=json -p "[{\"op\":\"replace\",\"path\":\"/spec/install/spec/deployments/0/spec/template/spec/containers/0/image\",\"value\":\"${intended_operator_image}\"}]"
  fi

  # An availability check alone can pass against the previous operator revision
  # while OLM rolls out the patched CSV: wait until the deployment template really
  # carries the intended image and allow-list, then wait for that rollout to finish.
  infomsg "Waiting for the Kiali operator deployment to run the intended configuration."
  operator_config_ok="false"
  for _ in $(seq 1 200); do
    operator_image="$(${CLIENT_EXE} -n ${operator_namespace} get deployment kiali-operator -o jsonpath='{.spec.template.spec.containers[0].image}')"
    operator_allowlist="$(${CLIENT_EXE} -n ${operator_namespace} get deployment kiali-operator -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="KIALI_CR_ALLOWED_NAMESPACES")].value}')"
    if [ "${operator_image}" == "${intended_operator_image}" ] && [ "${operator_allowlist}" == "istio-system" ]; then
      operator_config_ok="true"
      break
    fi
    sleep 3
  done
  if [ "${operator_config_ok}" != "true" ]; then
    infomsg "ERROR: The Kiali operator deployment never reached the intended configuration (image=${intended_operator_image}, allow-list=istio-system)."
    exit 1
  fi
  infomsg "Waiting for the Kiali operator rollout to finish."
  ${CLIENT_EXE} -n ${operator_namespace} rollout status deployment kiali-operator --timeout=300s
fi

if [ "${OPERATOR_INSTALLER}" != "skip" ]; then
  infomsg "Cleaning any residual Kiali installs that might be hanging around"
  hack/purge-kiali-from-cluster.sh --client-exe "$CLIENT_EXE"
else
  infomsg "Operator installation is being skipped so it is assumed you already have Kiali operator installed. No cleanup of residual Kiali installs will be performed. Make sure you do not have a Kiali CR installed - only the operator should be installed."
fi

# Check if Istio control plane (istiod) is actually installed, not just if the namespace exists
# This prevents false positives when istio-system namespace exists but Istio isn't installed
if ! $CLIENT_EXE get deployment istiod -n istio-system > /dev/null 2>&1; then
  if [ "${INSTALL_ISTIO}" == "true" ]; then
    infomsg "Istio control plane (istiod) not found - installing Istio now..."
    if [ ! -z "${ISTIO_VERSION}" ]; then
      DOWNLOAD_ISTIO_VERSION_ARG="--istio-version ${ISTIO_VERSION}"
    fi
    hack/istio/download-istio.sh ${DOWNLOAD_ISTIO_VERSION_ARG}
    hack/istio/install-istio-via-istioctl.sh --client-exe-path "$CLIENT_EXE" --reduce-resources true --disable-ipv6 true
  else
    infomsg "Istio control plane (istiod) is not installed, and this script was told not to install Istio. Aborting."
    exit 1
  fi
else
  infomsg "Istio control plane (istiod) is installed - assuming Istio is ready."
fi

if [ "${RUN_TESTS}" == "true" ]; then
  infomsg "Building the Molecule test docker image using [podman]"
  # Need to build molecule test image with podman here because the
  # tests run with podman and the image won't be available in the
  # local registry if we build with docker.
  make -e FORCE_MOLECULE_BUILD="true" -e DORP="podman" molecule-build

  mkdir -p "${LOGS_LOCAL_SUBDIR_ABS}"
  infomsg "Running the tests - logs are going here: ${LOGS_LOCAL_SUBDIR_ABS}"
  molecule_cmd=(hack/run-molecule-tests.sh
    --use-dev-images "${USE_DEV_IMAGES}"
    --spec-version "${SPEC_VERSION}"
    --helm-charts-repo "${SRC}/helm-charts"
    --client-exe "$CLIENT_EXE"
    --color false
    --test-logs-dir "${LOGS_LOCAL_SUBDIR_ABS}"
    -dorp "${DORP}"
    --cluster-type "kind"
    --operator-installer "${OPERATOR_INSTALLER:-helm}"
    --kind-name "${KIND_NAME}"
    --kind-exe "${KIND_EXE}"
  )
  if [ -n "${ALL_TESTS}" ]; then
    molecule_cmd+=(--all-tests "${ALL_TESTS}")
  fi
  if [ -n "${SKIP_TESTS}" ]; then
    molecule_cmd+=(--skip-tests "${SKIP_TESTS}")
  fi

  if [ "${CI}" == "true" ]; then
    molecule_cmd+=(-ci true)
    "${molecule_cmd[@]}"
  else
    molecule_cmd+=(-ci false)
    "${molecule_cmd[@]}" > "${LOGS_LOCAL_RESULTS}"
  fi

  cd ${LOGS_LOCAL_SUBDIR_ABS} || exit

  # compress large log files
  MAX_LOG_FILE_SIZE="50M"
  while IFS= read -r -d '' bigfile; do
    infomsg "This file is large and needs to be compressed: $(basename "${bigfile}")"
    tar -czf "${bigfile}.tgz" -C "${LOGS_LOCAL_SUBDIR_ABS}" --remove-files "$(basename "${bigfile}")"
  done < <(find "${LOGS_LOCAL_SUBDIR_ABS}" -maxdepth 1 -type f -size +"${MAX_LOG_FILE_SIZE}" -print0)

  if [ "${UPLOAD_LOGS}" == "true" ]; then
    infomsg "Committing the logs to github: ${LOGS_GITHUB_HTTPS_SUBDIR}"
    git add -A
    git commit -m "Test results for ${LOGS_LOCAL_SUBDIR}"
    git push
  else
    infomsg "The logs will not be uploaded. Test results can be found here: ${LOGS_LOCAL_SUBDIR_ABS}"
  fi

  # determine what message to send to IRC based on test results
  if grep FAILURE "${LOGS_LOCAL_RESULTS}"; then
    irc_msg="a FAILURE occurred in [$(grep FAILURE "${LOGS_LOCAL_RESULTS}" | wc -l)] tests"
  else
    irc_msg="all tests passed"
  fi

  if [ "${UPLOAD_LOGS}" == "true" ]; then
    irc_msg="kiali tests are done [${irc_msg}]: ${LOGS_GITHUB_HTTPS_RESULTS} (test logs directory: ${LOGS_GITHUB_HTTPS_SUBDIR})"
  else
    irc_msg="kiali tests are done [${irc_msg}]: Logs were not uploaded. See the local machine directory: ${LOGS_LOCAL_SUBDIR_ABS}"
  fi

  if [ "${IRC_ROOM}" == "" ]; then
    infomsg "Not sending IRC notification - results are: ${irc_msg}"
  else
    infomsg "Sending IRC notification to room [#${IRC_ROOM}]. msg=${irc_msg}"
    (
    echo 'NICK kiali-test-bot'
    echo 'USER kiali-test-bot 8 * : kiali-test-bot'
    sleep 10
    echo "JOIN #${IRC_ROOM}"
    sleep 5
    echo "PRIVMSG #${IRC_ROOM} : ${irc_msg}"
    echo QUIT
    ) | nc irc.libera.chat 6667
  fi
else
  infomsg "Test execution is disabled (--run-tests false). Environment setup is complete."
  infomsg "You can now manually run molecule tests using:"
  infomsg "  hack/run-molecule-tests.sh --client-exe \"$CLIENT_EXE\" --cluster-type kind --kind-exe \"${KIND_EXE}\" --kind-name \"${KIND_NAME}\" --use-dev-images \"${USE_DEV_IMAGES}\" --helm-charts-repo \"${SRC}/helm-charts\" [additional options]"
  infomsg "Environment setup complete. KIND cluster '${KIND_NAME}' is ready for testing."
  infomsg "Cluster details:"
  infomsg "  - Istio: $([ "${INSTALL_ISTIO}" == "true" ] && echo "installed" || echo "skipped")"
  infomsg "  - Hydra: $([ "${HYDRA_ENABLED}" == "true" ] && echo "installed" || echo "not installed")"
  infomsg "  - Dev images: $([ "${USE_DEV_IMAGES}" == "true" ] && echo "built and pushed" || echo "using published images")"
  infomsg "  - OLM: $([ "${OLM_ENABLED}" == "true" ] && echo "installed" || echo "not installed")"
fi
