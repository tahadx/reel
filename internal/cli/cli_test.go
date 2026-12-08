package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestReplayStartRejectsAnUnsupportedFrameRate(t *testing.T) {
	engine := &Engine{Paths: platform.ForTest(t.TempDir())}
	root := NewRootCmd(engine, "9.9.9")
	var out bytes.Buffer
	root.SetArgs([]string{"replay", "start", "--fps", "24"})
	root.SetOut(&out)
	root.SetErr(&out)

	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "30, 60, or 120") {
		t.Fatalf("Execute() = %v, want an unsupported frame rate error", err)
	}
}

func TestRootCmdVersion(t *testing.T) {
	engine := &Engine{Paths: platform.ForTest(t.TempDir())}

	root := NewRootCmd(engine, "9.9.9")
	var out bytes.Buffer
	root.SetArgs([]string{"--version"})
	root.SetOut(&out)
	root.SetErr(&out)

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() = %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "reel 9.9.9" {
		t.Errorf("version output = %q, want %q", got, "reel 9.9.9")
	}
}
