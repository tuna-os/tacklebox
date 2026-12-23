package cirecipes

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSkopeo serves $FAKE_STATE/manifest.json for `skopeo inspect --raw REF`.
const fakeSkopeo = `#!/bin/bash
echo "skopeo $*" >> "$FAKE_STATE/calls.log"
[ "$1 $2" = "inspect --raw" ] || exit 1
cat "$FAKE_STATE/manifest.json"
`

// fakeMount copies what the real mount would show: the ISO tree, the live
// root, or the bind source. The mount options are ignored.
const fakeMount = `#!/bin/bash
S="$FAKE_STATE"
echo "mount $*" >> "$S/calls.log"
case "$*" in
"-t iso9660 "*) cp -r "$S/iso/." "${!#}" ;;
"-t erofs "*) cp -r "$S/rootfs/." "${!#}" ;;
"-t overlay "*) cp -r "$S/rootfs/." "${!#}" ;;
"--bind "*) if [ -d "$2" ]; then cp -r "$2/." "$3"; else cp -f "$2" "$3"; fi ;;
"-o remount,bind,ro "*) ;;
*) echo "mount $*" >> "$S/forbidden.log"; exit 1 ;;
esac
`

// fakePreflight has the contract of tunaOS scripts/live-media-preflight.sh:
// "not run" and exit 0 without a receipt, a named hash mismatch and exit 1 for
// a bad blob. --iso reads the ISO itself, so here it reads the trees behind the
// fake mounts; --root reads the assembled root. FAKE_PREFLIGHT=blind never hashes; =flaky fails its second run
// for a reason that has nothing to do with the blob.
const fakePreflight = `#!/bin/bash
echo "preflight $*" >> "$FAKE_STATE/calls.log"
case "$1" in
--iso) root="$FAKE_STATE/rootfs" layout="$FAKE_STATE/iso/OCI" ;;
--root) root="$2" layout="$2/run/initramfs/live/OCI" ;;
*) exit 2 ;;
esac
if [ ! -s "$root/etc/bootc-installer/media-input.json" ]; then
	echo "live-media-preflight: not run: no media-input.json receipt"
	exit 0
fi
if [ "$FAKE_PREFLIGHT" = flaky ] && [ -e "$FAKE_STATE/ran" ]; then
	echo "fisherman: fatal: cannot take the install lock"
	exit 1
fi
touch "$FAKE_STATE/ran"
if [ "$FAKE_PREFLIGHT" != blind ]; then
	for b in "$layout"/blobs/sha256/*; do
		if [ "$(sha256sum "$b" | cut -d' ' -f1)" != "${b##*/}" ]; then
			echo "fisherman: fatal: bound blob hash mismatch: sha256:${b##*/}"
			exit 1
		fi
	done
fi
echo "live-media-preflight: ok, every embedded blob verified"
`

const (
	amd64Digest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	v2Digest    = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	armDigest   = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

func (e *env) request(manifest string) (out string, rc int, req map[string]any) {
	e.t.Helper()
	e.write(filepath.Join(e.bin, "skopeo"), fakeSkopeo, 0o755)
	e.write(filepath.Join(e.state, "manifest.json"), manifest, 0o644)
	file := filepath.Join(e.tmp, "request.json")
	out, rc = e.just(nil, "ci-pure-request", "tuna-os/yellowfin:niri", file)
	if body := e.read(file); body != "" {
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			e.t.Fatalf("request is not JSON: %v\n%s", err, body)
		}
	}
	return out, rc, req
}

func pinned(req map[string]any) any {
	inputs, _ := req["resolvedInputs"].(map[string]any)
	return inputs["platformManifestDigest"]
}

func TestPureRequestPinsPlainAmd64Manifest(t *testing.T) {
	desc := func(digest, arch, variant string) string {
		return fmt.Sprintf(`{"digest":%q,"platform":{"os":"linux","architecture":%q,"variant":%q}}`, digest, arch, variant)
	}
	e := newEnv(t)
	out, rc, req := e.request(`{"manifests":[` + strings.Join([]string{
		desc(armDigest, "arm64", ""), desc(v2Digest, "amd64", "v2"), desc(amd64Digest, "amd64", ""),
	}, ",") + `]}`)
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	if pinned(req) != amd64Digest || req["image"] != "tuna-os/yellowfin:niri" || req["schemaVersion"] != float64(1) {
		t.Fatalf("request = %v", req)
	}

	e = newEnv(t)
	if out, rc, req := e.request(`{"manifests":[` + desc(armDigest, "arm64", "") + `]}`); rc == 0 || req != nil {
		t.Fatalf("accepted an index without linux/amd64 (rc=%d, request=%v): %s", rc, req, out)
	}
}

func TestPureRequestPinsSingleManifestByItsOwnBytes(t *testing.T) {
	body := `{"config":{},"layers":[]}` + "\n"
	e := newEnv(t)
	out, rc, req := e.request(body)
	if want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body))); rc != 0 || pinned(req) != want {
		t.Fatalf("rc=%d request=%v, want pin %s: %s", rc, req, want, out)
	}
}

// pinnedISO writes the trees the fake mounts show for a pinned ISO.
func (e *env) pinnedISO() (layerPath string) {
	e.t.Helper()
	iso := filepath.Join(e.state, "iso")
	blob := func(body string) (digest, path string) {
		hex := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		path = filepath.Join(iso, "OCI", "blobs", "sha256", hex)
		e.write(path, body, 0o444)
		return "sha256:" + hex, path
	}
	small, layerPath := blob("small layer")
	large, _ := blob("a layer with more bytes")
	manifest, _ := blob(fmt.Sprintf(`{"layers":[{"digest":%q,"size":23},{"digest":%q,"size":11}]}`, large, small))
	e.write(filepath.Join(iso, "OCI", "index.json"), fmt.Sprintf(`{"manifests":[{"digest":%q}]}`, manifest), 0o644)
	e.write(filepath.Join(iso, "LiveOS", "yellowfin-niri.rootfs.sfs"), "", 0o644)
	e.write(filepath.Join(e.state, "rootfs", "etc", "bootc-installer", "media-input.json"), "{}", 0o644)
	e.write(filepath.Join(e.bin, "mount"), fakeMount, 0o755)
	e.write(filepath.Join(e.tmp, "preflight.sh"), fakePreflight, 0o755)
	return layerPath
}

func (e *env) preflight(mode string) (string, int) {
	e.t.Helper()
	out, rc := e.just(map[string]string{"FAKE_PREFLIGHT": mode},
		"ci-pure-preflight", "x.iso", filepath.Join(e.tmp, "pf"), filepath.Join(e.tmp, "preflight.sh"))
	if f := e.forbidden(); f != "" {
		e.t.Fatalf("unexpected mount: %s", f)
	}
	return out, rc
}

func TestPurePreflightVerifiesBlobsAndRejectsCorruption(t *testing.T) {
	e := newEnv(t)
	layer := e.pinnedISO()
	out, rc := e.preflight("")
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	for _, want := range []string{"every embedded blob verified", "corrupted blob sha256:" + filepath.Base(layer) + " rejected"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// The intact ISO goes through --iso, before this script mounts anything;
	// only the corrupted check uses the root assembled here.
	want := "preflight --iso x.iso\n"
	if calls := e.calls(); !strings.HasPrefix(calls, want) || strings.Count(calls, "preflight --iso ") != 1 ||
		strings.Count(calls, "preflight --root ") != 1 {
		t.Errorf("want one --iso run first and one --root run:\n%s", calls)
	}
	if got := strings.Count(e.calls(), "umount "); got != 5 {
		t.Errorf("%d mounts released, want 5:\n%s", got, e.calls())
	}
}

func TestPurePreflightFails(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  string
		spoil func(e *env, layer string)
		want  string
	}{
		"blob corrupted in the ISO": {
			spoil: func(e *env, layer string) {
				if err := os.Remove(layer); err != nil {
					e.t.Fatal(err)
				}
				e.write(layer, "SMALL layer", 0o444)
			},
			want: "did not verify",
		},
		"not run without a receipt": {
			spoil: func(e *env, _ string) {
				if err := os.RemoveAll(filepath.Join(e.state, "rootfs", "etc")); err != nil {
					e.t.Fatal(err)
				}
			},
			want: "nothing was verified",
		},
		"corruption accepted":                  {mode: "blind", want: "accepted an ISO with a corrupted blob"},
		"corrupted run fails for other reason": {mode: "flaky", want: "not with a hash mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			layer := e.pinnedISO()
			if tc.spoil != nil {
				tc.spoil(e, layer)
			}
			out, rc := e.preflight(tc.mode)
			if rc == 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("rc=%d, want failure with %q:\n%s", rc, tc.want, out)
			}
		})
	}
}
