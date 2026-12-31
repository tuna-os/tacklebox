package main

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/tuna-os/tacklebox/internal/blockdev"
	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/recipe"
)

// validateDedupLayout validates shared-store policy before the orchestrator
// starts any privileged or expensive build work.
func validateDedupLayout(r recipe.MediaRecipe) error {
	switch r.SharedStore.DedupLayout {
	case "", "combined", "delta":
	default:
		return fmt.Errorf("shared_store.dedup_layout %q: must be \"combined\" or \"delta\"", r.SharedStore.DedupLayout)
	}
	if r.SharedStore.DedupLayout != "" && !r.SharedStore.Dedup {
		return fmt.Errorf("shared_store.dedup_layout is set but dedup is false")
	}
	if r.SharedStore.DeltaBase != "" {
		if r.SharedStore.DedupLayout != "delta" {
			return fmt.Errorf("shared_store.delta_base is only meaningful with dedup_layout \"delta\"")
		}
		for _, env := range r.BootableEnvironments {
			if env.ID == r.SharedStore.DeltaBase {
				return nil
			}
		}
		return fmt.Errorf("shared_store.delta_base %q does not name a bootable environment", r.SharedStore.DeltaBase)
	}
	return nil
}

// deltaBaseEnv resolves the delta layout base environment after validation.
func deltaBaseEnv(r recipe.MediaRecipe) string {
	if r.SharedStore.DeltaBase != "" {
		return r.SharedStore.DeltaBase
	}
	return r.BootableEnvironments[0].ID
}

const (
	espBytes     uint64 = 1 << 30 // 1 GiB
	persistBytes uint64 = 2 << 30 // 2 GiB reserved at the end
	// Minimum store size we'll accept. Anything smaller can't hold even a
	// single bootc deployment.
	minStoreBytes uint64 = 3 << 30 // 3 GiB
	// Space for the GPT: sgdisk starts the first partition at 1 MiB and
	// keeps a backup table at the end of the disk.
	gptReserveBytes uint64 = 2 << 20 // 2 MiB
)

// computePartitions derives the disk layout from the recipe's total size,
// honouring any per-partition overrides in recipe.Partitions. STORE defaults
// to total - ESP - PERSIST so larger recipes automatically get larger
// shared stores.
func computePartitions(r recipe.MediaRecipe) ([]blockdev.Partition, error) {
	total, ok := parseSize(r.Size)
	if !ok {
		return nil, fmt.Errorf("unrecognised size %q in recipe", r.Size)
	}

	// Resolve sizes: explicit override -> parsed bytes; otherwise default.
	resolve := func(field, def string, defBytes uint64) (string, uint64, error) {
		if field == "" {
			return def, defBytes, nil
		}
		b, ok := parseSize(field)
		if !ok {
			return "", 0, fmt.Errorf("invalid partition size %q", field)
		}
		// Re-emit in sgdisk +SIZE form, in MiB unless the value is a whole
		// number of GiB. The returned byte count matches the emitted size.
		const mib = 1 << 20
		if b < mib {
			return "", 0, fmt.Errorf("partition size %q is below the 1 MiB minimum", field)
		}
		// Round up to a whole MiB. A value too close to the uint64 limit to
		// round is left alone; the size check below rejects it.
		if rounded, fits := addSizes(b, mib-1); fits {
			b = rounded / mib * mib
		}
		return "+" + formatSize(b), b, nil
	}

	espSpec, esp, err := resolve(r.Partitions.ESP, "+1G", espBytes)
	if err != nil {
		return nil, fmt.Errorf("partitions.esp: %w", err)
	}
	persistSpec, persist, err := resolve(r.Partitions.Persist, "", persistBytes)
	if err != nil {
		return nil, fmt.Errorf("partitions.persist: %w", err)
	}
	// Persist defaults to "0" (remainder) when no override; with override
	// we pin its size explicitly and let STORE float instead.
	persistIsRemainder := r.Partitions.Persist == ""

	// STORE: explicit override > computed remainder.
	var storeSpec string
	if r.Partitions.Store != "" {
		storeSpec, _, err = resolve(r.Partitions.Store, "", 0)
		if err != nil {
			return nil, fmt.Errorf("partitions.store: %w", err)
		}
	} else {
		// Sized so persist gets its target as remainder. A pinned persist
		// needs the GPT reserved here; a remainder persist absorbs it.
		var reserve uint64
		if !persistIsRemainder {
			reserve = gptReserveBytes
		}
		need, fits := addSizes(esp, persist, minStoreBytes, reserve)
		if !fits || total < need {
			detail := fmt.Sprintf("ESP %s + store %s + persist %s",
				formatSize(esp), formatSize(minStoreBytes), formatSize(persist))
			if reserve > 0 {
				detail += " + GPT " + formatSize(reserve)
			}
			return nil, fmt.Errorf("recipe size %s is too small: need at least %s (%s)",
				r.Size, formatSize(need), detail)
		}
		store := total - esp - persist - reserve
		if persistIsRemainder {
			// Whole GiB; persist takes what is left over.
			store = store >> 30 << 30
		} else {
			store = store >> 20 << 20
		}
		storeSpec = "+" + formatSize(store)
	}

	parts := []blockdev.Partition{
		{Number: 1, Label: "TBOX_ESP", Size: espSpec, Type: "ef00", FS: "vfat"},
		{Number: 2, Label: "TBOX_STORE", Size: storeSpec, Type: "8300", FS: r.SharedStore.Format},
	}
	// Persist is "0" (= sgdisk "use rest of disk") only when no override.
	if persistIsRemainder {
		parts = append(parts, blockdev.Partition{Number: 3, Label: "TBOX_PERSIST", Size: "0", Type: "8300", FS: "ext4"})
	} else {
		parts = append(parts, blockdev.Partition{Number: 3, Label: "TBOX_PERSIST", Size: persistSpec, Type: "8300", FS: "ext4"})
	}
	return parts, nil
}

// Rough per-env disk usage estimates (observed empirically — see commit
// notes). Treat anything without an explicit backend as ostree (the larger
// number) so we err on the side of warning.
const (
	ostreeEnvBytes    uint64 = 10 << 30
	composefsEnvBytes uint64 = 5 << 30
)

// estimateStoreUsage returns (estimated bytes needed, store bytes available,
// ok). If the recipe is malformed it returns ok=false and the caller skips
// the pre-flight warning.
func estimateStoreUsage(r recipe.MediaRecipe) (uint64, uint64, bool) {
	// Mirror computePartitions' sizing logic so the warning matches what
	// the build will actually create.
	total, ok := parseSize(r.Size)
	if !ok {
		return 0, 0, false
	}
	esp := espBytes
	if r.Partitions.ESP != "" {
		if b, ok := parseSize(r.Partitions.ESP); ok {
			esp = b
		}
	}
	var store uint64
	if r.Partitions.Store != "" {
		if b, ok := parseSize(r.Partitions.Store); ok {
			store = b
		}
	} else {
		persist := persistBytes
		if r.Partitions.Persist != "" {
			if b, ok := parseSize(r.Partitions.Persist); ok {
				persist = b
			}
		}
		if used, fits := addSizes(esp, persist); !fits || total <= used {
			return 0, 0, false
		}
		store = total - esp - persist
	}

	// We treat unknown / empty backend as ostree to match the DetectBackend
	// fallback bias and to err on the side of warning more (ostree estimate
	// is larger than composefs).
	var needed uint64
	for _, e := range r.BootableEnvironments {
		if e.Backend == string(install.BackendComposefs) {
			needed += composefsEnvBytes
		} else {
			needed += ostreeEnvBytes
		}
	}
	return needed, store, true
}

// allComposefs reports whether every bootable environment uses the composefs
// backend. When true and the recipe has offline_payloads, the orchestrator
// can use the VFS embed path (tuna-os/tacklebox#92).
func allComposefs(r recipe.MediaRecipe) bool {
	if len(r.BootableEnvironments) == 0 {
		return false
	}
	for _, env := range r.BootableEnvironments {
		backend := install.Backend(env.Backend)
		if backend == "" {
			// Auto-detect: treat as non-composefs for safety.
			return false
		}
		if backend != install.BackendComposefs {
			return false
		}
	}
	return true
}

// addSizes sums byte counts. ok is false when the sum does not fit in a
// uint64, in which case the returned sum is saturated at math.MaxUint64
// rather than wrapped, so callers can still print it.
func addSizes(sizes ...uint64) (sum uint64, ok bool) {
	for _, n := range sizes {
		var carry uint64
		sum, carry = bits.Add64(sum, n, 0)
		if carry != 0 {
			return math.MaxUint64, false
		}
	}
	return sum, true
}

// formatSize renders a byte count in the form parseSize and sgdisk accept: in
// GiB when it is a whole number of GiB, otherwise in MiB.
func formatSize(b uint64) string {
	if b%(1<<30) == 0 {
		return fmt.Sprintf("%dG", b>>30)
	}
	return fmt.Sprintf("%dM", b>>20)
}

// parseSize accepts forms like "32G", "16384M", "1T", "500K" (decimal G=2^30 here
// to match `truncate -s` conventions).
func parseSize(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	unit := uint64(1)
	digits := s
	switch s[len(s)-1] {
	case 'K', 'k':
		unit = 1 << 10
		digits = s[:len(s)-1]
	case 'M', 'm':
		unit = 1 << 20
		digits = s[:len(s)-1]
	case 'G', 'g':
		unit = 1 << 30
		digits = s[:len(s)-1]
	case 'T', 't':
		unit = 1 << 40
		digits = s[:len(s)-1]
	}
	var n uint64
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
		hi, lo := bits.Mul64(n, 10)
		sum, carry := bits.Add64(lo, uint64(c-'0'), 0)
		if hi != 0 || carry != 0 {
			return 0, false
		}
		n = sum
	}
	if n == 0 {
		return 0, false
	}
	hi, size := bits.Mul64(n, unit)
	if hi != 0 {
		return 0, false
	}
	return size, true
}
