package purefs

import (
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
)

// ostree-packed images ship each file as an object under /sysroot and link the
// real name to it (tuna-os/tacklebox#647).
func packedFile(t *testing.T, store oci.BlobStore, root *oci.Node, name, object, content string) {
	t.Helper()
	obj := "sysroot/ostree/repo/objects/" + object
	addFile(t, store, root, obj, content, 0o644, 0, 0)
	ensureDir(root, name[:strings.LastIndex(name, "/")]).Children[name[strings.LastIndex(name, "/")+1:]] =
		&oci.Node{Type: oci.TypeHardlink, Target: obj}
}

func TestEnsureLiveUser_OstreePackedImage(t *testing.T) {
	store := &oci.MemStore{}
	root := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	const passwd = "root:x:0:0:root:/root:/bin/bash\n"
	packedFile(t, store, root, "etc/passwd", "aa.file", passwd)
	packedFile(t, store, root, "etc/shadow", "bb.file", "root:*:19000:0:99999:7:::\n")
	packedFile(t, store, root, "etc/group", "cc.file", "root:x:0:\n")
	packedFile(t, store, root, "etc/skel/.bashrc", "dd.file", "# skel\n")

	if err := EnsureLiveUser(root, store, "liveuser", 1000); err != nil {
		t.Fatal(err)
	}

	got, err := readFile(store, root.Lookup("etc/passwd"))
	if err != nil || !strings.Contains(got, "\nliveuser:x:1000:1000:") {
		t.Errorf("etc/passwd = %q, %v", got, err)
	}
	// The object that etc/passwd linked to is not edited.
	obj, err := readFile(store, root.Lookup("sysroot/ostree/repo/objects/aa.file"))
	if err != nil || obj != passwd {
		t.Errorf("ostree object = %q, %v", obj, err)
	}
	if root.File("var/home/liveuser/.bashrc") == nil {
		t.Error("the hardlinked skel file is not in the home folder")
	}
}
