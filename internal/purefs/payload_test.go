package purefs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
)

func payloadTree(t *testing.T, files map[string]string) (*oci.Node, *oci.MemStore) {
	t.Helper()
	root := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	store := &oci.MemStore{}
	for p, content := range files {
		if err := writeFileNode(root, store, p, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, store
}

func TestProbeLayout(t *testing.T) {
	const sealed = "[composefs]\nenabled = yes\n"
	grub := map[string]string{"usr/lib/bootupd/updates/EFI/fedora/grubx64.efi": "MZ"}
	with := func(extra ...string) map[string]string {
		m := map[string]string{}
		for k, v := range grub {
			m[k] = v
		}
		for i := 0; i < len(extra); i += 2 {
			m[extra[i]] = extra[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  Layout
	}{
		"fedora":                 {with("usr/lib/os-release", "ID=fedora\n"), Layout{"grub2", false, "btrfs"}},
		"el":                     {with("usr/lib/os-release", "ID=almalinux\nID_LIKE=\"rhel fedora\"\n"), Layout{"grub2", false, "xfs"}},
		"el sealed with bootupd": {with("usr/lib/os-release", "ID=centos\n", "usr/lib/ostree/prepare-root.conf", sealed), Layout{"grub2", false, "ext4"}},
		"current bootupd": {map[string]string{
			"usr/lib/bootupd/updates/EFI.json":              "{}",
			"usr/lib/efi/grub2/2.12/EFI/fedora/grubx64.efi": "MZ",
			"usr/lib/efi/shim/16.0/EFI/fedora/shimx64.efi":  "MZ",
			"usr/lib/os-release":                            "ID=bazzite\nID_LIKE=fedora\n",
		}, Layout{"grub2", false, "btrfs"}},
		"composefs, old kernel": {map[string]string{
			"usr/lib/ostree/prepare-root.conf":   sealed,
			"usr/lib/os-release":                 "ID=fedora\n",
			"usr/lib/modules/6.17.1-200/vmlinuz": "K",
		}, Layout{"systemd", true, "ext4"}},
		"systemd-boot, new kernel": {map[string]string{
			"usr/lib/systemd/boot/efi/systemd-bootaa64.efi": "MZ",
			"usr/lib/os-release":                            "ID=arch\n",
			"usr/lib/modules/7.5.1-arch1/vmlinuz":           "K",
		}, Layout{"systemd", true, "btrfs"}},
	} {
		t.Run(name, func(t *testing.T) {
			root, store := payloadTree(t, c.files)
			got, err := ProbeLayout(root, store)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
	root, store := payloadTree(t, map[string]string{"usr/lib/os-release": "ID=fedora\n"})
	if _, err := ProbeLayout(root, store); err == nil {
		t.Error("an image with no boot path must be refused, not guessed")
	}
}

func TestProbeStoreKeepsOnlySmallBodies(t *testing.T) {
	s := &ProbeStore{}
	big := strings.Repeat("x", probeBlobCap*3)
	ref, n, err := s.Put(strings.NewReader(big))
	if err != nil || ref != "" || n != int64(len(big)) {
		t.Fatalf("big body: ref %q, size %d, err %v", ref, n, err)
	}
	ref, _, err = s.Put(strings.NewReader("ID=fedora\n"))
	if err != nil || ref == "" {
		t.Fatalf("small body: ref %q, err %v", ref, err)
	}
}

// The installer must end up naming the payload and nothing of the live system.
func TestWriteInstallerPayloadThenBind(t *testing.T) {
	const image = "quay.io/fedora/fedora-silverblue:44"
	digest := "sha256:" + strings.Repeat("a", 64)
	root, store := payloadTree(t, map[string]string{
		InstallerRecipeTreePath: `{"imgref":"ghcr.io/tuna-os/bonito:gnome","bootloader":"systemd","composeFsBackend":true,"local_imgref":"containers-storage:x","images":[{"imgref":"ghcr.io/tuna-os/bonito:gnome"}],"distro_name":"Bonito","tour":{"a":1}}`,
	})
	p := &PayloadSource{Image: image, Name: "Fedora Silverblue", PlatformManifestDigest: digest}
	if err := WriteInstallerPayload(root, store, p, Layout{"grub2", false, "btrfs"}); err != nil {
		t.Fatal(err)
	}
	media, err := WriteMediaInputJSON(image, digest, "", "", OfflineLayoutLivePath, image, "linux/amd64", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteLiveMarkerFiles(root, store, media); err != nil {
		t.Fatal(err)
	}
	read := func(p string) map[string]any {
		body, err := readFile(store, root.File(p))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	recipe := read(InstallerRecipeTreePath)
	for key, want := range map[string]any{
		"imgref": image, "targetImgref": image, "image": "", "bootloader": "grub2",
		"composeFsBackend": false, "filesystem": "btrfs",
	} {
		if recipe[key] != want {
			t.Errorf("recipe %s = %v, want %v", key, recipe[key], want)
		}
	}
	for _, key := range []string{"images", "local_imgref"} {
		if _, ok := recipe[key]; ok {
			t.Errorf("recipe keeps %s of the live system", key)
		}
	}
	if recipe["tour"] == nil {
		t.Error("recipe lost the frontend's own settings")
	}
	images := read(installerCatalogPath)["images"].([]any)
	if len(images) != 1 || images[0].(map[string]any)["imgref"] != image {
		t.Errorf("catalog = %v, want only the payload", images)
	}

	bare, bareStore := payloadTree(t, map[string]string{"etc/os-release": "ID=fedora\n"})
	if err := WriteInstallerPayload(bare, bareStore, p, Layout{}); err == nil {
		t.Error("a live image with no installer recipe must fail the build")
	}
}

func TestPayloadRequestValidation(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	good := PayloadSource{Image: "ghcr.io/ublue-os/bazzite:stable", PlatformManifestDigest: digest}
	req := BuildRequest{Image: "ghcr.io/tuna-os/bonito:gnome", Payload: &good}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]BuildRequest{
		"custom live image": {Image: "ghcr.io/a/b:c", CustomImage: true, Payload: &good},
		"no digest":         {Image: "ghcr.io/tuna-os/bonito:gnome", Payload: &PayloadSource{Image: good.Image}},
		"no registry host":  {Image: "ghcr.io/tuna-os/bonito:gnome", Payload: &PayloadSource{Image: "ublue-os/bazzite:stable", PlatformManifestDigest: digest}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
