package oci

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Node is one entry in the reconstructed rootfs. The tree is pure
// metadata; regular-file bodies live in a BlobStore so a multi-GB root
// never has to fit in memory.
type Node struct {
	Type     NodeType
	Mode     int64
	UID, GID int
	Size     int64
	// Ref addresses the body in the BlobStore (files only).
	Ref string
	// Target is the symlink target or hardlink destination path.
	Target string
	// Devmajor/Devminor for device nodes.
	Devmajor, Devminor int64
	Xattrs             map[string][]byte
	Children           map[string]*Node // dirs only

	// hardlinks, set on a tree's root only, holds the paths of its hardlink
	// nodes so that later layers can preserve their inodes.
	hardlinks map[string]bool
}

type NodeType uint8

const (
	TypeDir NodeType = iota
	TypeFile
	TypeSymlink
	TypeHardlink
	TypeChar
	TypeBlock
	TypeFifo
)

// BlobStore holds file bodies. Implementations: MemStore (tests, WASM
// first cut), DirStore (native builds — content-addressed temp files).
type BlobStore interface {
	Put(r io.Reader) (ref string, size int64, err error)
	Open(ref string) (io.ReadCloser, error)
}

// Unpack streams every layer of m bottom-to-top and applies OCI overlay
// semantics — whiteouts (.wh.<name>), opaque markers (.wh..wh..opq),
// replacement — returning the image's final rootfs tree. No mounts, no
// privileges: ownership and modes live in the tree, not on any real
// filesystem.
func (c *Client) Unpack(ref Ref, m *Manifest, store BlobStore, progress func(layer int, total int)) (*Node, error) {
	root := &Node{Type: TypeDir, Mode: 0o755, Children: map[string]*Node{}}

	// Pipeline: several layer fetches run ahead of the one being applied, so
	// the link stays busy through each decompress+apply. Overlay semantics
	// still hold — layers are APPLIED strictly in order; only the network
	// waits overlap. Depth is Client.FetchAhead (see DefaultFetchAhead): at
	// depth 1 (the old behaviour) a 100-layer image spent most of its wall
	// clock with an idle connection.
	pipe := newLayerPipeline(len(m.Layers), c.fetchAhead(), func(i int) (io.ReadCloser, error) {
		return c.Blob(ref, m.Layers[i])
	})
	defer pipe.close()

	for i, layer := range m.Layers {
		if progress != nil {
			progress(i, len(m.Layers))
		}
		body, err := pipe.next()
		if err != nil {
			return nil, fmt.Errorf("layer %d: %w", i, err)
		}
		if c.RetainLayer != nil {
			retained, rerr := c.RetainLayer(layer, body)
			if rerr != nil {
				body.Close()
				pipe.close()
				return nil, fmt.Errorf("layer %d: %w", i, rerr)
			}
			body = retained
		}
		if err := applyLayerFiltered(root, body, layer.MediaType, store, c.SkipBodies); err != nil {
			body.Close()
			return nil, fmt.Errorf("layer %d: %w", i, err)
		}
		if err := body.Close(); err != nil {
			return nil, fmt.Errorf("layer %d: %w", i, err)
		}
	}
	return root, nil
}

// layerPipeline fetches up to depth layers concurrently and hands them back in
// index order. Results are delivered in order regardless of completion order,
// so callers keep strict overlay semantics while the network runs ahead.
type layerPipeline struct {
	slots   []chan fetchedLayer
	launch  func(i int)
	depth   int
	n       int
	cur     int
	started int
}

type fetchedLayer struct {
	body io.ReadCloser
	err  error
}

func newLayerPipeline(n, depth int, get func(i int) (io.ReadCloser, error)) *layerPipeline {
	if depth < 1 {
		depth = 1
	}
	p := &layerPipeline{slots: make([]chan fetchedLayer, n), depth: depth, n: n}
	for i := range p.slots {
		p.slots[i] = make(chan fetchedLayer, 1)
	}
	// Prime: start the first `depth` fetches. Each completed slot triggers the
	// next unstarted index from next(), keeping exactly depth in flight.
	start := depth
	if start > n {
		start = n
	}
	p.launch = func(i int) {
		go func() {
			body, err := get(i)
			p.slots[i] <- fetchedLayer{body, err}
		}()
	}
	for i := 0; i < start; i++ {
		p.launch(i)
	}
	p.started = start
	return p
}

// next returns the next layer body in index order, launching one more fetch to
// keep the window full.
func (p *layerPipeline) next() (io.ReadCloser, error) {
	if p.cur >= p.n {
		return nil, io.EOF
	}
	f := <-p.slots[p.cur]
	p.cur++
	if p.started < p.n {
		p.launch(p.started)
		p.started++
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.body, nil
}

// close closes every body fetched or still being fetched but never consumed —
// on an error path the in-flight window would otherwise leak connections. It
// does not wait for slow fetches: each outstanding slot is drained by its own
// goroutine. Draining advances cur, so calling close again does nothing.
func (p *layerPipeline) close() {
	for ; p.cur < p.started; p.cur++ {
		go func(slot <-chan fetchedLayer) {
			if f := <-slot; f.body != nil {
				f.body.Close()
			}
		}(p.slots[p.cur])
	}
}

// UnpackOnto applies onto an EXISTING tree the layers of m whose digests
// are not in skip — the consumption side of live-overlay parity
// artifacts (tunaOS#673): an overlay image is the base image plus
// customize-delta layers; skipping the base's digests applies exactly
// the delta.
func (c *Client) UnpackOnto(root *Node, ref Ref, m *Manifest, store BlobStore, skip map[string]bool, progress func(layer, total int)) error {
	// Only the non-skipped layers are fetched, and they are pipelined the same
	// way Unpack does it — this path was fully serial (fetch, apply, fetch,
	// apply), which on the browser's live-overlay pull meant the link idled
	// through every decompress.
	var todo []int
	for i, layer := range m.Layers {
		if !skip[layer.Digest] {
			todo = append(todo, i)
		}
	}
	pipe := newLayerPipeline(len(todo), c.fetchAhead(), func(k int) (io.ReadCloser, error) {
		return c.Blob(ref, m.Layers[todo[k]])
	})
	defer pipe.close()

	applied := 0
	for _, i := range todo {
		if progress != nil {
			progress(i, len(m.Layers))
		}
		body, err := pipe.next()
		if err != nil {
			return fmt.Errorf("overlay layer %d: %w", i, err)
		}
		if err := applyLayerFiltered(root, body, m.Layers[i].MediaType, store, c.SkipBodies); err != nil {
			body.Close()
			return fmt.Errorf("overlay layer %d: %w", i, err)
		}
		if err := body.Close(); err != nil {
			return err
		}
		applied++
	}
	if applied == 0 {
		return fmt.Errorf("overlay added no layers beyond the base (%d shared)", len(m.Layers))
	}
	return nil
}

// layerReadBuffer is the size of the read buffer in front of the decompressor.
// It is a variable only so FuzzApplyTar can lower it.
var layerReadBuffer = 4 << 20

// SkipBodies, when set on a Client, drops the file bodies (and nodes)
// of matching paths during Unpack — boot-irrelevant junk (tmp/, caches)
// never hits the blob store. The path is slash-separated, no leading /.
func applyLayer(root *Node, r io.Reader, mediaType string, store BlobStore) error {
	return applyLayerFiltered(root, r, mediaType, store, nil)
}

func applyLayerFiltered(root *Node, r io.Reader, mediaType string, store BlobStore, skip func(string) bool) (retErr error) {
	// Large read buffer between the transport and the decompressor: on
	// GOOS=js every underlying Read is a JS promise round-trip, and zstd/
	// gzip issue small reads — unbuffered, a single layer costs hundreds
	// of thousands of event-loop hops and looks hung. Native path benefits
	// mildly too.
	r = bufio.NewReaderSize(r, layerReadBuffer)
	decoded := r
	var tr *tar.Reader
	switch {
	case strings.Contains(mediaType, "zstd"):
		zr, err := zstd.NewReader(r)
		if err != nil {
			return err
		}
		defer zr.Close()
		decoded = zr
		tr = tar.NewReader(zr)
	case strings.Contains(mediaType, "gzip"):
		gz, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		defer func() {
			if err := gz.Close(); retErr == nil {
				retErr = err
			}
		}()
		decoded = gz
		tr = tar.NewReader(gz)
	default:
		tr = tar.NewReader(r)
	}

	added := layerNodes{}
	links := boundLinks(root)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			links.restore(root)
			return finishLayer(decoded, r)
		}
		if err != nil {
			return err
		}
		if err := applyEntry(root, hdr, tr, store, skip, added, links); err != nil {
			return fmt.Errorf("%s: %w", hdr.Name, err)
		}
	}
}

// finishLayer runs only after successful tar application. Tar EOF can precede
// decoder EOF and transport EOF. Finish the decoder first so gzip/zstd trailer
// failures are visible, then the buffered raw stream so Blob.Close verifies the
// entire compressed digest and declared size. Both copies stream to Discard;
// an application/decoder/transport error returns without draining further.
func finishLayer(decoded, raw io.Reader) error {
	if _, err := io.Copy(io.Discard, decoded); err != nil {
		return fmt.Errorf("layer decoder completion: %w", err)
	}
	if _, err := io.Copy(io.Discard, raw); err != nil {
		return fmt.Errorf("layer blob completion: %w", err)
	}
	return nil
}

func splitClean(name string) []string {
	p := path.Clean("/" + name)
	if p == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(p, "/"), "/")
}

// dirOf walks (creating) to the parent of parts, returning it plus the
// final name component.
func dirOf(root *Node, parts []string) (*Node, string) {
	n := root
	for _, p := range parts[:len(parts)-1] {
		c, ok := n.Children[p]
		if !ok || c.Type != TypeDir {
			c = &Node{Type: TypeDir, Mode: 0o755, Children: map[string]*Node{}}
			n.Children[p] = c
		}
		n = c
	}
	return n, parts[len(parts)-1]
}

// layerNodes is the set of nodes the current layer has provided so far,
// including the parent directories of its entries. Whiteouts hide only content
// of lower layers, and the marker may come anywhere in the tar.
type layerNodes map[*Node]struct{}

// add records the node at parts and every directory above it.
func (l layerNodes) add(root *Node, parts []string) {
	n := root
	for _, p := range parts {
		n = n.Children[p]
		l[n] = struct{}{}
	}
}

// hideLower removes the lower-layer content of dir's child name: all of it, or
// only what lies below it when this layer provides the child itself.
func (l layerNodes) hideLower(dir *Node, name string) {
	child, ok := dir.Children[name]
	if !ok {
		return
	}
	if _, ok := l[child]; !ok {
		delete(dir.Children, name)
		return
	}
	l.hideLowerChildren(child)
}

func (l layerNodes) hideLowerChildren(dir *Node) {
	for name := range dir.Children {
		l.hideLower(dir, name)
	}
}

func applyEntry(root *Node, hdr *tar.Header, body io.Reader, store BlobStore, skip func(string) bool, added layerNodes, links linkSet) error {
	if skip != nil && hdr.Typeflag == tar.TypeReg && skip(strings.Trim(hdr.Name, "/")) {
		_, err := io.Copy(io.Discard, body)
		return err
	}
	node := &Node{Mode: hdr.Mode, UID: hdr.Uid, GID: hdr.Gid}
	if len(hdr.PAXRecords) > 0 {
		for k, v := range hdr.PAXRecords {
			if s, ok := strings.CutPrefix(k, "SCHILY.xattr."); ok {
				if node.Xattrs == nil {
					node.Xattrs = map[string][]byte{}
				}
				node.Xattrs[s] = []byte(v)
			}
		}
	}

	parts := splitClean(hdr.Name)
	if parts == nil {
		if hdr.Typeflag == tar.TypeDir {
			root.Mode = hdr.Mode
			root.UID, root.GID = hdr.Uid, hdr.Gid
			root.Xattrs = node.Xattrs
		}
		return nil
	}
	parent, name := dirOf(root, parts)

	if name == ".wh..wh..opq" {
		added.hideLowerChildren(parent)
		return nil
	}
	if strings.HasPrefix(name, ".wh.") {
		added.hideLower(parent, strings.TrimPrefix(name, ".wh."))
		return nil
	}

	switch hdr.Typeflag {
	case tar.TypeDir:
		if existing, ok := parent.Children[name]; ok && existing.Type == TypeDir {
			existing.Mode, existing.UID, existing.GID = hdr.Mode, hdr.Uid, hdr.Gid
			existing.Xattrs = node.Xattrs
			added.add(root, parts)
			return nil
		}
		node.Type = TypeDir
		node.Children = map[string]*Node{}
	case tar.TypeReg:
		ref, size, err := store.Put(body)
		if err != nil {
			return err
		}
		node.Type = TypeFile
		node.Ref = ref
		node.Size = size
	case tar.TypeSymlink:
		node.Type = TypeSymlink
		node.Target = hdr.Linkname
	case tar.TypeLink:
		node.Type = TypeHardlink
		node.Target = path.Clean("/" + hdr.Linkname)[1:]
		// Bind before the node replaces anything: the target may be its own name.
		links.bind(root, strings.Join(parts, "/"), node)
	case tar.TypeChar:
		node.Type = TypeChar
		node.Devmajor, node.Devminor = hdr.Devmajor, hdr.Devminor
	case tar.TypeBlock:
		node.Type = TypeBlock
		node.Devmajor, node.Devminor = hdr.Devmajor, hdr.Devminor
	case tar.TypeFifo:
		node.Type = TypeFifo
	default:
		return nil // pax headers etc. — already consumed by archive/tar
	}
	parent.Children[name] = node
	added.add(root, parts)
	return nil
}

// Lookup resolves a slash path inside the tree (no link following).
func (n *Node) Lookup(p string) *Node {
	cur := n
	for _, part := range splitClean(p) {
		if cur == nil || cur.Type != TypeDir {
			return nil
		}
		cur = cur.Children[part]
	}
	return cur
}

// Walk visits every node depth-first in sorted order — deterministic
// iteration is what makes two builds of the same image byte-identical.
func (n *Node) Walk(fn func(path string, node *Node) error) error {
	var rec func(prefix string, d *Node) error
	rec = func(prefix string, d *Node) error {
		names := make([]string, 0, len(d.Children))
		for name := range d.Children {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			c := d.Children[name]
			p := path.Join(prefix, name)
			if err := fn(p, c); err != nil {
				return err
			}
			if c.Type == TypeDir {
				if err := rec(p, c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return rec("", n)
}

// ── Stores ────────────────────────────────────────────────────────────────

// MemStore keeps bodies in memory. Fine for tests and small trees.
type MemStore struct {
	blobs [][]byte
}

func (s *MemStore) Put(r io.Reader) (string, int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", 0, err
	}
	s.blobs = append(s.blobs, b)
	return fmt.Sprintf("m%d", len(s.blobs)-1), int64(len(b)), nil
}

func (s *MemStore) Open(ref string) (io.ReadCloser, error) {
	var i int
	if _, err := fmt.Sscanf(ref, "m%d", &i); err != nil || i < 0 || i >= len(s.blobs) {
		return nil, fmt.Errorf("bad ref %q", ref)
	}
	return io.NopCloser(strings.NewReader(string(s.blobs[i]))), nil
}

// DirStore spills bodies to numbered files under dir — the native builds'
// store. Content lands with the invoking user's ownership; image ownership
// stays in the tree, applied by the squashfs writer, never by chown.
type DirStore struct {
	Dir string
	n   int
}

func (s *DirStore) Put(r io.Reader) (string, int64, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", 0, err
	}
	s.n++
	name := filepath.Join(s.Dir, fmt.Sprintf("b%08d", s.n))
	f, err := os.Create(name)
	if err != nil {
		return "", 0, err
	}
	size, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	return name, size, nil
}

func (s *DirStore) Open(ref string) (io.ReadCloser, error) {
	return os.Open(ref)
}

// ApplyTarOnto applies an uncompressed tar stream onto an existing tree with
// layer semantics: entries replace what is there, and OCI whiteouts
// (.wh.<name>, .wh..wh..opq) delete. It is how a caller layers extra files
// (for example a test harness's SSH key) over an already-assembled rootfs.
func ApplyTarOnto(root *Node, r io.Reader, store BlobStore) error {
	return applyLayer(root, r, "application/x-tar", store)
}

func ApplyTar(r io.Reader, store BlobStore) (*Node, error) {
	root := &Node{Type: TypeDir, Mode: 0o755, Children: map[string]*Node{}}
	if err := applyLayer(root, r, "application/x-tar", store); err != nil {
		return nil, err
	}
	return root, nil
}
