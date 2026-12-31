package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuna-os/tacklebox/internal/recipe"
)

// An env ID becomes a path component under tbox-install/ and EFI/, both of
// which are deleted as root. These IDs would widen or redirect that delete.
func TestRecipeLoadingRejectsBadEnvIDs(t *testing.T) {
	for name, ids := range map[string][]string{
		"empty":     {""},
		"dot":       {"."},
		"dotdot":    {".."},
		"separator": {"a/b"},
		"duplicate": {"a", "a"},
	} {
		t.Run(name, func(t *testing.T) {
			r := recipe.MediaRecipe{Size: "32G"}
			for _, id := range ids {
				r.BootableEnvironments = append(r.BootableEnvironments, baseTestEnv(id))
			}
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "recipe.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			check := func(cmd string, err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), "env id") {
					t.Errorf("%s: err = %v, want an env id rejection", cmd, err)
				}
			}
			m := newMockRunner(t)
			// The target does not exist, so update cannot get past the recipe.
			check("update", runUpdate(updateCmd, []string{path, filepath.Join(t.TempDir(), "missing.img")}))
			_, err = loadRecipe(path)
			check("add", err)
			_, _, err = loadBuildRecipe(path)
			check("build", err)
			if len(m.calls) != 0 {
				t.Errorf("commands ran: %v", m.calls)
			}
		})
	}
}

func TestUpdateEnvBootcRefusesBadEnvID(t *testing.T) {
	for _, id := range []string{"", ".", ".."} {
		t.Run("id="+id, func(t *testing.T) {
			m := newMockRunner(t)
			storeMount := t.TempDir()
			keep := filepath.Join(storeMount, "tbox-install", "keep")
			mustMkdirAll(t, keep)

			env := baseTestEnv(id)
			r := recipe.MediaRecipe{BootableEnvironments: []recipe.BootableEnvironment{env}}
			track := func(_ string, fn func() error) error { return fn() }

			if err := updateEnvBootc(env, r, storeMount, t.TempDir(), track); err == nil {
				t.Error("expected an error")
			}
			if m.anyCallContains("rm -rf") {
				t.Errorf("delete ran: %v", m.calls)
			}
			if _, err := os.Stat(keep); err != nil {
				t.Errorf("other env is gone: %v", err)
			}
		})
	}
}

func TestMediaSubpathRefusesBadComponents(t *testing.T) {
	base := t.TempDir()
	mustMkdirAll(t, filepath.Join(base, "tbox-install"))
	for _, name := range []string{"", ".", "..", "a/b"} {
		// The second case puts the bad component after a missing one.
		for _, rel := range [][]string{{"tbox-install", name}, {"missing", name}} {
			if got, err := mediaSubpath(base, rel...); err == nil {
				t.Errorf("mediaSubpath(%q) = %q, want an error", rel, got)
			}
		}
	}
}
