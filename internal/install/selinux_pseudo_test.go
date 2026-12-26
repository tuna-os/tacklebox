package install

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const fixtureContexts = `/.*	system_u:object_r:default_t:s0
/	-d	system_u:object_r:root_t:s0
/etc(/.*)?	system_u:object_r:etc_t:s0
/usr(/.*)?	system_u:object_r:usr_t:s0
`

func xattr(label string) string {
	return "x security.selinux=0t" + label + `\000`
}

func TestWriteSelinuxPseudoFile(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": fixtureContexts,
		"usr/share/a b\"c":                "x",
		"var/lib/containers/storage/blob": "x",
	})
	if err := os.Symlink("usr", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ok, err := WriteSelinuxPseudoFile(root, []string{"var/lib/containers/storage"}, &out)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	got := out.String()
	for _, want := range []string{
		`"/" ` + xattr("system_u:object_r:root_t:s0"),
		`"/usr/share/a b\"c" ` + xattr("system_u:object_r:usr_t:s0"),
		`"/etc/selinux/config" ` + xattr("system_u:object_r:etc_t:s0"),
		`"/link" ` + xattr("system_u:object_r:default_t:s0"),
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "containers/storage") {
		t.Errorf("excluded path labelled:\n%s", got)
	}
}

func TestWriteSelinuxPseudoFileNoPolicy(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"none":     {"usr/x": "x"},
		"disabled": {"etc/selinux/config": "SELINUX=disabled\nSELINUXTYPE=targeted\n"},
		"nofc":     {"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, files)
			var out bytes.Buffer
			ok, err := WriteSelinuxPseudoFile(root, nil, &out)
			if err != nil || ok || out.Len() != 0 {
				t.Fatalf("ok=%v err=%v out=%q", ok, err, out.String())
			}
		})
	}
}

func TestSquashfsXattrPseudo(t *testing.T) {
	for v, want := range map[string]bool{
		"mksquashfs version 4.6.1 (2023/03/25)\ncopyright": true,
		"mksquashfs version 4.6 (2022/09/03)":              true,
		"mksquashfs version 5.0 (2030/01/01)":              true,
		"mksquashfs version 4.5.1 (2022/03/17)":            false,
		"mksquashfs version 4.10 (2030/01/01)":             true,
		"":                                                 false,
		"garbage":                                          false,
	} {
		if got := squashfsXattrPseudo(v); got != want {
			t.Errorf("%q: got %v want %v", v, got, want)
		}
	}
}

func TestWriteSelinuxPseudoFile_LeadingSlashExcludeAndEmpty(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": fixtureContexts,
		"opt/x": "x",
	})
	var out bytes.Buffer
	if ok, err := WriteSelinuxPseudoFile(root, []string{"/opt"}, &out); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if strings.Contains(out.String(), `"/opt`) {
		t.Errorf("leading-slash exclude ignored:\n%s", out.String())
	}

	// A policy whose contexts match nothing emits nothing and is unlabelled.
	empty := t.TempDir()
	writeTree(t, empty, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": "/nomatch\tsystem_u:object_r:x_t:s0\n",
	})
	out.Reset()
	if ok, err := WriteSelinuxPseudoFile(empty, nil, &out); err != nil || ok || out.Len() != 0 {
		t.Errorf("ok=%v err=%v out=%q", ok, err, out.String())
	}
}

func TestWriteSelinuxPseudoFile_SymlinkCannotEscapeRoot(t *testing.T) {
	host := t.TempDir()
	writeTree(t, host, map[string]string{"config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n"})
	root := t.TempDir()
	writeTree(t, root, map[string]string{"etc/selinux/x": ""})
	if err := os.Symlink(filepath.Join(host, "config"), filepath.Join(root, "etc/selinux/config")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if ok, err := WriteSelinuxPseudoFile(root, nil, &out); err != nil || ok {
		t.Errorf("host file followed: ok=%v err=%v", ok, err)
	}
}

func TestWriteSelinuxPseudoFilePrefixed(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": fixtureContexts,
		"usr/share/a b": "x",
	})
	var out bytes.Buffer
	ok, err := WriteSelinuxPseudoFilePrefixed(root, "bluefin", nil, &out)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	got := out.String()
	for _, want := range []string{
		`"/bluefin" ` + xattr("system_u:object_r:root_t:s0"),
		`"/bluefin/usr/share/a b" ` + xattr("system_u:object_r:usr_t:s0"),
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"/usr`) || strings.Contains(got, `"/" `) {
		t.Errorf("unprefixed path in:\n%s", got)
	}
}

func TestWriteSelinuxPseudoFileWithPolicy(t *testing.T) {
	policy, tree := t.TempDir(), t.TempDir()
	writeTree(t, policy, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": fixtureContexts,
	})
	// The walked tree has no policy of its own (a tree-diff stage).
	writeTree(t, tree, map[string]string{"usr/bin/new": "x"})
	var plain bytes.Buffer
	if ok, err := WriteSelinuxPseudoFile(tree, nil, &plain); err != nil || ok {
		t.Fatalf("no policy in tree: ok=%v err=%v", ok, err)
	}
	var out bytes.Buffer
	ok, err := WriteSelinuxPseudoFileWithPolicy(tree, policy, "", nil, &out)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	got := out.String()
	for _, want := range []string{
		`"/" ` + xattr("system_u:object_r:root_t:s0"),
		`"/usr/bin/new" ` + xattr("system_u:object_r:usr_t:s0"),
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "etc/selinux") {
		t.Errorf("policy root must not be walked:\n%s", got)
	}
}

func TestPseudoTextValue(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"plain_nul", []byte("system_u:object_r:root_t:s0\x00"), `0tsystem_u:object_r:root_t:s0\000`},
		{"backslash", []byte(`a\b` + "\x00"), `0ta\134b\000`},
		{"control_and_high", []byte("a\nb\x7f\x80\x00"), `0ta\012b\177\200\000`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pseudoTextValue(tc.in); got != tc.want {
				t.Errorf("pseudoTextValue(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWriteSelinuxPseudoFile_Mksquashfs(t *testing.T) {
	mksq, err := exec.LookPath("mksquashfs")
	if err != nil {
		t.Skip("mksquashfs not installed")
	}
	verOut, err := exec.Command(mksq, "-version").CombinedOutput()
	if err != nil || !squashfsXattrPseudo(string(verOut)) {
		t.Skipf("mksquashfs < 4.6 or -version failed: %v %s", err, verOut)
	}

	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=targeted\n",
		"etc/selinux/targeted/contexts/files/file_contexts": fixtureContexts,
		"usr/share/a b\"c": "x",
	})
	pf := filepath.Join(t.TempDir(), "selinux.pf")
	f, err := os.OpenFile(pf, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := WriteSelinuxPseudoFile(root, nil, f)
	_ = f.Close()
	if err != nil || !ok {
		t.Fatalf("WriteSelinuxPseudoFile ok=%v err=%v", ok, err)
	}
	outSfs := filepath.Join(t.TempDir(), "out.sfs")
	// Exclude host security.selinux on SELinux-enabled build hosts so only the
	// pseudo file provides security.selinux.
	cmd := exec.Command(mksq, root, outSfs, "-noappend", "-xattrs-exclude", `^security\.selinux$`, "-pf", pf)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs -pf failed: %v\n%s", err, out)
	}
}
