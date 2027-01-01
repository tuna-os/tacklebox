package install

import (
	"path/filepath"
	"strings"
	"testing"
)

// A bootc image hardlinks /usr files to /sysroot/ostree/repo objects, and the
// two paths get different labels. One inode holds one label, so a labelled
// squash that keeps hardlinks leaves systemd as default_t and PID 1 freezes
// (tuna-os/tacklebox#658). Every labelled squash must split the links.
func TestLabelledSquashScriptsSplitHardlinks(t *testing.T) {
	origRoot := stagingRoot
	t.Cleanup(func() { SetStagingRoot(origRoot) })
	SetStagingRoot(t.TempDir())
	m := newMockRunner(t)
	image := "ghcr.io/test/hardlinks:latest"
	mockPodmanInspect(m, image, "sha256:hardlinks-id")
	orig := mksquashfsVersion
	t.Cleanup(func() { mksquashfsVersion = orig })
	mksquashfsVersion = func(string) string { return "mksquashfs version 4.6.1 (2023/03/25)" }
	if _, err := InstallLiveLabelled(image, filepath.Join(t.TempDir(), "out.sfs"), ""); err != nil {
		t.Fatal(err)
	}

	scripts := map[string]string{
		"per-env":   strings.Join(m.callStrings(), "\n"),
		"vfs store": vfsStoreScript(image, "/store", "mksquashfs", "/tmp/o.sfs", "", "1M", "/bin/tacklebox", "/tmp/selinux.pf"),
		"combined":  combinedSquashScript([]LiveEnv{{ID: "a", Image: image}}, "mksquashfs", "/tmp/o.sfs", "", "1M", "/bin/tacklebox", "/tmp/selinux.pf"),
		"delta":     deltaSquashScript(image, image, "/bin/tacklebox", "/stage", "/tmp/o.sfs", "/tmp/selinux.pf", "mksquashfs", "", "", "1M"),
	}
	for name, script := range scripts {
		if !strings.Contains(script, `squash -no-hardlinks -pf "$PF"`) {
			t.Errorf("%s: labelled squash keeps hardlinks:\n%s", name, script)
		}
	}
}
