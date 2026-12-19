package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/tuna-os/tacklebox/internal/blockdev"
	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/kernelcmdline"
	"github.com/tuna-os/tacklebox/internal/livemedia"
	"github.com/tuna-os/tacklebox/internal/recipe"
	"github.com/tuna-os/tacklebox/internal/runner"
	"github.com/tuna-os/tacklebox/internal/target"
)

// buildInstallContext carries the shared build state into one target-specific
// install strategy. Strategies own install mechanics; runBuild owns lifecycle
// and target preparation/finalization.
type buildInstallContext struct {
	r               recipe.MediaRecipe
	tgt             target.Target
	storeMount      string
	espMount        string
	track           func(string, func() error) error
	remoraManifests []*install.RemoraManifest
}

type buildInstallStrategy interface {
	install(ctx buildInstallContext, parallel int) error
}

type perEnvironmentInstaller interface {
	installEnvironment(
		env recipe.BootableEnvironment,
		r recipe.MediaRecipe,
		tgt target.Target,
		storeMount, espMount string,
		track func(string, func() error) error,
		remoraManifest *install.RemoraManifest,
	) error
}

type bootcInstallStrategy struct{}

type livePerEnvironmentInstallStrategy struct{}

type liveCombinedInstallStrategy struct{}

type liveDeltaInstallStrategy struct{}

func newBuildInstallStrategy(r recipe.MediaRecipe, tgt target.Target) (buildInstallStrategy, error) {
	switch tgt.InstallMode() {
	case target.InstallModeBootc:
		return bootcInstallStrategy{}, nil
	case target.InstallModeLive:
		if !r.SharedStore.Dedup {
			return livePerEnvironmentInstallStrategy{}, nil
		}
		if r.SharedStore.DedupLayout == "delta" {
			return liveDeltaInstallStrategy{}, nil
		}
		return liveCombinedInstallStrategy{}, nil
	default:
		return nil, fmt.Errorf("unsupported install mode %q", tgt.InstallMode())
	}
}

// runEnvs runs the install strategy that the target and recipe imply.
func runEnvs(r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, parallel int, track func(string, func() error) error, remoraManifests []*install.RemoraManifest) error {
	strategy, err := newBuildInstallStrategy(r, tgt)
	if err != nil {
		return err
	}
	return runInstallStrategy(strategy, r, tgt, storeMount, espMount, parallel, track, remoraManifests)
}

// runInstallStrategy runs strategy with the build's shared install state.
// runBuild calls it directly for a strategy the recipe cannot imply
// (--x13s-live); everything else goes through runEnvs.
func runInstallStrategy(strategy buildInstallStrategy, r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, parallel int, track func(string, func() error) error, remoraManifests []*install.RemoraManifest) error {
	return strategy.install(buildInstallContext{
		r:               r,
		tgt:             tgt,
		storeMount:      storeMount,
		espMount:        espMount,
		track:           track,
		remoraManifests: remoraManifests,
	}, parallel)
}

func (bootcInstallStrategy) install(ctx buildInstallContext, parallel int) error {
	return runPerEnvironmentInstalls(ctx, parallel, bootcInstallStrategy{})
}

func (bootcInstallStrategy) installEnvironment(env recipe.BootableEnvironment, r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error, _ *install.RemoraManifest) error {
	return installEnvBootc(env, r, tgt, storeMount, espMount, track)
}

func (livePerEnvironmentInstallStrategy) install(ctx buildInstallContext, parallel int) error {
	return runPerEnvironmentInstalls(ctx, parallel, livePerEnvironmentInstallStrategy{})
}

func (livePerEnvironmentInstallStrategy) installEnvironment(env recipe.BootableEnvironment, r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error, remoraManifest *install.RemoraManifest) error {
	return installEnvLive(env, r, tgt, storeMount, espMount, track, remoraManifest)
}

func (liveCombinedInstallStrategy) install(ctx buildInstallContext, _ int) error {
	return installEnvsLiveCombined(ctx.r, ctx.tgt, ctx.storeMount, ctx.espMount, ctx.track, ctx.remoraManifests)
}

func (liveDeltaInstallStrategy) install(ctx buildInstallContext, _ int) error {
	return installEnvsLiveDelta(ctx.r, ctx.tgt, ctx.storeMount, ctx.espMount, ctx.track, ctx.remoraManifests)
}

// runPerEnvironmentInstalls keeps sequential mode fail-fast and parallel mode
// aggregate-error behavior shared by bootc and non-deduplicated live installs.
func runPerEnvironmentInstalls(ctx buildInstallContext, parallel int, installer perEnvironmentInstaller) error {
	if parallel <= 1 {
		for i, env := range ctx.r.BootableEnvironments {
			if err := installer.installEnvironment(env, ctx.r, ctx.tgt, ctx.storeMount, ctx.espMount, ctx.track, remoraAt(ctx.remoraManifests, i)); err != nil {
				return err
			}
		}
		return nil
	}

	fmt.Printf(">>> Running %d environments with parallelism=%d\n", len(ctx.r.BootableEnvironments), parallel)
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	errs := make([]error, len(ctx.r.BootableEnvironments))
	for i, env := range ctx.r.BootableEnvironments {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, env recipe.BootableEnvironment) {
			defer wg.Done()
			defer func() { <-sem }()
			errs[i] = installer.installEnvironment(env, ctx.r, ctx.tgt, ctx.storeMount, ctx.espMount, ctx.track, remoraAt(ctx.remoraManifests, i))
		}(i, env)
	}
	wg.Wait()

	var failed []string
	for i, err := range errs {
		if err != nil {
			failed = append(failed, fmt.Sprintf("  - %s: %v", ctx.r.BootableEnvironments[i].ID, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d environment(s) failed:\n%s", len(failed), strings.Join(failed, "\n"))
	}
	return nil
}

// remoraAt returns the remora manifest for environment i, or nil when the
// manifest slice is absent or shorter than the environment list (remora
// layering is optional per environment).
func remoraAt(manifests []*install.RemoraManifest, i int) *install.RemoraManifest {
	if i >= 0 && i < len(manifests) {
		return manifests[i]
	}
	return nil
}

func installEnvBootc(env recipe.BootableEnvironment, r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error) error {
	backend := install.Backend(env.Backend)
	if backend == "" {
		detected, err := install.DetectBackend(env.Image)
		if err != nil {
			return err
		}
		backend = detected
	}

	envRoot := filepath.Join(storeMount, "tbox-install", env.ID)
	if err := track("clear:"+env.ID, func() error { return install.ClearEnvDir(envRoot) }); err != nil {
		return fmt.Errorf("clear env dir for %s: %w", env.ID, err)
	}
	if err := runner.Run("sudo", "mkdir", "-p", envRoot); err != nil {
		return fmt.Errorf("create env root for %s: %w", env.ID, err)
	}
	if err := track("install:"+env.ID, func() error {
		return install.PullAndInstall(env.Image, envRoot, env.ID, backend)
	}); err != nil {
		return fmt.Errorf("install %s: %w", env.ID, err)
	}

	bootDir := filepath.Join(espMount, "EFI", env.ID)
	if err := runner.Run("sudo", "mkdir", "-p", bootDir); err != nil {
		return fmt.Errorf("create boot dir %s: %w", bootDir, err)
	}
	if err := runner.Run("sudo", "chmod", "0755", bootDir); err != nil {
		return fmt.Errorf("chmod boot dir %s: %w", bootDir, err)
	}
	var initrdOverride string
	if err := track("initramfs:"+env.ID, func() error {
		var err error
		initrdOverride, err = install.PrepareInitramfs(env.Image, install.BlockInitramfsModules, env.SkipInitramfsRebuild)
		return err
	}); err != nil {
		return fmt.Errorf("prepare initramfs for %s: %w", env.ID, err)
	}
	var boot install.BootFiles
	if err := track("extract:"+env.ID, func() error {
		var err error
		boot, err = install.ExtractBootFiles(env.Image, bootDir, initrdOverride)
		return err
	}); err != nil {
		return fmt.Errorf("extract boot files for %s: %w", env.ID, err)
	}

	var ostreeBootcsum string
	if backend == install.BackendOstree {
		csum, fErr := install.FindOstreeDeployment(envRoot, env.ID)
		if fErr != nil {
			return fmt.Errorf("locate ostree deployment for %s: %w", env.ID, fErr)
		}
		if csum == "" {
			return fmt.Errorf("ostree backend declared but no deployment found under %s", envRoot)
		}
		ostreeBootcsum = csum
	}

	for _, mode := range env.Modes {
		id := fmt.Sprintf("%s-%s", env.ID, mode)
		options := envBootOptions(kernelcmdline.Build(env.ID, mode, backend, blockdev.UsbSafe, ostreeBootcsum), boot, r)
		isDefault := env.ID == r.DefaultBoot
		if err := install.WriteBLSEntry(espMount, id, envTitle(env, string(mode)), tgt.KernelPath(env.ID), tgt.InitrdPath(env.ID), envDevicetree(boot, tgt.DevicetreePath(env.ID)), options, isDefault); err != nil {
			return err
		}
	}

	// Provision the update-all timer and tools into the env's deployment.
	// Only for BlockTarget (live ISOs are ephemeral/read-only anyway).
	if err := track("provision:"+env.ID, func() error {
		return provisionUpdateSystem(envRoot, env.ID, r)
	}); err != nil {
		fmt.Fprintf(os.Stderr, ">>> WARNING: failed to provision update tools into %s: %v\n", env.ID, err)
	}

	fmt.Printf(">>> Finished environment: %s (kernel=%s)\n", env.ID, boot.Kver)
	return nil
}

// installEnvLive packs env's container rootfs as a single squashfs and
// writes a tbox-live BLS entry. ISO label comes from the IsoTarget;
// we reach it via a small interface to avoid a hard target.IsoTarget
// import.
func installEnvLive(env recipe.BootableEnvironment, r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error, remoraManifest *install.RemoraManifest) error {
	type labelled interface{ IsoLabel() string }
	label := "TACKLEBOX"
	if l, ok := tgt.(labelled); ok {
		label = l.IsoLabel()
	}

	env, err := customizeLiveEnvironment(env, track, remoraManifest)
	if err != nil {
		return err
	}

	// Initramfs first: a hopeless image (no dracut) fails here in
	// seconds instead of after a multi-minute squash.
	var initrdOverride string
	if err := track("initramfs:"+env.ID, func() error {
		var err error
		initrdOverride, err = install.PrepareInitramfs(env.Image, install.IsoInitramfsModules, env.SkipInitramfsRebuild)
		return err
	}); err != nil {
		return fmt.Errorf("prepare initramfs for %s: %w", env.ID, err)
	}

	sfs := filepath.Join(storeMount, env.ID+".rootfs.sfs")
	var liveLabelled bool
	if err := track("install:"+env.ID, func() error {
		var err error
		liveLabelled, err = install.InstallLiveLabelled(env.Image, sfs, r.SharedStore.Compression)
		return err
	}); err != nil {
		return fmt.Errorf("squashfs %s: %w", env.ID, err)
	}

	if liveLabelled {
		fmt.Printf(">>> [live] %s: squashfs carries SELinux labels; live entry boots enforcing\n", env.ID)
	}

	// Per-env kernel/initrd lives at /images/pxeboot/<env>/ inside the
	// FAT ESP (mirrored to iso-root by IsoTarget.Finalize).
	bootDir := filepath.Join(espMount, "images", "pxeboot", env.ID)
	if err := runner.Run("sudo", "mkdir", "-p", bootDir); err != nil {
		return fmt.Errorf("create boot dir %s: %w", bootDir, err)
	}
	if err := runner.Run("sudo", "chmod", "0755", bootDir); err != nil {
		return fmt.Errorf("chmod boot dir %s: %w", bootDir, err)
	}
	var boot install.BootFiles
	if err := track("extract:"+env.ID, func() error {
		var err error
		boot, err = install.ExtractBootFiles(env.Image, bootDir, initrdOverride)
		return err
	}); err != nil {
		return fmt.Errorf("extract boot files for %s: %w", env.ID, err)
	}

	options := envBootOptions(livemedia.SelinuxKargs(kernelcmdline.Live(env.ID, label), liveLabelled, false), boot, r)
	isDefault := env.ID == r.DefaultBoot
	if err := install.WriteBLSEntry(espMount, env.ID, envTitle(env, "live"), tgt.KernelPath(env.ID), tgt.InitrdPath(env.ID), envDevicetree(boot, tgt.DevicetreePath(env.ID)), options, isDefault); err != nil {
		return err
	}
	fmt.Printf(">>> Finished environment: %s (kernel=%s)\n", env.ID, boot.Kver)
	return nil
}

// customizeLiveEnvironment runs env's live_customize scripts, then remora
// layering, and returns env with Image set to the derived image. Everything
// downstream (initramfs, squash, boot-file extraction) works from it.
func customizeLiveEnvironment(env recipe.BootableEnvironment, track func(string, func() error) error, remoraManifest *install.RemoraManifest) (recipe.BootableEnvironment, error) {
	if len(env.LiveCustomize) > 0 {
		if err := track("customize:"+env.ID, func() error {
			derived, err := install.CustomizeLive(env.Image, env.LiveCustomize)
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return env, fmt.Errorf("live customize for %s: %w", env.ID, err)
		}
	}

	// Remora package/config layering: runs /usr/bin/remora apply inside a
	// container of the (possibly already customized) image, commits the
	// result, and squashes the derived image. Must happen after
	// live_customize so remora sees any filesystem changes those scripts
	// made, and before squash/extract so the layered packages land in the
	// final rootfs.
	if remoraManifest != nil {
		if err := track("remora:"+env.ID, func() error {
			derived, err := install.RemoraCustomize(env.Image, remoraManifest)
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return env, fmt.Errorf("remora customize for %s: %w", env.ID, err)
		}
	}
	return env, nil
}

// installEnvsLiveCombined is the cross-env dedup variant of the live
// install loop (shared_store.dedup). One mksquashfs pass packs every
// env's rootfs as a subtree of LiveOS/combined.rootfs.sfs, deduplicating
// files shared between images. Each env still gets its own kernel,
// initrd, and BLS entry; the entry pivots into the env's subtree via
// tacklebox.root= (see kernelcmdline.LiveCombined).
func installEnvsLiveCombined(r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error, remoraManifests []*install.RemoraManifest) error {
	type labelled interface{ IsoLabel() string }
	label := "TACKLEBOX"
	if l, ok := tgt.(labelled); ok {
		label = l.IsoLabel()
	}

	// Live customization first (see installEnvLive). Work on a copy of the
	// env list so the derived image refs stay local to this build pass.
	localEnvs := append([]recipe.BootableEnvironment(nil), r.BootableEnvironments...)
	for i := range localEnvs {
		env := &localEnvs[i]
		if len(env.LiveCustomize) == 0 {
			continue
		}
		if err := track("customize:"+env.ID, func() error {
			derived, err := install.CustomizeLive(env.Image, env.LiveCustomize)
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return fmt.Errorf("live customize for %s: %w", env.ID, err)
		}
	}

	// Remora layering for each env (after customize, before squash).
	for i := range localEnvs {
		env := &localEnvs[i]
		if remoraAt(remoraManifests, i) == nil {
			continue
		}
		if err := track("remora:"+env.ID, func() error {
			derived, err := install.RemoraCustomize(env.Image, remoraAt(remoraManifests, i))
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return fmt.Errorf("remora customize for %s: %w", env.ID, err)
		}
	}

	// Initramfs prep for every env up front: a hopeless image fails in
	// seconds, before the (single, expensive) combined squash.
	initrdOverrides := make(map[string]string, len(localEnvs))
	for _, env := range localEnvs {
		env := env
		if err := track("initramfs:"+env.ID, func() error {
			p, err := install.PrepareInitramfs(env.Image, install.IsoInitramfsModules, env.SkipInitramfsRebuild)
			initrdOverrides[env.ID] = p
			return err
		}); err != nil {
			return fmt.Errorf("prepare initramfs for %s: %w", env.ID, err)
		}
	}

	envs := make([]install.LiveEnv, 0, len(localEnvs))
	for _, e := range localEnvs {
		envs = append(envs, install.LiveEnv{ID: e.ID, Image: e.Image})
	}
	sfs := filepath.Join(storeMount, kernelcmdline.CombinedSquashName)
	var combinedLabelled bool
	if err := track("install:combined", func() error {
		var err error
		combinedLabelled, err = install.InstallLiveCombinedLabelled(envs, sfs, r.SharedStore.Compression)
		return err
	}); err != nil {
		return fmt.Errorf("combined squashfs: %w", err)
	}
	if combinedLabelled {
		fmt.Println(">>> [live] combined squashfs carries SELinux labels; live entries boot enforcing")
	}

	for _, env := range localEnvs {
		bootDir := filepath.Join(espMount, "images", "pxeboot", env.ID)
		if err := runner.Run("sudo", "mkdir", "-p", bootDir); err != nil {
			return fmt.Errorf("create boot dir %s: %w", bootDir, err)
		}
		if err := runner.Run("sudo", "chmod", "0755", bootDir); err != nil {
			return fmt.Errorf("chmod boot dir %s: %w", bootDir, err)
		}
		var boot install.BootFiles
		env := env
		if err := track("extract:"+env.ID, func() error {
			var err error
			boot, err = install.ExtractBootFiles(env.Image, bootDir, initrdOverrides[env.ID])
			return err
		}); err != nil {
			return fmt.Errorf("extract boot files for %s: %w", env.ID, err)
		}

		options := envBootOptions(livemedia.SelinuxKargs(kernelcmdline.LiveCombined(env.ID, label), combinedLabelled, false), boot, r)
		isDefault := env.ID == r.DefaultBoot
		if err := install.WriteBLSEntry(espMount, env.ID, envTitle(env, "live"), tgt.KernelPath(env.ID), tgt.InitrdPath(env.ID), envDevicetree(boot, tgt.DevicetreePath(env.ID)), options, isDefault); err != nil {
			return err
		}
		fmt.Printf(">>> Finished environment: %s (kernel=%s, combined)\n", env.ID, boot.Kver)
	}
	return nil
}

// installEnvsLiveDelta is the delta-dedup variant of the live install
// loop (shared_store.dedup_layout=delta). The base env's rootfs becomes
// LiveOS/base.rootfs.sfs; every other env gets a small
// LiveOS/<env>.delta.sfs diffed against it (install.TreeDiff — copies +
// overlayfs whiteouts). Each env keeps its own kernel, initrd, and BLS
// entry; non-base entries stack their delta as an extra overlay
// lowerdir via tacklebox.live.delta=.
//
// Compared to the combined layout: slightly weaker dedup (the diff is
// against one base, not global), but updating a single env's image only
// re-squashes that env's delta instead of the whole store.
func installEnvsLiveDelta(r recipe.MediaRecipe, tgt target.Target, storeMount, espMount string, track func(string, func() error) error, remoraManifests []*install.RemoraManifest) error {
	type labelled interface{ IsoLabel() string }
	label := "TACKLEBOX"
	if l, ok := tgt.(labelled); ok {
		label = l.IsoLabel()
	}
	baseID := deltaBaseEnv(r)

	// Live customization first (see installEnvLive). Work on a copy of the
	// env list so the derived image refs stay local to this build pass.
	localEnvs := append([]recipe.BootableEnvironment(nil), r.BootableEnvironments...)
	for i := range localEnvs {
		env := &localEnvs[i]
		if len(env.LiveCustomize) == 0 {
			continue
		}
		if err := track("customize:"+env.ID, func() error {
			derived, err := install.CustomizeLive(env.Image, env.LiveCustomize)
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return fmt.Errorf("live customize for %s: %w", env.ID, err)
		}
	}

	// Remora layering for each env (after customize, before squash).
	for i := range localEnvs {
		env := &localEnvs[i]
		if remoraAt(remoraManifests, i) == nil {
			continue
		}
		if err := track("remora:"+env.ID, func() error {
			derived, err := install.RemoraCustomize(env.Image, remoraAt(remoraManifests, i))
			if err == nil {
				env.Image = derived
			}
			return err
		}); err != nil {
			return fmt.Errorf("remora customize for %s: %w", env.ID, err)
		}
	}

	// Initramfs prep for every env up front: a hopeless image fails in
	// seconds, before the expensive base squash + diffs.
	initrdOverrides := make(map[string]string, len(localEnvs))
	for _, env := range localEnvs {
		env := env
		if err := track("initramfs:"+env.ID, func() error {
			p, err := install.PrepareInitramfs(env.Image, install.IsoInitramfsModules, env.SkipInitramfsRebuild)
			initrdOverrides[env.ID] = p
			return err
		}); err != nil {
			return fmt.Errorf("prepare initramfs for %s: %w", env.ID, err)
		}
	}

	var baseEnv install.LiveEnv
	envs := make([]install.LiveEnv, 0, len(localEnvs))
	for _, e := range localEnvs {
		le := install.LiveEnv{ID: e.ID, Image: e.Image}
		envs = append(envs, le)
		if e.ID == baseID {
			baseEnv = le
		}
	}
	var deltaLabelled bool
	if err := track("install:delta", func() error {
		var err error
		deltaLabelled, err = install.InstallLiveDeltaLabelled(baseEnv, envs, storeMount, kernelcmdline.BaseSquashName, r.SharedStore.Compression)
		return err
	}); err != nil {
		return fmt.Errorf("delta squashfs store: %w", err)
	}
	if deltaLabelled {
		fmt.Println(">>> [live] delta squashfs store carries SELinux labels; live entries boot enforcing")
	}

	for _, env := range localEnvs {
		bootDir := filepath.Join(espMount, "images", "pxeboot", env.ID)
		if err := runner.Run("sudo", "mkdir", "-p", bootDir); err != nil {
			return fmt.Errorf("create boot dir %s: %w", bootDir, err)
		}
		if err := runner.Run("sudo", "chmod", "0755", bootDir); err != nil {
			return fmt.Errorf("chmod boot dir %s: %w", bootDir, err)
		}
		var boot install.BootFiles
		env := env
		if err := track("extract:"+env.ID, func() error {
			var err error
			boot, err = install.ExtractBootFiles(env.Image, bootDir, initrdOverrides[env.ID])
			return err
		}); err != nil {
			return fmt.Errorf("extract boot files for %s: %w", env.ID, err)
		}

		options := envBootOptions(livemedia.SelinuxKargs(kernelcmdline.LiveDelta(env.ID, label, env.ID == baseID), deltaLabelled, false), boot, r)
		isDefault := env.ID == r.DefaultBoot
		if err := install.WriteBLSEntry(espMount, env.ID, envTitle(env, "live"), tgt.KernelPath(env.ID), tgt.InitrdPath(env.ID), envDevicetree(boot, tgt.DevicetreePath(env.ID)), options, isDefault); err != nil {
			return err
		}
		fmt.Printf(">>> Finished environment: %s (kernel=%s, delta)\n", env.ID, boot.Kver)
	}
	return nil
}

// envTitle returns the boot-menu title for an env: the recipe's `title`
// field when set (e.g. "Bluefin (GNOME)"), otherwise the env ID, with the
// boot mode appended.
func envTitle(env recipe.BootableEnvironment, mode string) string {
	t := env.Title
	if t == "" {
		t = env.ID
	}
	return fmt.Sprintf("%s (%s)", t, mode)
}

// envBootOptions completes an env's BLS options: base, then the kernel
// arguments its own image declares in /usr/lib/bootc/kargs.d (what bootc
// gives the installed system), then the recipe's explicit `kargs`.
func envBootOptions(base string, boot install.BootFiles, r recipe.MediaRecipe) string {
	return kernelcmdline.Append(kernelcmdline.Append(base, boot.Kargs), r.Kargs)
}

// envDevicetree is the BLS `devicetree` path for an env: path when its
// image ships a device tree for the kernel, "" (no line) otherwise.
func envDevicetree(boot install.BootFiles, path string) string {
	if !boot.Devicetree {
		return ""
	}
	return path
}
