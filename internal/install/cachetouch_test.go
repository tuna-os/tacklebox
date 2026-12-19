package install

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTouchCacheHitRefreshesMtime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "entry.img")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	touchCacheHit(p)
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(fi.ModTime()) > time.Minute {
		t.Fatalf("mtime not refreshed: %v", fi.ModTime())
	}
}

func TestTouchCacheHitIgnoresErrors(t *testing.T) {
	touchCacheHit(filepath.Join(t.TempDir(), "missing")) // must not panic or fail
}
