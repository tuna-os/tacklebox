#!/usr/bin/env bash
# ci-pure-request.sh IMAGE OUT.json
#
# Write a BuildRequest v1 to OUT.json that pins the linux/amd64 platform
# manifest IMAGE (<repo>:<tag> on ghcr.io) resolves to now. With the pin,
# purebuild embeds the verified OCI layout at /OCI and writes
# etc/bootc-installer/media-input.json into the live root.
#
# The pick matches purebuild's own default: architecture amd64, no variant.
# An index without that manifest is an error, never a fallback to another one.
set -euo pipefail

IMAGE="${1:?usage: $0 <repo>:<tag> <out.json>}"
OUT="${2:?usage: $0 <repo>:<tag> <out.json>}"
IMAGE="${IMAGE#ghcr.io/}"

RAW="$(mktemp)"
trap 'rm -f "$RAW"' EXIT
# --raw prints the exact manifest bytes, so their sha256 is the digest.
skopeo inspect --raw "docker://ghcr.io/${IMAGE}" >"$RAW"

if jq -e 'has("manifests")' "$RAW" >/dev/null; then
	digest="$(jq -r '[.manifests[]
		| select(.platform.os == "linux" and .platform.architecture == "amd64"
			and (.platform.variant // "") == "")][0].digest // empty' "$RAW")"
else
	digest="sha256:$(sha256sum "$RAW" | cut -d' ' -f1)"
fi
[[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || {
	echo "::error::${IMAGE} has no linux/amd64 platform manifest (got '${digest}')" >&2
	exit 1
}

jq -n --arg image "$IMAGE" --arg digest "$digest" '{
	schemaVersion: 1,
	kind: "build-request",
	image: $image,
	resolvedInputs: {platformManifestDigest: $digest}
}' >"$OUT"
echo ">>> ${IMAGE} pinned to ${digest}"
