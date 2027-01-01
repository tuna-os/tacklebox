package cirecipes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeStuckGuest writes $FAKE_SERIAL to the -serial file and exits, like a
// daemonized guest that never reaches login.
const fakeStuckGuest = `#!/bin/bash
while [ $# -gt 0 ]; do
	case "$1" in -serial) cp "$FAKE_SERIAL" "${2#file:}"; shift ;; esac
	shift
done
`

// A failed boot gate must say where the guest stopped. The serial log artifact
// and the job log both need a login to read; the annotation does not.
func TestLiveBootFailureReportsSerialTail(t *testing.T) {
	for _, tc := range []struct{ name, last, timeout, reason string }{
		{"timeout", "A start job is running for 100% of something", "0", "timeout after 0s"},
		{"panic", "Kernel panic - not syncing", "30", "kernel panic"},
		{"emergency", "You are in emergency mode", "30", "emergency mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string, mode os.FileMode) string {
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(body), mode); err != nil {
					t.Fatal(err)
				}
				return p
			}
			write("qemu-system-x86_64", fakeStuckGuest, 0o755)
			fw := write("ovmf.fd", "", 0o644)
			serial := write("serial", "early line\n::stop-commands::x\n\x1b[0;32m"+tc.last+"\x1b[0m\r\n", 0o644)

			cmd := exec.Command("bash", filepath.Join(repoRoot(t), "scripts/test-live-boot.sh"), "fake.iso", tc.timeout)
			cmd.Env = append(os.Environ(),
				"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_SERIAL="+serial,
				"QEMU_LIVE_LOG="+filepath.Join(dir, "live.log"),
				"TBOX_OVMF_CODE="+fw, "TBOX_OVMF_VARS="+fw)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("boot gate passed:\n%s", out)
			}

			var annotation string
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "::error title=serial log tail::") {
					annotation = line
				} else if strings.HasPrefix(line, "::stop-commands::") {
					t.Errorf("guest output reached the runner as a workflow command: %q", line)
				}
			}
			want := strings.ReplaceAll(tc.last, "%", "%25")
			if !strings.Contains(annotation, "early line%0A") || !strings.Contains(annotation, want) {
				t.Errorf("annotation %q lacks the serial tail ending %q:\n%s", annotation, want, out)
			}
			if strings.ContainsAny(annotation, "\x1b\r") {
				t.Errorf("annotation keeps terminal control bytes: %q", annotation)
			}
			if !strings.Contains(string(out), tc.reason) {
				t.Errorf("output lacks %q:\n%s", tc.reason, out)
			}
		})
	}
}
