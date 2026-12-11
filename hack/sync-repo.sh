#!/usr/bin/env bash
# Sync the upstream kiali GitHub org into a target repo (same or different org).
#
# DANGER:
#   --mirror   Makes the target match the source exactly (push --mirror). Refs on the
#              target that are not on the source are deleted (branches, tags, etc.).
#
#   (default)  Touches only branch refs named in SYNC_BRANCHES (never tags or other refs).
#              For each listed branch: rebase target-only commits onto upstream, align the
#              tip to upstream, or create the branch from upstream; then push (often
#              --force-with-lease). Does not remove any branch/tag ref from the target.
#              Unlisted branches and all tags stay unchanged. If a later branch fails,
#              earlier listed branches may already be updated on the remote.
#
# Modes:
#
#   --mirror   Full duplicate: clone --bare, push --mirror. Use for an empty target or
#              to reset the target from upstream. Prompts for confirmation before running.
#
#   (default)  Per-branch sync for SYNC_BRANCHES only (rebase / fast-forward / create +
#              push). Skips when the branch is missing on upstream (target copy unchanged).
#
# Examples:
#   ./hack/sync-repo.sh --mirror kiali kiali-custom
#   ./hack/sync-repo.sh kiali my-org/kiali-custom
#   SOURCE_REPO=kiali TARGET_REPO=kiali-custom TARGET_ORG=my-org ./hack/sync-repo.sh
#
# Source is always github.com/kiali/<repo> unless GIT_SOURCE_URL is set.
# Target may be org/repo or a repo name (TARGET_ORG, default kiali).
#
# Manual verification (no git network):
#   ./hack/sync-repo.sh -h
#   ./hack/sync-repo.sh   # exits: missing SOURCE_REPO / TARGET_REPO
#
# Override URLs: GIT_SOURCE_URL, GIT_TARGET_URL (GitHub SSH or https only).
#
set -euo pipefail

MODE=sync

# Upstream org; not configurable (use GIT_SOURCE_URL for non-GitHub sources).
KIALI_ORG=kiali

TARGET_ORG="${TARGET_ORG:-kiali}"

# Keep in sync with supported release branches in AGENTS.md (Supported Branches table).
DEFAULT_SYNC_BRANCHES=(
  master
  v2.33
  v2.27
  v2.22
  v2.17
  v2.11
)

die() {
  echo "ERROR: $*" >&2
  exit 1
}

usage() {
  cat <<EOF
Usage:
  $0 [--mirror] <source-repo> <target-repo>
  $0 [--mirror]   # SOURCE_REPO and TARGET_REPO set in the environment

  Source repo is always ${KIALI_ORG}/<name> unless GIT_SOURCE_URL is set.
  Target may be org/repo or a name (TARGET_ORG, default: ${TARGET_ORG}).

Environment:
  SOURCE_REPO, TARGET_REPO   repo names or org/repo (source org must be ${KIALI_ORG})
  TARGET_ORG                 org when target argument is repo name only
  SYNC_BRANCHES              space-separated branch list
  GIT_SOURCE_URL, GIT_TARGET_URL   GitHub SSH or https URLs only

Modes:
  Default sync updates only SYNC_BRANCHES (may rebase target-only commits, then push).
  It never deletes branch or tag refs on the target. Only --mirror removes extra refs
  (interactive confirmation required).
EOF
}

usage_stderr() {
  usage >&2
}

valid_name_component() {
  local label="$1"
  local value="$2"
  if [[ ! "${value}" =~ ^[A-Za-z0-9._-]+$ ]]; then
    die "${label} must match [A-Za-z0-9._-]+ (got: ${value})"
  fi
}

valid_branch_name() {
  local branch="$1"
  if [[ ! "${branch}" =~ ^[A-Za-z0-9._/-]+$ ]] || [[ "${branch}" == *".."* ]]; then
    die "invalid branch name: ${branch}"
  fi
}

validate_github_remote_url() {
  local label="$1"
  local url="$2"
  case "${url}" in
    git@github.com:*.git | https://github.com/*.git)
      return 0
      ;;
    *)
      die "${label} must be a GitHub git URL (git@github.com:org/repo.git or https://github.com/org/repo.git)"
      ;;
  esac
}

github_ssh_url() {
  local org="$1"
  local repo="$2"
  printf 'git@github.com:%s/%s.git' "${org}" "${repo}"
}

repo_urls() {
  local source_repo="$1"
  local target_repo="$2"

  if [[ -n "${GIT_SOURCE_URL:-}" ]]; then
    validate_github_remote_url "GIT_SOURCE_URL" "${GIT_SOURCE_URL}"
    SOURCE_URL="${GIT_SOURCE_URL}"
  else
    SOURCE_URL="$(github_ssh_url "${KIALI_ORG}" "${source_repo}")"
  fi

  if [[ -n "${GIT_TARGET_URL:-}" ]]; then
    validate_github_remote_url "GIT_TARGET_URL" "${GIT_TARGET_URL}"
    TARGET_URL="${GIT_TARGET_URL}"
  else
    TARGET_URL="$(github_ssh_url "${TARGET_ORG}" "${target_repo}")"
  fi

  if [[ "${SOURCE_URL}" == "${TARGET_URL}" ]]; then
    die "source and target URLs must differ (both resolve to ${SOURCE_URL})"
  fi
}

parse_source_repo_arg() {
  local arg="$1"
  local repo

  if [[ "${arg}" == */* ]]; then
    if [[ "${arg%%/*}" != "${KIALI_ORG}" ]]; then
      die "source must be ${KIALI_ORG}/<repo> (got: ${arg})"
    fi
    repo="${arg#*/}"
  else
    repo="${arg}"
  fi
  valid_name_component "source repo" "${repo}"
  printf '%s' "${repo}"
}

parse_target_repo_arg() {
  local arg="$1"
  local repo

  if [[ "${arg}" == */* ]]; then
    TARGET_ORG="${arg%%/*}"
    repo="${arg#*/}"
    valid_name_component "target org" "${TARGET_ORG}"
  else
    repo="${arg}"
  fi
  valid_name_component "target repo" "${repo}"
  printf '%s' "${repo}"
}

target_only_commit_count() {
  local work_dir="$1"
  local branch="$2"
  local count

  if ! count="$(git -C "${work_dir}" rev-list --count "source/${branch}..origin/${branch}")"; then
    die "failed to compare source/${branch} and origin/${branch}"
  fi
  printf '%s' "${count}"
}

sync_branch_header() {
  echo "branch $1"
}

sync_branch_detail() {
  echo "  $*"
}

# Indent git stdout/stderr (two spaces) under the current branch block (streams live).
git_indented() {
  local status=0

  { git "$@" 2>&1; status=$?; } | while IFS= read -r line; do
    printf '  %s\n' "${line}"
  done
  return "${status}"
}

git_work_indented() {
  local work_dir="$1"
  shift
  git_indented -C "${work_dir}" "$@"
}

confirm_mirror() {
  local source_repo="$1"
  local target_repo="$2"
  local answer

  if [[ ! -e /dev/tty ]]; then
    die "--mirror requires an interactive terminal to confirm"
  fi

  cat >&2 <<EOF

WARNING: --mirror will replace ${TARGET_ORG}/${target_repo} with ${KIALI_ORG}/${source_repo}.
Every ref on the target that is not on the source will be DELETED (branches, tags, etc.).

EOF
  if ! read -r -p "Type yes to continue: " answer </dev/tty; then
    die "mirror aborted (could not read confirmation)"
  fi
  if [[ "${answer}" != yes ]]; then
    die "mirror aborted"
  fi
}

mirror_whole_repo() {
  local source_repo="$1"
  local target_repo="$2"
  local bare_dir tmpdir

  confirm_mirror "${source_repo}" "${target_repo}"
  repo_urls "${source_repo}" "${target_repo}"

  tmpdir="$(mktemp -d)"
  # shellcheck disable=SC2064
  trap "rm -rf '${tmpdir}'" RETURN

  bare_dir="${tmpdir}/source.git"

  echo "Mirroring (all refs; extra target refs will be deleted) ${KIALI_ORG}/${source_repo} -> ${TARGET_ORG}/${target_repo}"
  git clone --bare "${SOURCE_URL}" "${bare_dir}"
  git -C "${bare_dir}" push --mirror "${TARGET_URL}"

  echo "Done: ${KIALI_ORG}/${source_repo} -> ${TARGET_ORG}/${target_repo}"
  echo
}

sync_branches() {
  local source_repo="$1"
  local target_repo="$2"
  local work_dir branch
  local target_only_count

  repo_urls "${source_repo}" "${target_repo}"

  work_dir="$(mktemp -d)"
  # shellcheck disable=SC2064
  trap "rm -rf '${work_dir}'" RETURN

  echo "Syncing branches ${KIALI_ORG}/${source_repo} -> ${TARGET_ORG}/${target_repo}"

  if ! git clone "${TARGET_URL}" "${work_dir}" 2>/dev/null; then
    die "cannot clone target (empty repo?). Bootstrap with: $0 --mirror <source-repo> <target-repo>"
  fi

  git -C "${work_dir}" remote add source "${SOURCE_URL}"
  # Prune only local tracking refs; pushes below are single-branch updates (never --mirror).
  git -C "${work_dir}" fetch source --prune
  git -C "${work_dir}" fetch origin

  for branch in "${SYNC_BRANCHES[@]}"; do
    sync_branch_header "${branch}"

    if ! git -C "${work_dir}" show-ref --verify --quiet "refs/remotes/source/${branch}"; then
      sync_branch_detail "not on source, skipping (target unchanged)"
      echo
      continue
    fi

    if git -C "${work_dir}" show-ref --verify --quiet "refs/remotes/origin/${branch}"; then
      target_only_count="$(target_only_commit_count "${work_dir}" "${branch}")"
      if [[ "${target_only_count}" -gt 0 ]]; then
        sync_branch_detail "${target_only_count} target-only commit(s): rebase onto source/${branch}"
        git_work_indented "${work_dir}" checkout -B "${branch}" "origin/${branch}"
        git_work_indented "${work_dir}" -c advice.detachedHead=false rebase "source/${branch}"
      else
        sync_branch_detail "no target-only commits: reset to source/${branch}"
        git_work_indented "${work_dir}" checkout -B "${branch}" "source/${branch}"
      fi
      git_work_indented "${work_dir}" status -sb
      sync_branch_detail "push to origin (force-with-lease)"
      git_work_indented "${work_dir}" push --force-with-lease origin "${branch}"
    else
      sync_branch_detail "new on target (from source)"
      git_work_indented "${work_dir}" checkout -B "${branch}" "source/${branch}"
      git_work_indented "${work_dir}" status -sb
      sync_branch_detail "push to origin"
      git_work_indented "${work_dir}" push origin "${branch}"
    fi
    echo
  done

  echo "Done: ${KIALI_ORG}/${source_repo} -> ${TARGET_ORG}/${target_repo}"
  echo
}

if [[ -n "${SYNC_BRANCHES:-}" ]]; then
  read -r -a SYNC_BRANCHES <<< "${SYNC_BRANCHES}"
  for branch in "${SYNC_BRANCHES[@]}"; do
    valid_branch_name "${branch}"
  done
else
  SYNC_BRANCHES=("${DEFAULT_SYNC_BRANCHES[@]}")
fi

show_help=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --mirror)
      MODE=mirror
      shift
      ;;
    -h|--help)
      show_help=true
      shift
      ;;
    --)
      shift
      break
      ;;
    -*)
      die "unknown option: $1"
      ;;
    *)
      break
      ;;
  esac
done

if [[ "${show_help}" == true ]]; then
  usage
  exit 0
fi

source_repo_name=""
target_repo_name=""

case $# in
  0) ;;
  1)
    die "source and target repos are both required"
    ;;
  2)
    source_repo_name="$(parse_source_repo_arg "$1")"
    target_repo_name="$(parse_target_repo_arg "$2")"
    ;;
  *)
    die "too many arguments"
    ;;
esac

if [[ -n "${SOURCE_REPO:-}" ]]; then
  if [[ -n "${source_repo_name}" ]]; then
    die "set source repo once: first argument or SOURCE_REPO"
  fi
  source_repo_name="$(parse_source_repo_arg "${SOURCE_REPO}")"
fi

if [[ -n "${TARGET_REPO:-}" ]]; then
  if [[ -n "${target_repo_name}" ]]; then
    die "set target repo once: second argument or TARGET_REPO"
  fi
  target_repo_name="$(parse_target_repo_arg "${TARGET_REPO}")"
fi

if [[ -z "${source_repo_name}" || -z "${target_repo_name}" ]]; then
  usage_stderr
  die "SOURCE_REPO and TARGET_REPO are required"
fi

if [[ -n "${GIT_SOURCE_URL:-}" && $# -ge 1 ]]; then
  die "use GIT_SOURCE_URL with env SOURCE_REPO/TARGET_REPO only, not with positional repo arguments"
fi

if [[ -n "${GIT_TARGET_URL:-}" && $# -ge 2 ]]; then
  die "use GIT_TARGET_URL with env SOURCE_REPO/TARGET_REPO only, not with positional repo arguments"
fi

if [[ "${MODE}" == mirror ]]; then
  mirror_whole_repo "${source_repo_name}" "${target_repo_name}"
else
  sync_branches "${source_repo_name}" "${target_repo_name}"
fi