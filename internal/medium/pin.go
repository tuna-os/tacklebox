package medium

import (
	"context"
	"fmt"
)

// PinnedDigestVerifier authenticates an installer image by the manifest
// digest its caller already trusts: the browser engine, where the catalog
// that pins the digest comes from the same origin as the engine itself, so a
// Sigstore check there would add no independent trust (and does not fit the
// wasm size budget). It accepts only the pinned manifest. A tag-only ref has
// no pin and is refused.
type PinnedDigestVerifier struct {
	// Digest is the pinned manifest digest (sha256:<hex>).
	Digest string
}

func (v PinnedDigestVerifier) Verify(_ context.Context, ref, subject string, _ []byte) error {
	if v.Digest == "" {
		return fmt.Errorf("%s is not pinned by digest: pin it as name@sha256:... or skip verification explicitly", ref)
	}
	if err := checkDigest(v.Digest); err != nil {
		return fmt.Errorf("pinned digest %q: %w", v.Digest, err)
	}
	if subject != v.Digest {
		return fmt.Errorf("manifest digest %s of %s does not match the pinned %s", subject, ref, v.Digest)
	}
	return nil
}
