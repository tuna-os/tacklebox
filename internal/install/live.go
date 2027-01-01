package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/tuna-os/tacklebox/internal/kargsd"
	"github.com/tuna-os/tacklebox/internal/runner"
)

// vfsStorePath, when non-empty, causes InstallLive to embed a VFS
// containers-storage store into the rootfs squashfs instead of excluding
// var/lib/containers/storage. Set by the orchestrator when the recipe uses
// composefs backends with offline_payloads (tuna-os/tacklebox#92).
var vfsStorePath string

// SetVFSStorePath sets the VFS store directory to embed in every subsequent
// InstallLive call. Callers must set this before running env installs and
// clear it afterwards.
func SetVFSStorePath(p string) { vfsStorePath = p }

// InstallLive packs the rootfs of image into a single squashfs file at
// dstSquashfs, suitable for a live ISO consumed by tbox-live.
//
// Uses `podman unshare` instead of `sudo podman` so that:
//   - Images in the invoking user's store (e.g. localhost/ images built with
//     plain `podman build`) are accessible even when tacklebox is run via sudo.
//   - UID mappings for overlay layer dirs are correct inside the squashfs
//     (the same reason SuperISO's build-store-sqfs.sh uses podman unshare).
//
// Mount and squashfs happen inside one `podman unshare -- sh -c '...'` session
// because the path returned by `podman image mount` only exists within that
// user-namespace context.
//
// The squashfs is written to a user-writable temp file first, then
// sudo-moved into dstSquashfs (which may be in a root-owned staging tree).
//
// Results are cached under <staging-root>/squashfs-cache keyed by image ID
// + compression settings, so rebuilding a multi-env ISO only re-squashes
// the envs whose image actually changed. compression is the recipe's
// shared_store.compression value ("release"/"max" for distribution
// quality; anything else means the fast default).
func InstallLive(image, dstSquashfs, compression string) error {
	_, err := installLive(image, dstSquashfs, compression, false)
	return err
}

// InstallLiveLabelled is InstallLive for per-env live entries. When
// mksquashfs is 4.6 or later and the image ships an SELinux policy, the
// squashfs also carries security.selinux labels from the image's own
// file_contexts (a pseudo file built inside the same unshare), and the
// returned labelled is true. Labelling is best-effort: if the walk or
// mksquashfs -pf fails, the build falls back to an unlabelled squash with a CI
// warning and labelled is false. Boot arguments are unchanged either way. With
// no policy or an older mksquashfs the output is that of InstallLive. The
// VFS-store variant is labelled the same way.
func InstallLiveLabelled(image, dstSquashfs, compression string) (labelled bool, err error) {
	return installLive(image, dstSquashfs, compression, true)
}

// mksquashfsVersion returns `mksquashfs -version` output; a variable so tests
// can pin the version.
var mksquashfsVersion = func(path string) string {
	out, _ := exec.Command(path, "-version").CombinedOutput()
	return string(out)
}

// selinuxSidecar names the marker stored beside a cached squashfs whose
// labels were embedded.
func selinuxSidecar(cachePath string) string { return cachePath + ".selinux" }

func installLive(image, dstSquashfs, compression string, label bool) (bool, error) {
	if vfsStorePath != "" {
		return installLiveWithStore(image, vfsStorePath, dstSquashfs, compression, label)
	}

	mountSerialise.Lock()
	defer mountSerialise.Unlock()

	mksquashfsPath, err := exec.LookPath("mksquashfs")
	if err != nil {
		return false, fmt.Errorf("mksquashfs not found in PATH: %w", err)
	}
	tboxPath := ""
	if label && squashfsXattrPseudo(mksquashfsVersion(mksquashfsPath)) {
		if tboxPath, err = os.Executable(); err != nil {
			tboxPath = ""
		}
	}
	level, block := squashParams(compression)

	// Cache lookup. A failed image-ID resolution disables caching for this
	// env (we still build) rather than failing the build.
	var cachePath string
	if _, id, err := podmanForImage(image); err == nil {
		parts := []string{id}
		if tboxPath != "" {
			parts = append(parts, "layout=selinux-pf-nohl")
		}
		cachePath = filepath.Join(stagingRoot, "squashfs-cache", squashCacheName(parts, level, block))
		if _, err := os.Stat(cachePath); err == nil {
			fmt.Printf(">>> [live] squashfs cache hit for %s\n", image)
			touchCacheHit(cachePath)
			labelled := false
			if tboxPath != "" {
				if _, serr := os.Stat(selinuxSidecar(cachePath)); serr == nil {
					labelled = true
					// Keep the marker as fresh as the squashfs so pruning
					// by age cannot separate them.
					touchCacheHit(selinuxSidecar(cachePath))
				}
			}
			return labelled, placeSquashfs(cachePath, dstSquashfs)
		}
	}

	// Write to a user-writable temp file; sudo-move to final dest
	// afterwards. The temp file is owned by root (tacklebox runs under
	// sudo), but mksquashfs runs as the original user inside podman
	// unshare — tempSquashFile makes it world-writable for that reason.
	tmpPath, err := tempSquashFile()
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(filepath.Dir(filepath.Dir(tmpPath)))

	// Single podman unshare session: mount → squashfs → unmount.
	// shellEscape is applied to every variable interpolated into the script.
	script := fmt.Sprintf(`set -eu
MOUNT=$(podman image mount %s)
trap 'podman image unmount %s' EXIT
%s "$MOUNT" %s \
  -noappend %s -b %s \
  -processors 4 \
  -e proc -e sys -e dev -e run -e tmp \
  -e var/lib/containers/storage`,
		shellEsc(image), shellEsc(image),
		mksquashfsPath, shellEsc(tmpPath),
		squashCompArgs(level), block)

	pfPath := ""
	if tboxPath != "" {
		// Label the mounted tree in the same session: the pseudo file stays
		// empty (and mksquashfs runs without -pf) for an image with no policy.
		pfPath = filepath.Join(filepath.Dir(tmpPath), "selinux.pf")
		if err := os.WriteFile(pfPath, nil, 0600); err != nil {
			return false, err
		}
		if err := os.Chmod(pfPath, 0666); err != nil {
			return false, err
		}
		var excl strings.Builder
		for _, x := range squashExcludes {
			fmt.Fprintf(&excl, " --exclude %s", shellEsc(x))
		}
		// Best-effort: a failed walk or a rejected -pf leaves the build
		// unlabelled (empty pseudo file) with a CI warning, never a failure.
		// Every labelled squash passes -no-hardlinks: bootc images hardlink
		// /usr files to /sysroot/ostree/repo objects, one inode holds one
		// label, and the repo path's default_t leaves PID 1 in kernel_t.
		script = fmt.Sprintf(`set -eu
MOUNT=$(podman image mount %[1]s)
trap 'podman image unmount %[1]s' EXIT
PF=%[4]s
%[3]s selinux-pseudo "$MOUNT" "$PF"%[5]s 2>"$PF.err" || { echo "::warning title=selinux-pseudo failed::$(head -c 2000 "$PF.err" | tr '\n' ' ')" >>"$PF.report"; : > "$PF"; }
squash() {
  %[6]s "$MOUNT" %[2]s "$@" \
    -noappend %[7]s -b %[8]s \
    -processors 4 \
    -e proc -e sys -e dev -e run -e tmp \
    -e var/lib/containers/storage
}
if [ -s "$PF" ]; then
  N=$(wc -l < "$PF")
  echo ">>> [live] selinux pseudo file: $N lines" >>"$PF.report"
  VER=$(%[6]s -version | head -n1)
  echo "$VER" >>"$PF.report"
  if squash -no-hardlinks -pf "$PF" >"$PF.log" 2>&1; then
    echo "::notice title=SELinux labels embedded::$N pseudo-file lines" >>"$PF.report"
  else
    echo "::warning title=mksquashfs -pf rejected the SELinux pseudo file::$VER | $(tail -n 20 "$PF.log" | tr '\n' ' ' | head -c 2000) | $(head -n 3 "$PF" | tr '\n' ' ')" >>"$PF.report"
    : > "$PF"
    squash
  fi
else
  echo ">>> [live] no SELinux labels for this squashfs" >>"$PF.report"
  squash
fi`,
			shellEsc(image), shellEsc(tmpPath),
			shellEsc(tboxPath), shellEsc(pfPath), excl.String(),
			mksquashfsPath,
			squashCompArgs(level), block)
	}

	fmt.Printf(">>> [live] squashing %s -> %s (podman unshare)\n", image, dstSquashfs)
	if err := runSquashScript(script, pfPath); err != nil {
		return false, fmt.Errorf("squashfs %s: %w", image, err)
	}

	labelled := false
	if pfPath != "" {
		st, err := os.Stat(pfPath)
		labelled = err == nil && st.Size() > 0
	}
	if err := stashSquashfs(tmpPath, cachePath, dstSquashfs); err != nil {
		return labelled, err
	}
	// Marker after the move, so a failed move leaves no orphan sidecar.
	if labelled && cachePath != "" {
		if err := runner.Run("sudo", "touch", selinuxSidecar(cachePath)); err != nil {
			return false, err
		}
	}
	return labelled, nil
}

// runSquashScript runs a squash script and then prints its labelling report.
// runner discards the child's stdout without --verbose, so a labelled script
// writes its warnings and result lines to <pfPath>.report instead. The report
// is printed even when the script fails.
func runSquashScript(script, pfPath string) error {
	err := RunUnshare(script)
	if pfPath != "" {
		// Absent when the script stopped before the labelling step.
		if report, rerr := os.ReadFile(pfPath + ".report"); rerr == nil {
			fmt.Print(string(report))
		}
	}
	return err
}

// InstallLiveWithStore is the composefs VFS-embed variant of InstallLive.
// It packs env's rootfs into a squashfs with the VFS store embedded at
// /var/lib/containers/storage, so the consumer can find offline payloads
// directly in the primary graphroot — no additionalimagestores or driver
// matching required.
//
// The approach uses overlayfs inside podman unshare:
//  1. Mount the image (read-only lower layer)
//  2. Create an overlay upper dir with the VFS store at
//     /var/lib/containers/storage + /etc/containers/storage.conf
//  3. Mount the overlay
//  4. mksquashfs the overlay mount (without excluding var/lib/containers/storage)
//
// This is zero-copy for the image rootfs — only the store is copied into the
// upper dir. The approach follows dakota-iso's pattern for composefs targets.
func InstallLiveWithStore(image, storePath, dstSquashfs, compression string) error {
	_, err := installLiveWithStore(image, storePath, dstSquashfs, compression, false)
	return err
}

// vfsStoreScript is the unshare script of the VFS-embed build. A non-empty
// tboxPath adds the best-effort SELinux pseudo-file step (pfPath); the embedded
// store is deliberately not excluded, so it is labelled too.
func vfsStoreScript(image, storePath, mksquashfsPath, tmpPath, level, block, tboxPath, pfPath string) string {
	head := fmt.Sprintf(`set -eu
LOWER=$(podman image mount %[1]s)
trap 'podman image unmount %[1]s >/dev/null 2>&1 || true' EXIT

STAGE=$(mktemp -d)
UPPER=$(mktemp -d)
WORK=$(mktemp -d)
trap 'umount "$STAGE" 2>/dev/null || true; rm -rf "$STAGE" "$UPPER" "$WORK"' EXIT

# Copy VFS store into upper.
mkdir -p "$UPPER"/var/lib/containers/storage
cp -a %[2]s/* "$UPPER"/var/lib/containers/storage/

# Copy storage.conf from the VFS store root (etc/containers/storage.conf).
if [ -d %[2]s/etc/containers ]; then
  mkdir -p "$UPPER"/etc/containers
  cp -a %[2]s/etc/containers/* "$UPPER"/etc/containers/
fi

# Overlay mount: lower=image rootfs, upper=VFS store additions.
mount -t overlay overlay -o lowerdir="$LOWER",upperdir="$UPPER",workdir="$WORK" "$STAGE"

`, shellEsc(image), shellEsc(storePath))
	if tboxPath == "" {
		return head + fmt.Sprintf(`%[1]s "$STAGE" %[2]s \
  -noappend %[3]s -b %[4]s \
  -processors 4 \
  -e proc -e sys -e dev -e run -e tmp
`, mksquashfsPath, shellEsc(tmpPath), squashCompArgs(level), block)
	}
	var excl strings.Builder
	for _, x := range squashExcludes {
		if x == "var/lib/containers/storage" {
			continue
		}
		fmt.Fprintf(&excl, " --exclude %s", shellEsc(x))
	}
	return head + fmt.Sprintf(`PF=%[4]s
%[3]s selinux-pseudo "$STAGE" "$PF"%[5]s 2>"$PF.err" || { echo "::warning title=selinux-pseudo failed::$(head -c 2000 "$PF.err" | tr '\n' ' ')" >>"$PF.report"; : > "$PF"; }
squash() {
  %[6]s "$STAGE" %[2]s "$@" \
    -noappend %[7]s -b %[8]s \
    -processors 4 \
    -e proc -e sys -e dev -e run -e tmp
}
if [ -s "$PF" ]; then
  N=$(wc -l < "$PF")
  echo ">>> [live] selinux pseudo file: $N lines" >>"$PF.report"
  VER=$(%[6]s -version | head -n1)
  echo "$VER" >>"$PF.report"
  if squash -no-hardlinks -pf "$PF" >"$PF.log" 2>&1; then
    echo "::notice title=SELinux labels embedded::$N pseudo-file lines" >>"$PF.report"
  else
    echo "::warning title=mksquashfs -pf rejected the SELinux pseudo file::$VER | $(tail -n 20 "$PF.log" | tr '\n' ' ' | head -c 2000) | $(head -n 3 "$PF" | tr '\n' ' ')" >>"$PF.report"
    : > "$PF"
    squash
  fi
else
  echo ">>> [live] no SELinux labels for this squashfs" >>"$PF.report"
  squash
fi
`, shellEsc(image), shellEsc(tmpPath), shellEsc(tboxPath), shellEsc(pfPath), excl.String(),
		mksquashfsPath, squashCompArgs(level), block)
}

// installLiveWithStore is InstallLiveWithStore plus best-effort build-time
// SELinux labelling (label=true, mksquashfs 4.6+). labelled is true only when
// the pseudo file is non-empty after the script.
func installLiveWithStore(image, storePath, dstSquashfs, compression string, label bool) (bool, error) {
	mountSerialise.Lock()
	defer mountSerialise.Unlock()

	mksquashfsPath, err := exec.LookPath("mksquashfs")
	if err != nil {
		return false, fmt.Errorf("mksquashfs not found in PATH: %w", err)
	}
	tboxPath := ""
	if label && squashfsXattrPseudo(mksquashfsVersion(mksquashfsPath)) {
		if tboxPath, err = os.Executable(); err != nil {
			tboxPath = ""
		}
	}
	level, block := squashParams(compression)

	tmpPath, err := tempSquashFile()
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(filepath.Dir(tmpPath))) }()

	// Keep the VFS root private while granting the selected unshare user access.
	if err := privateBuildDir(storePath); err != nil {
		return false, err
	}

	pfPath := ""
	if tboxPath != "" {
		pfPath = filepath.Join(filepath.Dir(tmpPath), "selinux.pf")
		if err := os.WriteFile(pfPath, nil, 0600); err != nil {
			return false, err
		}
		if err := os.Chmod(pfPath, 0666); err != nil {
			return false, err
		}
	}
	script := vfsStoreScript(image, storePath, mksquashfsPath, tmpPath, level, block, tboxPath, pfPath)

	fmt.Printf(">>> [live+vfs] squashing %s + VFS store -> %s (podman unshare, overlay merge)\n", image, dstSquashfs)
	if err := runSquashScript(script, pfPath); err != nil {
		return false, fmt.Errorf("squashfs with VFS store %s: %w", image, err)
	}
	labelled := false
	if pfPath != "" {
		st, err := os.Stat(pfPath)
		labelled = err == nil && st.Size() > 0
	}

	// Cache disabled for VFS-embed builds: the cache key would need to
	// include the VFS store content hash, which we haven't implemented.
	// The store is built once and shared across envs, so the extra build
	// time is acceptable.
	if err := runner.Run("sudo", "mkdir", "-p", filepath.Dir(dstSquashfs)); err != nil {
		return false, err
	}
	if err := runner.Run("sudo", "mv", tmpPath, dstSquashfs); err != nil {
		return false, fmt.Errorf("move squashfs to %s: %w", dstSquashfs, err)
	}
	return labelled, nil
}

// LiveEnv is the (env ID, image ref) pair InstallLiveCombined needs from
// the recipe — the install package stays recipe-agnostic.
type LiveEnv struct {
	ID    string
	Image string
}

// InstallLiveCombined packs every env's rootfs into ONE squashfs at
// dstSquashfs, one top-level subtree per env ID. mksquashfs's built-in
// duplicate detection then stores files shared across images (e.g. the
// Fedora base of bluefin + bazzite) exactly once — the cross-env dedup
// that motivates a multi-image ISO in the first place.
//
// At boot, tbox-live mounts the combined squashfs + overlay as usual
// and the tbox-root dracut module bind-mounts /sysroot/<env> over /sysroot
// (driven by tacklebox.root=<env> on the cmdline) — the same pivot it
// performs for block targets.
//
// Cached like InstallLive, keyed by ALL image IDs + compression: changing
// any env's image rebuilds the whole combined squashfs (the inherent
// trade-off of dedup vs per-env caching).
func InstallLiveCombined(envs []LiveEnv, dstSquashfs, compression string) error {
	_, err := installLiveCombined(envs, dstSquashfs, compression, false)
	return err
}

// InstallLiveCombinedLabelled is InstallLiveCombined with best-effort SELinux
// labelling (see InstallLiveLabelled). labelled is true only when every env
// carries labels in the combined squashfs; otherwise it is built unlabelled.
func InstallLiveCombinedLabelled(envs []LiveEnv, dstSquashfs, compression string) (labelled bool, err error) {
	return installLiveCombined(envs, dstSquashfs, compression, true)
}

func installLiveCombined(envs []LiveEnv, dstSquashfs, compression string, label bool) (bool, error) {
	mountSerialise.Lock()
	defer mountSerialise.Unlock()

	mksquashfsPath, err := exec.LookPath("mksquashfs")
	if err != nil {
		return false, fmt.Errorf("mksquashfs not found in PATH: %w", err)
	}
	tboxPath := ""
	if label && squashfsXattrPseudo(mksquashfsVersion(mksquashfsPath)) {
		if tboxPath, err = os.Executable(); err != nil {
			tboxPath = ""
		}
	}
	level, block := squashParams(compression)

	var cachePath string
	if ids, ok := resolveImageIDs(envs); ok {
		if tboxPath != "" {
			ids = append(ids, "layout=selinux-pf-nohl")
		}
		cachePath = filepath.Join(stagingRoot, "squashfs-cache", squashCacheName(ids, level, block))
		if _, err := os.Stat(cachePath); err == nil {
			fmt.Printf(">>> [live] combined squashfs cache hit (%d envs)\n", len(envs))
			touchCacheHit(cachePath)
			labelled := false
			if tboxPath != "" {
				if _, serr := os.Stat(selinuxSidecar(cachePath)); serr == nil {
					labelled = true
					touchCacheHit(selinuxSidecar(cachePath))
				}
			}
			return labelled, placeSquashfs(cachePath, dstSquashfs)
		}
	}

	tmpPath, err := tempSquashFile()
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(filepath.Dir(filepath.Dir(tmpPath)))

	pfPath := ""
	if tboxPath != "" {
		pfPath = filepath.Join(filepath.Dir(tmpPath), "selinux.pf")
		if err := os.WriteFile(pfPath, nil, 0600); err != nil {
			return false, err
		}
		if err := os.Chmod(pfPath, 0666); err != nil {
			return false, err
		}
	}

	fmt.Printf(">>> [live] squashing %d envs into %s (cross-env dedup, podman unshare)\n", len(envs), dstSquashfs)
	if err := runSquashScript(combinedSquashScript(envs, mksquashfsPath, tmpPath, level, block, tboxPath, pfPath), pfPath); err != nil {
		return false, fmt.Errorf("combined squashfs: %w", err)
	}
	labelled := false
	if pfPath != "" {
		st, err := os.Stat(pfPath)
		labelled = err == nil && st.Size() > 0
	}
	if err := stashSquashfs(tmpPath, cachePath, dstSquashfs); err != nil {
		return labelled, err
	}
	if labelled && cachePath != "" {
		if err := runner.Run("sudo", "touch", selinuxSidecar(cachePath)); err != nil {
			return false, err
		}
	}
	return labelled, nil
}

// combinedSquashScript builds the podman-unshare script for the combined
// squash: mount every image, rbind each under a staging dir entry named
// by env ID (so the squashfs subtrees get recipe-controlled names instead
// of podman's overlay hash paths), then run mksquashfs once over the
// staging root. The rbinds live in the unshare session's mount namespace
// and vanish with it; the trap unmounts are best-effort hygiene.
//
// A non-empty tboxPath/pfPath pair labels the squashfs: each env's tree is
// walked with the hidden selinux-pseudo subcommand (prefixed by the env ID)
// and the per-env files are concatenated into pfPath. If any env yields no
// labels, pfPath is truncated so a partly-labelled root is never built.
func combinedSquashScript(envs []LiveEnv, mksquashfsPath, tmpPath, level, block, tboxPath, pfPath string) string {
	var b strings.Builder
	b.WriteString("set -eu\nSTAGE=$(mktemp -d)\n")
	label := tboxPath != "" && pfPath != ""
	if label {
		fmt.Fprintf(&b, "TBOX=%s\nPF=%s\nALLOK=1\n: > \"$PF\"\n", shellEsc(tboxPath), shellEsc(pfPath))
	}

	b.WriteString("trap '")
	for _, e := range envs {
		fmt.Fprintf(&b, "umount -R \"$STAGE\"/%s 2>/dev/null || true; ", shellEsc(e.ID))
	}
	for _, e := range envs {
		fmt.Fprintf(&b, "podman image unmount %s >/dev/null 2>&1 || true; ", shellEsc(e.Image))
	}
	b.WriteString("' EXIT\n")

	excludes := squashExcludes
	var excludeArgs []string
	for _, e := range envs {
		fmt.Fprintf(&b, "M=$(podman image mount %s)\n", shellEsc(e.Image))
		fmt.Fprintf(&b, "mkdir -p \"$STAGE\"/%s\n", shellEsc(e.ID))
		fmt.Fprintf(&b, "mount --rbind \"$M\" \"$STAGE\"/%s\n", shellEsc(e.ID))
		if label {
			var excl strings.Builder
			for _, x := range squashExcludes {
				fmt.Fprintf(&excl, " --exclude %s", shellEsc(x))
			}
			fmt.Fprintf(&b, `if "$TBOX" selinux-pseudo "$STAGE"/%[1]s "$PF".env --prefix %[1]s%[2]s 2>"$PF.err"; then
  if [ -s "$PF".env ]; then cat "$PF".env >> "$PF"; else ALLOK=0; echo "::warning title=no SELinux policy in combined env::%[3]s" >>"$PF.report"; fi
else
  ALLOK=0; echo "::warning title=selinux-pseudo failed::%[3]s $(head -c 2000 "$PF.err" | tr '\n' ' ')" >>"$PF.report"
fi
`, shellEsc(e.ID), excl.String(), strings.ReplaceAll(e.ID, "'", ""))
		}
		for _, x := range excludes {
			excludeArgs = append(excludeArgs, shellEsc(e.ID+"/"+x))
		}
	}

	if !label {
		fmt.Fprintf(&b, `%s "$STAGE" %s \
  -noappend %s -b %s \
  -processors 4 \
  -e %s
`, mksquashfsPath, shellEsc(tmpPath), squashCompArgs(level), block, strings.Join(excludeArgs, " "))
		return b.String()
	}
	// All envs labelled or none: a partly-labelled root must never boot enforcing.
	fmt.Fprintf(&b, `[ "$ALLOK" = 1 ] || : > "$PF"
squash() {
  %[1]s "$STAGE" %[2]s "$@" \
    -noappend %[3]s -b %[4]s \
    -processors 4 \
    -e %[5]s
}
if [ -s "$PF" ]; then
  N=$(wc -l < "$PF")
  echo ">>> [live] combined selinux pseudo file: $N lines" >>"$PF.report"
  VER=$(%[1]s -version | head -n1)
  echo "$VER" >>"$PF.report"
  if squash -no-hardlinks -pf "$PF" >"$PF.log" 2>&1; then
    echo "::notice title=SELinux labels embedded::$N pseudo-file lines" >>"$PF.report"
  else
    echo "::warning title=mksquashfs -pf rejected the SELinux pseudo file::$VER | $(tail -n 20 "$PF.log" | tr '\n' ' ' | head -c 2000) | $(head -n 3 "$PF" | tr '\n' ' ')" >>"$PF.report"
    : > "$PF"
    squash
  fi
else
  echo ">>> [live] no SELinux labels for this squashfs" >>"$PF.report"
  squash
fi
`, mksquashfsPath, shellEsc(tmpPath), squashCompArgs(level), block, strings.Join(excludeArgs, " "))
	return b.String()
}

// squashExcludes is the subtree list pruned from every live squashfs
// (and, via tree-diff, from every delta): runtime mounts plus nested
// container storage.
var squashExcludes = []string{"proc", "sys", "dev", "run", "tmp", "var/lib/containers/storage"}

// InstallLiveDelta packs the delta layout (shared_store.dedup_layout=
// "delta"): the base env's rootfs as a full squashfs at
// <storeDir>/<baseName>, and for every OTHER env a small
// <env>.delta.sfs — a file-level diff against the base with overlayfs
// whiteouts (TreeDiff), computed inside podman unshare by re-execing
// this binary's hidden `tree-diff` subcommand (the mounted image trees
// only exist inside that user namespace).
//
// At boot, tbox-live loop-mounts base + delta and stacks them as
// overlay lowerdirs (tacklebox.live.delta= kernel arg).
//
// Caching: the base reuses InstallLive's per-image cache; each delta is
// keyed by (base image ID, env image ID, compression). That's the point
// of this layout — updating one env's image re-diffs only that env,
// where the combined layout rebuilds everything.
func InstallLiveDelta(baseEnv LiveEnv, envs []LiveEnv, storeDir, baseName, compression string) error {
	_, err := InstallLiveDeltaLabelled(baseEnv, envs, storeDir, baseName, compression)
	return err
}

// InstallLiveDeltaLabelled is InstallLiveDelta that also embeds SELinux labels
// (see InstallLiveLabelled). labelled is true only when the base AND every
// delta carry labels: a partly labelled lowerdir stack must never boot
// enforcing.
func InstallLiveDeltaLabelled(baseEnv LiveEnv, envs []LiveEnv, storeDir, baseName, compression string) (labelled bool, err error) {
	labelled, err = installLive(baseEnv.Image, filepath.Join(storeDir, baseName), compression, true)
	if err != nil {
		return false, fmt.Errorf("base squashfs (%s): %w", baseEnv.ID, err)
	}
	for _, env := range envs {
		if env.ID == baseEnv.ID {
			continue
		}
		dst := filepath.Join(storeDir, env.ID+".delta.sfs")
		l, err := installDelta(baseEnv.Image, env, dst, compression, true)
		if err != nil {
			return false, fmt.Errorf("delta squashfs %s: %w", env.ID, err)
		}
		labelled = labelled && l
	}
	return labelled, nil
}

// installDelta builds one env's delta squashfs against baseImage. With label
// set (and squashfs-tools 4.6+) it embeds SELinux labels, best-effort, from
// the env image's own policy; the result reports whether it did.
func installDelta(baseImage string, env LiveEnv, dstSquashfs, compression string, label bool) (bool, error) {
	mountSerialise.Lock()
	defer mountSerialise.Unlock()

	mksquashfsPath, err := exec.LookPath("mksquashfs")
	if err != nil {
		return false, fmt.Errorf("mksquashfs not found in PATH: %w", err)
	}
	tboxPath, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("locate tacklebox binary for tree-diff re-exec: %w", err)
	}
	attempt := label && squashfsXattrPseudo(mksquashfsVersion(mksquashfsPath))
	level, block := squashParams(compression)

	var cachePath string
	if ids, ok := resolveImageIDs([]LiveEnv{{ID: "base", Image: baseImage}, {ID: "env", Image: env.Image}}); ok {
		ids = append(ids, "layout=delta")
		if attempt {
			ids = append(ids, "layout=selinux-pf-nohl")
		}
		cachePath = filepath.Join(stagingRoot, "squashfs-cache", squashCacheName(ids, level, block))
		if _, err := os.Stat(cachePath); err == nil {
			fmt.Printf(">>> [live] delta squashfs cache hit for %s\n", env.ID)
			touchCacheHit(cachePath)
			labelled := false
			if attempt {
				if _, serr := os.Stat(selinuxSidecar(cachePath)); serr == nil {
					labelled = true
					touchCacheHit(selinuxSidecar(cachePath))
				}
			}
			return labelled, placeSquashfs(cachePath, dstSquashfs)
		}
	}

	tmpPath, err := tempSquashFile()
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(filepath.Dir(filepath.Dir(tmpPath)))

	// World-writable staging dir for the diff output: created by the
	// (possibly root) tacklebox process, written by the unshare user.
	// Lives under TMPDIR like tempSquashFile, cleaned up via sudo because
	// the userns leaves subuid-owned entries behind.
	stage, err := tempBuildDir("", "tbox-delta-*")
	if err != nil {
		return false, fmt.Errorf("mktemp delta stage: %w", err)
	}
	defer func() { _ = runner.Run("sudo", "rm", "-rf", filepath.Dir(stage)) }()

	var excludeFlags strings.Builder
	for _, x := range squashExcludes {
		fmt.Fprintf(&excludeFlags, " --exclude %s", shellEsc(x))
	}

	pfPath := ""
	if attempt {
		pfPath = filepath.Join(filepath.Dir(tmpPath), "selinux.pf")
		if err := os.WriteFile(pfPath, nil, 0600); err != nil {
			return false, err
		}
		if err := os.Chmod(pfPath, 0666); err != nil {
			return false, err
		}
	}
	script := deltaSquashScript(baseImage, env.Image, tboxPath, stage, tmpPath, pfPath,
		mksquashfsPath, excludeFlags.String(), squashCompArgs(level), block)

	fmt.Printf(">>> [live] diffing %s against base -> %s (podman unshare)\n", env.Image, dstSquashfs)
	if err := runSquashScript(script, pfPath); err != nil {
		return false, fmt.Errorf("delta squashfs %s: %w", env.ID, err)
	}
	labelled := false
	if pfPath != "" {
		st, err := os.Stat(pfPath)
		labelled = err == nil && st.Size() > 0
	}
	if err := stashSquashfs(tmpPath, cachePath, dstSquashfs); err != nil {
		return labelled, err
	}
	if labelled && cachePath != "" {
		if err := runner.Run("sudo", "touch", selinuxSidecar(cachePath)); err != nil {
			return false, err
		}
	}
	return labelled, nil
}

// deltaSquashScript builds the podman-unshare script for one delta squashfs.
// A non-empty pfPath labels it best-effort: the tree-diff stage is walked with
// the env image's mount as the policy root (the stage has no /etc/selinux),
// and a failed walk or rejected -pf falls back to the plain, unlabelled build.
func deltaSquashScript(baseImage, envImage, tboxPath, stage, tmpPath, pfPath, mksquashfsPath, excludeFlags, compArgs, block string) string {
	head := fmt.Sprintf(`set -eu
B=$(podman image mount %[1]s)
E=$(podman image mount %[2]s)
trap 'podman image unmount %[2]s >/dev/null 2>&1 || true; podman image unmount %[1]s >/dev/null 2>&1 || true' EXIT
%[3]s tree-diff "$B" "$E" %[4]s%[5]s
`, shellEsc(baseImage), shellEsc(envImage), shellEsc(tboxPath), shellEsc(stage), excludeFlags)
	if pfPath == "" {
		return head + fmt.Sprintf(`%[1]s %[2]s %[3]s \
  -noappend %[4]s -b %[5]s \
  -processors 4`, mksquashfsPath, shellEsc(stage), shellEsc(tmpPath), compArgs, block)
	}
	return head + fmt.Sprintf(`PF=%[1]s
%[2]s selinux-pseudo %[3]s "$PF" --policy-root "$E"%[4]s 2>"$PF.err" || { echo "::warning title=selinux-pseudo failed::$(head -c 2000 "$PF.err" | tr '\n' ' ')" >>"$PF.report"; : > "$PF"; }
squash() {
  %[5]s %[3]s %[6]s "$@" \
    -noappend %[7]s -b %[8]s \
    -processors 4
}
if [ -s "$PF" ]; then
  N=$(wc -l < "$PF")
  echo ">>> [live] delta selinux pseudo file: $N lines" >>"$PF.report"
  VER=$(%[5]s -version | head -n1)
  echo "$VER" >>"$PF.report"
  if squash -no-hardlinks -pf "$PF" >"$PF.log" 2>&1; then
    echo "::notice title=SELinux labels embedded::$N pseudo-file lines" >>"$PF.report"
  else
    echo "::warning title=mksquashfs -pf rejected the SELinux pseudo file::$VER | $(tail -n 20 "$PF.log" | tr '\n' ' ' | head -c 2000) | $(head -n 3 "$PF" | tr '\n' ' ')" >>"$PF.report"
    : > "$PF"
    squash
  fi
else
  echo ">>> [live] no SELinux labels for this squashfs" >>"$PF.report"
  squash
fi`, shellEsc(pfPath), shellEsc(tboxPath), shellEsc(stage), excludeFlags,
		mksquashfsPath, shellEsc(tmpPath), compArgs, block)
}

// resolveImageIDs maps each env to "<id>=<imageID>" for cache keying.
// Any unresolvable image disables caching (ok=false) rather than failing.
func resolveImageIDs(envs []LiveEnv) ([]string, bool) {
	parts := make([]string, 0, len(envs))
	for _, e := range envs {
		_, id, err := podmanForImage(e.Image)
		if err != nil {
			return nil, false
		}
		parts = append(parts, e.ID+"="+id)
	}
	return parts, true
}

// squashCacheName derives the squashfs-cache filename from the content
// identity parts (image IDs, or id=imageID pairs for combined builds) and
// the compression settings. Parts are sorted so recipe declaration order
// doesn't defeat the cache.
func squashCacheName(parts []string, level, block string) string {
	sorted := append([]string(nil), parts...)
	sort.Strings(sorted)
	h := sha256.Sum256([]byte(strings.Join(sorted, ",") + "|" + squashCompressor() + "|" + level + "|" + block))
	return hex.EncodeToString(h[:])[:16] + ".sfs"
}

// tempSquashFile creates the user-writable scratch file mksquashfs writes
// to inside podman unshare (see InstallLive for why the chmod).
func tempSquashFile() (string, error) {
	dir, err := tempBuildDir("", "tbox-live-*")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "output.squashfs")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		os.RemoveAll(filepath.Dir(dir))
		return "", err
	}
	if err := os.Chmod(file, 0666); err != nil {
		os.RemoveAll(filepath.Dir(dir))
		return "", err
	}
	return file, nil
}

// stashSquashfs moves a freshly-built squashfs into the cache (when
// cachePath is non-empty) and materializes it at dst; without a cache
// path it moves straight into place.
func stashSquashfs(tmpPath, cachePath, dst string) error {
	if cachePath != "" {
		if err := runner.Run("sudo", "mkdir", "-p", filepath.Dir(cachePath)); err != nil {
			return err
		}
		if err := runner.Run("sudo", "mv", tmpPath, cachePath); err != nil {
			return fmt.Errorf("move squashfs into cache: %w", err)
		}
		if err := runner.Run("sudo", "chmod", "0644", cachePath); err != nil {
			return err
		}
		return placeSquashfs(cachePath, dst)
	}
	if err := runner.Run("sudo", "mkdir", "-p", filepath.Dir(dst)); err != nil {
		return err
	}
	if err := runner.Run("sudo", "mv", tmpPath, dst); err != nil {
		return fmt.Errorf("move squashfs to %s: %w", dst, err)
	}
	return nil
}

// squashParams resolves mksquashfs zstd settings. Priority: the
// SUPERISO_COMPRESSION=release env var (kept for SuperISO script
// compatibility) > recipe compression ("release" or "max") > fast default
// (level 3, 128 KiB blocks — quick builds, ~10-15% larger output).
func squashParams(compression string) (level, block string) {
	level, block = "3", "131072"
	if compression == "release" || compression == "max" {
		level, block = "15", "1048576"
	}
	if os.Getenv("SUPERISO_COMPRESSION") == "release" {
		level, block = "15", "1048576"
	}
	return level, block
}

// SquashCompressors are the mksquashfs compressors a recipe may pick with
// shared_store.compressor. zstd is the default. The others exist for
// kernels built without CONFIG_SQUASHFS_ZSTD: Arch Linux ARM's
// linux-aarch64, for one, has XZ, ZLIB, LZ4 and LZO but not ZSTD, so a
// zstd live rootfs never mounts there (tuna-os/tunaOS#2705).
var SquashCompressors = []string{"zstd", "xz", "gzip", "lz4", "lzo"}

// recipeCompressor is the recipe's shared_store.compressor, set by the
// orchestrator through SetSquashCompressor before any squashfs is built.
var recipeCompressor string

// SetSquashCompressor sets the mksquashfs compressor for every
// subsequent squashfs (env rootfs, combined, delta and offline store).
// "" means the default (zstd). An unknown name is an error, so a typo in
// a recipe fails the build instead of silently falling back.
func SetSquashCompressor(c string) error {
	if c != "" && !validCompressor(c) {
		return fmt.Errorf("shared_store.compressor %q: want one of %s", c, strings.Join(SquashCompressors, ", "))
	}
	recipeCompressor = c
	return nil
}

func validCompressor(c string) bool {
	for _, k := range SquashCompressors {
		if c == k {
			return true
		}
	}
	return false
}

// squashCompressor resolves the active compressor. Priority: the
// TACKLEBOX_SQUASHFS_COMPRESSOR env var (when valid) > the recipe's
// shared_store.compressor > zstd.
func squashCompressor() string {
	if c := os.Getenv("TACKLEBOX_SQUASHFS_COMPRESSOR"); validCompressor(c) {
		return c
	}
	if recipeCompressor != "" {
		return recipeCompressor
	}
	return "zstd"
}

// squashCompArgs returns the mksquashfs compressor flags for the active
// compressor. level is squashParams' zstd level: "15" means the recipe
// asked for release/max quality, which maps to each compressor's
// strongest reasonable setting. xz and lzo have no level knob that
// matters here, so they ignore it.
func squashCompArgs(level string) string {
	release := level != "3"
	switch squashCompressor() {
	case "xz":
		return "-comp xz"
	case "gzip":
		if release {
			return "-comp gzip -Xcompression-level 9"
		}
		return "-comp gzip -Xcompression-level 6"
	case "lz4":
		if release {
			return "-comp lz4 -Xhc"
		}
		return "-comp lz4"
	case "lzo":
		return "-comp lzo"
	default:
		return "-comp zstd -Xcompression-level " + level
	}
}

// placeSquashfs materializes a cached squashfs into the staging tree.
// Hardlink first — the cache and the ISO staging tree both live under the
// output base, and nothing mutates the file after placement — falling back
// to a reflink-friendly copy when they're on different filesystems.
func placeSquashfs(cachePath, dst string) error {
	if err := runner.Run("sudo", "mkdir", "-p", filepath.Dir(dst)); err != nil {
		return err
	}
	_ = runner.Run("sudo", "rm", "-f", dst)
	if err := runner.Run("sudo", "ln", cachePath, dst); err == nil {
		return nil
	}
	if err := runner.Run("sudo", "cp", "--reflink=auto", cachePath, dst); err != nil {
		return fmt.Errorf("place squashfs %s -> %s: %w", cachePath, dst, err)
	}
	return nil
}

// shellEsc single-quotes a string for safe interpolation into a shell script.
// Embedded single quotes are escaped with the '"'"' idiom.
func shellEsc(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// extractScript runs inside a container and copies vmlinuz + initramfs.img
// out of /usr/lib/modules/<kver>/ to /dest/, with the kernel's device tree
// (/usr/lib/modules/<kver>/devicetree, the file ostree loads for installed
// systems) when the image ships one, and the image's
// /usr/lib/bootc/kargs.d/*.toml into /dest/kargs.d/. It prints KVER= and
// the image's architecture as ARCH= (`uname -m`), which kargs.d's
// match-architectures is checked against.
// Kernel preference order (tuna-os/tacklebox#86 item 3):
//  1. non-debug kernel that ships both vmlinuz and initramfs.img
//  2. non-debug kernel with only vmlinuz
//  3. a +debug kernel (CentOS Stream ships these WITHOUT an initramfs and
//     they sort first alphabetically — the old "first modules.dep wins"
//     logic picked them and the build died at the initramfs copy)
//
// Missing initramfs on the final choice is a clear, actionable error.
const extractScript = `set -eu
kver=""
kver_noinitrd=""
kver_debug=""
for d in /usr/lib/modules/*/; do
  [ -f "$d/modules.dep" ] || continue
  b=$(basename "$d")
  case "$b" in
  *+debug*|*-debug)
    [ -z "$kver_debug" ] && kver_debug="$b"
    continue ;;
  esac
  if [ -f "$d/vmlinuz" ] && [ -f "$d/initramfs.img" ]; then
    kver="$b"
    break
  fi
  if [ -f "$d/vmlinuz" ] && [ -z "$kver_noinitrd" ]; then
    kver_noinitrd="$b"
  fi
done
[ -n "$kver" ] || kver="$kver_noinitrd"
[ -n "$kver" ] || kver="$kver_debug"
if [ -z "$kver" ]; then
  echo "no kernel found under /usr/lib/modules (looked for modules.dep):" >&2
  ls /usr/lib/modules >&2 || true
  exit 1
fi
if [ ! -f "/usr/lib/modules/$kver/initramfs.img" ]; then
  echo "kernel $kver has no initramfs.img (debug kernels usually ship without one)." >&2
  echo "Regenerate it in the image: dracut --force --reproducible --no-hostonly --kver $kver" >&2
  exit 1
fi
cp "/usr/lib/modules/$kver/vmlinuz" /dest/vmlinuz
cp "/usr/lib/modules/$kver/initramfs.img" /dest/initrd.img
if [ -f "/usr/lib/modules/$kver/devicetree" ]; then
  cp "/usr/lib/modules/$kver/devicetree" /dest/devicetree
fi
if [ -d /usr/lib/bootc/kargs.d ]; then
  mkdir /dest/kargs.d
  for f in /usr/lib/bootc/kargs.d/*.toml /usr/lib/bootc/kargs.d/.?*.toml; do
    if [ ! -f "$f" ]; then
      # Unmatched glob: skip. Anything else that exists (directory,
      # broken link) is refused, as bootc and the pure paths refuse it.
      if [ -e "$f" ] || [ -L "$f" ]; then
        echo "kargs.d/${f##*/}: not a regular file" >&2
        exit 1
      fi
      continue
    fi
    cp "$f" /dest/kargs.d/
  done
fi
arch=$(uname -m)
printf 'KVER=%s\n' "$kver"
printf 'ARCH=%s\n' "$arch"
`

// extractCacheMu + extractCache: per-image staging cache so a multi-env
// recipe sharing an image only pays the podman run cost once.
type stagedFiles struct {
	dir        string
	kver       string
	devicetree bool     // dir holds the kernel's devicetree
	kargs      []string // the image's kargs.d arguments for its architecture
}

var (
	extractCacheMu sync.Mutex
	extractCache   = map[string]stagedFiles{}
)

var stagingRoot = "/tmp"

func SetStagingRoot(p string) { stagingRoot = p }

// fetchToStaging extracts vmlinuz + initramfs (and devicetree, when the
// image ships one) from image into a host staging directory using rootless
// podman (no sudo), and reads the image's kargs.d.
//
// Running without sudo means the user's own container store is used, so
// localhost/ images built with plain `podman build` are found without
// needing to be transferred to root's store. The extracted files are
// written to a user-writable temp dir and then sudo-moved into the final
// staging path (which may be root-owned).
func fetchToStaging(image string) (stagedFiles, error) {
	extractCacheMu.Lock()
	if s, ok := extractCache[image]; ok {
		extractCacheMu.Unlock()
		return s, nil
	}
	extractCacheMu.Unlock()

	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '.' || r == '_' || r == '-':
			return r
		}
		return '_'
	}, image)
	finalDir := filepath.Join(stagingRoot, "tbox-extract", safe)

	// Use a user-writable temp dir for the podman run so rootless podman
	// can write the output files without needing elevated permissions.
	tmpDir, err := tempBuildDir("", "tbox-extract-*")
	if err != nil {
		return stagedFiles{}, fmt.Errorf("mktemp: %w", err)
	}
	defer os.RemoveAll(filepath.Dir(tmpDir))

	if runner.Verbose {
		fmt.Printf(">>> Extracting boot files from %s\n", image)
	}

	// Use UserPodmanPrefix() so that when tacklebox runs under sudo,
	// we drop back to the original user who has the images in their store.
	upodman := UserPodmanPrefix()
	runArgs := append(upodman[1:],
		"run", "--rm",
		"--security-opt", "label=disable",
		"--log-driver", "k8s-file",
		"-v", tmpDir+":/dest",
		"--entrypoint", "/bin/sh",
		image, "-c", extractScript)
	out, err := runner.Output(upodman[0], runArgs...)
	if err != nil {
		return stagedFiles{}, fmt.Errorf("extract boot files for %s: %w", image, err)
	}

	var kver, arch string
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "KVER="); ok && kver == "" {
			kver = v
		}
		if v, ok := strings.CutPrefix(line, "ARCH="); ok && arch == "" {
			arch = v
		}
	}
	if kver == "" {
		return stagedFiles{}, fmt.Errorf("extract %s: no KVER line in output: %s", image, string(out))
	}
	kargs, err := readKargsD(filepath.Join(tmpDir, "kargs.d"), arch)
	if err != nil {
		return stagedFiles{}, fmt.Errorf("%s: %w", image, err)
	}

	files := []string{"vmlinuz", "initrd.img"}
	_, statErr := os.Stat(filepath.Join(tmpDir, "devicetree"))
	devicetree := statErr == nil
	if devicetree {
		files = append(files, "devicetree")
	}

	// sudo-move extracted files into the (possibly root-owned) final staging dir.
	if err := runner.Run("sudo", "mkdir", "-p", finalDir); err != nil {
		return stagedFiles{}, err
	}
	for _, f := range files {
		src := filepath.Join(tmpDir, f)
		dst := filepath.Join(finalDir, f)
		if err := runner.Run("sudo", "mv", src, dst); err != nil {
			return stagedFiles{}, fmt.Errorf("mv %s -> %s: %w", src, dst, err)
		}
	}

	s := stagedFiles{dir: finalDir, kver: kver, devicetree: devicetree, kargs: kargs}
	extractCacheMu.Lock()
	extractCache[image] = s
	extractCacheMu.Unlock()
	return s, nil
}

func CleanupStaging() {
	extractCacheMu.Lock()
	defer extractCacheMu.Unlock()
	for _, s := range extractCache {
		_ = runner.Run("sudo", "rm", "-rf", s.dir)
	}
	root := filepath.Join(stagingRoot, "tbox-extract")
	if fi, err := os.Stat(root); err == nil && fi.IsDir() {
		_ = runner.Run("sudo", "rmdir", root)
	}
	extractCache = map[string]stagedFiles{}
}

// readKargsD reads the kargs.d files the extract script copied to dir
// (absent when the image has no /usr/lib/bootc/kargs.d) by bootc's rules.
func readKargsD(dir, arch string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read kargs.d: %w", err)
	}
	files := make(map[string][]byte, len(entries))
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read kargs.d: %w", err)
		}
		files[e.Name()] = data
	}
	return kargsd.Parse(files, arch)
}

// BootFiles describes what ExtractBootFiles placed for one image.
type BootFiles struct {
	Kver string
	// Devicetree is true when the image ships a device tree for the
	// kernel; it was copied to destDir/devicetree.
	Devicetree bool
	// Kargs are the image's /usr/lib/bootc/kargs.d arguments for its
	// architecture, in bootc's order.
	Kargs []string
}

// ExtractBootFiles copies vmlinuz + initramfs (and the kernel's devicetree,
// when the image ships one) from the per-image staging cache into destDir.
// initrdOverride, when non-empty, is a host path to a prepared initramfs
// (see PrepareInitramfs) used instead of the image's stock one; the
// vmlinuz still comes from the image.
func ExtractBootFiles(image string, destDir string, initrdOverride string) (BootFiles, error) {
	if err := runner.Run("sudo", "mkdir", "-p", destDir); err != nil {
		return BootFiles{}, err
	}
	if err := runner.Run("sudo", "chmod", "0755", destDir); err != nil {
		return BootFiles{}, fmt.Errorf("chmod boot dir %s: %w", destDir, err)
	}
	s, err := fetchToStaging(image)
	if err != nil {
		return BootFiles{}, err
	}
	initrdSrc := filepath.Join(s.dir, "initrd.img")
	if initrdOverride != "" {
		initrdSrc = initrdOverride
	}
	copies := [][2]string{{filepath.Join(s.dir, "vmlinuz"), "vmlinuz"}, {initrdSrc, "initrd.img"}}
	if s.devicetree {
		copies = append(copies, [2]string{filepath.Join(s.dir, "devicetree"), "devicetree"})
	}
	for _, c := range copies {
		dst := filepath.Join(destDir, c[1])
		if err := runner.Run("sudo", "cp", c[0], dst); err != nil {
			return BootFiles{}, fmt.Errorf("copy %s from staging: %w", c[1], err)
		}
		if err := runner.Run("sudo", "chmod", "0644", dst); err != nil {
			return BootFiles{}, fmt.Errorf("chmod %s in dest: %w", c[1], err)
		}
	}
	return BootFiles{Kver: s.kver, Devicetree: s.devicetree, Kargs: s.kargs}, nil
}

// mountSerialise prevents concurrent podman image mount calls for the same
// image from racing (podman handles it but logs warnings).
var mountSerialise sync.Mutex
