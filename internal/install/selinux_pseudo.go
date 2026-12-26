package install

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/tuna-os/tacklebox/internal/selinux"
)

// WriteSelinuxPseudoFile walks the mounted rootfs at root and writes a
// mksquashfs pseudo file (-pf) that adds a security.selinux xattr to every
// entry, from the file_contexts the image itself ships. The labels live in
// the squashfs image, so no privileged xattr write on disk is needed.
//
// exclude lists root-relative paths pruned from the walk (the mksquashfs -e
// list). It returns false, and writes nothing to out, when the image has no
// SELinux policy or SELinux is disabled.
func WriteSelinuxPseudoFile(root string, exclude []string, out io.Writer) (bool, error) {
	return WriteSelinuxPseudoFilePrefixed(root, "", exclude, out)
}

// WriteSelinuxPseudoFilePrefixed is WriteSelinuxPseudoFile for a tree that
// sits at <prefix> inside the squashfs (a combined-layout env dir). Every
// path is emitted as <prefix>/<path> and the root itself as <prefix>, but
// labels are looked up by the in-image path, since the env dir becomes / at
// boot.
func WriteSelinuxPseudoFilePrefixed(root, prefix string, exclude []string, out io.Writer) (bool, error) {
	return WriteSelinuxPseudoFileWithPolicy(root, root, prefix, exclude, out)
}

// WriteSelinuxPseudoFileWithPolicy walks root like
// WriteSelinuxPseudoFilePrefixed but reads the SELinux policy (config,
// file_contexts and subs) from policyRoot. The delta layout needs this: its
// tree-diff stage holds only the changed files, so the policy comes from the
// env's own image mount. The walked root itself is labelled as "/".
func WriteSelinuxPseudoFileWithPolicy(root, policyRoot, prefix string, exclude []string, out io.Writer) (bool, error) {
	prefix = strings.Trim(prefix, "/")
	// Every read of the image's policy goes through os.Root so an absolute or
	// ".." symlink inside the image cannot reach the build host's files.
	rt, err := os.OpenRoot(policyRoot)
	if err != nil {
		return false, err
	}
	defer func() { _ = rt.Close() }()
	cfg, err := rt.Open("etc/selinux/config")
	if err != nil {
		return false, nil
	}
	ptype := selinux.PolicyType(cfg)
	_ = cfg.Close()
	if ptype == "" {
		return false, nil
	}
	dir := "etc/selinux/" + ptype + "/contexts/files/file_contexts"
	if st, err := rt.Stat(dir); err != nil || !st.Mode().IsRegular() {
		return false, nil
	}
	open := func(names ...string) ([]io.Reader, func(), error) {
		var rs []io.Reader
		var cs []io.Closer
		closeAll := func() {
			for _, c := range cs {
				_ = c.Close()
			}
		}
		for _, n := range names {
			st, err := rt.Stat(n)
			if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
				continue
			}
			f, err := rt.Open(n)
			if err != nil {
				closeAll()
				return nil, func() {}, err
			}
			rs, cs = append(rs, f), append(cs, f)
		}
		return rs, closeAll, nil
	}
	ctxs, closeCtx, err := open(dir, dir+".homedirs", dir+".local")
	if err != nil {
		return false, err
	}
	defer closeCtx()
	subs, closeSubs, err := open(dir+".subs_dist", dir+".subs")
	if err != nil {
		return false, err
	}
	defer closeSubs()
	c, err := selinux.Parse(ctxs, subs)
	if err != nil {
		return false, err
	}

	skip := map[string]bool{}
	for _, e := range exclude {
		skip[strings.TrimPrefix(filepath.Clean(e), "/")] = true
	}
	// Buffer: a failed walk must not leave a partial pseudo file behind.
	var buf strings.Builder
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel != "." && skip[rel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		letter, ok := fileContextsType(d.Type())
		if !ok {
			return nil
		}
		path := "/"
		if rel != "." {
			path = "/" + filepath.ToSlash(rel)
		}
		label := c.Lookup(path, letter)
		if label == "" {
			return nil
		}
		if prefix != "" {
			if rel == "." {
				path = "/" + prefix
			} else {
				path = "/" + prefix + path
			}
		}
		fmt.Fprintf(&buf, "%s x %s=%s\n", pseudoQuote(path), selinux.XattrName, pseudoTextValue(append([]byte(label), 0)))
		return nil
	})
	if err != nil {
		return false, err
	}
	if buf.Len() == 0 {
		return false, nil
	}
	if _, err := io.WriteString(out, buf.String()); err != nil {
		return false, err
	}
	return true, nil
}

// fileContextsType maps a directory-entry type to the file_contexts letter.
func fileContextsType(m fs.FileMode) (byte, bool) {
	switch {
	case m.IsDir():
		return 'd', true
	case m&fs.ModeSymlink != 0:
		return 'l', true
	case m&fs.ModeNamedPipe != 0:
		return 'p', true
	case m&fs.ModeSocket != 0:
		return 's', true
	case m&fs.ModeCharDevice != 0:
		return 'c', true
	case m&fs.ModeDevice != 0:
		return 'b', true
	case m.IsRegular():
		return '-', true
	}
	return 0, false
}

// pseudoQuote double-quotes a pseudo-file pathname, escaping the quote and
// backslash, so names with spaces or special characters stay one token.
func pseudoQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// pseudoTextValue encodes an xattr value with mksquashfs's 0t escaped-text
// prefix (octal escapes for '\', control bytes, and non-ASCII bytes including
// the trailing NUL). Avoids 0x hex encoding because squashfs-tools's
// hex_decode() allocates size>>2 bytes for size>>1 decoded bytes, overflowing
// the heap and aborting with "malloc(): corrupted top size" on 4.6.1.
func pseudoTextValue(val []byte) string {
	var b strings.Builder
	b.Grow(2 + len(val) + 4)
	b.WriteString("0t")
	for _, c := range val {
		if c == '\\' || c < 0x20 || c >= 0x7f {
			b.WriteByte('\\')
			b.WriteByte('0' + (c>>6)&7)
			b.WriteByte('0' + (c>>3)&7)
			b.WriteByte('0' + c&7)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

var mksquashfsVersionRE = regexp.MustCompile(`(?m)^mksquashfs version (\d+)\.(\d+)`)

// squashfsXattrPseudo reports whether `mksquashfs -version` output names a
// release (4.6 or later) whose pseudo files can define xattrs.
func squashfsXattrPseudo(versionOutput string) bool {
	if m := mksquashfsVersionRE.FindStringSubmatch(versionOutput); m != nil {
		maj, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		return maj > 4 || maj == 4 && minor >= 6
	}
	return false
}
