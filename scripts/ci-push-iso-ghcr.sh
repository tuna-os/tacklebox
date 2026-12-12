#!/usr/bin/env bash
# ci-push-iso-ghcr.sh ISO_PATH CHECKSUM_PATH TAG_PREFIX [TITLE]
#
# Push a built ISO and its checksum file to GHCR as an OCI artifact using oras.
# Publishes both a dated immutable tag (<TAG_PREFIX>-<YYYYMMDD>-<sha7>) and a
# rolling latest tag (<TAG_PREFIX>-latest) in a single oras push, then verifies
# the pushed digest resolves on GHCR.
#
# Required env:
#   GH_TOKEN                   token with packages:write
#   GITHUB_ACTOR               registry login username
#   GITHUB_REPOSITORY          <owner>/<repo>
#   GITHUB_REPOSITORY_OWNER    <owner>
#   GITHUB_SHA                 commit SHA
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/ci-lib.sh
. "$SCRIPT_DIR/ci-lib.sh"

if [ $# -lt 3 ] || [ $# -gt 4 ]; then
	ci_err "usage: ci-push-iso-ghcr.sh ISO_PATH CHECKSUM_PATH TAG_PREFIX [TITLE]"
	exit 1
fi

iso_path=$1
checksum_path=$2
tag_prefix=$3
title=${4:-$tag_prefix}

[ -f "$iso_path" ] || {
	ci_err "ISO not found: $iso_path"
	exit 1
}
[ -f "$checksum_path" ] || {
	ci_err "checksum file not found: $checksum_path"
	exit 1
}
[ -n "${GH_TOKEN:-}" ] || {
	ci_err "GH_TOKEN is required"
	exit 1
}

iso_dir=$(cd "$(dirname "$iso_path")" && pwd)
checksum_dir=$(cd "$(dirname "$checksum_path")" && pwd)
if [ "$iso_dir" != "$checksum_dir" ]; then
	ci_err "ISO ($iso_dir) and checksum ($checksum_dir) must be in the same directory"
	exit 1
fi

iso_name=$(basename "$iso_path")
checksum_name=$(basename "$checksum_path")
owner=${GITHUB_REPOSITORY_OWNER,,}
repo="ghcr.io/${owner}/tacklebox-iso"
stamp="$(date -u +%Y%m%d)-${GITHUB_SHA::7}"
dated_tag="${tag_prefix}-${stamp}"
latest_tag="${tag_prefix}-latest"
resolve_attempts=${ORAS_RESOLVE_ATTEMPTS:-30}
resolve_sleep=${ORAS_RESOLVE_SLEEP:-5}

printf '%s\n' "$GH_TOKEN" | oras login ghcr.io -u "$GITHUB_ACTOR" --password-stdin

digest=$(
	cd "$iso_dir"
	oras push "${repo}:${dated_tag},${latest_tag}" \
		--artifact-type application/vnd.tunaos.iso.v1 \
		--annotation "org.opencontainers.image.source=https://github.com/${GITHUB_REPOSITORY}" \
		--annotation "org.opencontainers.image.revision=${GITHUB_SHA}" \
		--annotation "org.opencontainers.image.title=${iso_name}" \
		--format go-template='{{.digest}}' \
		"${iso_name}:application/x-iso9660-image" \
		"${checksum_name}:text/plain"
)

if ! [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	ci_err "unexpected digest from oras push: ${digest}"
	exit 1
fi

# GHCR can answer "not found" briefly right after a push; wait until the
# digest resolves before reporting success.
resolved=0
for i in $(seq 1 "$resolve_attempts"); do
	if oras manifest fetch --descriptor "${repo}@${digest}" >/dev/null 2>&1; then
		resolved=1
		break
	fi
	if [ "$i" -lt "$resolve_attempts" ]; then
		sleep "$resolve_sleep"
	fi
done
if [ "$resolved" -ne 1 ]; then
	ci_err "${repo}@${digest} did not resolve after push"
	exit 1
fi

size=$(stat -c%s "$iso_path")
ci_log "pushed ${repo}:${dated_tag} and :${latest_tag} (${digest}, ${size} bytes)"

if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	{
		echo "## ${title} pushed to GHCR"
		echo "- \`oras pull ${repo}:${latest_tag}\`"
		echo "- \`oras pull ${repo}:${dated_tag}\`"
		echo "- Digest: \`${digest}\` (${size} bytes)"
	} >>"$GITHUB_STEP_SUMMARY"
fi
