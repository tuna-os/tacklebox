#!/usr/bin/env bash
# ci-cache-key.sh [IMAGE...]
#
# Content key for the build caches (initramfs-cache, squashfs-cache): the first
# 16 hex chars of a sha256 over the sorted image IDs of the given images (which
# must already be pulled) and a format salt. Unchanged images give the same key
# so actions/cache hits exactly and skips its save; changed images miss, restore
# the newest prefix entry, and save once.
#
# Prints the key; when GITHUB_OUTPUT is set also appends "key=<key>" to it.
#
# Env:
#   CACHE_SALT   format salt (the workflow passes a hash of the code that
#                writes the caches, plus the recipe file where relevant)
#   PODMAN       podman invocation (default "sudo podman"; must be the store
#                the pull used)

set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/ci-lib.sh
. "$SCRIPT_DIR/ci-lib.sh"

PODMAN=${PODMAN:-sudo podman}
SALT=${CACHE_SALT:-}

ids=""
if [ $# -gt 0 ]; then
	for img in "$@"; do
		# shellcheck disable=SC2086  # PODMAN is a command line, split on purpose
		id=$($PODMAN image inspect --format '{{.Id}}' "$img") || {
			ci_err "cannot inspect $img; was it pulled?"
			exit 1
		}
		ids+="$id"$'\n'
	done
	ids=$(printf '%s' "$ids" | LC_ALL=C sort -u)
fi

key=$(printf 'salt=%s\n%s\n' "$SALT" "$ids" | sha256sum | cut -c1-16)
ci_log "cache key $key (salt ${SALT:-none}, $# image(s))"
printf '%s\n' "$key"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
	printf 'key=%s\n' "$key" >>"$GITHUB_OUTPUT"
fi
