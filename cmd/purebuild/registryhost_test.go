package main

import "testing"

func TestTrimRegistryHost(t *testing.T) {
	for _, tc := range []struct{ repo, registry, want string }{
		{"quay.io/org/name", "https://quay.io", "org/name"},
		{"org/name", "https://ghcr.io", "org/name"},
		{"quay.io/org/name", "https://relay.example", "quay.io/org/name"},
	} {
		if got := trimRegistryHost(tc.repo, tc.registry); got != tc.want {
			t.Errorf("trimRegistryHost(%q, %q) = %q, want %q", tc.repo, tc.registry, got, tc.want)
		}
	}
}
