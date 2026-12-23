package tacklebox

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nonDracutInitrd is a fake initrd root without /lib/dracut-lib.sh, as in
// GNOME-OS-family, mkosi and systemd-only initrds. The scripts run from the
// embedded FS with their absolute paths moved below root.
type nonDracutInitrd struct {
	t    *testing.T
	root string
}

func newNonDracutInitrd(t *testing.T, cmdline string) *nonDracutInitrd {
	t.Helper()
	i := &nonDracutInitrd{t: t, root: t.TempDir()}
	i.write("proc/cmdline", cmdline+"\n", 0o644)
	i.write("proc/mounts", "", 0o644)
	i.write("run/keep", "", 0o644)
	i.write("bin/mount", "#!/bin/sh\necho \"$*\" >> '"+i.root+"/mounts.log'\n", 0o755)
	for _, tool := range []string{"modprobe", "insmod", "udevadm", "findmnt"} {
		i.write("bin/"+tool, "#!/bin/sh\nexit 0\n", 0o755)
	}
	return i
}

func (i *nonDracutInitrd) write(name, body string, mode os.FileMode) {
	i.t.Helper()
	p := filepath.Join(i.root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		i.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		i.t.Fatal(err)
	}
}

func (i *nonDracutInitrd) read(name string) string {
	i.t.Helper()
	b, err := os.ReadFile(filepath.Join(i.root, name))
	if err != nil {
		i.t.Fatal(err)
	}
	return string(b)
}

func (i *nonDracutInitrd) run(shell, script string, args ...string) (string, error) {
	i.t.Helper()
	src, err := fs.ReadFile(DracutModules, script)
	if err != nil {
		i.t.Fatal(err)
	}
	var moved []string
	for _, p := range []string{
		"/lib/dracut-lib.sh", "/proc/cmdline", "/proc/mounts", "/run/",
		"/dev/disk/", "/etc/tacklebox/", "/sysroot",
	} {
		// The generated unit must keep the real mount point.
		if p == "/sysroot" && strings.HasSuffix(script, "generator.sh") {
			continue
		}
		moved = append(moved, p, i.root+p)
	}
	name := filepath.Base(script)
	i.write(name, strings.NewReplacer(moved...).Replace(string(src)), 0o755)

	cmd := exec.Command(shell, append([]string{filepath.Join(i.root, name)}, args...)...)
	cmd.Env = []string{"PATH=" + filepath.Join(i.root, "bin") + ":" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (i *nonDracutInitrd) wantContains(name string, wants ...string) {
	i.t.Helper()
	got := i.read(name)
	for _, want := range wants {
		if !strings.Contains(got, want) {
			i.t.Errorf("%s: missing %q in:\n%s", name, want, got)
		}
	}
}

const (
	liveGenerator = "src/dracut/90tbox-live/tbox-live-generator.sh"
	liveRoot      = "src/dracut/90tbox-live/tbox-live-root.sh"
	rootMount     = "src/dracut/95tbox-root/tbox-root-mount.sh"
)

func (i *nonDracutInitrd) generate() {
	i.t.Helper()
	dir := func(d string) string { return filepath.Join(i.root, d) }
	if out, err := i.run("sh", liveGenerator, dir("normal"), dir("early"), dir("late")); err != nil {
		i.t.Fatalf("generator: %v\n%s", err, out)
	}
}

// Without the units, systemd-fstab-generator makes a sysroot.mount from
// root=tbox:… and the boot stops there (tacklebox#607).
func TestLiveGeneratorWithoutDracutLib(t *testing.T) {
	i := newNonDracutInitrd(t, "BOOT_IMAGE=/vmlinuz quiet root=tbox:CDLABEL=TBX_ISO rw")
	i.generate()
	i.wantContains("early/sysroot.mount",
		"Where=/sysroot\n", "Type=overlay\n", "Requires=tbox-live-prepare.service\n",
		"Options=lowerdir="+i.root+"/run/rootfsbase,")
	i.wantContains("early/tbox-live-prepare.service", "tbox-live-root --wait\n")
	if got, want := i.read("run/tbox-live-root.dev"), i.root+"/dev/disk/by-label/TBX_ISO"; got != want {
		t.Errorf("live device = %q, want %q", got, want)
	}
}

func TestLiveGeneratorWithoutDracutLibDelta(t *testing.T) {
	i := newNonDracutInitrd(t, "root=tbox:CDLABEL=TBX_ISO tacklebox.live.delta=env.delta.sfs")
	i.generate()
	i.wantContains("early/sysroot.mount",
		"lowerdir="+i.root+"/run/tbox-delta:"+i.root+"/run/rootfsbase,")
}

func TestLiveGeneratorWithoutDracutLibIgnoresOtherRoots(t *testing.T) {
	i := newNonDracutInitrd(t, "root=LABEL=TBOX_STORE rw")
	i.generate()
	if _, err := os.Stat(filepath.Join(i.root, "early")); !os.IsNotExist(err) {
		t.Errorf("generator claimed a root that is not tbox: (stat err %v)", err)
	}
}

func TestLiveRootWithoutDracutLib(t *testing.T) {
	i := newNonDracutInitrd(t, "quiet root=tbox:CDLABEL=TBX_ISO"+
		" tacklebox.live.squashimg=env.sfs tacklebox.live.overlay.size=1234")
	i.write("dev/disk/by-label/TBX_ISO", "", 0o644)
	i.generate()

	// The fallback die: the medium does not hold the image yet.
	out, err := i.run("sh", liveRoot, "--wait")
	if err == nil || !strings.Contains(out, "Tacklebox: FATAL:") || !strings.Contains(out, "/LiveOS/env.sfs not found") {
		t.Fatalf("missing image: err %v, output:\n%s", err, out)
	}

	i.write("run/initramfs/live/LiveOS/env.sfs", "", 0o644)
	if out, err := i.run("sh", liveRoot, "--wait"); err != nil {
		t.Fatalf("tbox-live-root: %v\n%s", err, out)
	}
	i.wantContains("mounts.log",
		"-o ro "+i.root+"/dev/disk/by-label/TBX_ISO "+i.root+"/run/initramfs/live\n",
		"-o ro,loop "+i.root+"/run/initramfs/live/LiveOS/env.sfs "+i.root+"/run/rootfsbase\n",
		"size=1234m")
	i.read("run/tacklebox-live-done")
}

func TestRootMountWithoutDracutLib(t *testing.T) {
	i := newNonDracutInitrd(t, "quiet root=LABEL=TBOX_STORE tacklebox.root=envs/bluefin")
	i.write("sysroot/envs/bluefin/keep", "", 0o644)
	out, err := i.run("bash", rootMount)
	if err != nil {
		t.Fatalf("tbox-root-mount: %v\n%s", err, out)
	}
	if strings.Contains(out, "dracut-lib.sh") {
		t.Errorf("sourced a missing dracut-lib.sh:\n%s", out)
	}
	if got, want := i.read("mounts.log"), "--bind "+i.root+"/sysroot/envs/bluefin "+i.root+"/sysroot\n"; got != want {
		t.Errorf("mounts = %q, want %q", got, want)
	}
}
