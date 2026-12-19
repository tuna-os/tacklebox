package main

// Tests for the DDI input fetcher (cmd/purebuild/ddi.go), which was 0%:
// local-dir artifact reads, sha256 verification, xz decompression, and the
// checksum-mismatch error path.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
	"github.com/tuna-os/tacklebox/internal/purefs"
)

func TestDdiFetcher_LocalDirRead(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte("abc"), 0o644)

	f := newDdiFetcher(dir)
	b, err := f.bytes("SHA256SUMS")
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	if string(b) != "abc" {
		t.Errorf("bytes = %q, want abc", b)
	}
}

func TestDdiFetcher_RejectsPlaintextHTTP(t *testing.T) {
	// SHA256SUMS is unsigned and travels the same channel as the artifacts,
	// so a plaintext source lets one attacker supply both sides of the
	// checksum comparison.
	f := newDdiFetcher("http://artifacts.example/snow")
	_, err := f.open("SHA256SUMS")
	if err == nil {
		t.Fatal("open over http://: expected a refusal")
	}
	if !strings.Contains(err.Error(), "https://") {
		t.Errorf("error should point at the supported forms, got: %v", err)
	}
}

func TestDdiFetcher_MissingFile(t *testing.T) {
	f := newDdiFetcher(t.TempDir())
	if _, err := f.bytes("nope"); err == nil {
		t.Fatal("bytes of missing file: expected error")
	}
}

func TestDdiFetcher_ToFileVerifiesSha(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("uki-image-bytes")
	os.WriteFile(filepath.Join(dir, "uki.efi"), payload, 0o644)
	sum := sha256.Sum256(payload)
	want := hex.EncodeToString(sum[:])

	f := newDdiFetcher(dir)
	dst := filepath.Join(t.TempDir(), "out.efi")
	if err := f.toFile("uki.efi", want, dst); err != nil {
		t.Fatalf("toFile: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Error("toFile wrote wrong bytes")
	}
}

func TestDdiFetcher_ToFileShaMismatch(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "uki.efi"), []byte("payload"), 0o644)

	f := newDdiFetcher(dir)
	dst := filepath.Join(t.TempDir(), "out.efi")
	err := f.toFile("uki.efi", "deadbeef", dst)
	if err == nil {
		t.Fatal("toFile with wrong sha: expected error")
	}
	if !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Errorf("error = %v, want sha256 mismatch", err)
	}
}

func TestDdiFetcher_ToFileEmptyShaSkipsVerify(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "uki.efi"), []byte("payload"), 0o644)

	f := newDdiFetcher(dir)
	dst := filepath.Join(t.TempDir(), "out.efi")
	if err := f.toFile("uki.efi", "", dst); err != nil {
		t.Fatalf("toFile with empty sha: %v", err)
	}
}

func ddiTestPE(sections map[string][]byte) []byte {
	var names []string
	for n := range sections {
		names = append(names, n)
	}
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	const (
		peOff      = 0x80
		optSize    = 240
		secHdrSize = 40
		align      = 512
	)
	headerEnd := peOff + 4 + 20 + optSize + len(names)*secHdrSize
	dataOff := (headerEnd + align - 1) / align * align

	var buf bytes.Buffer
	dos := make([]byte, peOff)
	dos[0], dos[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(dos[0x3c:], peOff)
	buf.Write(dos)
	buf.WriteString("PE\x00\x00")

	fh := make([]byte, 20)
	binary.LittleEndian.PutUint16(fh[0:], 0x8664)
	binary.LittleEndian.PutUint16(fh[2:], uint16(len(names)))
	binary.LittleEndian.PutUint16(fh[16:], optSize)
	binary.LittleEndian.PutUint16(fh[18:], 0x2002)
	buf.Write(fh)

	opt := make([]byte, optSize)
	binary.LittleEndian.PutUint16(opt[0:], 0x20b)
	binary.LittleEndian.PutUint32(opt[108:], 16)
	buf.Write(opt)

	off := dataOff
	var bodies [][]byte
	va := uint32(0x1000)
	for _, n := range names {
		body := sections[n]
		padded := (len(body) + align - 1) / align * align
		if padded == 0 {
			padded = align
		}
		hdr := make([]byte, secHdrSize)
		copy(hdr[0:8], n)
		binary.LittleEndian.PutUint32(hdr[8:], uint32(len(body)))
		binary.LittleEndian.PutUint32(hdr[12:], va)
		binary.LittleEndian.PutUint32(hdr[16:], uint32(padded))
		binary.LittleEndian.PutUint32(hdr[20:], uint32(off))
		buf.Write(hdr)
		pb := make([]byte, padded)
		copy(pb, body)
		bodies = append(bodies, pb)
		off += padded
		va += uint32(padded) + 0x1000
	}
	buf.Write(make([]byte, dataOff-buf.Len()))
	for _, b := range bodies {
		buf.Write(b)
	}
	return buf.Bytes()
}

func ddiTestErofs(t *testing.T, labelled bool) []byte {
	t.Helper()
	store := &oci.MemStore{}
	ref, _, err := store.Put(strings.NewReader("NAME=Snow\n"))
	if err != nil {
		t.Fatal(err)
	}
	root := &oci.Node{
		Type: oci.TypeDir,
		Mode: 0o755,
		Children: map[string]*oci.Node{
			"etc": {
				Type: oci.TypeDir,
				Mode: 0o755,
				Children: map[string]*oci.Node{
					"os-release": {Type: oci.TypeFile, Mode: 0o644, Ref: ref, Size: int64(len("NAME=Snow\n"))},
				},
			},
		},
	}
	if labelled {
		x := func(n *oci.Node, label string) {
			n.Xattrs = map[string][]byte{"security.selinux": []byte(label + "\x00")}
		}
		x(root, "system_u:object_r:root_t:s0")
		x(root.Children["etc"], "system_u:object_r:etc_t:s0")
		x(root.Children["etc"].Children["os-release"], "system_u:object_r:etc_t:s0")
	}
	var buf bytes.Buffer
	if err := purefs.WriteErofs(root, store, &buf, 0); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestBuildDdiSELinuxEnforcement(t *testing.T) {
	uki := ddiTestPE(map[string][]byte{
		".linux":   []byte("KERNEL-STUB"),
		".initrd":  []byte("07070100000000"),
		".cmdline": []byte("root=PARTUUID=x\x00"),
	})
	const (
		ukiName  = "snow-ab_1.0.0.efi"
		rootName = "snow-ab_1.0.0_11111111-2222-3333-4444-555555666666.root.raw"
	)
	for _, tc := range []struct {
		name           string
		labelled       bool
		permissive     bool
		wantPermissive bool
	}{
		{"labelled-enforcing", true, false, false},
		{"labelled-permissive-flag", true, true, true},
		{"unlabelled-permissive", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := t.TempDir()
			rootImg := ddiTestErofs(t, tc.labelled)
			if err := os.WriteFile(filepath.Join(src, ukiName), uki, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, rootName), rootImg, 0o644); err != nil {
				t.Fatal(err)
			}
			manifest := fmt.Sprintf("%s  %s\n%s  %s\n", shaHex(uki), ukiName, shaHex(rootImg), rootName)
			if err := os.WriteFile(filepath.Join(src, "SHA256SUMS"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			sdBoot := filepath.Join(t.TempDir(), "systemd-bootx64.efi")
			if err := os.WriteFile(sdBoot, []byte("MZ-SDBOOT"), 0o644); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "out.iso")
			if err := buildDdi(src, "snow-ab", "SNOW_LIVE", filepath.Join(t.TempDir(), "work"), out, "linux/amd64", sdBoot, tc.permissive); err != nil {
				t.Fatalf("buildDdi: %v", err)
			}
			isoBytes, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			start := bytes.Index(isoBytes, []byte("title SNOW_LIVE 1.0.0 (live)\n"))
			if start < 0 {
				t.Fatalf("missing DDI BLS entry in ISO")
			}
			rest := isoBytes[start:]
			if end := bytes.Index(rest, []byte("\n\x00")); end > 0 {
				rest = rest[:end]
			}
			entry := string(rest)
			if has := strings.Contains(entry, "enforcing=0"); has != tc.wantPermissive {
				t.Fatalf("labelled=%t permissive=%t: enforcing=0 present=%t, want %t in BLS entry:\n%s",
					tc.labelled, tc.permissive, has, tc.wantPermissive, entry)
			}
		})
	}
}
