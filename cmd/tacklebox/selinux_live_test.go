package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/recipe"
	"github.com/tuna-os/tacklebox/internal/runner"
	"github.com/tuna-os/tacklebox/internal/target"
)

// pinLabelledSquashfs makes the build see squashfs-tools 4.6 and a mocked
// unshare that fills the pseudo file, as selinux-pseudo does for an image
// with an SELinux policy.
func pinLabelledSquashfs(t *testing.T, label bool) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = -version ] && echo 'mksquashfs version 4.6.1 (2023/03/25)'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "mksquashfs"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	prev := runner.RunFn
	t.Cleanup(func() { runner.RunFn = prev })
	re := regexp.MustCompile(`/[^'"\s]*selinux\.pf`)
	runner.RunFn = func(in io.Reader, name string, args ...string) error {
		for _, a := range args {
			if mm := re.FindString(a); label && mm != "" && strings.Contains(a, "selinux-pseudo") {
				if err := os.WriteFile(strings.Trim(mm, `'"`), []byte("\"/\" x security.selinux=0t\\000\n"), 0o600); err != nil {
					return err
				}
			}
		}
		return prev(in, name, args...)
	}
}

func liveOptions(t *testing.T, label bool) string {
	m := newMockRunner(t)
	withLiveTestEnv(t, m)
	pinLabelledSquashfs(t, label)
	env := baseTestEnv("lab")
	seedImage(t, m, &env, extractSeed{arch: "x86_64"})
	storeMount, espMount := t.TempDir(), t.TempDir()
	tgt := &fakeIsoTarget{fakeTarget: fakeTarget{mode: target.InstallModeLive}, label: "TBX"}
	if err := installEnvLive(env, liveRecipe(env), tgt, storeMount, espMount, noopTrack, nil); err != nil {
		t.Fatalf("installEnvLive: %v", err)
	}
	return optionsOf(t, readEntry(t, espMount, "lab"))
}

func TestInstallEnvLiveLabelledRootBootsEnforcing(t *testing.T) {
	if opts := liveOptions(t, true); strings.Contains(opts, "enforcing=0") {
		t.Errorf("labelled squashfs must not boot enforcing=0: %s", opts)
	}
}

func TestX13sKernelArgsSelinux(t *testing.T) {
	r := x13sTestRecipe()
	boot := install.BootFiles{}
	has := func(args []string) bool { return slices.Contains(args, "enforcing=0") }
	if has(x13sKernelArgs("e", "L", true, boot, r)) {
		t.Error("labelled x13s root must not boot enforcing=0")
	}
	if !has(x13sKernelArgs("e", "L", false, boot, r)) {
		t.Error("unlabelled x13s root must keep enforcing=0")
	}
}

func TestInstallEnvLiveUnlabelledRootKeepsEnforcing0(t *testing.T) {
	if opts := liveOptions(t, false); !strings.Contains(opts, "enforcing=0") {
		t.Errorf("unlabelled squashfs must keep enforcing=0: %s", opts)
	}
}

func TestSelinuxPseudoCommand(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": "/.*\tsystem_u:object_r:default_t:s0\n/\t-d\tsystem_u:object_r:root_t:s0\n",
		"skipme/a": "x",
	}
	for n, b := range files {
		p := filepath.Join(root, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "pf")
	if err := os.WriteFile(out, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := selinuxPseudoCmd.Flags().Set("exclude", "skipme"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = selinuxPseudoCmd.Flags().Set("exclude", "") })
	if err := selinuxPseudoCmd.RunE(selinuxPseudoCmd, []string{root, out}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if !strings.Contains(string(got), `"/" x security.selinux=0tsystem_u:object_r:root_t:s0\000`) || strings.Contains(string(got), "skipme") {
		t.Errorf("pseudo file:\n%s", got)
	}

	// No policy: the file stays empty.
	empty := t.TempDir()
	if err := os.WriteFile(out, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := selinuxPseudoCmd.RunE(selinuxPseudoCmd, []string{empty, out}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); len(got) != 0 {
		t.Errorf("expected empty, got %q", got)
	}
}

func combinedOptions(t *testing.T, label bool) string {
	m := newMockRunner(t)
	withLiveTestEnv(t, m)
	pinLabelledSquashfs(t, label)
	a, b := baseTestEnv("alpha"), baseTestEnv("beta")
	seedImage(t, m, &a, extractSeed{arch: "x86_64"})
	seedImage(t, m, &b, extractSeed{arch: "x86_64"})
	r := liveRecipe(a, b)
	r.SharedStore = recipe.SharedStore{Dedup: true, DedupLayout: "combined", Compression: "zstd"}
	storeMount, espMount := t.TempDir(), t.TempDir()
	tgt := &fakeIsoTarget{fakeTarget: fakeTarget{mode: target.InstallModeLive}, label: "TBX"}
	if err := installEnvsLiveCombined(r, tgt, storeMount, espMount, noopTrack, nil); err != nil {
		t.Fatalf("installEnvsLiveCombined: %v", err)
	}
	return optionsOf(t, readEntry(t, espMount, "alpha")) + "\n" + optionsOf(t, readEntry(t, espMount, "beta"))
}

func TestCombinedLabelledRootBootsEnforcing(t *testing.T) {
	if opts := combinedOptions(t, true); strings.Contains(opts, "enforcing=0") {
		t.Errorf("labelled combined squashfs must not boot enforcing=0: %s", opts)
	}
}

func TestCombinedUnlabelledRootKeepsEnforcing0(t *testing.T) {
	if opts := combinedOptions(t, false); strings.Count(opts, "enforcing=0") != 2 {
		t.Errorf("unlabelled combined squashfs must keep enforcing=0: %s", opts)
	}
}

// The combined script passes a not-yet-existing "$PF".env as OUT_FILE; the
// command must create it (regression: it used to fail with ENOENT, silently
// forcing every combined ISO back to unlabelled enforcing=0).
func TestSelinuxPseudoCommandCreatesOutputWithPrefix(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": "/.*\tsystem_u:object_r:default_t:s0\n/\t-d\tsystem_u:object_r:root_t:s0\n",
	}
	for n, b := range files {
		p := filepath.Join(root, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "pf.env") // deliberately not created
	if err := selinuxPseudoCmd.Flags().Set("prefix", "envA"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = selinuxPseudoCmd.Flags().Set("prefix", "") })
	if err := selinuxPseudoCmd.RunE(selinuxPseudoCmd, []string{root, out}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, `"/envA" x security.selinux=0tsystem_u:object_r:root_t:s0\000`) || !strings.Contains(s, `"/envA/etc/selinux/config" x`) {
		t.Errorf("pseudo file:\n%s", s)
	}
}

func deltaOptions(t *testing.T, label bool) (base, delta string) {
	m := newMockRunner(t)
	withLiveTestEnv(t, m)
	pinLabelledSquashfs(t, label)
	a, b := baseTestEnv("alpha"), baseTestEnv("beta")
	seedImage(t, m, &a, extractSeed{arch: "x86_64"})
	seedImage(t, m, &b, extractSeed{arch: "x86_64"})
	r := liveRecipe(a, b)
	r.SharedStore = recipe.SharedStore{Dedup: true, DedupLayout: "delta", DeltaBase: "alpha"}
	storeMount, espMount := t.TempDir(), t.TempDir()
	tgt := &fakeIsoTarget{fakeTarget: fakeTarget{mode: target.InstallModeLive}, label: "TBX"}
	if err := installEnvsLiveDelta(r, tgt, storeMount, espMount, noopTrack, nil); err != nil {
		t.Fatalf("installEnvsLiveDelta: %v", err)
	}
	return optionsOf(t, readEntry(t, espMount, "alpha")), optionsOf(t, readEntry(t, espMount, "beta"))
}

func TestDeltaLabelledRootBootsEnforcing(t *testing.T) {
	base, delta := deltaOptions(t, true)
	if strings.Contains(base, "enforcing=0") || strings.Contains(delta, "enforcing=0") {
		t.Errorf("labelled delta store must not boot enforcing=0: base=%s delta=%s", base, delta)
	}
}

func TestDeltaUnlabelledRootKeepsEnforcing0(t *testing.T) {
	base, delta := deltaOptions(t, false)
	if !strings.Contains(base, "enforcing=0") || !strings.Contains(delta, "enforcing=0") {
		t.Errorf("unlabelled delta store must keep enforcing=0: base=%s delta=%s", base, delta)
	}
}
