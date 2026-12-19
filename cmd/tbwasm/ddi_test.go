//go:build js && wasm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall/js"
	"testing"

	"github.com/tuna-os/tacklebox/internal/oci"
	"github.com/tuna-os/tacklebox/internal/purefs"
)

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

type ddiHTTPFixture struct {
	files map[string][]byte
}

func (f *ddiHTTPFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "ddi.invalid" || req.Method != http.MethodGet {
		return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL)
	}
	name := strings.TrimPrefix(req.URL.Path, "/")
	data, ok := f.files[name]
	if !ok {
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("not found")),
			Request:    req,
		}, nil
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(data)),
		Request:    req,
	}, nil
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestDdiIsoSELinuxEnforcement(t *testing.T) {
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
		wantPermissive bool
	}{
		{"labelled-erofs-drops-enforcing-0", true, false},
		{"unlabelled-erofs-keeps-enforcing-0", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observedAPIsOnce.Do(registerAPIs)
			_ = js.Global().Call("eval", observedOPFSShim)
			prev := http.DefaultClient
			rootImg := ddiTestErofs(t, tc.labelled)
			manifest := fmt.Sprintf("%s  %s\n%s  %s\n", shaHex(uki), ukiName, shaHex(rootImg), rootName)
			http.DefaultClient = &http.Client{Transport: &ddiHTTPFixture{files: map[string][]byte{
				"SHA256SUMS": []byte(manifest),
				ukiName:      uki,
				rootName:     rootImg,
			}}}
			defer func() {
				_, _ = observedAwait(t, js.Global().Call("tboxResetAsync"))
				http.DefaultClient = prev
			}()

			sdboot := []byte("MZ-SDBOOT")
			jsSdboot := js.Global().Get("Uint8Array").New(len(sdboot))
			js.CopyBytesToJS(jsSdboot, sdboot)
			opts := js.Global().Get("Object").New()
			opts.Set("base", "https://ddi.invalid")
			opts.Set("stem", "snow-ab")
			opts.Set("label", "SNOW_LIVE")
			opts.Set("sdboot", jsSdboot)

			var iso bytes.Buffer
			sink := js.FuncOf(func(_ js.Value, args []js.Value) any {
				chunk := make([]byte, args[0].Get("length").Int())
				js.CopyBytesToGo(chunk, args[0])
				iso.Write(chunk)
				return nil
			})
			defer sink.Release()

			observedMustResolve(t, js.Global().Call("tboxBuildDdiIso", opts, sink))
			isoBytes := iso.Bytes()
			start := bytes.Index(isoBytes, []byte("title SNOW_LIVE 1.0.0 (live)\n"))
			if start < 0 {
				t.Fatalf("missing DDI BLS entry in ISO (%d bytes)", len(isoBytes))
			}
			rest := isoBytes[start:]
			end := bytes.Index(rest, []byte("\n\x00"))
			if end > 0 {
				rest = rest[:end]
			}
			entry := string(rest)
			has := strings.Contains(entry, "enforcing=0")
			if has != tc.wantPermissive {
				t.Fatalf("labelled=%t: enforcing=0 present=%t, want %t in BLS entry:\n%s",
					tc.labelled, has, tc.wantPermissive, entry)
			}
		})
	}
}
