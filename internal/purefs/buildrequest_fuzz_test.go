package purefs

import "testing"

// FuzzParseBuildRequest feeds ParseBuildRequest the JSON a browser caller can
// supply. It may reject it, but it must not panic, and what it accepts must
// have its schema version and kind set and pass Validate. Run it with
// `just fuzz-buildrequest`.
func FuzzParseBuildRequest(f *testing.F) {
	for _, seed := range []string{
		// A curated target with pinned inputs.
		`{"schemaVersion":1,"kind":"build-request","image":"ghcr.io/tuna-os/sailfin:kde","target":{"variant":"sailfin","flavor":"kde","platform":"linux/amd64"},"resolvedInputs":{"platformManifestDigest":"sha256:1111111111111111111111111111111111111111111111111111111111111111"}}`,
		// A custom image that relies on the defaults.
		`{"customImage":true,"image":"fixture/boot:test","registry":"https://registry.invalid"}`,
		// A custom image with an installer kit.
		`{"customImage":true,"image":"example/custom-os:latest","resolvedInputs":{"platformManifestDigest":"sha256:1111111111111111111111111111111111111111111111111111111111111111"},"installerKit":{"source":"tuna-os/bonito:gnome","overlayDigest":"sha256:2222222222222222222222222222222222222222222222222222222222222222","baseDigest":"sha256:3333333333333333333333333333333333333333333333333333333333333333"}}`,
		// A curated live image with an installer payload.
		`{"image":"tuna-os/bonito:gnome","payload":{"image":"ghcr.io/ublue-os/silverblue-main:latest","platformManifestDigest":"sha256:1111111111111111111111111111111111111111111111111111111111111111"}}`,
		// Rejected: a custom image that claims a qualification or a target.
		`{"schemaVersion":1,"kind":"build-request","customImage":true,"image":"ghcr.io/example/custom-os:latest","qualificationId":"qual-fake-123"}`,
		`{"schemaVersion":1,"kind":"build-request","customImage":true,"image":"ghcr.io/example/custom-os:latest","target":{"variant":"flounder","flavor":"xfce","platform":"linux/amd64"}}`,
		`{"schemaVersion":1,"kind":"build-request","image":"quay.io/example/custom:tag","target":{"variant":"custom","flavor":"tag","platform":"linux/amd64"},"qualificationId":"qual-fake-456"}`,
		`{"schemaVersion":2,"image":"a:b"}`,
		`null`,
		``,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		req, err := ParseBuildRequest(data)
		if err != nil {
			return
		}
		if req.SchemaVersion != BuildRequestSchemaVersion {
			t.Errorf("accepted request has SchemaVersion %d, want %d", req.SchemaVersion, BuildRequestSchemaVersion)
		}
		if req.Kind != BuildRequestKind {
			t.Errorf("accepted request has Kind %q, want %q", req.Kind, BuildRequestKind)
		}
		if err := req.Validate(); err != nil {
			t.Errorf("accepted request fails Validate: %v", err)
		}
	})
}
