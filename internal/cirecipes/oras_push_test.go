package cirecipes

import (
	"path/filepath"
	"strings"
	"testing"
)

const fakeOras = `#!/bin/bash
set -euo pipefail
S="$FAKE_STATE"
mkdir -p "$S"
echo "oras $*" >> "$S/oras-calls.log"
cmd=$1
shift
case "$cmd" in
login)
	cat > "$S/oras-login-token"
	;;
push)
	printf 'cwd=%s\n' "$PWD" > "$S/oras-push-cwd"
	echo "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	;;
manifest)
	sub=$1
	shift
	if [ "$sub" = "fetch" ]; then
		n=$(cat "$S/fetch-count" 2>/dev/null || echo 0)
		n=$((n + 1))
		echo "$n" > "$S/fetch-count"
		if [ "$n" -le "${FAKE_ORAS_FETCH_FAIL_FIRST:-0}" ]; then
			exit 1
		fi
		echo '{"mediaType":"application/vnd.oci.image.manifest.v1+json"}'
		exit 0
	fi
	exit 1
	;;
*)
	exit 1
	;;
esac
`

func TestPushIsoGhcrSuccessAndRetry(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.bin, "oras"), fakeOras, 0o755)

	isoDir := filepath.Join(e.tmp, "iso-out")
	iso := filepath.Join(isoDir, "bazzite-aio.iso")
	sums := filepath.Join(isoDir, "SHA256SUMS")
	summary := filepath.Join(e.tmp, "summary.md")
	e.write(iso, "fake-iso-bytes", 0o644)
	e.write(sums, "deadbeef  bazzite-aio.iso\n", 0o644)

	extra := map[string]string{
		"GH_TOKEN":                   "test-token",
		"GITHUB_ACTOR":               "github-actions[bot]",
		"GITHUB_REPOSITORY":          "Tuna-OS/tacklebox",
		"GITHUB_REPOSITORY_OWNER":    "Tuna-OS",
		"GITHUB_SHA":                 "abcdef1234567890",
		"GITHUB_STEP_SUMMARY":        summary,
		"ORAS_RESOLVE_ATTEMPTS":      "3",
		"ORAS_RESOLVE_SLEEP":         "0",
		"FAKE_ORAS_FETCH_FAIL_FIRST": "1",
	}

	out, rc := e.runEnv(extra, "ci-push-iso-ghcr.sh", iso, sums, "bazzite-aio", "Bazzite AIO ISO")
	if rc != 0 {
		t.Fatalf("ci-push-iso-ghcr.sh failed (%d): %s", rc, out)
	}

	calls := e.read(filepath.Join(e.state, "oras-calls.log"))
	if !strings.Contains(calls, "oras login ghcr.io -u github-actions[bot] --password-stdin") {
		t.Fatalf("missing oras login call:\n%s", calls)
	}
	if !strings.Contains(calls, "ghcr.io/tuna-os/tacklebox-iso:bazzite-aio-") || !strings.Contains(calls, ",bazzite-aio-latest") {
		t.Fatalf("missing lowercase repo or dual tag in oras push:\n%s", calls)
	}
	if !strings.Contains(calls, "bazzite-aio.iso:application/x-iso9660-image SHA256SUMS:text/plain") {
		t.Fatalf("expected relative artifact paths in oras push:\n%s", calls)
	}
	cwd := strings.TrimSpace(e.read(filepath.Join(e.state, "oras-push-cwd")))
	if cwd != "cwd="+isoDir {
		t.Fatalf("oras push cwd = %q, want cwd=%s", cwd, isoDir)
	}
	sumText := e.read(summary)
	if !strings.Contains(sumText, "## Bazzite AIO ISO pushed to GHCR") ||
		!strings.Contains(sumText, "oras pull ghcr.io/tuna-os/tacklebox-iso:bazzite-aio-latest") {
		t.Fatalf("unexpected step summary:\n%s", sumText)
	}
}

func TestPushIsoGhcrRefusesInvalidInputs(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.bin, "oras"), fakeOras, 0o755)

	isoDir := filepath.Join(e.tmp, "iso-out")
	otherDir := filepath.Join(e.tmp, "other")
	iso := filepath.Join(isoDir, "test.iso")
	sums := filepath.Join(isoDir, "SHA256SUMS")
	otherSums := filepath.Join(otherDir, "SHA256SUMS")
	e.write(iso, "fake-iso", 0o644)
	e.write(sums, "abc  test.iso\n", 0o644)
	e.write(otherSums, "abc  test.iso\n", 0o644)

	baseEnv := map[string]string{
		"GH_TOKEN":                "test-token",
		"GITHUB_ACTOR":            "actor",
		"GITHUB_REPOSITORY":       "tuna-os/tacklebox",
		"GITHUB_REPOSITORY_OWNER": "tuna-os",
		"GITHUB_SHA":              "abcdef1234567890",
		"ORAS_RESOLVE_ATTEMPTS":   "2",
		"ORAS_RESOLVE_SLEEP":      "0",
	}

	// Different directories must fail before touching oras.
	if out, rc := e.runEnv(baseEnv, "ci-push-iso-ghcr.sh", iso, otherSums, "test"); rc == 0 {
		t.Fatalf("expected failure when checksum is in a different dir: %s", out)
	}
	// Missing token must fail.
	noTok := map[string]string{
		"GITHUB_ACTOR":            "actor",
		"GITHUB_REPOSITORY":       "tuna-os/tacklebox",
		"GITHUB_REPOSITORY_OWNER": "tuna-os",
		"GITHUB_SHA":              "abcdef1234567890",
	}
	if out, rc := e.runEnv(noTok, "ci-push-iso-ghcr.sh", iso, sums, "test"); rc == 0 {
		t.Fatalf("expected failure when GH_TOKEN is unset: %s", out)
	}
	// Unresolvable digest must fail.
	failFetch := map[string]string{}
	for k, v := range baseEnv {
		failFetch[k] = v
	}
	failFetch["FAKE_ORAS_FETCH_FAIL_FIRST"] = "99"
	if out, rc := e.runEnv(failFetch, "ci-push-iso-ghcr.sh", iso, sums, "test"); rc == 0 {
		t.Fatalf("expected failure when manifest fetch keeps failing: %s", out)
	}
}
