package muse

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProfileCleanupHandlesLateChromiumWrites(t *testing.T) {
	root := t.TempDir()
	abandoned := filepath.Join(root, "abandoned")
	saved := filepath.Join(root, "saved")
	write := func(profile string) {
		dir := filepath.Join(profile, "Default", "Cache")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "state"), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(abandoned)
	write(saved)
	var waits int
	err := removeClosedProfile(abandoned, func(time.Duration) {
		waits++
		if waits <= 2 {
			write(abandoned)
		}
	})
	if err != nil || waits != 3 {
		t.Fatalf("cleanup: %v, checks: %d", err, waits)
	}
	if _, err = os.Stat(abandoned); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("abandoned cache remains")
	}
	if _, err = os.Stat(filepath.Join(saved, "Default", "Cache", "state")); err != nil {
		t.Fatal("other profile changed")
	}
}

func TestProfileCleanupBoundedOnRepeatedWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "abandoned")
	var total time.Duration
	err := removeClosedProfile(path, func(delay time.Duration) {
		total += delay
		if total > 2*time.Second {
			t.Fatal("retry budget exceeded")
		}
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil || total == 0 {
		t.Fatal("cleanup did not retry")
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing final removal")
	}
}
