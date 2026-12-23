#!/usr/bin/env bash
# ci-pure-preflight.sh ISO WORKDIR PREFLIGHT
#
# Prove, without booting, that every blob embedded in a digest-pinned
# purebuild ISO verifies, and that a corrupted blob does not. Run as root.
#
# PREFLIGHT is tunaOS scripts/live-media-preflight.sh. It runs the fisherman
# shipped in the live root, which hashes every embedded blob before it looks at
# the (nonexistent) disk. The script's --iso mode reads squashfs roots only, so
# this one assembles the live root as tbox-live does and uses --root:
#
#   ISO (loop, ro) -> /LiveOS/*.rootfs.sfs (EROFS, loop, ro) -> overlay root,
#   with the ISO read-only at /run/initramfs/live, so the layout is at
#   /run/initramfs/live/OCI, the path in media-input.json.
#
# Two checks, both required:
#   1. The ISO as built must report "every embedded blob verified". "not run"
#      (no receipt) exits 0 in PREFLIGHT, but a pinned build must carry a
#      receipt, so here it is a failure.
#   2. With one byte changed in one layer blob, PREFLIGHT must fail and name
#      that blob. The changed copy is bind-mounted over the original; the ISO
#      is not modified and not copied.
set -euo pipefail

usage="usage: $0 <iso> <workdir> <live-media-preflight.sh>"
ISO="${1:?$usage}"
WORK="${2:?$usage}"
PREFLIGHT="${3:?$usage}"

fail() {
	echo "::error::live media preflight: $*" >&2
	exit 1
}

MOUNTS=()
cleanup() {
	local i
	for ((i = ${#MOUNTS[@]} - 1; i >= 0; i--)); do
		umount "${MOUNTS[$i]}" || true
	done
}
trap cleanup EXIT
# mnt TARGET ARGS...: mount and remember TARGET for cleanup.
mnt() {
	local target=$1
	shift
	mount "$@" "$target"
	MOUNTS+=("$target")
}

iso="$WORK/iso" lower="$WORK/lower" root="$WORK/root"
mkdir -p "$iso" "$lower" "$root" "$WORK/upper" "$WORK/work"

mnt "$iso" -t iso9660 -o loop,ro "$ISO"
shopt -s nullglob
images=("$iso"/LiveOS/*.rootfs.sfs)
[ "${#images[@]}" -eq 1 ] || fail "expected one LiveOS/*.rootfs.sfs in $ISO, found ${#images[@]}"
mnt "$lower" -t erofs -o loop,ro "${images[0]}"
# Writable upper: the preflight puts its recipe in the root's /tmp and
# fisherman takes a lock in /run.
mnt "$root" -t overlay -o "lowerdir=$lower,upperdir=$WORK/upper,workdir=$WORK/work" overlay
live="$root/run/initramfs/live"
mkdir -p "$live"
mnt "$live" --bind "$iso"

# run_preflight LOG: exit status of PREFLIGHT, output shown and kept in LOG.
run_preflight() {
	local rc=0
	"$PREFLIGHT" --root "$root" >"$1" 2>&1 || rc=$?
	cat "$1"
	return "$rc"
}

echo ">>> preflight: the ISO as built"
run_preflight "$WORK/good.log" || fail "an embedded blob of $ISO did not verify"
grep -q 'every embedded blob verified' "$WORK/good.log" ||
	fail "nothing was verified; a pinned build must carry etc/bootc-installer/media-input.json"

echo ">>> preflight: one byte changed in one layer blob"
layout="$live/OCI"
manifest="$(jq -er '.manifests[0].digest' "$layout/index.json")"
layer="$(jq -er '.layers | min_by(.size) | .digest' "$layout/blobs/sha256/${manifest#sha256:}")"
hex="${layer#sha256:}"
bad="$WORK/corrupt-blob"
cp "$layout/blobs/sha256/$hex" "$bad"
chmod u+w "$bad"
# Same size, different content: only hashing can find it.
offset=$(($(stat -c %s "$bad") / 2))
byte="$(od -An -tu1 -j "$offset" -N 1 "$bad" | tr -d ' ')"
printf '%b' "\\0$(printf '%03o' $((byte ^ 255)))" |
	dd of="$bad" bs=1 seek="$offset" conv=notrunc status=none
! cmp -s "$bad" "$layout/blobs/sha256/$hex" || fail "could not change blob $layer"
mnt "$layout/blobs/sha256/$hex" --bind "$bad"
# fisherman refuses a blob that is not on a read-only filesystem, and that
# refusal would hide the hash check.
mount -o remount,bind,ro "$layout/blobs/sha256/$hex"

if run_preflight "$WORK/bad.log"; then
	fail "accepted an ISO with a corrupted blob ($layer)"
fi
grep -qF "hash mismatch: $layer" "$WORK/bad.log" ||
	fail "failed on the corrupted ISO, but not with a hash mismatch of $layer"
echo ">>> preflight: corrupted blob $layer rejected"
