// Package purefs authors the media filesystems — EROFS live root, FAT ESP,
// ISO9660 — in pure Go (ADR: tunaOS docs/adr/0002-browser-iso-builder.md),
// replacing the mksquashfs / mkfs.fat+mcopy / xorriso shell-outs so the same
// code runs natively in CI and as WASM in the browser, without root:
// ownership and modes come from the oci.Node tree, never a real filesystem.
//
// EROFS rather than squashfs for the live root: every TunaOS variant's
// kernel ships erofs (composefs — how bootc systems boot — runs on it),
// go has no usable squashfs writer, and tbox-live mounts with -t auto.
// Uncompressed FLAT_PLAIN layout for now; LZ4 clusters are a follow-up.
package purefs

import (
	"encoding/binary"
	"fmt"
	"io"
	"path"
	"sort"

	"github.com/tuna-os/tacklebox/internal/oci"
)

// Format constants per Linux fs/erofs/erofs_fs.h (v6.8).
const (
	erofsMagic    = 0xe0f5e1e2
	erofsSBOffset = 1024
	blkBits       = 12
	blkSize       = 1 << blkBits
	slotSize      = 32 // compact inode

	// An inode with an SELinux label carries one shared xattr: a 12-byte
	// header and one 4-byte id after the inode. Every inode of a labelled
	// image takes two slots, so nid*slotSize stays its address.
	xattrIbodySize   = 16
	xattrIcount      = 2 // 1 + (xattrIbodySize-12)/4
	xattrIdxSecurity = 6 // EROFS_XATTR_INDEX_SECURITY
	selinuxXattr     = "security.selinux"

	ifmtDir     = 0o040000
	ifmtReg     = 0o100000
	ifmtSymlink = 0o120000
	ifmtChar    = 0o020000
	ifmtBlock   = 0o060000
	ifmtFifo    = 0o010000
)

var ftByType = map[oci.NodeType]byte{
	oci.TypeFile:    1,
	oci.TypeDir:     2,
	oci.TypeChar:    3,
	oci.TypeBlock:   4,
	oci.TypeFifo:    5,
	oci.TypeSymlink: 7,
}

// inode is the layout-resolved form of one filesystem object.
type inode struct {
	node     *oci.Node
	nid      uint64
	nlink    uint32
	size     int64
	blkAddr  uint32
	dirData  []byte // packed dirents (dirs only)
	linkData []byte // symlink target (symlinks only)
	children map[string]*inode
	parent   *inode
	xattrID  uint32 // shared xattr id; valid when label is set
	label    string
}

// WriteErofs streams an EROFS image of the rootfs tree to w. File bodies
// come from store one at a time, so peak memory stays at metadata scale.
// The output is deterministic for a given tree (sorted iteration, fixed
// build time), which is what makes browser and CI builds byte-identical.
func WriteErofs(root *oci.Node, store oci.BlobStore, w io.Writer, buildTime int64) error {
	// ── Pass 1: mirror the tree into inodes, resolving hardlinks to a
	// shared inode and packing directory payloads once nids are known.
	inodes := []*inode{}
	byPath := map[string]*inode{}

	var mirror func(prefix string, n *oci.Node, parent *inode) *inode
	mirror = func(prefix string, n *oci.Node, parent *inode) *inode {
		in := &inode{node: n, parent: parent}
		inodes = append(inodes, in)
		byPath[prefix] = in
		if n.Type == oci.TypeDir {
			in.children = map[string]*inode{}
			names := make([]string, 0, len(n.Children))
			for name := range n.Children {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				c := n.Children[name]
				if c.Type == oci.TypeHardlink {
					continue // second pass, after all targets exist
				}
				in.children[name] = mirror(path.Join(prefix, name), c, in)
			}
		}
		return in
	}
	rootIn := mirror("", root, nil)

	// Hardlinks: same inode object under another name.
	var linkHard func(prefix string, n *oci.Node, parent *inode) error
	linkHard = func(prefix string, n *oci.Node, parent *inode) error {
		names := make([]string, 0, len(n.Children))
		for name := range n.Children {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			c := n.Children[name]
			p := path.Join(prefix, name)
			switch c.Type {
			case oci.TypeHardlink:
				// Follow hardlink chains to the final target, since
				// byPath only has entries for non-hardlink nodes — a
				// hardlink-to-hardlink would never resolve (rpm uses
				// these; GNOME-OS-family images exercise them heavily).
				// After 8 hops we give up and drop the entry.
				// Targets may be any non-directory; a missing target
				// is logged and skipped rather than failing a long
				// build over one entry.
				targetPath := c.Target
				for hops := 0; hops < 8; hops++ {
					t, ok := byPath[targetPath]
					if !ok {
						fmt.Printf("!!! erofs: dropping hardlink %s -> %s (target missing)\n", p, targetPath)
						break
					}
					if t.node.Type != oci.TypeHardlink {
						if t.node.Type == oci.TypeDir {
							fmt.Printf("!!! erofs: dropping hardlink %s -> %s (target is directory)\n", p, targetPath)
						} else {
							parent.children[name] = t
						}
						break
					}
					targetPath = t.node.Target
				}
			case oci.TypeDir:
				if err := linkHard(p, c, byPath[p]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := linkHard("", root, rootIn); err != nil {
		return err
	}

	// Shared SELinux labels, in first-use order: the table stays small
	// (hundreds of contexts) however many files carry them. A hardlinked
	// inode keeps the label of the path that created it.
	var shared []byte
	ids := map[string]uint32{}
	for _, in := range inodes {
		in.label = string(in.node.Xattrs[selinuxXattr])
		if in.label == "" {
			continue
		}
		id, ok := ids[in.label]
		if !ok {
			id = uint32(len(shared) / 4)
			ids[in.label] = id
			shared = append(shared, byte(len("selinux")), xattrIdxSecurity)
			shared = binary.LittleEndian.AppendUint16(shared, uint16(len(in.label)))
			shared = append(shared, "selinux"...)
			shared = append(shared, in.label...)
			for len(shared)%4 != 0 {
				shared = append(shared, 0)
			}
		}
		in.xattrID = id
	}
	slots := 1
	if len(shared) > 0 {
		slots = 2
	}

	// Assign nids (slot indexes) in traversal order.
	for i, in := range inodes {
		in.nid = uint64(i * slots)
	}

	// nlink: dirs 2+subdirs; others = dirent references.
	for _, in := range inodes {
		if in.node.Type == oci.TypeDir {
			n := uint32(2)
			for _, c := range in.children {
				if c.node.Type == oci.TypeDir {
					n++
				}
			}
			in.nlink = n
		}
	}
	for _, in := range inodes {
		if in.node.Type != oci.TypeDir {
			continue
		}
		for _, c := range in.children {
			if c.node.Type != oci.TypeDir {
				c.nlink++
			}
		}
	}
	for _, in := range inodes {
		if in.nlink == 0 {
			in.nlink = 1
		}
	}

	// Sizes + payloads.
	for _, in := range inodes {
		switch in.node.Type {
		case oci.TypeDir:
			data, size, err := packDirents(in)
			if err != nil {
				return err
			}
			in.dirData = data
			in.size = size
		case oci.TypeFile:
			in.size = in.node.Size
		case oci.TypeSymlink:
			in.linkData = []byte(in.node.Target)
			in.size = int64(len(in.linkData))
		}
	}

	// ── Layout: block 0 (superblock) | inode slots | shared xattrs | data.
	metaBlk := uint32(1)
	metaBlocks := uint32((len(inodes)*slots*slotSize + blkSize - 1) / blkSize)
	xattrBlk := metaBlk + metaBlocks
	metaBlocks += uint32((len(shared) + blkSize - 1) / blkSize)
	next := metaBlk + metaBlocks
	for _, in := range inodes {
		if in.size > 0 {
			in.blkAddr = next
			next += uint32((in.size + blkSize - 1) / blkSize)
		}
	}
	totalBlocks := next

	// ── Emit. Superblock + inode table are small; stream data blocks.
	head := make([]byte, int(metaBlk+metaBlocks)*blkSize)
	sb := head[erofsSBOffset:]
	le := binary.LittleEndian
	le.PutUint32(sb[0:], erofsMagic)
	sb[12] = blkBits
	le.PutUint16(sb[14:], uint16(rootIn.nid))
	le.PutUint64(sb[16:], uint64(len(inodes)))
	le.PutUint64(sb[24:], uint64(buildTime))
	le.PutUint32(sb[36:], totalBlocks)
	le.PutUint32(sb[40:], metaBlk)
	if len(shared) > 0 {
		le.PutUint32(sb[44:], xattrBlk)
		copy(head[int(xattrBlk)*blkSize:], shared)
	}
	copy(sb[64:], "tunaos-live")
	sb[88] = blkBits // dirblkbits

	for _, in := range inodes {
		off := int(metaBlk)*blkSize + int(in.nid)*slotSize
		mode := uint16(in.node.Mode & 0o7777)
		switch in.node.Type {
		case oci.TypeDir:
			mode |= ifmtDir
		case oci.TypeFile:
			mode |= ifmtReg
		case oci.TypeSymlink:
			mode = ifmtSymlink | 0o777
		case oci.TypeChar:
			mode |= ifmtChar
		case oci.TypeBlock:
			mode |= ifmtBlock
		case oci.TypeFifo:
			mode |= ifmtFifo
		}
		b := head[off:]
		le.PutUint16(b[0:], 0) // compact | FLAT_PLAIN
		le.PutUint16(b[4:], mode)
		// Compact inodes have 16-bit nlink, uid and gid: refuse rather than
		// truncate (uid 65536 would become root).
		for _, f := range []struct {
			name  string
			value int64
		}{{"nlink", int64(in.nlink)}, {"uid", int64(in.node.UID)}, {"gid", int64(in.node.GID)}} {
			if f.value < 0 || f.value > 0xffff {
				return fmt.Errorf("nid %d: %s %d does not fit in compact inode", in.nid, f.name, f.value)
			}
		}
		le.PutUint16(b[6:], uint16(in.nlink))
		if in.size > 0xffffffff {
			return fmt.Errorf("file too large for compact inode: %d", in.size)
		}
		le.PutUint32(b[8:], uint32(in.size))
		if in.node.Type == oci.TypeChar || in.node.Type == oci.TypeBlock {
			le.PutUint32(b[16:], uint32(in.node.Devmajor<<8|in.node.Devminor&0xff|(in.node.Devminor&^0xff)<<12))
		} else {
			le.PutUint32(b[16:], in.blkAddr)
		}
		if in.label != "" {
			le.PutUint16(b[2:], xattrIcount)
			b[slotSize+4] = 1 // h_shared_count
			le.PutUint32(b[slotSize+12:], in.xattrID)
		}
		le.PutUint32(b[20:], uint32(in.nid+1)) // i_ino (stat only)
		le.PutUint16(b[24:], uint16(in.node.UID))
		le.PutUint16(b[26:], uint16(in.node.GID))
	}
	if _, err := w.Write(head); err != nil {
		return err
	}

	// Data blocks in nid order (matches blkAddr assignment above).
	pad := make([]byte, blkSize)
	for _, in := range inodes {
		if in.size == 0 {
			continue
		}
		var written int64
		switch in.node.Type {
		case oci.TypeDir:
			nw, err := w.Write(in.dirData)
			if err != nil {
				return err
			}
			written = int64(nw)
		case oci.TypeSymlink:
			nw, err := w.Write(in.linkData)
			if err != nil {
				return err
			}
			written = int64(nw)
		case oci.TypeFile:
			r, err := store.Open(in.node.Ref)
			if err != nil {
				return fmt.Errorf("nid %d: %w", in.nid, err)
			}
			written, err = io.Copy(w, r)
			r.Close()
			if err != nil {
				return err
			}
			if written != in.size {
				return fmt.Errorf("nid %d: size drifted (%d != %d)", in.nid, written, in.size)
			}
		}
		if rem := written % blkSize; rem != 0 {
			if _, err := w.Write(pad[:blkSize-rem]); err != nil {
				return err
			}
		}
	}
	return nil
}

// packDirents packs a directory's entries (incl. "." and "..") into
// self-contained 4K blocks: dirent array first, then names; nameoff is
// block-relative. Returns the padded bytes and the exact used size (the
// kernel derives the final name's length from the inode size).
func packDirents(in *inode) ([]byte, int64, error) {
	type ent struct {
		name string
		nid  uint64
		ft   byte
	}
	list := []ent{
		{".", in.nid, 2},
		{"..", parentNid(in), 2},
	}
	names := make([]string, 0, len(in.children))
	for name := range in.children {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		c := in.children[name]
		list = append(list, ent{name, c.nid, ftByType[c.node.Type]})
	}
	sort.Slice(list, func(a, b int) bool { return list[a].name < list[b].name })

	var blocks [][]byte
	var lastUsed int
	i := 0
	for i < len(list) {
		k, used := 0, 0
		for i+k < len(list) {
			need := 12 + len(list[i+k].name)
			if used+need > blkSize {
				break
			}
			used += need
			k++
		}
		if k == 0 {
			return nil, 0, fmt.Errorf("name too long: %s", list[i].name)
		}
		blk := make([]byte, blkSize)
		nameOff := 12 * k
		for j := 0; j < k; j++ {
			e := list[i+j]
			binary.LittleEndian.PutUint64(blk[12*j:], e.nid)
			binary.LittleEndian.PutUint16(blk[12*j+8:], uint16(nameOff))
			blk[12*j+10] = e.ft
			copy(blk[nameOff:], e.name)
			nameOff += len(e.name)
		}
		blocks = append(blocks, blk)
		lastUsed = nameOff
		i += k
	}
	if len(blocks) == 0 {
		return nil, 0, nil
	}
	out := make([]byte, 0, len(blocks)*blkSize)
	for _, b := range blocks {
		out = append(out, b...)
	}
	return out, int64((len(blocks)-1)*blkSize + lastUsed), nil
}

func parentNid(in *inode) uint64 {
	if in.parent != nil {
		return in.parent.nid
	}
	return in.nid
}

// ErofsRootHasSELinux reports whether an EROFS image's root inode carries a
// security.selinux extended attribute (inline or in the shared xattr table).
// Non-EROFS inputs return false, nil so callers can treat unlabelled or
// non-EROFS roots conservatively.
func ErofsRootHasSELinux(r io.ReaderAt) (bool, error) {
	const sbLen = 128
	var sb [sbLen]byte
	if err := readAtExact(r, sb[:], erofsSBOffset); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return false, nil
		}
		return false, err
	}
	le := binary.LittleEndian
	if le.Uint32(sb[0:4]) != erofsMagic {
		return false, nil
	}
	blkszbits := sb[12]
	if blkszbits < 9 || blkszbits > 16 {
		return false, fmt.Errorf("erofs: invalid blkszbits %d", blkszbits)
	}
	blkSize := int64(1) << blkszbits
	rootNid := le.Uint16(sb[14:16])
	metaBlk := le.Uint32(sb[40:44])
	xattrBlk := le.Uint32(sb[44:48])

	inodeOff := int64(metaBlk)*blkSize + int64(rootNid)*slotSize
	var ino [4]byte
	if err := readAtExact(r, ino[:], inodeOff); err != nil {
		return false, fmt.Errorf("erofs: read root inode: %w", err)
	}
	icount := int(le.Uint16(ino[2:4]))
	if icount == 0 {
		return false, nil
	}
	inodeSize := int64(32)
	if le.Uint16(ino[0:2])&1 != 0 {
		inodeSize = 64
	}
	ibodySize := 12 + (icount-1)*4
	ibody := make([]byte, ibodySize)
	if err := readAtExact(r, ibody, inodeOff+inodeSize); err != nil {
		return false, fmt.Errorf("erofs: read root xattrs: %w", err)
	}
	sharedCount := int(ibody[4])
	if 12+sharedCount*4 > ibodySize {
		return false, fmt.Errorf("erofs: truncated xattr ibody")
	}
	for i := 0; i < sharedCount; i++ {
		if xattrBlk == 0 {
			return false, fmt.Errorf("erofs: shared xattr referenced with xattr_blkaddr=0")
		}
		id := le.Uint32(ibody[12+i*4:])
		off := int64(xattrBlk)*blkSize + int64(id)*4
		var hdr [4]byte
		if err := readAtExact(r, hdr[:], off); err != nil {
			return false, fmt.Errorf("erofs: read shared xattr: %w", err)
		}
		nameLen := int(hdr[0])
		if hdr[1] == xattrIdxSecurity && nameLen == len("selinux") && le.Uint16(hdr[2:4]) > 0 {
			var name [len("selinux")]byte
			if err := readAtExact(r, name[:], off+4); err != nil {
				return false, fmt.Errorf("erofs: read shared xattr name: %w", err)
			}
			if string(name[:]) == "selinux" {
				return true, nil
			}
		}
	}
	for pos := 12 + sharedCount*4; pos+4 <= ibodySize; {
		nameLen := int(ibody[pos])
		nameIdx := ibody[pos+1]
		valSize := int(le.Uint16(ibody[pos+2 : pos+4]))
		if pos+4+nameLen > ibodySize {
			return false, fmt.Errorf("erofs: truncated inline xattr")
		}
		if nameIdx == xattrIdxSecurity && nameLen == len("selinux") && valSize > 0 && string(ibody[pos+4:pos+4+nameLen]) == "selinux" {
			return true, nil
		}
		pos += (4 + nameLen + valSize + 3) &^ 3
	}
	return false, nil
}

func readAtExact(r io.ReaderAt, p []byte, off int64) error {
	for len(p) > 0 {
		n, err := r.ReadAt(p, off)
		p = p[n:]
		off += int64(n)
		if err != nil {
			if err == io.EOF && len(p) == 0 {
				return nil
			}
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}
