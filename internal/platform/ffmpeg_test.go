package platform

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestRunWithTimeoutContextCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.Command("sleep", "5")
	cancel()

	start := time.Now()
	if RunWithTimeoutContext(ctx, cmd, 10*time.Second) {
		t.Fatal("RunWithTimeoutContext() = true, want false after cancellation")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancellation took %s, want under 2s", elapsed)
	}
}
