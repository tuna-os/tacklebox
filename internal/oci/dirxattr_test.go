package oci

import (
	"archive/tar"
	"reflect"
	"testing"
)

func xattrDir(name string, xattrs map[string]string) func(*tar.Writer) {
	return func(tw *tar.Writer) {
		pax := map[string]string{}
		for k, v := range xattrs {
			pax["SCHILY.xattr."+k] = v
		}
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeDir, PAXRecords: pax})
	}
}

// An upper layer's directory entry carries that directory's full metadata, so
// its xattrs replace the lower ones. A directory a layer only implies as a
// parent keeps what it had.
func TestApplyTarOntoDirXattrs(t *testing.T) {
	old := map[string]string{"user.a": "1"}
	oldWant := map[string][]byte{"user.a": []byte("1")}
	for _, tc := range []struct {
		name  string
		path  string // directory to inspect; "" is the root
		lower func(*tar.Writer)
		upper func(*tar.Writer)
		want  map[string][]byte
	}{
		{"redeclared without xattrs", "d", xattrDir("d/", old), dir("d/"), nil},
		{"redeclared with other xattrs", "d", xattrDir("d/", old), xattrDir("d/", map[string]string{"user.b": "2"}), map[string][]byte{"user.b": []byte("2")}},
		{"only implied as parent", "d", xattrDir("d/", old), file("d/other", "", 0o644), oldWant},
		{"root entry sets xattrs", "", dir("./"), xattrDir("./", old), oldWant},
		{"root entry drops xattrs", "", xattrDir("./", old), dir("./"), nil},
		{"root without entry", "", xattrDir("./", old), file("other", "", 0o644), oldWant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &MemStore{}
			entries := []func(*tar.Writer){tc.lower}
			if tc.path != "" {
				entries = append(entries, file("d/kept", "", 0o644))
			}
			root, err := ApplyTar(tarOf(t, entries...), store)
			if err != nil {
				t.Fatal(err)
			}
			if err := ApplyTarOnto(root, tarOf(t, tc.upper), store); err != nil {
				t.Fatal(err)
			}
			n := root.Lookup(tc.path)
			if n == nil {
				t.Fatalf("%q missing", tc.path)
			}
			if !reflect.DeepEqual(n.Xattrs, tc.want) {
				t.Errorf("xattrs = %q, want %q", n.Xattrs, tc.want)
			}
			if tc.path != "" && root.Lookup("d/kept") == nil {
				t.Error("lower-layer child d/kept lost")
			}
		})
	}
}
