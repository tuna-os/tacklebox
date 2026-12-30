package purefs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
)

func hostTree(t *testing.T, without ...string) (*oci.Node, *oci.MemStore) {
	files := map[string]string{
		"usr/share/wayland-sessions/plasma.desktop": "",
		"usr/bin/flatpak":                           "",
		"home/liveuser/.bashrc":                     "",
	}
	for _, p := range without {
		delete(files, p)
	}
	return payloadTree(t, files)
}

func TestCanHostInstaller(t *testing.T) {
	root, _ := hostTree(t)
	if err := CanHostInstaller(root); err != nil {
		t.Fatal(err)
	}
	for name, drop := range map[string]string{"desktop": "usr/share/wayland-sessions/plasma.desktop", "flatpak": "usr/bin/flatpak"} {
		root, _ := hostTree(t, drop)
		if err := CanHostInstaller(root); err == nil {
			t.Errorf("an image with no %s can host the installer", name)
		}
	}
	own, _ := payloadTree(t, map[string]string{"usr/share/wayland-sessions/plasma.desktop": "", "usr/bin/flatpak": "", "var/lib/flatpak/repo/config": ""})
	if err := CanHostInstaller(own); err == nil {
		t.Error("an image's own Flatpak installation would be replaced")
	}
}

func TestGraftInstallerKit(t *testing.T) {
	overlay, _ := payloadTree(t, map[string]string{
		"var/lib/flatpak/app/org.bootcinstaller.Installer/current": "x",
		"var/lib/flatpak/repo/config":                              "",
		"etc/polkit-1/rules.d/99-live-installer.rules":             "rules",
		"usr/share/polkit-1/actions/org.tunaos.Installer.policy":   "policy",
		"etc/passwd": "root:x:0:0::/root:/bin/sh\n",
	})
	// The overlay's bodies live in its own store; a build shares one.
	root, store := hostTree(t)
	if err := GraftInstallerKit(root, store, overlay, "Silverblue"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"var/lib/flatpak/repo/config", "etc/polkit-1/rules.d/99-live-installer.rules",
		"etc/xdg/autostart/org.tunaos.installer-live.desktop", "home/liveuser/.config/gnome-initial-setup-done", InstallerRecipeTreePath} {
		if root.Lookup(p) == nil {
			t.Errorf("no /%s", p)
		}
	}
	if root.Lookup("etc/passwd") != nil {
		t.Error("the overlay's accounts came with the kit")
	}

	p := &PayloadSource{Image: "ghcr.io/ublue-os/silverblue-main:latest", Name: "Silverblue", PlatformManifestDigest: "sha256:" + strings.Repeat("a", 64)}
	if err := WriteInstallerPayload(root, store, p, Layout{Bootloader: "grub2", Filesystem: "btrfs"}); err != nil {
		t.Fatal(err)
	}
	var recipe map[string]any
	if err := json.Unmarshal([]byte(readProbeFile(root, store, InstallerRecipeTreePath)), &recipe); err != nil {
		t.Fatal(err)
	}
	if recipe["imgref"] != p.Image || recipe["steps"] == nil {
		t.Errorf("recipe: %v", recipe)
	}
}

func TestGraftInstallerKitRefusesAnOverlayWithoutTheInstaller(t *testing.T) {
	overlay, _ := payloadTree(t, map[string]string{"var/lib/flatpak/repo/config": ""})
	root, store := hostTree(t)
	if err := GraftInstallerKit(root, store, overlay, "x"); err == nil {
		t.Fatal("grafted a kit with no installer")
	}
}
