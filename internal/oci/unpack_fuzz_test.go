package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"testing"
)

const (
	// A short compressed input can expand enormously, so the input is capped
	// well below what the fuzzing engine would generate.
	fuzzMaxInput = 16 << 10
	// Total body bytes one input may store.
	fuzzMaxStored = 1 << 20
)

// boundedMemStore is a MemStore with a total size budget. MemStore reads a
// body whole, and a sparse tar header or a compressed layer can declare a body
// of many GiB in a few bytes; without the budget the fuzzer would only ever
// report that the test process ran out of memory.
type boundedMemStore struct {
	MemStore
	left int64
}

func (s *boundedMemStore) Put(r io.Reader) (string, int64, error) {
	ref, n, err := s.MemStore.Put(io.LimitReader(r, s.left+1))
	if err != nil {
		return "", 0, err
	}
	if n > s.left {
		return "", 0, errors.New("fuzz store budget exceeded")
	}
	s.left -= n
	return ref, n, nil
}

// FuzzApplyTar feeds arbitrary layer blobs, plain and compressed, through the
// layer unpacker. Run it with `just fuzz`.
func FuzzApplyTar(f *testing.F) {
	// The production buffer costs a 4 MiB allocation per call, which limits
	// fuzzing to a handful of executions per second.
	defer func(n int) { layerReadBuffer = n }(layerReadBuffer)
	layerReadBuffer = 4 << 10

	const (
		plain = iota
		gzipped
		zstded
		encodings
	)
	for _, entries := range [][]tarEntry{
		overlayLower(),
		overlayUpper(),
		append(overlayLower(), overlayUpper()...),
		{ // xattrs, remaining node types and names that need cleaning
			{hdr: tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o700}},
			{hdr: tar.Header{Name: "../bin/ping", Typeflag: tar.TypeReg, PAXRecords: map[string]string{"SCHILY.xattr.security.capability": "\x01\x02"}}, body: []byte("ping")},
			{hdr: tar.Header{Name: "bin/ping/under-file", Typeflag: tar.TypeLink, Linkname: "../../bin/ping"}},
			{hdr: tar.Header{Name: "loop", Typeflag: tar.TypeSymlink, Linkname: "loop"}},
			{hdr: tar.Header{Name: "dev/sda", Typeflag: tar.TypeBlock, Devmajor: 8}},
			{hdr: tar.Header{Name: "run/fifo", Typeflag: tar.TypeFifo}},
			{hdr: tar.Header{Name: ".wh.", Typeflag: tar.TypeReg}},
			{hdr: tar.Header{Name: ".wh..wh..opq", Typeflag: tar.TypeReg}},
		},
	} {
		raw := tarLayer(f, entries)
		f.Add(raw, uint8(plain))
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		if _, err := zw.Write(raw); err != nil {
			f.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			f.Fatal(err)
		}
		f.Add(gz.Bytes(), uint8(gzipped))
		f.Add(zstdLayer(f, entries), uint8(zstded))
	}

	f.Fuzz(func(t *testing.T, data []byte, encoding uint8) {
		if len(data) > fuzzMaxInput {
			t.Skip()
		}
		store := &boundedMemStore{left: fuzzMaxStored}
		var root *Node
		var err error
		switch encoding % encodings {
		case plain:
			root, err = ApplyTar(bytes.NewReader(data), store)
		case gzipped:
			root = completionRoot()
			err = applyLayer(root, bytes.NewReader(data), "application/vnd.oci.image.layer.v1.tar+gzip", store)
		case zstded:
			root = completionRoot()
			err = applyLayer(root, bytes.NewReader(data), "application/vnd.oci.image.layer.v1.tar+zstd", store)
		}
		if err != nil {
			return
		}

		// Walk terminates exactly when no node is reachable twice: a cycle
		// would revisit one, and this stops the walk there.
		seen := map[*Node]bool{root: true}
		err = root.Walk(func(p string, n *Node) error {
			if n == nil {
				t.Fatalf("%q: nil node", p)
			}
			if seen[n] {
				t.Fatalf("%q: node reached twice", p)
			}
			seen[n] = true
			switch n.Type {
			case TypeDir:
				if n.Children == nil {
					t.Fatalf("%q: directory without a children map", p)
				}
			case TypeFile:
				body, err := store.Open(n.Ref)
				if err != nil {
					t.Fatalf("%q: %v", p, err)
				}
				size, err := io.Copy(io.Discard, body)
				if err != nil || size != n.Size {
					t.Fatalf("%q: body is %d bytes (err %v), node says %d", p, size, err, n.Size)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
