// Installer payload: media whose live system is one image (a curated TunaOS
// target with its installer) and whose installed system is another.
//
// An image from outside the catalog brings no installer and no live setup, so
// a stick built from it alone starts a desktop that cannot install anything.
// A BuildRequest `payload` puts that image in the embedded OCI layout instead
// of the live image's own, and points the live system's installer at it.
package purefs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/tuna-os/tacklebox/internal/oci"
)

// PayloadSource is the image the installer on the media puts on the disk.
type PayloadSource struct {
	// Image is the full reference, registry host included
	// ("ghcr.io/owner/name:tag"). The installed system tracks it for updates.
	Image string `json:"image"`
	// Name is what the installer calls the system.
	Name string `json:"name,omitempty"`
	// PlatformManifestDigest is the manifest the caller verified. Required:
	// the build fetches exactly it, never what the tag names later.
	PlatformManifestDigest string `json:"platformManifestDigest"`
	// IndexDigest is the index that listed it, if any.
	IndexDigest string `json:"indexDigest,omitempty"`
}

// Split gives the registry base URL, the repository and the tag.
func (p *PayloadSource) Split() (registry, repo, tag string, err error) {
	name, tag, ok := SplitImageRef(p.Image)
	if ok {
		if host, rest, found := strings.Cut(name, "/"); found && strings.ContainsAny(host, ".:") {
			return "https://" + host, rest, tag, nil
		}
	}
	return "", "", "", fmt.Errorf("payload image %q must be <registry>/<repo>:<tag>", p.Image)
}

// Validate checks the reference and the digests.
func (p *PayloadSource) Validate() error {
	if _, _, _, err := p.Split(); err != nil {
		return err
	}
	if !validOfflineDigest(p.PlatformManifestDigest) {
		return fmt.Errorf("payload platformManifestDigest %q must be sha256:<64 lowercase hex>", p.PlatformManifestDigest)
	}
	if p.IndexDigest != "" && !validOfflineDigest(p.IndexDigest) {
		return fmt.Errorf("payload indexDigest %q must be sha256:<64 lowercase hex>", p.IndexDigest)
	}
	return nil
}

// probeBlobCap is the largest body ProbeStore keeps. The files that decide a
// layout (os-release, prepare-root.conf) are far smaller.
const probeBlobCap = 4 << 10

// ProbeStore keeps small file bodies and drops the rest, so a whole image can
// be read into a tree to probe it without writing its files anywhere.
type ProbeStore struct {
	small oci.MemStore
}

// Put stores r when it is small, and only counts it otherwise.
func (s *ProbeStore) Put(r io.Reader) (string, int64, error) {
	head, err := io.ReadAll(io.LimitReader(r, probeBlobCap+1))
	if err != nil {
		return "", 0, err
	}
	if len(head) <= probeBlobCap {
		return s.small.Put(bytes.NewReader(head))
	}
	n, err := io.Copy(io.Discard, r)
	return "", int64(len(head)) + n, err
}

// Open returns a body Put kept.
func (s *ProbeStore) Open(ref string) (io.ReadCloser, error) {
	if ref == "" {
		return nil, fmt.Errorf("probe store: body was not kept")
	}
	return s.small.Open(ref)
}

// Layout is how an image wants to be laid out on a disk.
type Layout struct {
	Bootloader string // "grub2" or "systemd"
	ComposeFs  bool
	Filesystem string // "xfs", "ext4" or "btrfs"
}

// ProbeLayout reads the layout from an image's own files. It follows tunaOS's
// installer-recipe-backend.sh, whose order matters: a bootupd payload comes
// first, so a sealed image that still ships bootupd stays on the ostree path.
// An image that shows neither path is an error: a wrong guess is a disk that
// does not boot.
func ProbeLayout(root *oci.Node, store oci.BlobStore) (Layout, error) {
	sealed := composefsEnabled(root, store)
	layout := Layout{Bootloader: "grub2"}
	switch {
	case hasBootupdGrub(root):
	case sealed || hasMatch(root, "usr/lib/systemd/boot/efi", "systemd-boot", ".efi"):
		layout = Layout{Bootloader: "systemd", ComposeFs: true}
	default:
		return Layout{}, fmt.Errorf("cannot tell how this image boots: it has no bootupd payload, no composefs setting and no systemd-boot")
	}
	layout.Filesystem = "xfs"
	if sealed {
		layout.Filesystem = "ext4" // XFS has no fs-verity
	}
	if btrfsFamily(root, store) {
		if (!sealed && !layout.ComposeFs) || kernelsHaveVerityFix(root) {
			layout.Filesystem = "btrfs"
		} else {
			layout.Filesystem = "ext4"
		}
	}
	return layout, nil
}

// readProbeFile reads a small file, following symlinks and hardlinks.
func readProbeFile(root *oci.Node, store oci.BlobStore, p string) string {
	for range 8 {
		if n := root.File(p); n != nil {
			body, err := readFile(store, n)
			if err != nil {
				return ""
			}
			return body
		}
		n := root.Lookup(p)
		if n == nil || n.Type != oci.TypeSymlink {
			return ""
		}
		if path.IsAbs(n.Target) {
			p = strings.TrimPrefix(path.Clean(n.Target), "/")
		} else {
			p = path.Join(path.Dir(p), n.Target)
		}
	}
	return ""
}

func composefsEnabled(root *oci.Node, store oci.BlobStore) bool {
	section := ""
	for _, line := range strings.Split(readProbeFile(root, store, "usr/lib/ostree/prepare-root.conf"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && section == "[composefs]" && strings.TrimSpace(key) == "enabled" {
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "yes", "true", "1", "signed":
				return true
			}
		}
	}
	return false
}

// hasMatch reports a file <prefix>*<suffix> anywhere below dir.
func hasMatch(root *oci.Node, dir, prefix, suffix string) bool {
	n := root.Lookup(dir)
	if n == nil {
		return false
	}
	for name, c := range n.Children {
		if c.Type == oci.TypeDir {
			if hasMatch(root, path.Join(dir, name), prefix, suffix) {
				return true
			}
		} else if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func hasBootupdGrub(root *oci.Node) bool {
	if hasMatch(root, "usr/lib/bootupd/updates/EFI", "grub", ".efi") {
		return true
	}
	return root.Lookup("usr/lib/bootupd/updates/EFI.json") != nil &&
		hasMatch(root, "usr/lib/efi/grub2", "grub", ".efi") &&
		hasMatch(root, "usr/lib/efi/shim", "shim", ".efi")
}

// btrfsFamily reports a distribution whose kernel has btrfs. EL has none.
func btrfsFamily(root *oci.Node, store oci.BlobStore) bool {
	release := readProbeFile(root, store, "usr/lib/os-release")
	if release == "" {
		release = readProbeFile(root, store, "etc/os-release")
	}
	var id string
	var words []string
	for _, line := range strings.Split(release, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || (key != "ID" && key != "ID_LIKE") {
			continue
		}
		value = strings.Trim(value, `"'`)
		if key == "ID" {
			id = value
		}
		words = append(words, strings.Fields(value)...)
	}
	if id == "hummingbird" { // names rhel in ID_LIKE, ships btrfs
		return true
	}
	family := false
	for _, w := range words {
		switch w {
		case "rhel", "centos", "almalinux", "rocky", "ol", "eln":
			return false
		case "fedora", "arch", "opensuse", "opensuse-tumbleweed", "opensuse-leap", "suse", "ubuntu", "debian", "gentoo":
			family = true
		}
	}
	return family
}

// kernelsHaveVerityFix reports that every kernel is 7.4-rc2 or newer, the
// first with working fs-verity on btrfs.
func kernelsHaveVerityFix(root *oci.Node) bool {
	names := dirChildren(root, "usr/lib/modules")
	for _, rel := range names {
		parts := strings.SplitN(rel, ".", 3)
		if len(parts) < 2 {
			return false
		}
		major, err := strconv.Atoi(parts[0])
		if err != nil {
			return false
		}
		minor, err := strconv.Atoi(strings.SplitN(parts[1], "-", 2)[0])
		if err != nil || major < 7 || (major == 7 && minor < 4) {
			return false
		}
		if major == 7 && minor == 4 && (strings.Contains(rel, "rc0") || strings.Contains(rel, "rc1.")) {
			return false
		}
	}
	return len(names) > 0
}

// installerCatalogPath is the image catalog the installer frontends read
// before their own.
const installerCatalogPath = "etc/bootc-installer/images.json"

// WriteInstallerPayload points the live system's installer at the payload:
// a catalog that names only it, and its layout in the installer recipe. The
// live image's own name, apps and layout must not reach the installed system.
// The recipe's source keys are bound afterwards by WriteLiveMarkerFiles.
func WriteInstallerPayload(root *oci.Node, store oci.BlobStore, p *PayloadSource, layout Layout) error {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		repo, _, _ := SplitImageRef(p.Image)
		name = path.Base(repo)
	}
	leaf := map[string]any{
		"name":                name,
		"imgref":              p.Image,
		"bootloader":          layout.Bootloader,
		"composefs":           layout.ComposeFs,
		"filesystem":          layout.Filesystem,
		"needs_user_creation": true,
		"flatpaks":            []string{},
		"extras":              map[string]bool{},
	}
	catalog, err := json.MarshalIndent(map[string]any{
		"default_image":     p.Image,
		"fallback_flatpaks": []string{},
		"images":            []any{leaf},
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileNode(root, store, installerCatalogPath, string(catalog)+"\n", 0o644); err != nil {
		return fmt.Errorf("installer payload: %w", err)
	}

	n := root.File(InstallerRecipeTreePath)
	if n == nil {
		// Without it the installer would not know what to install.
		return fmt.Errorf("installer payload: the live image has no /%s, so it has no installer to point at %s", InstallerRecipeTreePath, p.Image)
	}
	body, err := readFile(store, n)
	if err != nil {
		return fmt.Errorf("installer payload: %w", err)
	}
	var recipe map[string]any
	if err := json.Unmarshal([]byte(body), &recipe); err != nil || recipe == nil {
		return fmt.Errorf("installer payload: the live image's installer recipe is not a JSON object")
	}
	delete(recipe, "images")
	delete(recipe, "local_imgref")
	delete(recipe, "flatpakVarPath")
	recipe["imgref"] = p.Image
	recipe["bootloader"] = layout.Bootloader
	recipe["composeFsBackend"] = layout.ComposeFs
	recipe["filesystem"] = layout.Filesystem
	recipe["distro_name"] = name
	recipe["welcome_title"] = "Install " + name
	out, err := json.MarshalIndent(recipe, "", "  ")
	if err != nil {
		return err
	}
	return writeFileNode(root, store, InstallerRecipeTreePath, string(out)+"\n", 0o644)
}
