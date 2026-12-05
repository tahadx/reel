package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveOutputDirFollowsTheDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_VIDEOS_DIR", "")
	videos := filepath.Join(home, "Videos")
	legacy := filepath.Join(videos, "Reel")
	current := filepath.Join(videos, "reel")

	if got := DefaultOutputDir(); got != current {
		t.Fatalf("DefaultOutputDir() = %q, want %q", got, current)
	}
	if got := LegacyOutputDir(); got != legacy {
		t.Fatalf("LegacyOutputDir() = %q, want %q", got, legacy)
	}

	// Nothing on disk: the current default wins.
	if got := ResolveOutputDir(""); got != current {
		t.Fatalf("empty setting = %q, want %q", got, current)
	}

	// The old folder still holds the history while the rename is pending.
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ResolveOutputDir(""); got != legacy {
		t.Fatalf("pending empty setting = %q, want %q", got, legacy)
	}
	if got := ResolveOutputDir(legacy); got != legacy {
		t.Fatalf("pending old default = %q, want %q", got, legacy)
	}
	if got := ResolveOutputDir("~/Videos/Reel"); got != legacy {
		t.Fatalf("pending ~ default = %q, want %q", got, legacy)
	}

	// Once the current folder exists too, the history reads it.
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ResolveOutputDir(""); got != current {
		t.Fatalf("migrated empty setting = %q, want %q", got, current)
	}
	if got := ResolveOutputDir(legacy); got != current {
		t.Fatalf("migrated old default = %q, want %q", got, current)
	}

	// A custom folder is the user's choice.
	custom := filepath.Join(home, "Takes")
	if got := ResolveOutputDir(custom); got != custom {
		t.Fatalf("custom setting = %q, want %q", got, custom)
	}
}
