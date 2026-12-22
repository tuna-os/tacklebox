#!/usr/bin/env bash
# Prove that a flatpak app with extra data can install inside customize-live's
# container on this host.
#
#   sudo ./scripts/test-customize-sandbox.sh ./tacklebox
#
# flatpak runs such an app's apply_extra script in a bwrap sandbox that needs
# mount(2), which podman's AppArmor profile denies, and a writable
# /proc/sys/user, which podman mounts read-only. Either one stopped every
# tunaOS live overlay whose image declares Compass or Decks (tuna-os/tunaOS#5955).
# The rules come from the host, so no unit test can see them: run this on an
# AppArmor host (the GitHub Ubuntu runners) to cover both.
#
# The image is Fedora plus bubblewrap and a stand-in flatpak. The stand-in runs
# the real bwrap with the options flatpak passes for apply_extra, so the test
# needs no Flatpak remote. Everything else is the real customize-live path.
set -euo pipefail

TBX="$(realpath "${1:?usage: test-customize-sandbox.sh TACKLEBOX_BINARY}")"
BASE="${TBX_SANDBOX_BASE:-quay.io/fedora/fedora:44}"
IMAGE="localhost/tbox-sandbox-test:base-$$"
OUT="localhost/tbox-sandbox-test:out-$$"
work="$(mktemp -d)"

cleanup() {
	local derived
	# customize-live also leaves its localhost/tbox-live-custom:<key> tag.
	derived="$(podman images --no-trunc --format '{{.ID}} {{.Repository}}:{{.Tag}}' |
		awk -v id="$(podman image inspect --format 'sha256:{{.Id}}' "$OUT" 2>/dev/null || echo none)" \
			'$1 == id && $2 ~ /tbox-live-custom/ { print $2 }')"
	# shellcheck disable=SC2086 # one tag per word
	podman rmi --force --ignore "$OUT" $derived "$IMAGE" >/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

echo "AppArmor: $(cat /sys/module/apparmor/parameters/enabled 2>/dev/null || echo absent)"
podman --version

cat >"$work/flatpak" <<'STUB'
#!/bin/bash
# Stand-in for flatpak: see scripts/test-customize-sandbox.sh.
[[ "$1" == preinstall && "$2" != --help ]] || exit 0
if (: >/proc/sys/vm/swappiness) 2>/dev/null; then
	echo "FAIL: /proc/sys outside user/ is writable" >&2
	exit 1
fi
bwrap --ro-bind / / --unshare-user --disable-userns --cap-drop ALL \
	true && touch /etc/apply-extra-ran
STUB
chmod 0755 "$work/flatpak"
cat >"$work/Containerfile" <<EOF
FROM ${BASE}
RUN dnf -y install bubblewrap util-linux && dnf clean all
COPY flatpak /usr/local/bin/flatpak
RUN install -d /etc/flatpak/preinstall.d && touch /etc/flatpak/preinstall.d/test.preinstall
EOF
podman build --log-level error -t "$IMAGE" "$work"

mkdir "$work/script"
cat >"$work/script/check.sh" <<'EOF'
#!/bin/bash
set -eu
test -e /etc/apply-extra-ran
if (: >/proc/sys/user/max_user_namespaces) 2>/dev/null; then
	echo "FAIL: /proc/sys/user stayed writable after the preinstall step" >&2
	exit 1
fi
EOF
"$TBX" customize-live --image "$IMAGE" --script "$work/script/check.sh" --tag "$OUT"
echo "PASS: apply_extra sandbox ran inside the customize container"
