package purefs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
)

func addFile(t *testing.T, store oci.BlobStore, root *oci.Node, p string, body string, mode int64, uid, gid int) {
	t.Helper()
	ref, _, err := store.Put(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(p, "/")
	n := root
	for _, d := range parts[:len(parts)-1] {
		c, ok := n.Children[d]
		if !ok {
			c = &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
			n.Children[d] = c
		}
		n = c
	}
	n.Children[parts[len(parts)-1]] = &oci.Node{Type: oci.TypeFile, Mode: mode, UID: uid, GID: gid, Ref: ref, Size: int64(len(body))}
}

func TestWriteErofsFsck(t *testing.T) {
	if _, err := exec.LookPath("fsck.erofs"); err != nil {
		t.Skip("fsck.erofs not installed")
	}
	store := &oci.MemStore{}
	root := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	addFile(t, store, root, "etc/os-release", "NAME=TunaOS\n", 0o644, 0, 0)
	addFile(t, store, root, "usr/bin/tool", "#!/bin/sh\necho ok\n", 0o755, 42, 43)
	big := strings.Repeat("x", 3*4096+123)
	addFile(t, store, root, "usr/lib/big.bin", big, 0o644, 0, 0)
	root.Children["bin"] = &oci.Node{Type: oci.TypeSymlink, Target: "usr/bin"}
	root.Lookup("usr/bin").Children["tool2"] = &oci.Node{Type: oci.TypeHardlink, Target: "usr/bin/tool"}
	root.Children["dev"] = &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{
		"null": {Type: oci.TypeChar, Mode: 0o666, Devmajor: 1, Devminor: 3},
	}}
	// A directory large enough to span several dirent blocks.
	many := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	root.Children["many"] = many
	for i := 0; i < 500; i++ {
		addFile(t, store, root, filepath.Join("many", strings.Repeat("f", 20)+string(rune('a'+i%26))+strings.Repeat("-", 3)+string(rune('0'+i%10))+string(rune('0'+(i/10)%10))+string(rune('0'+(i/100)%10))), "x\n", 0o644, 0, 0)
	}

	out := filepath.Join(t.TempDir(), "test.erofs")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteErofs(root, store, f, 1700000000); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if b, err := exec.Command("fsck.erofs", out).CombinedOutput(); err != nil {
		t.Fatalf("fsck.erofs: %v\n%s", err, b)
	}

	// fsck --extract compares content without needing a mount (no root).
	dest := filepath.Join(t.TempDir(), "x")
	if b, err := exec.Command("fsck.erofs", "--extract="+dest, out).CombinedOutput(); err != nil {
		t.Fatalf("fsck.erofs --extract: %v\n%s", err, b)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "etc/os-release")); err != nil || string(b) != "NAME=TunaOS\n" {
		t.Errorf("os-release: %q err=%v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "usr/lib/big.bin")); err != nil || string(b) != big {
		t.Errorf("big.bin mismatch (len=%d) err=%v", len(b), err)
	}
	if target, err := os.Readlink(filepath.Join(dest, "bin")); err != nil || target != "usr/bin" {
		t.Errorf("symlink: %q err=%v", target, err)
	}
}

func TestWriteErofsSELinuxLabels(t *testing.T) {
	for _, tool := range []string{"fsck.erofs", "dump.erofs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	store := &oci.MemStore{}
	root := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	addFile(t, store, root, "a/labelled", "one", 0o644, 0, 0)
	addFile(t, store, root, "a/plain", "two", 0o644, 0, 0)
	label := func(n *oci.Node, l string) { n.Xattrs = map[string][]byte{"security.selinux": []byte(l + "\x00")} }
	label(root, "system_u:object_r:root_t:s0")
	label(root.Lookup("a"), "system_u:object_r:usr_t:s0")
	label(root.Lookup("a/labelled"), "system_u:object_r:usr_t:s0")
	img := filepath.Join(t.TempDir(), "l.erofs")
	f, err := os.Create(img)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteErofs(root, store, f, 0); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("fsck.erofs", "--extract", img).CombinedOutput(); err != nil {
		t.Fatalf("fsck.erofs: %v\n%s", err, out)
	}
	for path, want := range map[string]string{"/": "Xattr size: 16", "/a/labelled": "Xattr size: 16", "/a/plain": "Xattr size: 0"} {
		out, err := exec.Command("dump.erofs", "--path="+path, img).CombinedOutput()
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: want %q (err %v)\n%s", path, want, err, out)
		}
	}
}

func TestErofsRootHasSELinux(t *testing.T) {
	buildImage := func(labelled bool) []byte {
		store := &oci.MemStore{}
		root := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
		addFile(t, store, root, "etc/os-release", "NAME=TunaOS\n", 0o644, 0, 0)
		if labelled {
			root.Xattrs = map[string][]byte{"security.selinux": []byte("system_u:object_r:root_t:s0\x00")}
		}
		var buf bytes.Buffer
		if err := WriteErofs(root, store, &buf, 0); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	for _, tc := range []struct {
		name string
		data []byte
		want bool
	}{
		{"labelled-writeerofs", buildImage(true), true},
		{"unlabelled-writeerofs", buildImage(false), false},
		{"short-non-erofs", []byte("not erofs"), false},
		{"zero-non-erofs", make([]byte, 4096), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ErofsRootHasSELinux(bytes.NewReader(tc.data))
			if err != nil {
				t.Fatalf("ErofsRootHasSELinux: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %t, want %t", got, tc.want)
			}
		})
	}

	// Extended 64-byte root inode with inline security.selinux xattr (as mkfs.erofs emits).
	t.Run("extended-inode-inline-selinux", func(t *testing.T) {
		img := make([]byte, 2*blkSize)
		le := binary.LittleEndian
		sb := img[erofsSBOffset:]
		le.PutUint32(sb[0:], erofsMagic)
		sb[12] = blkBits
		le.PutUint16(sb[14:], 0) // root_nid = 0
		le.PutUint32(sb[40:], 1) // meta_blkaddr = 1

		ino := img[blkSize:]
		le.PutUint16(ino[0:], 1) // extended inode (64 bytes)
		val := []byte("system_u:object_r:root_t:s0\x00")
		inlineSize := (4 + len("selinux") + len(val) + 3) &^ 3
		icount := 1 + inlineSize/4
		le.PutUint16(ino[2:], uint16(icount))
		// ibody starts at ino[64:]; inline xattr starts at +12.
		x := ino[64+12:]
		x[0] = byte(len("selinux"))
		x[1] = xattrIdxSecurity
		le.PutUint16(x[2:], uint16(len(val)))
		copy(x[4:], "selinux")
		copy(x[4+len("selinux"):], val)

		got, err := ErofsRootHasSELinux(bytes.NewReader(img))
		if err != nil {
			t.Fatalf("ErofsRootHasSELinux: %v", err)
		}
		if !got {
			t.Error("got false, want true for extended inode with inline security.selinux")
		}
	})

	// Compact inode with a user.foo xattr only (no security.selinux).
	t.Run("compact-inode-non-selinux-xattr", func(t *testing.T) {
		img := make([]byte, 2*blkSize)
		le := binary.LittleEndian
		sb := img[erofsSBOffset:]
		le.PutUint32(sb[0:], erofsMagic)
		sb[12] = blkBits
		le.PutUint16(sb[14:], 0)
		le.PutUint32(sb[40:], 1)

		ino := img[blkSize:]
		le.PutUint16(ino[0:], 0) // compact inode (32 bytes)
		val := []byte("bar")
		inlineSize := (4 + len("foo") + len(val) + 3) &^ 3
		le.PutUint16(ino[2:], uint16(1+inlineSize/4))
		x := ino[32+12:]
		x[0] = byte(len("foo"))
		x[1] = 1 // EROFS_XATTR_INDEX_USER
		le.PutUint16(x[2:], uint16(len(val)))
		copy(x[4:], "foo")
		copy(x[4+len("foo"):], val)

		got, err := ErofsRootHasSELinux(bytes.NewReader(img))
		if err != nil {
			t.Fatalf("ErofsRootHasSELinux: %v", err)
		}
		if got {
			t.Error("got true, want false when only user.foo xattr is present")
		}
	})
}

// Compact inodes hold uid, gid and nlink in 16 bits; a larger value must be an
// error, not a truncation (uid 65536 would become root).
func TestWriteErofsRejectsFieldsAbove16Bits(t *testing.T) {
	newRoot := func() *oci.Node {
		return &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	}
	for _, tc := range []struct {
		name  string
		setup func(root *oci.Node)
		want  string
	}{
		{"uid", func(r *oci.Node) { r.UID = 65536 }, "nid 0: uid 65536"},
		{"gid", func(r *oci.Node) { r.GID = 65537 }, "nid 0: gid 65537"},
		{"negative-uid", func(r *oci.Node) { r.UID = -1 }, "nid 0: uid -1"},
		{"nlink", func(r *oci.Node) {
			r.Children["f"] = &oci.Node{Type: oci.TypeFifo}
			for i := 0; i < 65535; i++ {
				r.Children[fmt.Sprintf("l%05d", i)] = &oci.Node{Type: oci.TypeHardlink, Target: "f"}
			}
		}, "nid 1: nlink 65536"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newRoot()
			tc.setup(root)
			var buf bytes.Buffer
			err := WriteErofs(root, &oci.MemStore{}, &buf, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
			if buf.Len() != 0 {
				t.Errorf("wrote %d bytes before failing", buf.Len())
			}
		})
	}

	t.Run("65535-round-trips", func(t *testing.T) {
		root := newRoot()
		root.UID, root.GID = 65535, 65535
		var buf bytes.Buffer
		if err := WriteErofs(root, &oci.MemStore{}, &buf, 0); err != nil {
			t.Fatal(err)
		}
		ino := buf.Bytes()[blkSize:] // root is nid 0 in the first meta block
		uid, gid := binary.LittleEndian.Uint16(ino[24:]), binary.LittleEndian.Uint16(ino[26:])
		if uid != 65535 || gid != 65535 {
			t.Errorf("uid=%d gid=%d, want 65535", uid, gid)
		}
	})
}
