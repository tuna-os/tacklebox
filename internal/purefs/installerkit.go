// Installer kit: media that starts an image from outside the catalog, with
// TunaOS's installer added to its own live desktop.
//
// The installer is a system Flatpak, which carries its own runtime, so one
// copy runs on any distribution that has flatpak and a desktop. The kit takes
// it from the published live overlay of a curated image: the same bytes that
// installer media of that image already ship. Nothing is built per system.
package purefs

import (
	"fmt"
	"path"
	"strings"

	"github.com/tuna-os/tacklebox/internal/oci"
)

// InstallerKit names the published live overlay to take the installer from.
type InstallerKit struct {
	// Name is what the installer calls the system on the media.
	Name string `json:"name,omitempty"`
	// Source is the curated image whose live overlay has the installer, for
	// example "tuna-os/bonito:gnome".
	Source string `json:"source"`
	// OverlayDigest is the overlay manifest to use.
	OverlayDigest string `json:"overlayDigest"`
	// BaseDigest is the image that overlay was built on. Its layers are not
	// part of the kit.
	BaseDigest string `json:"baseDigest"`
	// Registry is where Source lives. Default: DefaultRegistry.
	Registry string `json:"registry,omitempty"`
}

// Validate checks the reference and the digests.
func (k *InstallerKit) Validate() error {
	if _, ok := LiveOverlayRef(k.Source); !ok {
		return fmt.Errorf("installer kit source %q must be tuna-os/<variant>:<flavor>", k.Source)
	}
	for name, d := range map[string]string{"overlayDigest": k.OverlayDigest, "baseDigest": k.BaseDigest} {
		if !validOfflineDigest(d) {
			return fmt.Errorf("installer kit %s %q must be sha256:<64 lowercase hex>", name, d)
		}
	}
	return nil
}

const installerAppID = "org.bootcinstaller.Installer"

// kitPaths is what the kit takes from the overlay. Everything else in it
// (accounts, package databases, compiled caches) belongs to its own base.
var kitPaths = []string{
	"var/lib/flatpak",
	"etc/polkit-1/rules.d/99-live-installer.rules",
	"usr/share/polkit-1/actions/org.tunaos.Installer.policy",
}

// CanHostInstaller reports why an image cannot run the kit, or nil. The
// installer needs a desktop to show itself in and flatpak to run.
func CanHostInstaller(root *oci.Node) error {
	if d := DetectDesktop(root); d == "" || d == "none" {
		return fmt.Errorf("the image has no desktop for the installer to run in")
	}
	if !binInTree(root, "flatpak") {
		return fmt.Errorf("the image has no flatpak, which the installer needs")
	}
	if root.Lookup("var/lib/flatpak/repo") != nil {
		return fmt.Errorf("the image already ships a Flatpak installation, which the installer's would replace")
	}
	return nil
}

// GraftInstallerKit puts the installer of overlay (the delta layers of a live
// overlay, unpacked alone) into root, and makes the live session start it.
func GraftInstallerKit(root *oci.Node, store oci.BlobStore, overlay *oci.Node, name string) error {
	if overlay.Lookup("var/lib/flatpak/app/"+installerAppID) == nil {
		return fmt.Errorf("installer kit: the overlay has no %s", installerAppID)
	}
	for _, p := range kitPaths {
		n := overlay.Lookup(p)
		if n == nil {
			return fmt.Errorf("installer kit: the overlay has no /%s", p)
		}
		if err := linksStayInside(n); err != nil {
			return fmt.Errorf("installer kit: %w", err)
		}
		ensureDir(root, path.Dir(p)).Children[path.Base(p)] = n
	}

	title := "Install " + strings.Join(strings.Fields(name), " ")
	if err := writeFileNode(root, store, "etc/xdg/autostart/org.tunaos.installer-live.desktop",
		"[Desktop Entry]\nType=Application\nName="+title+"\nExec=flatpak run "+installerAppID+"\nIcon="+installerAppID+"\n", 0o644); err != nil {
		return err
	}
	// The installer reads its steps here; WriteInstallerPayload adds the rest.
	const recipe = `{
  "log_file": "/var/log/bootc-installer.log",
  "steps": {
    "welcome": {"template": "welcome", "protected": true},
    "image": {"template": "image", "protected": true},
    "disk": {"template": "disk"},
    "encryption": {"template": "encryption"}
  }
}
`
	if err := writeFileNode(root, store, InstallerRecipeTreePath, recipe, 0o644); err != nil {
		return err
	}
	// GNOME's first-run setup would cover the installer in the live session.
	for _, home := range []string{"var/home/liveuser", "home/liveuser"} {
		dir := root.Lookup(home)
		if dir == nil || dir.Type != oci.TypeDir {
			continue
		}
		config := ensureDir(dir, ".config")
		config.UID, config.GID = dir.UID, dir.GID
		if err := writeFileNode(dir, store, ".config/gnome-initial-setup-done", "yes\n", 0o644); err != nil {
			return err
		}
		done := config.Children["gnome-initial-setup-done"]
		done.UID, done.GID = dir.UID, dir.GID
	}
	return nil
}

// linksStayInside refuses a hardlink to a file that is not part of the kit:
// it would dangle, or point at whatever the image has at that path.
func linksStayInside(n *oci.Node) error {
	if n.Type != oci.TypeDir {
		return nil
	}
	return n.Walk(func(p string, c *oci.Node) error {
		if c.Type == oci.TypeHardlink && !strings.HasPrefix(c.Target, "var/lib/flatpak/") {
			return fmt.Errorf("%s links to %s, outside the kit", p, c.Target)
		}
		return nil
	})
}
