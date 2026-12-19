package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/tuna-os/tacklebox/internal/blockdev"
	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/liveboot"
	"github.com/tuna-os/tacklebox/internal/runner"
	"github.com/tuna-os/tacklebox/internal/target"
)

var buildCmd = &cobra.Command{
	Use:   "build RECIPE [TARGET]",
	Short: "Build a multi-boot image from a recipe",
	Long: `Build a multi-boot image, or provision a real disk, from a recipe.

If TARGET is omitted, a sparse raw image is created at <output-base>/tacklebox.img.
If TARGET begins with /dev/, it is treated as a real block device and partitioned in place.

Examples:
  # Build a raw image file
  tacklebox build examples/multi-test.json

  # Provision a USB stick (DESTRUCTIVE)
  sudo tacklebox build examples/multi-test.json /dev/sda

  # Build and compress for distribution
  tacklebox build recipe.json --xz -b /tmp/dist
`,
	Args:         cobra.RangeArgs(1, 2),
	SilenceUsage: true,
	RunE:         runBuild,
}

func runBuild(cmd *cobra.Command, args []string) error {
	verbose, _ := cmd.Flags().GetBool("verbose")
	runner.Verbose = verbose

	unsafe, _ := cmd.Flags().GetBool("unsafe")
	blockdev.UsbSafe = !unsafe
	if unsafe {
		fmt.Fprintln(os.Stderr, ">>> WARNING: --unsafe set; skipping USB-corruption-resistance defaults")
	}

	r, remoraManifests, err := loadBuildRecipe(args[0])
	if err != nil {
		return err
	}

	// Validate the target argument shape before doing any filesystem work,
	// so a typo like `tacklebox build recipe.json sdaX` fails instantly
	// instead of after creating an output directory.
	if len(args) == 2 && !strings.HasPrefix(args[1], "/dev/") {
		return fmt.Errorf("target %q does not look like a block device (must start with /dev/)", args[1])
	}

	outputBase, _ := cmd.Flags().GetString("output-base")
	if err := os.MkdirAll(outputBase, 0755); err != nil {
		return fmt.Errorf("create output directory %s: %w", outputBase, err)
	}
	// Host-side extract cache lives under the build output so it shares disk
	// budget with the build itself and gets cleaned up alongside it.
	install.SetStagingRoot(outputBase)
	defer install.CleanupStaging()

	// Cleanup stack runs in LIFO order, including on SIGINT.
	var cleanups []func()
	addCleanup := func(f func()) { cleanups = append(cleanups, f) }
	runCleanups := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
		cleanups = nil
	}
	defer runCleanups()

	// SIGINT/SIGTERM: run cleanups then exit non-zero so leftover loop devices
	// and mounts don't accumulate when the user cancels mid-build.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig, ok := <-sigCh
		if !ok {
			return
		}
		fmt.Fprintf(os.Stderr, "\n>>> Caught %s, cleaning up...\n", sig)
		runCleanups()
		os.Exit(130)
	}()
	defer signal.Stop(sigCh)
	defer close(sigCh)

	isoOut, _ := cmd.Flags().GetString("iso")
	var deviceArg string
	isBlockDevice := false
	isIso := isoOut != ""
	if isIso && len(args) == 2 {
		return fmt.Errorf("cannot pass a TARGET argument together with --iso")
	}
	// --x13s-live: validate the manifest and the recipe scope before any
	// target preparation (tacklebox#388, step 1).
	var x13sInstall *x13sLiveInstallStrategy
	if path, _ := cmd.Flags().GetString("x13s-live"); path != "" {
		if !isIso {
			return fmt.Errorf("--x13s-live requires --iso")
		}
		x13s, err := loadX13sLive(path)
		if err != nil {
			return err
		}
		scope := x13sScope(r, isIso, len(args) == 2)
		if err := liveboot.ValidateScope(scope); err != nil {
			return err
		}
		x13sInstall = &x13sLiveInstallStrategy{live: x13s, scope: scope}
		fmt.Printf(">>> Experimental X13s live ISO: %s, kernel %s\n", scope.Image, x13s.manifest.KernelRelease)
	}
	if len(args) == 2 {
		deviceArg = args[1]
		isBlockDevice = true
		fmt.Printf(">>> Target is a block device: %s\n", deviceArg)
		assumeYes, _ := cmd.Flags().GetBool("yes")
		allowFixed, _ := cmd.Flags().GetBool("allow-fixed-disk")
		if err := checkBlockTarget(deviceArg, allowFixed); err != nil {
			return err
		}
		if err := confirmDestructive(deviceArg, assumeYes); err != nil {
			return err
		}
	}

	fmt.Printf(">>> Building media: %s (%s)\n", r.MediaName, r.Size)
	fmt.Printf(">>> Output directory: %s\n", outputBase)

	// Pre-flight: free-space and store-sizing warnings. Done here (not in
	// the target) because they're recipe-shaped, not target-shaped, and
	// most useful before we've burned any I/O. ISO targets don't have a
	// fixed-size store partition so the warnings only apply to the
	// loop-image case.
	if !isBlockDevice && !isIso {
		needed, ok := parseSize(r.Size)
		if !ok {
			return fmt.Errorf("unrecognised size %q in recipe (expected e.g. 32G, 16384M)", r.Size)
		}
		if free, err := target.FreeBytes(outputBase); err == nil && free < needed/2 {
			fmt.Fprintf(os.Stderr,
				">>> WARNING: only %d MiB free under %s; recipe asks for %s (sparse, but installs will write real data)\n",
				free/(1024*1024), outputBase, r.Size)
		}
		if needed, store, ok := estimateStoreUsage(r); ok && needed > store {
			fmt.Fprintf(os.Stderr,
				">>> WARNING: %d environments may need ~%d GiB of store, but recipe layout only allocates ~%d GiB.\n"+
					">>>          Consider increasing recipe size (current: %s).\n",
				len(r.BootableEnvironments), needed>>30, store>>30, r.Size)
		}
	}

	timings := map[string]time.Duration{}
	var timingsMu sync.Mutex
	track := func(name string, fn func() error) error {
		t0 := time.Now()
		err := fn()
		timingsMu.Lock()
		timings[name] = time.Since(t0)
		timingsMu.Unlock()
		return err
	}
	buildStart := time.Now()

	tgt, err := newBuildTarget(r, outputBase, deviceArg, isoOut)
	if err != nil {
		return err
	}
	addCleanup(tgt.Cleanup)

	mp, err := tgt.Prepare(track)
	if err != nil {
		return err
	}

	// Pre-pull all images in parallel — both env images and offline payloads.
	// The actual install steps still run sequentially (locking / ordering
	// constraints) but overlapping network I/O here cuts wall time significantly.
	if err := track("pre-pull (parallel)", func() error {
		return prePullAll(r, tgt.InstallMode() == target.InstallModeLive)
	}); err != nil {
		return err
	}

	parallelN, _ := cmd.Flags().GetInt("parallel-install")
	if parallelN < 1 {
		parallelN = 1
	}
	if parallelN > len(r.BootableEnvironments) {
		parallelN = len(r.BootableEnvironments)
	}

	useVFS, cleanupOffline, err := prepareBuildOfflineStore(r, tgt.InstallMode(), outputBase, track)
	defer cleanupOffline()
	if err != nil {
		return err
	}

	if x13sInstall != nil {
		err = runInstallStrategy(x13sInstall, r, tgt, mp.StoreMount, mp.EspMount, parallelN, track, remoraManifests)
	} else {
		err = runEnvs(r, tgt, mp.StoreMount, mp.EspMount, parallelN, track, remoraManifests)
	}
	if err != nil {
		return err
	}

	if err := finishBuildOfflineStore(r, tgt.InstallMode(), mp.StoreMount, outputBase, useVFS, track); err != nil {
		return err
	}

	artifact, err := tgt.Finalize(track)
	if err != nil {
		return err
	}
	if x13sInstall != nil {
		receipt, err := writeX13sReceipt(artifact, x13sInstall.scope, x13sInstall.result)
		if err != nil {
			return fmt.Errorf("write X13s receipt: %w", err)
		}
		fmt.Printf(">>> X13s receipt: %s\n", receipt)
	}

	xz, _ := cmd.Flags().GetBool("xz")
	switch {
	case isIso:
		fmt.Printf(">>> Tacklebox ISO complete: %s\n", artifact)
		if xz {
			if err := compressArtifact(artifact); err != nil {
				return err
			}
		}
	case isBlockDevice:
		fmt.Printf(">>> Tacklebox provisioning complete: %s\n", artifact)
	default:
		fmt.Printf(">>> Tacklebox build complete: %s\n", artifact)
		if xz {
			if err := compressArtifact(artifact); err != nil {
				return err
			}
		}
	}

	printTimings(timings, time.Since(buildStart))
	return nil
}

// compressArtifact xz-compresses artifact next to itself, keeping the
// original. -f overwrites a stale .xz from a previous build.
func compressArtifact(artifact string) error {
	fmt.Printf(">>> Compressing image to %s.xz...\n", artifact)
	if err := runner.Run("xz", "-T0", "-k", "-f", artifact); err != nil {
		return fmt.Errorf("compress image %s: %w", artifact, err)
	}
	fmt.Printf(">>> Compression complete: %s.xz\n", artifact)
	return nil
}

func printTimings(t map[string]time.Duration, total time.Duration) {
	// Stable column layout. Sort by descending duration so the cost centres
	// stand out without the reader having to scan the whole list.
	type row struct {
		name string
		d    time.Duration
	}
	rows := make([]row, 0, len(t))
	for k, v := range t {
		rows = append(rows, row{k, v})
	}
	// Simple insertion sort — list is tiny.
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j-1].d < rows[j].d; j-- {
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
	fmt.Println(">>> Phase timings:")
	for _, r := range rows {
		fmt.Printf("    %-24s %8s  (%4.1f%%)\n", r.name, r.d.Round(time.Millisecond), 100*float64(r.d)/float64(total))
	}
	fmt.Printf("    %-24s %8s\n", "TOTAL", total.Round(time.Millisecond))
}

// automountRoots are where a desktop session mounts removable media. Mounts
// there are cleared by blockdev.UnmountDevice; any other mount means the disk
// is in use.
var automountRoots = []string{"/run/media/", "/media/"}

// inspectBlockDevice is replaced in tests.
var inspectBlockDevice = blockdev.Inspect

// checkBlockTarget applies the same device policy as write-medium: refuse a
// disk that is not removable unless allowFixed, and refuse one with a
// partition mounted outside the desktop automount roots. It runs before the
// prompt, so --yes does not skip it.
func checkBlockTarget(device string, allowFixed bool) error {
	info, err := inspectBlockDevice(device)
	if err != nil {
		return fmt.Errorf("refusing to write %s: cannot inspect it: %w", device, err)
	}
	for _, m := range info.Mounted {
		auto := false
		for _, root := range automountRoots {
			if strings.HasPrefix(m, root) {
				auto = true
				break
			}
		}
		if !auto {
			return fmt.Errorf("refusing to write %s: it is in use, mounted at %s", device, m)
		}
	}
	if !info.Removable && !allowFixed {
		return fmt.Errorf("refusing to write %s: not a removable device; pass --allow-fixed-disk as well if you are sure", device)
	}
	return nil
}

// confirmDestructive prints a summary of the target and requires the user to
// type 'yes' before continuing — unless --yes is set or stdin isn't a tty
// (CI / scripts). This prevents the classic `sudo tacklebox build x /dev/sda`
// typo from nuking the wrong disk.
func confirmDestructive(target string, assumeYes bool) error {
	if assumeYes {
		fmt.Printf(">>> --yes set, skipping destructive confirmation for %s\n", target)
		return nil
	}
	// Best-effort summary: lsblk if available, otherwise nothing.
	if out, err := runner.Output("lsblk", "-o", "NAME,SIZE,TYPE,MODEL,LABEL,MOUNTPOINT", target); err == nil {
		fmt.Println(string(out))
	}

	// Detect non-interactive stdin (e.g. running in CI) and refuse unless --yes.
	fi, err := os.Stdin.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		return fmt.Errorf("refusing to destroy %s without --yes (stdin is not a terminal)", target)
	}

	fmt.Printf(">>> About to ERASE %s and write a new partition table. Type 'yes' to continue: ", target)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read confirmation: %w", err)
	}
	if strings.TrimSpace(strings.ToLower(line)) != "yes" {
		return fmt.Errorf("aborted by user")
	}
	return nil
}

func init() {
	buildCmd.Flags().String("iso", "", "Produce a UEFI-bootable .iso at this path instead of a disk image. Implies live-mode install for every env.")
	buildCmd.Flags().String("x13s-live", "", "Experimental: build a Lenovo ThinkPad X13s live ISO (with --iso) from the liveboot manifest at this path. The recipe must have one live-only environment with a sha256-pinned image and no offline payloads or dedup. See docs/x13s-live-loader-prototype.md.")
	buildCmd.Flags().Bool("xz", false, "Compress the final image with xz")
	buildCmd.Flags().BoolP("verbose", "v", false, "Stream subprocess output and command traces")
	buildCmd.Flags().Bool("allow-fixed-disk", false, "Allow a TARGET block device that is not removable (loop devices, internal disks)")
	buildCmd.Flags().BoolP("yes", "y", false, "Skip destructive confirmation when TARGET is a /dev/* device")
	buildCmd.Flags().Int("parallel-install", 1, "How many bootc installs to run concurrently. Experimental; >1 shares /var/lib/containers across envs and is fastest when total wall time matters more than risk.")
	buildCmd.Flags().Bool("unsafe", false, "Disable USB-corruption-resistance defaults (ext4 csums, rootflags=commit=1,errors=remount-ro). Default is safe-on.")
	rootCmd.AddCommand(buildCmd)
}
