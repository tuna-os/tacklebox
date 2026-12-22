package install

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/runner"
)

var errUncached = errors.New("no such image")

func writeScript(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCustomizeCacheKeyStable(t *testing.T) {
	dir := t.TempDir()
	s := writeScript(t, dir, "a.sh", "echo hi\n")

	k1, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	k2, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	if k1 != k2 {
		t.Fatalf("same inputs produced different keys: %s vs %s", k1, k2)
	}
	if len(k1) != 16 {
		t.Fatalf("key length = %d, want 16", len(k1))
	}
}

func TestCustomizeCacheKeyVariesByContentAndImage(t *testing.T) {
	dir := t.TempDir()
	s := writeScript(t, dir, "a.sh", "echo hi\n")

	base, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}

	otherImage, err := customizeCacheKey("sha256:def", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	if otherImage == base {
		t.Fatal("different image IDs produced the same key")
	}

	writeScript(t, dir, "a.sh", "echo changed\n")
	changed, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	if changed == base {
		t.Fatal("changed script content produced the same key")
	}
}

func TestCustomizeCacheKeyVariesByScriptOrder(t *testing.T) {
	dir := t.TempDir()
	a := writeScript(t, dir, "a.sh", "echo a\n")
	b := writeScript(t, dir, "b.sh", "echo b\n")

	ab, err := customizeCacheKey("sha256:abc", []string{a, b})
	if err != nil {
		t.Fatal(err)
	}
	ba, err := customizeCacheKey("sha256:abc", []string{b, a})
	if err != nil {
		t.Fatal(err)
	}
	if ab == ba {
		t.Fatal("script order should change the key (scripts run in order)")
	}
}

func TestCustomizeCacheKeyMissingScript(t *testing.T) {
	if _, err := customizeCacheKey("sha256:abc", []string{"/nonexistent/x.sh"}); err == nil {
		t.Fatal("expected error for missing script")
	}
}

func TestCustomizeLiveNoScriptsPassthrough(t *testing.T) {
	ref, err := CustomizeLive("ghcr.io/example/image:latest", nil)
	if err != nil {
		t.Fatal(err)
	}
	if ref != "ghcr.io/example/image:latest" {
		t.Fatalf("no-scripts case must return the original ref, got %s", ref)
	}
}

func TestCustomizeTimeoutSeconds(t *testing.T) {
	t.Setenv("TBOX_CUSTOMIZE_TIMEOUT", "")
	if got := customizeTimeoutSeconds(); got != 0 {
		t.Fatalf("default = %d, want 0 (disabled; tunaOS#1893)", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_TIMEOUT", "300")
	if got := customizeTimeoutSeconds(); got != 300 {
		t.Fatalf("override = %d, want 300", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_TIMEOUT", "0")
	if got := customizeTimeoutSeconds(); got != 0 {
		t.Fatalf("0 must disable, got %d", got)
	}
	// Junk keeps the disabled default rather than silently enabling a cap.
	t.Setenv("TBOX_CUSTOMIZE_TIMEOUT", "soon")
	if got := customizeTimeoutSeconds(); got != 0 {
		t.Fatalf("junk = %d, want the 0 default", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_TIMEOUT", "-5")
	if got := customizeTimeoutSeconds(); got != 0 {
		t.Fatalf("negative = %d, want the 0 default", got)
	}
}

func TestCustomizeExtraCaps(t *testing.T) {
	t.Setenv("TBOX_CUSTOMIZE_CAPS", "")
	if got := customizeExtraCaps(); len(got) != 0 {
		t.Fatalf("unset = %v, want no extras", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_CAPS", "net_admin")
	if got := customizeExtraCaps(); len(got) != 1 || got[0] != "net_admin" {
		t.Fatalf("single = %v, want [net_admin]", got)
	}
	// Spacing and empty segments are caller sloppiness, not extra caps.
	t.Setenv("TBOX_CUSTOMIZE_CAPS", " net_admin ,,sys_time ")
	if got := customizeExtraCaps(); len(got) != 2 || got[0] != "net_admin" || got[1] != "sys_time" {
		t.Fatalf("list = %v, want [net_admin sys_time]", got)
	}
}

func TestCustomizeExtraCapsReachPodmanRun(t *testing.T) {
	dir := t.TempDir()
	s := writeScript(t, dir, "customize-live.sh", "echo hi\n")
	t.Setenv("TBOX_CUSTOMIZE_CAPS", "net_admin")
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "0")

	origOut, origRun, origStreamed := runner.OutputFn, runner.RunFn, runner.RunStreamedFn
	t.Cleanup(func() {
		runner.OutputFn, runner.RunFn, runner.RunStreamedFn = origOut, origRun, origStreamed
	})

	runner.OutputFn = func(name string, args ...string) ([]byte, error) {
		return []byte("sha256:testimageid\n"), nil
	}
	runner.RunFn = func(stdin io.Reader, name string, args ...string) error {
		if len(args) > 0 && args[0] == "image" { // `image exists` → cache miss
			return errUncached
		}
		return nil
	}
	var streamed [][]string
	runner.RunStreamedFn = func(stdin io.Reader, name string, args ...string) error {
		streamed = append(streamed, append([]string{name}, args...))
		return nil
	}

	if _, err := CustomizeLive("ghcr.io/example/image:latest", []string{s}); err != nil {
		t.Fatal(err)
	}
	if len(streamed) < 1 {
		t.Fatalf("expected a streamed customize run, got %d calls", len(streamed))
	}
	joined := strings.Join(streamed[0], " ")
	if !strings.Contains(joined, "--cap-add sys_admin") {
		t.Fatalf("fixed cap set must stay first; args: %s", joined)
	}
	idx := strings.Index(joined, "--cap-add sys_admin")
	rest := joined[idx+len("--cap-add sys_admin"):]
	if !strings.Contains(rest, "--cap-add net_admin") {
		t.Fatalf("TBOX_CUSTOMIZE_CAPS must append --cap-add after the fixed set; args: %s", joined)
	}
}

// tuna-os/tunaOS#5955: label=disable covers SELinux only. On an AppArmor host
// podman's default profile denies mount(2), so the bwrap sandbox flatpak uses
// for apply_extra died and no overlay with Compass or Decks was published.
// scripts/test-customize-sandbox.sh proves the behaviour on such a host. The
// rest of the confinement must stay: seccomp, and the read-only /proc/sys that
// keeps a customize script from changing the build host's kernel settings.
func TestCustomizeRunLiftsOnlyAppArmor(t *testing.T) {
	s := writeScript(t, t.TempDir(), "customize-live.sh", "echo hi\n")
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "0")

	origOut, origRun, origStreamed := runner.OutputFn, runner.RunFn, runner.RunStreamedFn
	t.Cleanup(func() {
		runner.OutputFn, runner.RunFn, runner.RunStreamedFn = origOut, origRun, origStreamed
	})
	runner.OutputFn = func(name string, args ...string) ([]byte, error) {
		return []byte("sha256:testimageid\n"), nil
	}
	runner.RunFn = func(stdin io.Reader, name string, args ...string) error {
		if len(args) > 0 && args[0] == "image" { // `image exists` → cache miss
			return errUncached
		}
		return nil
	}
	var streamed [][]string
	runner.RunStreamedFn = func(stdin io.Reader, name string, args ...string) error {
		streamed = append(streamed, args)
		return nil
	}

	if _, err := CustomizeLive("ghcr.io/example/image:latest", []string{s}); err != nil {
		t.Fatal(err)
	}
	if len(streamed) == 0 {
		t.Fatal("no streamed customize run")
	}
	var opts []string
	for i, a := range streamed[0] {
		if a == "--security-opt" {
			opts = append(opts, streamed[0][i+1])
		}
		if a == "--privileged" {
			t.Error("the customize run must not be privileged")
		}
	}
	if got, want := strings.Join(opts, " "), "label=disable apparmor=unconfined"; got != want {
		t.Fatalf("--security-opt values = %q, want %q", got, want)
	}
}

func TestCustomizeCommitTimeoutSeconds(t *testing.T) {
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "")
	if got := customizeCommitTimeoutSeconds(); got != 600 {
		t.Fatalf("default = %d, want 600", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "1200")
	if got := customizeCommitTimeoutSeconds(); got != 1200 {
		t.Fatalf("override = %d, want 1200", got)
	}
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "0")
	if got := customizeCommitTimeoutSeconds(); got != 0 {
		t.Fatalf("0 must disable, got %d", got)
	}
	for _, invalid := range []string{"soon", "-5"} {
		t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", invalid)
		if got := customizeCommitTimeoutSeconds(); got != 600 {
			t.Fatalf("invalid value %q = %d, want the 600 default", invalid, got)
		}
	}
}

// tuna-os/tunaOS#1772: a wedged customize script produced 87 minutes of
// silence ending in a bare job cancellation, because (a) quiet mode discarded
// the container's output, (b) nothing bounded the container, and (c) the two
// scripts were indistinguishable in the log. This pins all three fixes at the
// runner seams: the customize `podman run` must go through the STREAMED
// runner, carry --timeout, and its inner script must announce each script.
func TestCustomizeLiveStreamsWithTimeoutAndMarkers(t *testing.T) {
	dir := t.TempDir()
	s := writeScript(t, dir, "customize-live.sh", "echo hi\n")
	t.Setenv("TBOX_CUSTOMIZE_COMMIT_TIMEOUT", "1200")

	origOut, origRun, origStreamed := runner.OutputFn, runner.RunFn, runner.RunStreamedFn
	t.Cleanup(func() {
		runner.OutputFn, runner.RunFn, runner.RunStreamedFn = origOut, origRun, origStreamed
	})

	runner.OutputFn = func(name string, args ...string) ([]byte, error) {
		// podmanForImage image inspect — succeed on the first (user) probe.
		return []byte("sha256:testimageid\n"), nil
	}
	var plainCalls [][]string
	runner.RunFn = func(stdin io.Reader, name string, args ...string) error {
		plainCalls = append(plainCalls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "image" { // `image exists` → cache miss
			return errUncached
		}
		return nil
	}
	var streamed [][]string
	runner.RunStreamedFn = func(stdin io.Reader, name string, args ...string) error {
		streamed = append(streamed, append([]string{name}, args...))
		return nil
	}

	if _, err := CustomizeLive("ghcr.io/example/image:latest", []string{s}); err != nil {
		t.Fatal(err)
	}

	if len(streamed) != 2 {
		t.Fatalf("expected the customize run and its commit to stream, got %d streamed calls", len(streamed))
	}
	joined := strings.Join(streamed[0], " ")
	if strings.Contains(joined, "--timeout") {
		t.Fatalf("customize run must not carry --timeout by default (tunaOS#1893); args: %s", joined)
	}
	commitJoined := strings.Join(streamed[1], " ")
	if !strings.Contains(commitJoined, "timeout --foreground 1200") {
		t.Fatalf("commit must use the configured timeout; args: %s", commitJoined)
	}
	if !strings.Contains(commitJoined, "commit") {
		t.Fatalf("the customize commit must stream too; args: %s", commitJoined)
	}
	inner := streamed[0][len(streamed[0])-1]
	// baseline.sh is prepended, so two scripts and two markers.
	if !strings.Contains(inner, "(1/2) baseline.sh") || !strings.Contains(inner, "(2/2) customize-live.sh") {
		t.Fatalf("inner script must announce each script; got:\n%s", inner)
	}
	for _, c := range plainCalls {
		j := strings.Join(c, " ")
		if strings.Contains(j, " run ") {
			t.Fatalf("the customize `podman run` went through the quiet runner: %s", j)
		}
	}
}

// Regression: the key hashed only the named scripts, but the whole directory
// is mounted and customize-live.sh sources desktop-<flavor>.sh out of it. So
// editing an adapter left the tag unchanged, the build reported
// "derived image cache hit", and shipped the previous live payload while
// looking successful — the ISO silently did not contain the change.
func TestCustomizeCacheKeyVariesBySourcedSibling(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "customize-live.sh")
	sibling := filepath.Join(dir, "desktop-cosmic.sh")
	if err := os.WriteFile(main, []byte("source ./desktop-cosmic.sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sibling, []byte("OnlyShowIn=COSMIC;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	before, err := customizeCacheKey("sha256:img", []string{main})
	if err != nil {
		t.Fatal(err)
	}

	// Edit ONLY the sibling — the named script is untouched.
	if err := os.WriteFile(sibling, []byte("# no OnlyShowIn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := customizeCacheKey("sha256:img", []string{main})
	if err != nil {
		t.Fatal(err)
	}

	if before == after {
		t.Fatalf("editing a sourced sibling must change the cache key; got %q both times", before)
	}
}

func TestCustomizeCacheKeyVariesByPreinstallSetting(t *testing.T) {
	s := writeScript(t, t.TempDir(), "a.sh", "echo a\n")
	t.Setenv("TBOX_FLATPAK_PREINSTALL", "")
	unset, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TBOX_FLATPAK_PREINSTALL", "0")
	skipped, err := customizeCacheKey("sha256:abc", []string{s})
	if err != nil {
		t.Fatal(err)
	}
	if unset == skipped {
		t.Error("TBOX_FLATPAK_PREINSTALL=0 must not reuse the derived image baked with preinstall")
	}
}
