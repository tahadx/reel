package media

import (
	"context"
	"os/exec"
	"strconv"
	"time"

	"github.com/tahadx/reel/internal/platform"
)

// MakePreview renders a thumbnail from a take.
func MakePreview(ctx context.Context, file, preview string, seek float64) bool {
	if !platform.IsRegularFile(file) {
		return false
	}
	cmd := exec.Command("ffmpeg",
		"-y", "-ss", strconv.FormatFloat(seek, 'f', 3, 64), "-i", file,
		"-frames:v", "1", "-q:v", "3", preview, "-loglevel", "error",
	)
	cmd.Stdin = nil
	return platform.RunWithTimeoutContext(ctx, cmd, 120*time.Second)
}
