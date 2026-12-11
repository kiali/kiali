#!/bin/bash

##############################################################################
# download-istio.sh
#
# This simply confirms you have a specific Istio version installed in a
# specific output directory and if you do not it will download it.
#
# The 'istioctl' client tool will be found in <output-dir>/istio-#/bin
# where "#" is the Istio version.
#
# By default, the version will be the latest version of Istio.
# By default, the output directory will be ../../_output.
#
# You can set the version you want as well as your own output directory.
# See the --help output for details.
##############################################################################

# The version used by the getLatestIstio script - if empty, gets the latest version
ISTIO_VERSION=
# GitHub token for authenticated API requests (to avoid rate limiting).
# Falls back to the GITHUB_TOKEN environment variable automatically provided by GitHub Actions.
GITHUB_TOKEN="${GITHUB_TOKEN:-}"

# process command line args
while [ $# -gt 0 ]; do
  key="$1"
  case $key in
    -div|--dev-istio-version)
      DEV_ISTIO_VERSION="$2"
      shift;shift
      ;;
    -iv|--istio-version)
      ISTIO_VERSION="$2"
      shift;shift
      ;;
    -o|--output)
      OUTPUT_DIR="$2"
      shift;shift
      ;;
    -gt|--github-token)
      GITHUB_TOKEN="$2"
      shift;shift
      ;;
    -h|--help)
      cat <<HELPMSG
Valid command line arguments:
  -div|--dev-istio-version <version>: If you want a dev version to download, use this option and do not use -iv.
                                      The value of this option is something like "1.4-dev" or "1.5-dev". If you
                                      want the latest master build, set this to "latest".
  -iv|--istio-version <#.#.#>: Released version of Istio to download. (default will be the latest version)
  -o|--output <dir> : Output directory where Istio is (or will be downloaded to if it doesn't exist).
  -gt|--github-token <token> : GitHub personal access token for authenticated API requests (avoids rate limiting).
  -h|--help : This message.
HELPMSG
      exit 1
      ;;
    *)
      echo "Unknown argument [$key]. Aborting."
      exit 1
      ;;
  esac
done

# Go to the main output directory
HACK_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUTPUT_DIR="${OUTPUT_DIR:-${HACK_SCRIPT_DIR}/../../_output}"
mkdir -p "$OUTPUT_DIR"
cd "$OUTPUT_DIR" || exit
OUTPUT_DIR="$(pwd)" # remove the .. references
echo "Output Directory: ${OUTPUT_DIR}"

# Prepare authentication header if token is provided
AUTH_HEADER=""
if [ -n "${GITHUB_TOKEN}" ]; then
  AUTH_HEADER="Authorization: token ${GITHUB_TOKEN}"
fi

if [ -z "${ISTIO_VERSION}" ]; then
  if [ -z "${DEV_ISTIO_VERSION}" ]; then
    # get the latest released version with retry logic
    echo "Getting the latest Istio version from GitHub..."

    for attempt in $(seq 1 120); do
      # Write the response body and headers to temp files so that HTTP_CODE is captured
      # cleanly by curl's -w flag. The old approach using %{header_json} was broken because
      # %{header_json} outputs multi-line JSON, making tail-based line counting unreliable.
      RESPONSE_BODY_FILE=$(mktemp)
      RESPONSE_HEADERS_FILE=$(mktemp)
      if [ -n "${AUTH_HEADER}" ]; then
        HTTP_CODE=$(curl -L -s -H "${AUTH_HEADER}" -w "%{http_code}" -o "${RESPONSE_BODY_FILE}" -D "${RESPONSE_HEADERS_FILE}" "https://api.github.com/repos/istio/istio/releases?per_page=100" 2>/dev/null)
      else
        HTTP_CODE=$(curl -L -s -w "%{http_code}" -o "${RESPONSE_BODY_FILE}" -D "${RESPONSE_HEADERS_FILE}" "https://api.github.com/repos/istio/istio/releases?per_page=100" 2>/dev/null)
      fi
      RESPONSE_BODY=$(cat "${RESPONSE_BODY_FILE}")
      rm -f "${RESPONSE_BODY_FILE}"

      # Extract rate limit headers from the response headers file
      RETRY_AFTER=$(grep -i "^retry-after:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      RATELIMIT_REMAINING=$(grep -i "^x-ratelimit-remaining:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      RATELIMIT_RESET=$(grep -i "^x-ratelimit-reset:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      rm -f "${RESPONSE_HEADERS_FILE}"

      # Check for rate limiting (403 or 429) - implement retry with exponential backoff
      if [ "$HTTP_CODE" = "403" ] || [ "$HTTP_CODE" = "429" ]; then
        echo "WARNING: GitHub API rate limit exceeded (HTTP $HTTP_CODE)."

        # Determine wait time based on GitHub's guidance
        # https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api
        WAIT_TIME=60

        if [ -n "${RETRY_AFTER}" ]; then
          # Respect the retry-after header (highest priority)
          WAIT_TIME="${RETRY_AFTER}"
          echo "GitHub provided retry-after header: ${RETRY_AFTER} seconds"
        elif [ -n "${RATELIMIT_RESET}" ] && [ "${RATELIMIT_REMAINING}" = "0" ]; then
          # Calculate time until rate limit reset
          CURRENT_TIME=$(date +%s)
          WAIT_TIME=$((RATELIMIT_RESET - CURRENT_TIME + 5))  # Add 5 second buffer
          if [ $WAIT_TIME -lt 0 ]; then
            WAIT_TIME=60
          fi
          echo "Rate limit will reset at $(date -d @${RATELIMIT_RESET})"
        else
          # Use exponential backoff: 2^attempt minutes (capped at 30 minutes)
          BACKOFF_MINUTES=$((2 ** (attempt > 5 ? 5 : attempt)))
          WAIT_TIME=$((BACKOFF_MINUTES * 60))
          if [ $WAIT_TIME -gt 1800 ]; then
            WAIT_TIME=1800  # Cap at 30 minutes
          fi
          echo "Using exponential backoff: ${BACKOFF_MINUTES} minutes"
        fi

        if [ -z "${GITHUB_TOKEN}" ]; then
          echo "TIP: You can use --github-token <token> to authenticate and avoid rate limits."
        fi

        if [ ${attempt} -ge 5 ]; then
          echo "ERROR: Failed to get Istio version after ${attempt} attempts due to rate limiting."
          echo "Please try again later or use --github-token <token> to authenticate."
          exit 1
        fi

        echo "Will retry after ${WAIT_TIME} seconds... (attempt ${attempt}/120)"
        sleep ${WAIT_TIME}
        continue
      fi

      VERSION_WE_WANT=$(echo "$RESPONSE_BODY" | \
            jq -r '.[].tag_name' 2>/dev/null | \
            grep -v -E "(snapshot|alpha|beta|rc)\.[0-9]$" | sort -t"." -k 1.2g,1 -k 2g,2 -k 3g | tail -n 1)

      if [[ "${VERSION_WE_WANT}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        echo "Successfully retrieved the latest Istio version: [$VERSION_WE_WANT]"
        break
      elif [ ${attempt} -eq 120 ]; then
        echo "ERROR: Failed to get the latest Istio version from GitHub after 120 attempts (2 hours). Giving up."
        exit 1
      else
        echo "WARNING: Failed to get the latest Istio version from GitHub. Will retry in 60 seconds... (attempt ${attempt}/120)"
        sleep 60
      fi
    done
    ISTIO_VERSION="${VERSION_WE_WANT}"
  else
    # See https://github.com/istio/istio/wiki/Dev%20Builds
    VERSION_WE_WANT="$(curl -L -s https://storage.googleapis.com/istio-build/dev/${DEV_ISTIO_VERSION})"
    if [ -z "${VERSION_WE_WANT}" ]; then
      echo "There is no known build for dev version ${DEV_ISTIO_VERSION}"
      exit 1
    fi
  fi
else
  VERSION_WE_WANT="${ISTIO_VERSION}"
  echo "Will use a specific Istio version: $VERSION_WE_WANT"
fi

# See if Istio is downloaded; if not, get it now.
echo "Will look for Istio here: ${OUTPUT_DIR}/istio-${VERSION_WE_WANT}"
if [ ! -d "./istio-${VERSION_WE_WANT}" ]; then
  echo "Cannot find Istio ${VERSION_WE_WANT} - will download it now..."
  if [[ "${VERSION_WE_WANT}" == *latest ]]; then
    OLD_IFS=$IFS
    IFS='.' read -r major minor_patch <<< "$VERSION_WE_WANT"
    IFS='-' read -r minor patch <<< "$minor_patch"
    IFS=$OLD_IFS
    if [[ "${patch}" != *latest* ]]; then
      echo "Latest just supported as the patch version"
       exit 1
    fi
    VERSION_TO_MATCH="${major}.${minor}"
    echo "Getting the latest patch version for [${VERSION_TO_MATCH}]..."
    for attempt in $(seq 1 120); do
      RESPONSE_BODY_FILE=$(mktemp)
      RESPONSE_HEADERS_FILE=$(mktemp)
      if [ -n "${AUTH_HEADER}" ]; then
        HTTP_CODE=$(curl -L -s -H "${AUTH_HEADER}" -w "%{http_code}" -o "${RESPONSE_BODY_FILE}" -D "${RESPONSE_HEADERS_FILE}" "https://api.github.com/repos/istio/istio/releases?per_page=100" 2>/dev/null)
      else
        HTTP_CODE=$(curl -L -s -w "%{http_code}" -o "${RESPONSE_BODY_FILE}" -D "${RESPONSE_HEADERS_FILE}" "https://api.github.com/repos/istio/istio/releases?per_page=100" 2>/dev/null)
      fi
      RESPONSE_BODY=$(cat "${RESPONSE_BODY_FILE}")
      rm -f "${RESPONSE_BODY_FILE}"

      # Extract rate limit headers from the response headers file
      RETRY_AFTER=$(grep -i "^retry-after:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      RATELIMIT_REMAINING=$(grep -i "^x-ratelimit-remaining:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      RATELIMIT_RESET=$(grep -i "^x-ratelimit-reset:" "${RESPONSE_HEADERS_FILE}" | sed 's/[^:]*: *//' | tr -d '\r' | head -n1)
      rm -f "${RESPONSE_HEADERS_FILE}"

      # Check for rate limiting (403 or 429) - implement retry with exponential backoff
      if [ "$HTTP_CODE" = "403" ] || [ "$HTTP_CODE" = "429" ]; then
        echo "WARNING: GitHub API rate limit exceeded (HTTP $HTTP_CODE)."

        # Determine wait time based on GitHub's guidance
        # https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api
        WAIT_TIME=60

        if [ -n "${RETRY_AFTER}" ]; then
          # Respect the retry-after header (highest priority)
          WAIT_TIME="${RETRY_AFTER}"
          echo "GitHub provided retry-after header: ${RETRY_AFTER} seconds"
        elif [ -n "${RATELIMIT_RESET}" ] && [ "${RATELIMIT_REMAINING}" = "0" ]; then
          # Calculate time until rate limit reset
          CURRENT_TIME=$(date +%s)
          WAIT_TIME=$((RATELIMIT_RESET - CURRENT_TIME + 5))  # Add 5 second buffer
          if [ $WAIT_TIME -lt 0 ]; then
            WAIT_TIME=60
          fi
          echo "Rate limit will reset at $(date -d @${RATELIMIT_RESET})"
        else
          # Use exponential backoff: 2^attempt minutes (capped at 30 minutes)
          BACKOFF_MINUTES=$((2 ** (attempt > 5 ? 5 : attempt)))
          WAIT_TIME=$((BACKOFF_MINUTES * 60))
          if [ $WAIT_TIME -gt 1800 ]; then
            WAIT_TIME=1800  # Cap at 30 minutes
          fi
          echo "Using exponential backoff: ${BACKOFF_MINUTES} minutes"
        fi

        if [ -z "${GITHUB_TOKEN}" ]; then
          echo "TIP: You can use --github-token <token> to authenticate and avoid rate limits."
        fi

        if [ ${attempt} -ge 5 ]; then
          echo "ERROR: Failed to get latest patch version after ${attempt} attempts due to rate limiting."
          echo "Please try again later or use --github-token <token> to authenticate."
          exit 1
        fi

        echo "Will retry after ${WAIT_TIME} seconds... (attempt ${attempt}/120)"
        sleep ${WAIT_TIME}
        continue
      fi

      LATEST=$(echo "$RESPONSE_BODY" | \
       jq -r --arg VERSION_TO_MATCH "$VERSION_TO_MATCH" '.[] | select(.tag_name | startswith($VERSION_TO_MATCH)) | .tag_name' \
       | sort -V \
       | tail -n 1)
      if [[ "${LATEST}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        echo "Successfully retrieved the latest patch version [${LATEST}]"
        break
      elif [ ${attempt} -eq 120 ]; then
        echo "ERROR: Failed to get the latest patch version for [${VERSION_TO_MATCH}] from GitHub after 120 attempts (2 hours). Giving up."
        exit 1
      else
        echo "WARNING: Failed to get the latest patch version from GitHub. Will retry in 60 seconds... (attempt ${attempt}/120)"
        sleep 60
      fi
    done
    if [[ -z ${LATEST} ]]; then
      echo "Couldn't find the latest version"
      exit 1
    fi
    echo "Will use Istio [${LATEST}]"
    VERSION_WE_WANT=${LATEST}
    ISTIO_VERSION=${LATEST}
  fi
  if [ -z "${DEV_ISTIO_VERSION}" ]; then
    export ISTIO_VERSION
    # istio's downloadIstio script probes the release tarball with a single
    # retry-less HEAD request. From CI runners that request is occasionally
    # throttled or dropped by the GitHub release CDN and the script then
    # reports the release as "not found" even though the tarball exists,
    # failing the whole job. Retry the pipeline a few times before giving up.
    DOWNLOAD_ATTEMPTS=5
    DOWNLOAD_OK="false"
    for ((download_attempt=1; download_attempt<=DOWNLOAD_ATTEMPTS; download_attempt++)); do
      if curl -L --retry 4 --retry-delay 5 https://istio.io/downloadIstio | sh -; then
        DOWNLOAD_OK="true"
        break
      fi
      echo "WARNING: Istio download attempt ${download_attempt}/${DOWNLOAD_ATTEMPTS} failed."
      if [ "${download_attempt}" -lt "${DOWNLOAD_ATTEMPTS}" ]; then
        # Remove partial artifacts so the retry starts clean.
        rm -f "./istio-${VERSION_WE_WANT}-linux-amd64.tar.gz" 2>/dev/null || true
        rm -rf "./istio-${VERSION_WE_WANT}" 2>/dev/null || true
        echo "Will retry in 30 seconds... (attempt ${download_attempt}/${DOWNLOAD_ATTEMPTS})"
        sleep 30
      fi
    done
    if [ "${DOWNLOAD_OK}" != "true" ]; then
      echo "ERROR: Failed to download Istio ${VERSION_WE_WANT} after ${DOWNLOAD_ATTEMPTS} attempts."
      exit 1
    fi
  else
    # See https://github.com/istio/istio/wiki/Dev%20Builds
    curl -L https://gcsweb.istio.io/gcs/istio-build/dev/${VERSION_WE_WANT}/istio-${VERSION_WE_WANT}-linux-amd64.tar.gz | tar xvfz -
    if [ ! -d "./istio-${VERSION_WE_WANT}" ]; then
      echo "Could not download ${VERSION_WE_WANT}"
      exit 1
    fi
  fi
fi

cd "./istio-${VERSION_WE_WANT}/" || exit
ISTIO_DIR="$(pwd)"
echo "Istio is found here: ${ISTIO_DIR}"
if [ -x "${ISTIO_DIR}/bin/istioctl" ]; then
  ISTIOCTL="${ISTIO_DIR}/bin/istioctl"
  ${ISTIOCTL} version --remote=false
  echo "istioctl is found here: ${ISTIO_DIR}/bin/istioctl"
else
  echo "WARNING: istioctl is NOT found at ${ISTIO_DIR}/bin/istioctl"
  exit 1
fi
