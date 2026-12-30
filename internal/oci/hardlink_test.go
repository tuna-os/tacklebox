package oci

import (
	"archive/tar"
	"io"
	"testing"
)

func hardlink(name, target string) func(*tar.Writer) {
	return func(tw *tar.Writer) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Linkname: target, Typeflag: tar.TypeLink})
	}
}

// A hardlink keeps the inode it named when its layer was applied, whatever
// later layers do to the other names.
func TestHardlinkSurvivesLaterLayers(t *testing.T) {
	original := func(tw *tar.Writer) {
		_ = tw.WriteHeader(&tar.Header{
			Name: "usr/d/a", Mode: 0o4750, Uid: 7, Gid: 8, Size: 3, Typeflag: tar.TypeReg,
			PAXRecords: map[string]string{"SCHILY.xattr.user.k": "v"},
		})
		_, _ = tw.Write([]byte("OLD"))
	}
	base := []func(*tar.Writer){original, hardlink("usr/b", "usr/d/a"), hardlink("usr/c", "usr/b")}
	wh := func(name string) func(*tar.Writer) { return file(name, "", 0) }

	for name, tc := range map[string]struct {
		upper     []func(*tar.Writer)
		survivors []string
	}{
		"whiteout target":        {[]func(*tar.Writer){wh("usr/d/.wh.a")}, []string{"usr/b", "usr/c"}},
		"replace target":         {[]func(*tar.Writer){file("usr/d/a", "NEW", 0o644)}, []string{"usr/b", "usr/c"}},
		"whiteout directory":     {[]func(*tar.Writer){wh("usr/.wh.d")}, []string{"usr/b", "usr/c"}},
		"opaque directory":       {[]func(*tar.Writer){wh("usr/d/.wh..wh..opq")}, []string{"usr/b", "usr/c"}},
		"file over directory":    {[]func(*tar.Writer){file("usr/d", "x", 0o644)}, []string{"usr/b", "usr/c"}},
		"whiteout middle link":   {[]func(*tar.Writer){wh("usr/.wh.b")}, []string{"usr/d/a", "usr/c"}},
		"whiteout two names":     {[]func(*tar.Writer){wh("usr/d/.wh.a"), wh("usr/.wh.b")}, []string{"usr/c"}},
		"replace link and file":  {[]func(*tar.Writer){file("usr/b", "NEW", 0o644), wh("usr/d/.wh.a")}, []string{"usr/c"}},
		"relink target to other": {[]func(*tar.Writer){file("usr/n", "NEW", 0o644), hardlink("usr/d/a", "usr/n")}, []string{"usr/b", "usr/c"}},
		"self link":              {[]func(*tar.Writer){hardlink("usr/d/a", "usr/d/a")}, []string{"usr/d/a", "usr/b", "usr/c"}},
		// A new link to a link gets the inode that link holds, not whatever
		// its target path names by then.
		"link to link after replace":    {[]func(*tar.Writer){file("usr/d/a", "NEW", 0o644), hardlink("usr/e", "usr/b")}, []string{"usr/b", "usr/c", "usr/e"}},
		"link to link over directory":   {[]func(*tar.Writer){file("usr/d", "x", 0o644), hardlink("usr/e", "usr/b")}, []string{"usr/b", "usr/c", "usr/e"}},
		"relink target then link to it": {[]func(*tar.Writer){file("usr/d/a", "NEW", 0o644), hardlink("usr/d/a", "usr/b"), hardlink("usr/e", "usr/d/a")}, []string{"usr/d/a", "usr/b", "usr/c", "usr/e"}},
		"self link of link":             {[]func(*tar.Writer){file("usr/d/a", "NEW", 0o644), hardlink("usr/b", "usr/b")}, []string{"usr/b", "usr/c"}},
		"link to link then replace it":  {[]func(*tar.Writer){file("usr/d/a", "NEW", 0o644), hardlink("usr/e", "usr/b"), file("usr/b", "NEW", 0o644)}, []string{"usr/c", "usr/e"}},
		"whiteout, link, replace link":  {[]func(*tar.Writer){wh("usr/d/.wh.a"), hardlink("usr/e", "usr/b"), file("usr/b", "NEW", 0o644)}, []string{"usr/c", "usr/e"}},
	} {
		// In one layer on top of the base, and in the base layer itself.
		for _, sameLayer := range []bool{false, true} {
			if sameLayer && (name == "whiteout target" || name == "whiteout directory" || name == "opaque directory" ||
				name == "whiteout middle link" || name == "whiteout two names" || name == "replace link and file" ||
				name == "whiteout, link, replace link") {
				continue // whiteouts only hide lower layers
			}
			t.Run(name+map[bool]string{true: " same layer"}[sameLayer], func(t *testing.T) {
				store := &MemStore{}
				lower, upper := base, tc.upper
				if sameLayer {
					lower, upper = append(append([]func(*tar.Writer){}, base...), tc.upper...), nil
				}
				root, err := ApplyTar(tarOf(t, lower...), store)
				if err != nil {
					t.Fatal(err)
				}
				if err := ApplyTarOnto(root, tarOf(t, upper...), store); err != nil {
					t.Fatal(err)
				}
				// A further layer must not lose track of retargeted links.
				if err := ApplyTarOnto(root, tarOf(t, dir("var/")), store); err != nil {
					t.Fatal(err)
				}
				var inode *Node
				for _, p := range tc.survivors {
					n := root.Lookup(p)
					for hops := 0; n != nil && n.Type == TypeHardlink && hops < 8; hops++ {
						n = root.Lookup(n.Target)
					}
					if n == nil || n.Type != TypeFile {
						t.Fatalf("%s does not resolve to a file: %+v", p, n)
					}
					if inode != nil && n != inode {
						t.Errorf("%s no longer shares the inode", p)
					}
					inode = n
					r, err := store.Open(n.Ref)
					if err != nil {
						t.Fatal(err)
					}
					body, _ := io.ReadAll(r)
					if string(body) != "OLD" || n.Mode != 0o4750 || n.UID != 7 || n.GID != 8 || string(n.Xattrs["user.k"]) != "v" {
						t.Errorf("%s: body %q mode %o owner %d:%d xattrs %q", p, body, n.Mode, n.UID, n.GID, n.Xattrs)
					}
				}
			})
		}
	}
}
