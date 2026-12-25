package install

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/runner"
)

// runSquashScripts runs one labelled squash build in quiet mode and returns
// what reached stdout. The squash script runs for real under sh, against fake
// podman, mount, mksquashfs and tacklebox binaries; walk is the fake
// selinux-pseudo body.
func runSquashScripts(t *testing.T, walk string, build func(out string) error) string {
	t.Helper()
	bin, mnt := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{
		"podman":     `[ "$2" != mount ] || echo '` + mnt + `'`,
		"mount":      "exit 0",
		"umount":     "exit 0",
		"mksquashfs": "exit 0",
		"tbox":       `[ "$1" = selinux-pseudo ] || exit 0` + "\n" + walk,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TACKLEBOX_CONTEXT", "root")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	origRun, origOutput, origVerbose := runner.RunFn, runner.OutputFn, runner.Verbose
	origVersion, origRoot, origStdout := mksquashfsVersion, stagingRoot, os.Stdout
	t.Cleanup(func() {
		runner.RunFn, runner.OutputFn, runner.Verbose = origRun, origOutput, origVerbose
		mksquashfsVersion, stagingRoot, os.Stdout = origVersion, origRoot, origStdout
	})
	runner.Verbose = false
	runner.RunFn = func(in io.Reader, name string, args ...string) error {
		if name != "sh" {
			return nil // sudo file moves
		}
		// The labelling step re-execs this binary; point it at the fake.
		return runner.DefaultRun(in, name, "-c", strings.ReplaceAll(args[1], exe, filepath.Join(bin, "tbox")))
	}
	runner.OutputFn = func(string, ...string) ([]byte, error) { return nil, os.ErrNotExist } // no cache
	mksquashfsVersion = func(string) string { return "mksquashfs version 4.6.1 (2023/03/25)" }
	SetStagingRoot(t.TempDir())

	log, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	os.Stdout = log
	buildErr := build(filepath.Join(t.TempDir(), "out.sfs"))
	os.Stdout = origStdout
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	got, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestLabellingOutputReachesQuietBuildLog(t *testing.T) {
	envs := []LiveEnv{{ID: "a", Image: "img-a"}}
	builds := map[string]func(t *testing.T, out string) error{
		"per-env": func(_ *testing.T, out string) error {
			_, err := InstallLiveLabelled("img", out, "")
			return err
		},
		"vfs-store": func(t *testing.T, out string) error {
			store := t.TempDir()
			if err := os.WriteFile(filepath.Join(store, "layer"), nil, 0o600); err != nil {
				return err
			}
			prev := vfsStorePath
			t.Cleanup(func() { vfsStorePath = prev })
			SetVFSStorePath(store)
			_, err := InstallLiveLabelled("img", out, "")
			return err
		},
		"combined": func(_ *testing.T, out string) error {
			_, err := InstallLiveCombinedLabelled(envs, out, "")
			return err
		},
		"delta": func(_ *testing.T, out string) error {
			_, err := installDelta("base", envs[0], out, "", true)
			return err
		},
	}
	cases := map[string]struct {
		walk string
		want []string
	}{
		"walk fails":   {"echo boom >&2; exit 1", []string{"::warning title=selinux-pseudo failed::", "boom"}},
		"no labels":    {"exit 0", []string{"no SELinux"}},
		"labels added": {`echo line > "$3"`, []string{"pseudo file: 1 lines", "::notice title=SELinux labels embedded::"}},
	}
	for layout, build := range builds {
		for name, tc := range cases {
			t.Run(layout+"/"+name, func(t *testing.T) {
				got := runSquashScripts(t, tc.walk, func(out string) error { return build(t, out) })
				for _, want := range tc.want {
					if !strings.Contains(got, want) {
						t.Errorf("quiet build log missing %q:\n%s", want, got)
					}
				}
			})
		}
	}
}
