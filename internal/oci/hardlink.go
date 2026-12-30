package oci

import (
	"path"
	"sort"
	"strings"
)

// A hardlink node names its inode by path, but a tar hardlink keeps the inode
// it named when its own layer was applied. linkSet holds that inode for every
// link while one layer is applied, so that restore can repair the paths the
// layer broke. Its cost follows the number of hardlinks, not the tree size.
type linkSet map[string]boundLink // by link path

type boundLink struct {
	link, inode *Node
	inodePath   string
}

// maxLinkHops bounds the walk along a chain of links, which may be a cycle.
const maxLinkHops = 40

// bind records the inode that link, about to be put at p, names now. A link
// with a missing or directory target has none and is left as it is. A target
// that is itself a bound link gives its inode: until restore runs, its path may
// name another file or none.
func (s linkSet) bind(root *Node, p string, link *Node) {
	b := boundLink{link: link}
	target := link.Target
	for range maxLinkHops {
		n := root.Lookup(target)
		if n == nil || n.Type == TypeDir {
			break
		}
		if n.Type != TypeHardlink {
			b.inode, b.inodePath = n, target
			break
		}
		if t, ok := s[strings.Join(splitClean(target), "/")]; ok && t.link == n && t.inode != nil {
			b.inode, b.inodePath = t.inode, t.inodePath
			break
		}
		target = n.Target
	}
	s[p] = b
}

// boundLinks binds the links that earlier layers left in the tree.
func boundLinks(root *Node) linkSet {
	s := linkSet{}
	for p := range root.hardlinks {
		if n := root.Lookup(p); n != nil && n.Type == TypeHardlink {
			s.bind(root, p, n)
		}
	}
	return s
}

// restore points every surviving link at its inode again. When the layer took
// away the name that held the inode, the first surviving link (in path order)
// becomes that name and the others are retargeted to it.
func (s linkSet) restore(root *Node) {
	paths := make([]string, 0, len(s))
	for p := range s {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	live := map[string]bool{}
	home := map[*Node]string{}
	for _, p := range paths {
		b := s[p]
		if root.Lookup(p) != b.link {
			continue // removed or replaced
		}
		if b.inode != nil {
			h, ok := home[b.inode]
			if !ok {
				h = b.inodePath
				if root.Lookup(h) != b.inode {
					dir, name := path.Split(p)
					root.Lookup(strings.TrimSuffix(dir, "/")).Children[name] = b.inode
					h = p
				}
				home[b.inode] = h
			}
			if h == p {
				continue // p now holds the inode itself
			}
			b.link.Target = h
		}
		live[p] = true
	}
	// Replaced, not edited: a cloned tree may share the old map.
	root.hardlinks = live
}

// File returns the regular file at p, following hardlinks to the node that
// holds the contents. ostree-packed images store every file this way, as a
// link to an object under sysroot/ostree. It returns nil when p is missing,
// is not a file or a hardlink to one, or the links form a cycle.
func (n *Node) File(p string) *Node {
	for range maxLinkHops {
		c := n.Lookup(p)
		if c == nil {
			return nil
		}
		switch c.Type {
		case TypeFile:
			return c
		case TypeHardlink:
			p = c.Target
		default:
			return nil
		}
	}
	return nil
}
