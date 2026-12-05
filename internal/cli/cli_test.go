package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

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
