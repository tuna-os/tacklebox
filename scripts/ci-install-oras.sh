#!/usr/bin/env bash
# ci-install-oras.sh — install a checksum-verified ORAS CLI to /usr/local/bin/oras.
#
# Uses the official v1.3.4 release checksums (same pins as tunaos-packages).
# An unsupported architecture or checksum mismatch fails closed before extraction.
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/ci-lib.sh
. "$SCRIPT_DIR/ci-lib.sh"

version="1.3.4"
case "$(uname -m)" in
x86_64)
	arch="amd64"
	sha256="f27adb935022d94df8dc77719c322dda592c78a0d57a6f7dcdd8d900b248c454"
	;;
aarch64 | arm64)
	arch="arm64"
	sha256="15702c6e3a4a56a8bd8ac5c17efdbcab56d9bada661ccbcf017f5b10c1d89399"
	;;
*)
	ci_err "unsupported architecture for ORAS: $(uname -m)"
	exit 1
	;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

archive="oras_${version}_linux_${arch}.tar.gz"
curl --fail --location --retry 3 --silent --show-error \
	"https://github.com/oras-project/oras/releases/download/v${version}/${archive}" \
	--output "${tmp}/${archive}"
printf '%s  %s\n' "$sha256" "${tmp}/${archive}" | sha256sum --check -
tar -xzf "${tmp}/${archive}" -C "$tmp" oras
ci_sudo install -m 0755 "${tmp}/oras" /usr/local/bin/oras
oras version
