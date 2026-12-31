package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/tuna-os/tacklebox/internal/blockdev"
	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/recipe"
	"github.com/tuna-os/tacklebox/internal/runner"
)

// recordedCall is one runner.Run/Output invocation captured by mockRunner,
// for tests to assert against without touching a real podman/losetup/mount.
type recordedCall struct {
	name string
	args []string
}

func (c recordedCall) String() string { return c.name + " " + strings.Join(c.args, " ") }

// mockRunner swaps runner.RunFn/OutputFn/RunCombinedFn for the duration of
// a test. update.go, and everything internal/install does on its behalf
// (Pull, PullAndInstall, ExtractBootFiles, ClearEnvDir, ...), all bottom
// out in these three runner vars — the seam the package already exposes
// for exactly this purpose (see runner.go's `var RunFn`/`var OutputFn`).
// That means the whole runUpdate pipeline is unit-testable without adding
// any new indirection to production code, and without root.
type mockRunner struct {
	mu    sync.Mutex
	calls []recordedCall
	// runErr, keyed by "name args...", fails one specific command while
	// every other mocked call succeeds.
	runErr map[string]error
	// outputErr, same keying, fails a specific Output call.
	outputErr map[string]error
	// outputMap, same keying, returns specific bytes for a specific call.
	outputMap map[string][]byte
	// defaultOutput is returned for any Output call with no outputMap/
	// outputErr entry. Several update.go code paths (fetchToStaging's
	// podman run) require *some* well-formed output to proceed, so tests
	// that don't care about the exact command can rely on this instead of
	// enumerating every call.
	defaultOutput []byte
	// extract seeds, per image, what the boot-file extract container
	// (install.fetchToStaging's `podman run … -v <dir>:/dest`) leaves in
	// its /dest directory and the architecture it reports — standing in
	// for an image's /usr/lib/modules/<kver>/devicetree and
	// /usr/lib/bootc/kargs.d.
	extract map[string]extractSeed
}

// extractSeed is one image's content as the extract container sees it.
type extractSeed struct {
	arch  string            // `uname -m` inside the image
	files map[string]string // /dest-relative path -> content
}

func newMockRunner(t *testing.T) *mockRunner {
	t.Helper()
	m := &mockRunner{
		runErr:        map[string]error{},
		outputErr:     map[string]error{},
		outputMap:     map[string][]byte{},
		defaultOutput: []byte("KVER=6.12.0-1.el10.x86_64\n"),
	}
	origRun, origOutput, origCombined := runner.RunFn, runner.OutputFn, runner.RunCombinedFn
	runner.RunFn = func(_ io.Reader, name string, args ...string) error {
		return m.run(name, args...)
	}
	runner.OutputFn = m.output
	runner.RunCombinedFn = func(name string, args ...string) ([]byte, error) {
		return m.output(name, args...)
	}
	t.Cleanup(func() {
		runner.RunFn = origRun
		runner.OutputFn = origOutput
		runner.RunCombinedFn = origCombined
	})
	return m
}

func (m *mockRunner) run(name string, args ...string) error {
	m.mu.Lock()
	m.calls = append(m.calls, recordedCall{name, args})
	key := name + " " + strings.Join(args, " ")
	err := m.runErr[key]
	m.mu.Unlock()

	// Mirror "mkdir -p" as a real side effect so tests exercising code
	// downstream of update.go's env-root setup (e.g. FindOstreeDeployment,
	// which stats the real filesystem) see the directory a real `sudo
	// mkdir -p` would have left behind.
	if err == nil && name == "sudo" && len(args) == 3 && args[0] == "mkdir" && args[1] == "-p" {
		os.MkdirAll(args[2], 0755)
	}
	if err == nil && name == "sudo" && len(args) == 3 && args[0] == "cp" {
		if data, readErr := os.ReadFile(args[1]); readErr == nil {
			os.WriteFile(args[2], data, 0644)
		}
	}
	if err == nil && name == "sudo" && len(args) == 3 && args[0] == "mv" {
		os.Rename(args[1], args[2])
	}
	return err
}

func (m *mockRunner) output(name string, args ...string) ([]byte, error) {
	m.mu.Lock()
	m.calls = append(m.calls, recordedCall{name, args})
	key := name + " " + strings.Join(args, " ")
	err, hasErr := m.outputErr[key]
	out, hasOut := m.outputMap[key]
	m.mu.Unlock()

	// install.ClearEnvDir issues "sudo rm -rf <dir>" via RunCombined and
	// then verifies removal with a real os.Stat. Mirror that side effect
	// on the real filesystem so tests that seed a real directory tree
	// (e.g. to exercise FindOstreeDeployment) see it actually go away,
	// matching what a real `rm -rf` would do.
	if name == "sudo" && len(args) == 3 && args[0] == "rm" && args[1] == "-rf" {
		if !hasErr {
			os.RemoveAll(args[2])
		}
	}

	if hasErr {
		return nil, err
	}
	if hasOut {
		return out, nil
	}
	if dest, seed, ok := m.extractSeedFor(args); ok {
		for rel, content := range seed.files {
			p := filepath.Join(dest, rel)
			os.MkdirAll(filepath.Dir(p), 0755)
			os.WriteFile(p, []byte(content), 0644)
		}
		return append(append([]byte(nil), m.defaultOutput...), "ARCH="+seed.arch+"\n"...), nil
	}
	return m.defaultOutput, nil
}

// extractSeedFor recognises the extract container's `-v <dir>:/dest` and
// returns that host dir with the seed of the image the run names.
func (m *mockRunner) extractSeedFor(args []string) (string, extractSeed, bool) {
	dest := ""
	for i, a := range args {
		if a == "-v" && i+1 < len(args) && strings.HasSuffix(args[i+1], ":/dest") {
			dest = strings.TrimSuffix(args[i+1], ":/dest")
		}
	}
	if dest == "" {
		return "", extractSeed{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range args {
		if seed, ok := m.extract[a]; ok {
			return dest, seed, true
		}
	}
	return "", extractSeed{}, false
}

func (m *mockRunner) callStrings() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	for i, c := range m.calls {
		out[i] = c.String()
	}
	return out
}

func (m *mockRunner) anyCallContains(substr string) bool {
	for _, s := range m.callStrings() {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// --- resolveDevice (loop-device path) ---

func TestResolveDeviceLoopSuccess(t *testing.T) {
	m := newMockRunner(t)
	img := filepath.Join(t.TempDir(), "tacklebox.img")
	if err := os.WriteFile(img, []byte("x"), 0644); err != nil {
		t.Fatalf("write temp image: %v", err)
	}
	m.outputMap["sudo losetup --find --show --partscan "+img] = []byte("/dev/loop7\n")

	var cleanups []func()
	addCleanup := func(f func()) { cleanups = append(cleanups, f) }

	got, err := resolveDevice(img, addCleanup)
	if err != nil {
		t.Fatalf("resolveDevice: %v", err)
	}
	if got != "/dev/loop7" {
		t.Errorf("got %q, want /dev/loop7 (output should be trimmed)", got)
	}
	if len(cleanups) != 1 {
		t.Fatalf("expected 1 cleanup registered, got %d", len(cleanups))
	}
	cleanups[0]()
	if !m.anyCallContains("sudo losetup -d /dev/loop7") {
		t.Errorf("expected cleanup to detach the loop device, calls: %v", m.callStrings())
	}
}

func TestResolveDeviceLoopAttachFailure(t *testing.T) {
	m := newMockRunner(t)
	img := filepath.Join(t.TempDir(), "tacklebox.img")
	if err := os.WriteFile(img, []byte("x"), 0644); err != nil {
		t.Fatalf("write temp image: %v", err)
	}
	m.outputErr["sudo losetup --find --show --partscan "+img] = fmt.Errorf("no free loop devices")

	_, err := resolveDevice(img, func(func()) {})
	if err == nil {
		t.Fatal("expected an error when losetup fails")
	}
	if !strings.Contains(err.Error(), "attach loop device") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- confirmDestructive (shared with build.go, called directly by runUpdate) ---

func TestConfirmDestructiveYesSkipsPrompt(t *testing.T) {
	// assumeYes must short-circuit before any lsblk/stdin interaction.
	newMockRunner(t)
	if err := confirmDestructive("/dev/sdb", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConfirmDestructiveRefusesNonInteractive(t *testing.T) {
	// go test's stdin is either not a char device at all (refused before
	// any read) or is /dev/null (a char device that immediately EOFs on
	// read) — both are the "not really an interactive terminal" case and
	// both must produce an error rather than silently proceeding.
	newMockRunner(t)
	err := confirmDestructive("/dev/sdb", false)
	if err == nil {
		t.Fatal("expected an error when stdin is not an interactive terminal and --yes is unset")
	}
	if !strings.Contains(err.Error(), "without --yes") && !strings.Contains(err.Error(), "read confirmation") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- prePullAll (shared with build.go, called directly by runUpdate) ---

func TestPrePullAllEmptyRecipeIsNoop(t *testing.T) {
	m := newMockRunner(t)
	if err := prePullAll(recipe.MediaRecipe{}, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.calls) != 0 {
		t.Errorf("expected no runner calls for an empty recipe, got: %v", m.callStrings())
	}
}

func TestPrePullAllDedupsAndSkipsLocalhostInBlockMode(t *testing.T) {
	m := newMockRunner(t)
	r := recipe.MediaRecipe{
		BootableEnvironments: []recipe.BootableEnvironment{
			{ID: "a", Image: "ghcr.io/test/img:latest"},
			{ID: "b", Image: "ghcr.io/test/img:latest"}, // duplicate ref
			{ID: "c", Image: "localhost/built:latest"},  // skipped in block mode
		},
	}
	if err := prePullAll(r, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	pulls := 0
	for _, s := range m.callStrings() {
		if strings.Contains(s, "image exists ghcr.io/test/img:latest") {
			pulls++
		}
		if strings.Contains(s, "localhost/built") {
			t.Errorf("localhost/ image should be skipped in block (non-user-store) mode, got call: %s", s)
		}
	}
	if pulls != 1 {
		t.Errorf("expected the duplicate image ref to be pulled exactly once, got %d calls", pulls)
	}
}

func TestPrePullAllAggregatesFailures(t *testing.T) {
	m := newMockRunner(t)
	r := recipe.MediaRecipe{
		BootableEnvironments: []recipe.BootableEnvironment{
			{ID: "a", Image: "ghcr.io/test/broken:latest"},
		},
	}
	// Force "image exists" AND the retry "pull" itself to fail so the
	// image is reported as truly failed (not skip-because-present).
	m.runErr["podman image exists ghcr.io/test/broken:latest"] = fmt.Errorf("not found")
	m.runErr["podman pull ghcr.io/test/broken:latest"] = fmt.Errorf("registry unreachable")

	err := prePullAll(r, false)
	if err == nil {
		t.Fatal("expected an aggregated error")
	}
	if !strings.Contains(err.Error(), "ghcr.io/test/broken:latest") {
		t.Errorf("expected the failed image ref in the error, got: %v", err)
	}
}

// --- updateEnvBootc ---

func baseTestEnv(id string) recipe.BootableEnvironment {
	return recipe.BootableEnvironment{
		ID:      id,
		Image:   "ghcr.io/test/" + id + ":latest",
		Backend: string(install.BackendComposefs), // skips DetectBackend's skopeo inspect
		Modes:   []recipe.BootMode{recipe.ModePersistent},
		// Skips PrepareInitramfs's probe/rebuild container entirely.
		SkipInitramfsRebuild: true,
	}
}

func TestUpdateEnvBootcWritesBLSEntry(t *testing.T) {
	newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	env := baseTestEnv("aurora")
	r := recipe.MediaRecipe{
		DefaultBoot:          "aurora",
		BootableEnvironments: []recipe.BootableEnvironment{env},
	}
	track := func(_ string, fn func() error) error { return fn() }

	if err := updateEnvBootc(env, r, storeMount, espMount, track); err != nil {
		t.Fatalf("updateEnvBootc: %v", err)
	}

	entry := filepath.Join(espMount, "loader", "entries", "aurora-persistent.conf")
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatalf("expected BLS entry to be written at %s: %v", entry, err)
	}
	content := string(data)
	if !strings.Contains(content, "sort-key 00-tbox-aurora-persistent") {
		t.Errorf("expected the default-boot env to get the 00- sort prefix, got:\n%s", content)
	}
	if !strings.Contains(content, "linux /EFI/aurora/vmlinuz") {
		t.Errorf("expected the BLS entry to point at the env's kernel, got:\n%s", content)
	}
}

func TestUpdateEnvBootcMultipleModesWriteSeparateEntries(t *testing.T) {
	newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	env := baseTestEnv("bazzite")
	env.Modes = []recipe.BootMode{recipe.ModeLive, recipe.ModePersistent}
	r := recipe.MediaRecipe{
		DefaultBoot:          "someone-else",
		BootableEnvironments: []recipe.BootableEnvironment{env},
	}
	track := func(_ string, fn func() error) error { return fn() }

	if err := updateEnvBootc(env, r, storeMount, espMount, track); err != nil {
		t.Fatalf("updateEnvBootc: %v", err)
	}

	for _, mode := range []string{"live", "persistent"} {
		entry := filepath.Join(espMount, "loader", "entries", "bazzite-"+mode+".conf")
		if _, err := os.Stat(entry); err != nil {
			t.Errorf("expected a BLS entry for mode %s: %v", mode, err)
		}
	}
}

func TestUpdateEnvBootcRemovesDroppedModeEntries(t *testing.T) {
	cases := []struct {
		name  string
		envID string
		modes []recipe.BootMode
		// seeded entries that belong to the update's env or a neighbour
		seeded  []string
		removed []string
	}{
		{
			name:    "dropped mode",
			envID:   "gnome",
			modes:   []recipe.BootMode{recipe.ModeLive},
			seeded:  []string{"gnome-live.conf", "gnome-persistent.conf", "gnome-hwe-persistent.conf"},
			removed: []string{"gnome-persistent.conf"},
		},
		{
			// "gnome-live.conf" is gnome's live entry, not env "gnome-live".
			name:    "id that ends in a mode name",
			envID:   "gnome-live",
			modes:   []recipe.BootMode{recipe.ModePersistent},
			seeded:  []string{"gnome-live.conf", "gnome-live-live.conf"},
			removed: []string{"gnome-live-live.conf"},
		},
		{
			name:   "no modes listed",
			envID:  "gnome",
			seeded: []string{"gnome-live.conf", "gnome-persistent.conf"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newMockRunner(t)
			espMount := t.TempDir()
			entries := filepath.Join(espMount, "loader", "entries")
			if err := os.MkdirAll(entries, 0755); err != nil {
				t.Fatalf("setup: %v", err)
			}
			for _, name := range c.seeded {
				if err := os.WriteFile(filepath.Join(entries, name), []byte("old\n"), 0644); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}
			env := baseTestEnv(c.envID)
			env.Modes = c.modes
			r := recipe.MediaRecipe{BootableEnvironments: []recipe.BootableEnvironment{env}}
			track := func(_ string, fn func() error) error { return fn() }

			if err := updateEnvBootc(env, r, t.TempDir(), espMount, track); err != nil {
				t.Fatalf("updateEnvBootc: %v", err)
			}

			// mockRunner does not simulate `sudo rm -f`: assert the commands.
			var got, want []string
			for _, s := range m.callStrings() {
				if strings.HasPrefix(s, "sudo rm -f ") {
					got = append(got, s)
				}
			}
			for _, name := range c.removed {
				want = append(want, "sudo rm -f "+filepath.Join(entries, name))
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("removals = %q, want %q", got, want)
			}
		})
	}
}

func TestUpdateEnvBootcDetectsBackendWhenUnset(t *testing.T) {
	m := newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	env := baseTestEnv("detect-me")
	env.Backend = "" // forces install.DetectBackend
	// skopeo inspect output containing "ostree" selects the ostree backend.
	// Keyed to this exact call only — the default output (used elsewhere,
	// e.g. fetchToStaging's KVER extraction) must stay untouched.
	m.outputMap["skopeo inspect docker://"+env.Image] = []byte(`{"Labels":{"ostree.commit":"deadbeef"}}` + "\n")
	// Force the ostree-deployment "sudo ls -1" lookup to fail so
	// FindOstreeDeployment falls back to a real os.ReadDir — no need to
	// fake ls output formatting, just create the directory it expects.
	envRoot := filepath.Join(storeMount, "tbox-install", env.ID)
	deployDir := filepath.Join(envRoot, "ostree", "boot.1", env.ID, "somehash123")
	m.outputErr["sudo ls -1 "+filepath.Join(envRoot, "ostree", "boot.1", env.ID)] = fmt.Errorf("permission denied")

	// updateEnvBootc clears envRoot before (re)creating it, so the fake
	// deployment tree must be materialized AFTER that point — simulate
	// "bootc install" actually writing a deployment by hooking its podman
	// invocation and creating the directory as a side effect.
	origRun := runner.RunFn
	runner.RunFn = func(stdin io.Reader, name string, args ...string) error {
		if name == "podman" {
			for _, a := range args {
				if a == "bootc" {
					if err := os.MkdirAll(filepath.Join(deployDir, "0"), 0755); err != nil {
						t.Fatalf("materialize fake deployment dir: %v", err)
					}
					break
				}
			}
		}
		return origRun(stdin, name, args...)
	}

	r := recipe.MediaRecipe{BootableEnvironments: []recipe.BootableEnvironment{env}}
	track := func(_ string, fn func() error) error { return fn() }

	if err := updateEnvBootc(env, r, storeMount, espMount, track); err != nil {
		t.Fatalf("updateEnvBootc: %v", err)
	}

	entry := filepath.Join(espMount, "loader", "entries", "detect-me-persistent.conf")
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatalf("expected BLS entry: %v", err)
	}
	if !strings.Contains(string(data), "somehash123") {
		t.Errorf("expected the detected ostree bootcsum in the kernel cmdline, got:\n%s", string(data))
	}
}

func TestUpdateEnvBootcClearEnvDirFailurePropagates(t *testing.T) {
	m := newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	env := baseTestEnv("broken")
	envRoot := filepath.Join(storeMount, "tbox-install", "broken")
	if err := os.MkdirAll(envRoot, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// ClearEnvDir issues "rm -rf" via RunCombined (not Run), so the failure
	// must be seeded on outputErr, not runErr.
	m.outputErr["sudo rm -rf "+envRoot] = fmt.Errorf("device busy")

	track := func(_ string, fn func() error) error { return fn() }
	r := recipe.MediaRecipe{BootableEnvironments: []recipe.BootableEnvironment{env}}
	err := updateEnvBootc(env, r, storeMount, espMount, track)
	if err == nil {
		t.Fatal("expected an error when clearing the env dir fails")
	}
	if !strings.Contains(err.Error(), "clear env dir") {
		t.Errorf("unexpected error: %v", err)
	}
}

// --- runEnvsUpdate ---

func noopTrack(_ string, fn func() error) error { return fn() }

func TestRunEnvsUpdateSequentialStopsOnFirstError(t *testing.T) {
	m := newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	envs := []recipe.BootableEnvironment{baseTestEnv("first"), baseTestEnv("second"), baseTestEnv("third")}
	r := recipe.MediaRecipe{BootableEnvironments: envs}

	secondRoot := filepath.Join(storeMount, "tbox-install", "second")
	m.runErr["sudo mkdir -p "+secondRoot] = fmt.Errorf("no space left on device")

	err := runEnvsUpdate(r, storeMount, espMount, 1, noopTrack)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "update second") {
		t.Errorf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(espMount, "loader", "entries", "first-persistent.conf")); statErr != nil {
		t.Error("expected the first (successful) env's BLS entry to exist")
	}
	if _, statErr := os.Stat(filepath.Join(espMount, "loader", "entries", "third-persistent.conf")); statErr == nil {
		t.Error("sequential mode should stop after the first failure — third should never run")
	}
}

func TestRunEnvsUpdateParallelAggregatesAllFailures(t *testing.T) {
	m := newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	envs := []recipe.BootableEnvironment{baseTestEnv("ok"), baseTestEnv("bad1"), baseTestEnv("bad2")}
	r := recipe.MediaRecipe{BootableEnvironments: envs}

	m.runErr["sudo mkdir -p "+filepath.Join(storeMount, "tbox-install", "bad1")] = fmt.Errorf("boom1")
	m.runErr["sudo mkdir -p "+filepath.Join(storeMount, "tbox-install", "bad2")] = fmt.Errorf("boom2")

	err := runEnvsUpdate(r, storeMount, espMount, 3, noopTrack)
	if err == nil {
		t.Fatal("expected an aggregated error")
	}
	if !strings.Contains(err.Error(), "2 environment(s) failed") {
		t.Errorf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "bad1") || !strings.Contains(err.Error(), "bad2") {
		t.Errorf("expected both failed env IDs in the aggregated error, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(espMount, "loader", "entries", "ok-persistent.conf")); statErr != nil {
		t.Error("expected the successful env's BLS entry to exist even though siblings failed")
	}
}

func TestRunEnvsUpdateParallelAllSucceed(t *testing.T) {
	newMockRunner(t)
	storeMount := t.TempDir()
	espMount := t.TempDir()
	envs := []recipe.BootableEnvironment{baseTestEnv("e1"), baseTestEnv("e2"), baseTestEnv("e3")}
	r := recipe.MediaRecipe{BootableEnvironments: envs}

	if err := runEnvsUpdate(r, storeMount, espMount, 2, noopTrack); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, id := range []string{"e1", "e2", "e3"} {
		entry := filepath.Join(espMount, "loader", "entries", id+"-persistent.conf")
		if _, err := os.Stat(entry); err != nil {
			t.Errorf("expected BLS entry for %s: %v", id, err)
		}
	}
}

// --- runUpdate (full command, end to end) ---

func writeTestRecipe(t *testing.T, r recipe.MediaRecipe) string {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal recipe: %v", err)
	}
	path := filepath.Join(t.TempDir(), "recipe.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("write recipe: %v", err)
	}
	return path
}

func TestRunUpdateEndToEnd(t *testing.T) {
	m := newMockRunner(t)
	outputBase := t.TempDir()

	env := baseTestEnv("aurora")
	r := recipe.MediaRecipe{
		MediaName:            "test-media",
		DefaultBoot:          "aurora",
		BootableEnvironments: []recipe.BootableEnvironment{env},
	}
	recipePath := writeTestRecipe(t, r)

	// Target is a plain file, not /dev/*, so runUpdate exercises
	// resolveDevice's loop-attach path.
	targetImg := filepath.Join(t.TempDir(), "tacklebox.img")
	if err := os.WriteFile(targetImg, []byte("x"), 0644); err != nil {
		t.Fatalf("write target image: %v", err)
	}
	m.outputMap["sudo losetup --find --show --partscan "+targetImg] = []byte("/dev/loop9\n")

	rootCmd.SetArgs([]string{
		"update", recipePath, targetImg,
		"--yes",
		"--output-base", outputBase,
	})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rootCmd.Execute: %v\ncalls: %v", err, m.callStrings())
	}

	if !m.anyCallContains("sudo mount -o nosuid,nodev /dev/loop9p1") {
		t.Error("expected the ESP partition to be mounted nosuid,nodev")
	}
	if !m.anyCallContains("sudo mount -o nosuid,nodev /dev/loop9p2") {
		t.Error("expected the STORE partition to be mounted nosuid,nodev")
	}
	if !m.anyCallContains("sudo umount") {
		t.Error("expected cleanup to unmount what it mounted")
	}
	if !m.anyCallContains("sudo losetup -d /dev/loop9") {
		t.Error("expected the loop device to be detached on cleanup")
	}

	entry := filepath.Join(outputBase, "update-esp", "loader", "entries", "aurora-persistent.conf")
	if _, err := os.Stat(entry); err != nil {
		t.Errorf("expected the env's BLS entry to be written: %v", err)
	}
}

func TestRunUpdateRejectsEmptyRecipe(t *testing.T) {
	newMockRunner(t)
	outputBase := t.TempDir()
	recipePath := writeTestRecipe(t, recipe.MediaRecipe{MediaName: "empty"})
	target := filepath.Join(t.TempDir(), "target.img")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("write target: %v", err)
	}

	rootCmd.SetArgs([]string{"update", recipePath, target, "--yes", "--output-base", outputBase})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected an error for a recipe with no bootable_environments")
	}
	if !strings.Contains(err.Error(), "no bootable_environments") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunUpdateRejectsMissingTarget(t *testing.T) {
	newMockRunner(t)
	outputBase := t.TempDir()
	env := baseTestEnv("x")
	recipePath := writeTestRecipe(t, recipe.MediaRecipe{BootableEnvironments: []recipe.BootableEnvironment{env}})

	rootCmd.SetArgs([]string{"update", recipePath, "/nonexistent/tacklebox.img", "--yes", "--output-base", outputBase})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected an error for a nonexistent target file")
	}
}

func TestCheckBlockTarget(t *testing.T) {
	orig := inspectBlockDevice
	t.Cleanup(func() { inspectBlockDevice = orig })
	cases := []struct {
		name       string
		info       blockdev.DeviceInfo
		err        error
		allowFixed bool
		want       string
	}{
		{"removable ok", blockdev.DeviceInfo{Removable: true}, nil, false, ""},
		{"fixed refused", blockdev.DeviceInfo{}, nil, false, "not a removable"},
		{"fixed allowed", blockdev.DeviceInfo{}, nil, true, ""},
		{"root mounted", blockdev.DeviceInfo{Removable: true, Mounted: []string{"/", "/boot/efi"}}, nil, true, "in use"},
		{"automount ok", blockdev.DeviceInfo{Removable: true, Mounted: []string{"/run/media/u/USB", "/media/u/X"}}, nil, false, ""},
		{"lookalike root", blockdev.DeviceInfo{Removable: true, Mounted: []string{"/run/mediax"}}, nil, false, "in use"},
		{"inspect error", blockdev.DeviceInfo{}, errors.New("boom"), true, "cannot inspect"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inspectBlockDevice = func(string) (blockdev.DeviceInfo, error) { return tc.info, tc.err }
			err := checkBlockTarget("/dev/sdb", tc.allowFixed)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func withNonTTYStdin(t *testing.T) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	_ = w.Close()
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
}

func TestBuildAndUpdateBlockDeviceCheck(t *testing.T) {
	origInspect := inspectBlockDevice
	t.Cleanup(func() { inspectBlockDevice = origInspect })

	recipePath := writeTestRecipe(t, recipe.MediaRecipe{
		MediaName:            "test-media",
		Size:                 "10G",
		DefaultBoot:          "aurora",
		BootableEnvironments: []recipe.BootableEnvironment{baseTestEnv("aurora")},
	})

	commands := []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "build", cmd: buildCmd},
		{name: "update", cmd: updateCmd},
	}

	execSubcmd := func(t *testing.T, sub string, cmd *cobra.Command, extraArgs ...string) error {
		t.Helper()
		resetFlags := func() {
			for _, f := range []string{"yes", "allow-fixed-disk"} {
				if err := cmd.Flags().Set(f, "false"); err != nil {
					t.Fatalf("reset flag %s on %s: %v", f, sub, err)
				}
			}
		}
		resetFlags()
		t.Cleanup(func() {
			rootCmd.SetArgs(nil)
			resetFlags()
		})
		args := append([]string{sub, recipePath, "/dev/sdb", "--output-base", t.TempDir()}, extraArgs...)
		rootCmd.SetArgs(args)
		return rootCmd.Execute()
	}

	for _, c := range commands {
		t.Run(c.name, func(t *testing.T) {
			if f := c.cmd.Flags().Lookup("allow-fixed-disk"); f == nil {
				t.Fatalf("--allow-fixed-disk flag is not registered on %s", c.name)
			}

			t.Run("refuses non-removable even with --yes", func(t *testing.T) {
				m := newMockRunner(t)
				inspected := false
				inspectBlockDevice = func(dev string) (blockdev.DeviceInfo, error) {
					inspected = true
					if dev != "/dev/sdb" {
						t.Errorf("inspected %q, want /dev/sdb", dev)
					}
					return blockdev.DeviceInfo{Removable: false}, nil
				}
				err := execSubcmd(t, c.name, c.cmd, "--yes")
				if err == nil || !strings.Contains(err.Error(), "not a removable") {
					t.Fatalf("got %v, want error containing %q", err, "not a removable")
				}
				if !inspected {
					t.Fatal("expected inspectBlockDevice to be called")
				}
				if len(m.calls) != 0 {
					t.Fatalf("expected no runner calls on refusal, got %v", m.callStrings())
				}
			})

			t.Run("refuses non-automounted mount even with --yes", func(t *testing.T) {
				m := newMockRunner(t)
				inspected := false
				inspectBlockDevice = func(dev string) (blockdev.DeviceInfo, error) {
					inspected = true
					if dev != "/dev/sdb" {
						t.Errorf("inspected %q, want /dev/sdb", dev)
					}
					return blockdev.DeviceInfo{Removable: true, Mounted: []string{"/"}}, nil
				}
				err := execSubcmd(t, c.name, c.cmd, "--yes")
				if err == nil || !strings.Contains(err.Error(), "in use") {
					t.Fatalf("got %v, want error containing %q", err, "in use")
				}
				if !inspected {
					t.Fatal("expected inspectBlockDevice to be called")
				}
				if len(m.calls) != 0 {
					t.Fatalf("expected no runner calls on refusal, got %v", m.callStrings())
				}
			})

			t.Run("refuses before confirmDestructive without --yes", func(t *testing.T) {
				for _, tc := range []struct {
					name string
					info blockdev.DeviceInfo
					want string
				}{
					{"non-removable", blockdev.DeviceInfo{Removable: false}, "not a removable"},
					{"mounted at root", blockdev.DeviceInfo{Removable: true, Mounted: []string{"/"}}, "in use"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						withNonTTYStdin(t)
						m := newMockRunner(t)
						inspectBlockDevice = func(string) (blockdev.DeviceInfo, error) { return tc.info, nil }
						err := execSubcmd(t, c.name, c.cmd)
						if err == nil || !strings.Contains(err.Error(), tc.want) {
							t.Fatalf("got %v, want error containing %q", err, tc.want)
						}
						if strings.Contains(err.Error(), "stdin is not a terminal") {
							t.Fatalf("confirmDestructive ran before checkBlockTarget: %v", err)
						}
						if len(m.calls) != 0 {
							t.Fatalf("expected no runner calls (including lsblk) before refusal, got %v", m.callStrings())
						}
					})
				}
			})

			t.Run("--allow-fixed-disk allows non-removable past checkBlockTarget", func(t *testing.T) {
				for _, tc := range []struct {
					name    string
					mounted []string
				}{
					{"unmounted", nil},
					{"automounted", []string{"/run/media/u/USB"}},
				} {
					t.Run(tc.name+"/reaches confirmDestructive without --yes", func(t *testing.T) {
						withNonTTYStdin(t)
						newMockRunner(t)
						inspectBlockDevice = func(string) (blockdev.DeviceInfo, error) {
							return blockdev.DeviceInfo{Removable: false, Mounted: tc.mounted}, nil
						}
						err := execSubcmd(t, c.name, c.cmd, "--allow-fixed-disk")
						if err == nil || !strings.Contains(err.Error(), "stdin is not a terminal") {
							t.Fatalf("got %v, want confirmDestructive refusal (stdin is not a terminal)", err)
						}
					})

					t.Run(tc.name+"/proceeds past confirmDestructive with --yes", func(t *testing.T) {
						m := newMockRunner(t)
						inspectBlockDevice = func(string) (blockdev.DeviceInfo, error) {
							return blockdev.DeviceInfo{Removable: false, Mounted: tc.mounted}, nil
						}
						if c.name == "build" {
							m.outputErr["sgdisk --zap-all /dev/sdb"] = errors.New("stop-after-check")
							err := execSubcmd(t, c.name, c.cmd, "--allow-fixed-disk", "--yes")
							if err == nil || !strings.Contains(err.Error(), "stop-after-check") {
								t.Fatalf("got %v, want build to reach sgdisk after passing device check", err)
							}
							if !m.anyCallContains("sgdisk --zap-all /dev/sdb") {
								t.Fatalf("expected sgdisk --zap-all /dev/sdb, calls: %v", m.callStrings())
							}
						} else {
							if err := execSubcmd(t, c.name, c.cmd, "--allow-fixed-disk", "--yes"); err != nil {
								t.Fatalf("unexpected error: %v\ncalls: %v", err, m.callStrings())
							}
							if !m.anyCallContains("sudo mount -o nosuid,nodev /dev/sdb1") {
								t.Fatalf("expected ESP mount on /dev/sdb1, calls: %v", m.callStrings())
							}
						}
					})
				}
			})
		})
	}
}
