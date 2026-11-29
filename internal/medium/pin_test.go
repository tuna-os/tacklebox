package medium

import (
	"context"
	"strings"
	"testing"
)

func TestPinnedDigestVerifier(t *testing.T) {
	pin := "sha256:" + strings.Repeat("a", 64)
	other := "sha256:" + strings.Repeat("b", 64)
	ctx := context.Background()
	if err := (PinnedDigestVerifier{Digest: pin}).Verify(ctx, "ghcr.io/o/i@"+pin, pin, nil); err != nil {
		t.Fatalf("pinned manifest refused: %v", err)
	}
	for name, tc := range map[string]struct{ pin, subject, want string }{
		"other manifest": {pin, other, "does not match"},
		"tag only":       {"", pin, "not pinned"},
		"malformed pin":  {"sha256:zz", "sha256:zz", "pinned digest"},
	} {
		t.Run(name, func(t *testing.T) {
			err := (PinnedDigestVerifier{Digest: tc.pin}).Verify(ctx, "ghcr.io/o/i", tc.subject, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
}
