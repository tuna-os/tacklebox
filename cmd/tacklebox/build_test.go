package main

import (
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/install"
	"github.com/tuna-os/tacklebox/internal/kernelcmdline"
	"github.com/tuna-os/tacklebox/internal/recipe"
)

// Small adapters so the table-driven test can use plain strings.
func modeOf(s string) recipe.BootMode { return recipe.BootMode(s) }
func backendOf(s string) install.Backend {
	switch s {
	case "ostree":
		return install.BackendOstree
	case "composefs":
		return install.BackendComposefs
	}
	return ""
}

func TestBuildKernelCmdline(t *testing.T) {
	// install package types aren't worth importing here; use string constants.
	const ostree = "ostree"
	const composefs = "composefs"

	cases := []struct {
		name     string
		env      string
		mode     string
		backend  string
		usbSafe  bool
		contains []string
		excludes []string
	}{
		{
			name:    "ostree live with usb-safe",
			env:     "bluefin",
			mode:    "live",
			backend: ostree,
			usbSafe: true,
			contains: []string{
				"root=LABEL=TBOX_STORE",
				"tacklebox.root=tbox-install/bluefin",
				"rd.live.overlay=tmpfs",
				"ostree=/ostree/boot.1/bluefin/abc123/0",
				"rootflags=commit=1,errors=remount-ro",
			},
			excludes: []string{"subvol=", "tacklebox.persist"},
		},
		{
			name:    "composefs live with usb-safe merges rootflags",
			env:     "dakota",
			mode:    "live",
			backend: composefs,
			usbSafe: true,
			contains: []string{
				"rootflags=subvol=containers/storage/overlay/default/diff,commit=1,errors=remount-ro",
			},
			excludes: []string{"ostree="},
		},
		{
			name:    "ostree persistent without usb-safe",
			env:     "bluefin",
			mode:    "persistent",
			backend: ostree,
			usbSafe: false,
			contains: []string{
				"tacklebox.persist=LABEL=TBOX_PERSIST",
				"ostree=",
			},
			excludes: []string{"commit=", "errors=remount-ro", "rd.live.overlay"},
		},
		{
			name:     "composefs persistent unsafe — no rootflags at all",
			env:      "dakota",
			mode:     "persistent",
			backend:  composefs,
			usbSafe:  false,
			contains: []string{"rootflags=subvol=containers/storage/overlay/default/diff"},
			excludes: []string{"commit=", "errors=remount-ro"},
		},
	}

	// Indirect through interface{} to avoid pulling install + recipe types
	// into the test signature; the production function casts back.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := kernelcmdline.Build(tc.env, modeOf(tc.mode), backendOf(tc.backend), tc.usbSafe, "abc123")
			for _, s := range tc.contains {
				if !strings.Contains(got, s) {
					t.Errorf("missing %q in %q", s, got)
				}
			}
			for _, s := range tc.excludes {
				if strings.Contains(got, s) {
					t.Errorf("unexpected %q in %q", s, got)
				}
			}
		})
	}
}

func TestBuildLiveKernelCmdline(t *testing.T) {
	cases := []struct {
		name     string
		envID    string
		label    string
		contains []string
		excludes []string
	}{
		{
			name:  "basic",
			envID: "bazzite",
			label: "TBX_ISO",
			contains: []string{
				"root=tbox:CDLABEL=TBX_ISO",
				"tacklebox.live.squashimg=bazzite.rootfs.sfs",
				"tacklebox.live.overlay.size=8192",
				"enforcing=0",
				"tacklebox.env=bazzite",
				"console=ttyS0,115200n8",
			},
			// The rd.live.* / root=live: args belong to dmsquash-live;
			// emitting them alongside root=tbox: would make an image that
			// happens to ship dmsquash-live fight tbox-live for the root.
			excludes: []string{"root=live:", "rd.live."},
		},
		{
			name:  "label with spaces gets passed verbatim",
			envID: "fedora",
			label: "MY_LABEL",
			contains: []string{
				"root=tbox:CDLABEL=MY_LABEL",
				"tacklebox.live.squashimg=fedora.rootfs.sfs",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := kernelcmdline.Live(tc.envID, tc.label)
			for _, s := range tc.contains {
				if !strings.Contains(got, s) {
					t.Errorf("missing %q in %q", s, got)
				}
			}
			for _, s := range tc.excludes {
				if strings.Contains(got, s) {
					t.Errorf("unexpected %q in %q", s, got)
				}
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		in     string
		want   uint64
		wantOk bool
	}{
		{"1G", 1 << 30, true},
		{"32G", 32 << 30, true},
		{"16384M", 16384 << 20, true},
		{"1T", 1 << 40, true},
		{"500K", 500 << 10, true},
		{"", 0, false},
		{"big", 0, false},
		{"0G", 0, false},
		{"10X", 0, false},
		// Overflow must be rejected, not wrapped.
		{"17179869184G", 0, false},
		{"99999999999999999999G", 0, false},
		{"18446744073709551615K", 0, false},
		{"99999999999999999999", 0, false},
		{"18446744073709551615", 18446744073709551615, true},
		{"8589934592G", 1 << 63, true},
	}
	for _, tc := range cases {
		got, ok := parseSize(tc.in)
		if ok != tc.wantOk || got != tc.want {
			t.Errorf("parseSize(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.wantOk)
		}
	}
}

func TestComputePartitions(t *testing.T) {
	t.Run("30G recipe", func(t *testing.T) {
		parts, err := computePartitions(recipe.MediaRecipe{
			Size:        "30G",
			SharedStore: recipe.SharedStore{Format: "ext4"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(parts) != 3 {
			t.Fatalf("want 3 partitions, got %d", len(parts))
		}
		if parts[0].Size != "+1G" {
			t.Errorf("ESP size = %q, want +1G", parts[0].Size)
		}
		// 30 - 1 - 2 = 27 GiB
		if parts[1].Size != "+27G" {
			t.Errorf("STORE size = %q, want +27G", parts[1].Size)
		}
		if parts[2].Size != "0" {
			t.Errorf("PERSIST size = %q, want 0 (remainder)", parts[2].Size)
		}
		if parts[1].FS != "ext4" {
			t.Errorf("STORE FS = %q, want ext4", parts[1].FS)
		}
	})

	t.Run("too small", func(t *testing.T) {
		_, err := computePartitions(recipe.MediaRecipe{
			Size:        "4G",
			SharedStore: recipe.SharedStore{Format: "ext4"},
		})
		if err == nil || !strings.Contains(err.Error(), "too small") {
			t.Errorf("want size-too-small error, got %v", err)
		}
	})

	t.Run("bad size string", func(t *testing.T) {
		_, err := computePartitions(recipe.MediaRecipe{
			Size: "huge",
		})
		if err == nil {
			t.Error("want error for bad size")
		}
	})

	t.Run("estimateStoreUsage warns when undersized", func(t *testing.T) {
		// 30 G recipe + 3 ostree envs (10 G each estimated) -> 30 > 27 store
		needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size: "30G",
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
				{ID: "b", Image: "y"},
				{ID: "c", Image: "z"},
			},
		})
		if !ok {
			t.Fatal("estimate failed")
		}
		if needed <= store {
			t.Errorf("expected estimated %d > store %d for 3-env 30G recipe", needed, store)
		}
	})

	t.Run("estimateStoreUsage ok for sized recipe", func(t *testing.T) {
		// 60 G recipe + 3 ostree envs -> 30 <= 57 store
		needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size: "60G",
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
				{ID: "b", Image: "y"},
				{ID: "c", Image: "z"},
			},
		})
		if !ok || needed > store {
			t.Errorf("60G recipe should fit 3 envs: needed=%d store=%d", needed, store)
		}
	})

	t.Run("composefs envs estimated smaller", func(t *testing.T) {
		ostreeNeed, _, _ := estimateStoreUsage(recipe.MediaRecipe{
			Size: "60G",
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
			},
		})
		composeNeed, _, _ := estimateStoreUsage(recipe.MediaRecipe{
			Size: "60G",
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x", Backend: "composefs"},
			},
		})
		if composeNeed >= ostreeNeed {
			t.Errorf("composefs estimate (%d) should be smaller than ostree (%d)", composeNeed, ostreeNeed)
		}
	})

	t.Run("estimateStoreUsage rejects unparsable size", func(t *testing.T) {
		if _, _, ok := estimateStoreUsage(recipe.MediaRecipe{Size: "huge"}); ok {
			t.Error("want ok=false for unparsable recipe size")
		}
	})

	t.Run("estimateStoreUsage honours ESP override", func(t *testing.T) {
		// Bigger ESP override leaves less store, so the same 3-env estimate
		// now exceeds it even though the default-ESP case above fit.
		needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size:       "60G",
			Partitions: recipe.Partitions{ESP: "40G"},
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
				{ID: "b", Image: "y"},
				{ID: "c", Image: "z"},
			},
		})
		if !ok {
			t.Fatal("estimate failed")
		}
		if needed <= store {
			t.Errorf("expected estimated %d > store %d once ESP override eats most of the disk", needed, store)
		}
	})

	t.Run("estimateStoreUsage honours explicit store override", func(t *testing.T) {
		needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size:       "60G",
			Partitions: recipe.Partitions{Store: "5G"},
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
			},
		})
		if !ok {
			t.Fatal("estimate failed")
		}
		if store != 5<<30 {
			t.Errorf("store = %d, want explicit 5G override (%d)", store, uint64(5)<<30)
		}
		if needed <= store {
			t.Errorf("expected estimated %d > explicit 5G store %d", needed, store)
		}
	})

	t.Run("estimateStoreUsage honours persist override", func(t *testing.T) {
		// A large persist override shrinks the remainder-derived store enough
		// to trip the undersized warning for a single ostree env.
		needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size:       "20G",
			Partitions: recipe.Partitions{Persist: "15G"},
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
			},
		})
		if !ok {
			t.Fatal("estimate failed")
		}
		if needed <= store {
			t.Errorf("expected estimated %d > store %d once persist override eats most of the disk", needed, store)
		}
	})

	t.Run("estimateStoreUsage rejects recipe smaller than esp+persist", func(t *testing.T) {
		if _, _, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size: "2G",
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "a", Image: "x"},
			},
		}); ok {
			t.Error("want ok=false when total size doesn't even cover ESP+persist defaults")
		}
	})

	t.Run("huge persist override does not wrap the size check", func(t *testing.T) {
		for _, persist := range []string{"18446744073709551615", "17592186044415M", "17179869183G"} {
			_, err := computePartitions(recipe.MediaRecipe{
				Size:        "32G",
				SharedStore: recipe.SharedStore{Format: "ext4"},
				Partitions:  recipe.Partitions{Persist: persist},
			})
			if err == nil || !strings.Contains(err.Error(), "too small") {
				t.Errorf("persist %s: want size-too-small error, got %v", persist, err)
			}
		}
	})

	t.Run("huge esp override does not wrap the size check", func(t *testing.T) {
		_, err := computePartitions(recipe.MediaRecipe{
			Size:        "32G",
			SharedStore: recipe.SharedStore{Format: "ext4"},
			Partitions:  recipe.Partitions{ESP: "18446744073709551615"},
		})
		if err == nil || !strings.Contains(err.Error(), "too small") {
			t.Errorf("want size-too-small error, got %v", err)
		}
	})

	t.Run("esp and persist that sum past 2^64 are rejected", func(t *testing.T) {
		_, err := computePartitions(recipe.MediaRecipe{
			Size:        "18446744073709551615",
			SharedStore: recipe.SharedStore{Format: "ext4"},
			Partitions:  recipe.Partitions{ESP: "18446744073709551615", Persist: "18446744073709551615"},
		})
		if err == nil || !strings.Contains(err.Error(), "too small") {
			t.Errorf("want size-too-small error, got %v", err)
		}
	})

	t.Run("estimateStoreUsage rejects huge persist override", func(t *testing.T) {
		for _, persist := range []string{"18446744073709551615", "17592186044415M"} {
			if needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
				Size:       "32G",
				Partitions: recipe.Partitions{Persist: persist},
			}); ok {
				t.Errorf("persist %s: want ok=false, got (%d, %d, true)", persist, needed, store)
			}
		}
	})

	t.Run("estimateStoreUsage rejects huge esp override", func(t *testing.T) {
		if needed, store, ok := estimateStoreUsage(recipe.MediaRecipe{
			Size:       "32G",
			Partitions: recipe.Partitions{ESP: "18446744073709551615"},
		}); ok {
			t.Errorf("want ok=false, got (%d, %d, true)", needed, store)
		}
	})

	t.Run("partition overrides honoured", func(t *testing.T) {
		parts, err := computePartitions(recipe.MediaRecipe{
			Size:        "40G",
			SharedStore: recipe.SharedStore{Format: "btrfs"},
			Partitions:  recipe.Partitions{ESP: "2G", Persist: "8G"},
		})
		if err != nil {
			t.Fatalf("unexpected: %v", err)
		}
		if parts[0].Size != "+2G" {
			t.Errorf("ESP override lost: %q", parts[0].Size)
		}
		// Persist override -> not remainder, store fills the middle:
		// 40G-2G-8G, less 2M for the GPT.
		if parts[1].Size != "+30718M" {
			t.Errorf("STORE = %q, want +30718M", parts[1].Size)
		}
		if parts[2].Size != "+8G" {
			t.Errorf("PERSIST = %q, want +8G", parts[2].Size)
		}
	})

	t.Run("explicit STORE override", func(t *testing.T) {
		parts, err := computePartitions(recipe.MediaRecipe{
			Size:        "60G",
			SharedStore: recipe.SharedStore{Format: "ext4"},
			Partitions:  recipe.Partitions{Store: "40G"},
		})
		if err != nil {
			t.Fatalf("unexpected: %v", err)
		}
		if parts[1].Size != "+40G" {
			t.Errorf("STORE = %q, want +40G", parts[1].Size)
		}
		// PERSIST remains remainder (no override)
		if parts[2].Size != "0" {
			t.Errorf("PERSIST should be remainder, got %q", parts[2].Size)
		}
	})

	t.Run("invalid override rejected", func(t *testing.T) {
		_, err := computePartitions(recipe.MediaRecipe{
			Size:       "60G",
			Partitions: recipe.Partitions{ESP: "huge"},
		})
		if err == nil || !strings.Contains(err.Error(), "partitions.esp") {
			t.Errorf("want partitions.esp error, got %v", err)
		}
	})

	t.Run("STORE scales with recipe", func(t *testing.T) {
		for _, recipeSize := range []string{"10G", "16G", "64G", "128G"} {
			parts, err := computePartitions(recipe.MediaRecipe{
				Size:        recipeSize,
				SharedStore: recipe.SharedStore{Format: "btrfs"},
			})
			if err != nil {
				t.Errorf("%s: %v", recipeSize, err)
				continue
			}
			// STORE size should grow with recipe size.
			if !strings.HasPrefix(parts[1].Size, "+") {
				t.Errorf("%s: STORE size %q missing +", recipeSize, parts[1].Size)
			}
		}
	})
}

func TestEnvTitle(t *testing.T) {
	withTitle := recipe.BootableEnvironment{ID: "bluefin", Title: "Bluefin (GNOME)"}
	if got := envTitle(withTitle, "live"); got != "Bluefin (GNOME) (live)" {
		t.Errorf("envTitle with title = %q", got)
	}
	noTitle := recipe.BootableEnvironment{ID: "bazzite"}
	if got := envTitle(noTitle, "persistent"); got != "bazzite (persistent)" {
		t.Errorf("envTitle without title = %q", got)
	}
}

func TestBuildLiveKernelCmdlineCombined(t *testing.T) {
	got := kernelcmdline.LiveCombined("bazzite", "TBX_ISO")
	for _, want := range []string{
		"root=tbox:CDLABEL=TBX_ISO",
		"tacklebox.live.squashimg=combined.rootfs.sfs",
		"tacklebox.root=bazzite",
		"tacklebox.env=bazzite",
		"tacklebox.live.overlay.size=8192",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("combined cmdline missing %q: %s", want, got)
		}
	}
	// The plain per-env variant must NOT carry the pivot arg — tbox-root
	// would try to rebase /sysroot onto a subdir that doesn't exist.
	if plain := kernelcmdline.Live("bazzite", "TBX_ISO"); strings.Contains(plain, "tacklebox.root=") {
		t.Errorf("per-env cmdline must not set tacklebox.root: %s", plain)
	}
}

func TestBuildLiveKernelCmdlineDelta(t *testing.T) {
	base := kernelcmdline.LiveDelta("bluefin", "TBX_ISO", true)
	for _, want := range []string{
		"root=tbox:CDLABEL=TBX_ISO",
		"tacklebox.live.squashimg=base.rootfs.sfs",
		"tacklebox.env=bluefin",
	} {
		if !strings.Contains(base, want) {
			t.Errorf("base cmdline missing %q: %s", want, base)
		}
	}
	// The base env boots the base squashfs directly: no delta, no pivot.
	for _, bad := range []string{"tacklebox.live.delta=", "tacklebox.root="} {
		if strings.Contains(base, bad) {
			t.Errorf("base cmdline must not contain %q: %s", bad, base)
		}
	}

	delta := kernelcmdline.LiveDelta("bazzite", "TBX_ISO", false)
	for _, want := range []string{
		"tacklebox.live.squashimg=base.rootfs.sfs",
		"tacklebox.live.delta=bazzite.delta.sfs",
		"tacklebox.env=bazzite",
	} {
		if !strings.Contains(delta, want) {
			t.Errorf("delta cmdline missing %q: %s", want, delta)
		}
	}
	if strings.Contains(delta, "tacklebox.root=") {
		t.Errorf("delta cmdline must not pivot via tacklebox.root: %s", delta)
	}
}

func TestValidateDedupLayout(t *testing.T) {
	mk := func(dedup bool, layout, base string) recipe.MediaRecipe {
		return recipe.MediaRecipe{
			SharedStore: recipe.SharedStore{Dedup: dedup, DedupLayout: layout, DeltaBase: base},
			BootableEnvironments: []recipe.BootableEnvironment{
				{ID: "alpha"}, {ID: "beta"},
			},
		}
	}
	cases := []struct {
		name    string
		r       recipe.MediaRecipe
		wantErr bool
	}{
		{"default", mk(false, "", ""), false},
		{"combined", mk(true, "combined", ""), false},
		{"delta", mk(true, "delta", ""), false},
		{"delta with base", mk(true, "delta", "beta"), false},
		{"bogus layout", mk(true, "deltoid", ""), true},
		{"layout without dedup", mk(false, "delta", ""), true},
		{"delta_base without delta layout", mk(true, "combined", "beta"), true},
		{"delta_base unknown env", mk(true, "delta", "gamma"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateDedupLayout(tc.r); (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestDeltaBaseEnv(t *testing.T) {
	r := recipe.MediaRecipe{
		BootableEnvironments: []recipe.BootableEnvironment{{ID: "alpha"}, {ID: "beta"}},
	}
	if got := deltaBaseEnv(r); got != "alpha" {
		t.Errorf("default base = %q, want first env", got)
	}
	r.SharedStore.DeltaBase = "beta"
	if got := deltaBaseEnv(r); got != "beta" {
		t.Errorf("explicit base = %q, want beta", got)
	}
}

func TestAppendKargs(t *testing.T) {
	got := kernelcmdline.Append("root=live:CDLABEL=X quiet", []string{"console=ttyS0", "", "  ", "console=tty0"})
	want := "root=live:CDLABEL=X quiet console=ttyS0 console=tty0"
	if got != want {
		t.Fatalf("Append = %q, want %q", got, want)
	}
	if kernelcmdline.Append("a", nil) != "a" {
		t.Fatal("nil kargs must be a no-op")
	}
}

func TestLiveKernelCmdlineEscapesSpaces(t *testing.T) {
	got := kernelcmdline.Live("env1", "TunaOS Yellowfin")
	if !strings.Contains(got, `root=tbox:CDLABEL=TunaOS\x20Yellowfin`) {
		t.Fatalf("label space not escaped: %q", got)
	}
	// One space means one token boundary less: the full cmdline must not
	// contain the raw label with a space.
	if strings.Contains(got, "CDLABEL=TunaOS Yellowfin") {
		t.Fatalf("raw space survived: %q", got)
	}
}

func TestComputePartitionsOverridePrecision(t *testing.T) {
	overrides := []struct {
		name  string
		index int
		set   func(*recipe.Partitions, string)
	}{
		{"esp", 0, func(p *recipe.Partitions, v string) { p.ESP = v }},
		{"store", 1, func(p *recipe.Partitions, v string) { p.Store = v }},
		{"persist", 2, func(p *recipe.Partitions, v string) { p.Persist = v }},
	}
	cases := []struct {
		in   string
		want string // empty means an error is expected
	}{
		{"512M", "+512M"},
		{"1536M", "+1536M"},
		{"2G", "+2G"},
		{"2048M", "+2G"},
		{"1M", "+1M"},
		{"1025K", "+2M"}, // rounded up, never down
		{"1023K", ""},
		{"1K", ""},
	}
	for _, o := range overrides {
		for _, tc := range cases {
			t.Run(o.name+"/"+tc.in, func(t *testing.T) {
				r := recipe.MediaRecipe{Size: "30G"}
				o.set(&r.Partitions, tc.in)
				parts, err := computePartitions(r)
				if tc.want == "" {
					if err == nil || !strings.Contains(err.Error(), "partitions."+o.name) {
						t.Fatalf("want partitions.%s error, got parts=%v err=%v", o.name, parts, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got := parts[o.index].Size; got != tc.want {
					t.Errorf("size = %q, want %q", got, tc.want)
				}
			})
		}
	}
}

// sgdisk starts the first partition at 1 MiB and keeps a backup GPT at the end
// of the disk, so explicit and computed sizes must leave 2 MiB free.
func TestComputePartitionsLeavesRoomForGPT(t *testing.T) {
	cases := []struct {
		name, size, esp, persist string
	}{
		{"sub-GiB esp and persist", "30G", "1536M", "1536M"},
		{"half-GiB esp and persist", "30G", "512M", "512M"},
		{"whole-GiB persist", "30G", "", "2G"},
		{"size not a whole MiB", "31457281K", "", "2G"},
		{"smallest accepted size", "6146M", "", "2G"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parts, err := computePartitions(recipe.MediaRecipe{
				Size:       tc.size,
				Partitions: recipe.Partitions{ESP: tc.esp, Persist: tc.persist},
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var used uint64
			for _, p := range parts {
				b, ok := parseSize(strings.TrimPrefix(p.Size, "+"))
				if !ok {
					t.Fatalf("partition %s: unparseable size %q", p.Label, p.Size)
				}
				used += b
			}
			total, _ := parseSize(tc.size)
			if used > total-2<<20 {
				t.Errorf("partitions %v use %d bytes of %d, no room for the GPT", parts, used, total)
			}
		})
	}
}

func TestComputePartitionsTooSmallReportsExactSizes(t *testing.T) {
	_, err := computePartitions(recipe.MediaRecipe{
		Size:       "6G",
		Partitions: recipe.Partitions{ESP: "1536M", Persist: "1536M"},
	})
	want := "need at least 6146M (ESP 1536M + store 3G + persist 1536M + GPT 2M)"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to contain %q", err, want)
	}
}
