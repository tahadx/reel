package platform

import (
	"context"
	"errors"
	"testing"
)

func TestRunContextCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := RunContext(ctx, "sleep", "5"); !errors.Is(err, context.Canceled) {
		t.Fatalf("RunContext() error = %v, want context.Canceled", err)
	}
}
