package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/runner"
)

// verifyLayout describes a one-layer source image for the verify command.
type verifyLayout struct {
	dirTransport                        bool // dir: layout instead of OCI
	manifestType, configType, layerType string
}

// writeVerifyLayout writes the image and returns its skopeo reference and the
// path of the layer blob.
//
// The blob is the uncompressed tar, which is what containers-storage hands to
// a copy: it keeps layers unpacked but keeps the image's manifest.
func writeVerifyLayout(t *testing.T, dir string, l verifyLayout) (string, string) {
	t.Helper()
	blobs, ref := filepath.Join(dir, "blobs", "sha256"), "oci:"+dir+":img"
	if l.dirTransport {
		blobs, ref = dir, "dir:"+dir
	}
	if err := os.MkdirAll(blobs, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	desc := func(mediaType string, data []byte) map[string]any {
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		write(filepath.Join(blobs, sum), data)
		return map[string]any{"mediaType": mediaType, "digest": "sha256:" + sum, "size": len(data)}
	}
	marshal := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	raw := make([]byte, 10240) // an empty tar archive
	layer := desc(l.layerType, raw)
	config := desc(l.configType, marshal(map[string]any{
		"architecture": "arm64",
		"os":           "linux",
		"rootfs": map[string]any{
			"type":     "layers",
			"diff_ids": []string{fmt.Sprintf("sha256:%x", sha256.Sum256(raw))},
		},
	}))
	image := marshal(map[string]any{
		"schemaVersion": 2,
		"mediaType":     l.manifestType,
		"config":        config,
		"layers":        []any{layer},
	})
	if l.dirTransport {
		write(filepath.Join(dir, "manifest.json"), image)
		write(filepath.Join(dir, "version"), []byte("Directory Transport Version: 1.1\n"))
	} else {
		manifest := desc(l.manifestType, image)
		manifest["annotations"] = map[string]string{"org.opencontainers.image.ref.name": "img"}
		write(filepath.Join(dir, "index.json"), marshal(map[string]any{"schemaVersion": 2, "manifests": []any{manifest}}))
		write(filepath.Join(dir, "oci-layout"), []byte(`{"imageLayoutVersion":"1.0.0"}`))
	}
	return ref, filepath.Join(blobs, strings.TrimPrefix(layer["digest"].(string), "sha256:"))
}

// The verify command must accept every manifest format a payload can have, and
// still reject a layer that no longer matches its digest
// (tuna-os/tacklebox#624). Only the containers-storage source is swapped for a
// layout on disk; skopeo is real.
func TestVerifyOfflineStorePayload_LayerFormats(t *testing.T) {
	if _, err := exec.LookPath("skopeo"); err != nil {
		t.Skip("skopeo not installed")
	}
	t.Setenv("TACKLEBOX_CONTEXT", "user")
	t.Setenv("SUDO_USER", "")
	t.Setenv("TACKLEBOX_OFFLINE_COPY_TIMEOUT", "120")

	oci := func(layer string) verifyLayout {
		return verifyLayout{
			manifestType: "application/vnd.oci.image.manifest.v1+json",
			configType:   "application/vnd.oci.image.config.v1+json",
			layerType:    "application/vnd.oci.image.layer.v1." + layer,
		}
	}
	formats := map[string]verifyLayout{
		"oci zstd": oci("tar+zstd"),
		"oci gzip": oci("tar+gzip"),
		"oci tar":  oci("tar"),
		// An OCI layout cannot hold a Docker manifest.
		"docker schema2": {
			dirTransport: true,
			manifestType: "application/vnd.docker.distribution.manifest.v2+json",
			configType:   "application/vnd.docker.container.image.v1+json",
			layerType:    "application/vnd.docker.image.rootfs.diff.tar.gzip",
		},
	}

	for format, l := range formats {
		for name, corrupt := range map[string]bool{"intact": false, "corrupt layer": true} {
			t.Run(format+"/"+name, func(t *testing.T) {
				staging := t.TempDir()
				ref, layer := writeVerifyLayout(t, t.TempDir(), l)
				if corrupt {
					// Same size, so only the digest check can reject it.
					if err := os.WriteFile(layer, bytes.Repeat([]byte{1}, 10240), 0o644); err != nil {
						t.Fatal(err)
					}
				}

				source := regexp.MustCompile(`'containers-storage:[^']*'`)
				var output []byte
				oldRunFn := runner.RunFn
				t.Cleanup(func() { runner.RunFn = oldRunFn })
				runner.RunFn = func(_ io.Reader, _ string, args ...string) error {
					script := source.ReplaceAllLiteralString(args[len(args)-1], shellEsc(ref))
					script = strings.Replace(script, "skopeo copy", "skopeo --insecure-policy copy", 1)
					var err error
					output, err = exec.Command("sh", "-c", script).CombinedOutput()
					return err
				}

				err := verifyOfflineStorePayload("ghcr.io/tuna-os/app:stable",
					filepath.Join(staging, "tbox-offline-store"), filepath.Join(staging, "run"))
				if corrupt && (err == nil || !strings.Contains(strings.ToLower(string(output)), "digest")) {
					t.Fatalf("corrupt layer was not rejected on its digest: %v\n%s", err, output)
				}
				if !corrupt && err != nil {
					t.Fatalf("verify: %v\n%s", err, output)
				}
				if left, _ := os.ReadDir(staging); len(left) != 0 {
					t.Errorf("verify left scratch data behind: %v", left)
				}
			})
		}
	}
}
