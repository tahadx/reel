package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RunWithTimeout runs a prepared command and kills it after timeout.
func RunWithTimeout(cmd *exec.Cmd, timeout time.Duration) bool {
	return RunWithTimeoutContext(context.Background(), cmd, timeout)
}

// RunWithTimeoutContext runs a prepared command until it exits, the context
// is cancelled, or the timeout expires.
func RunWithTimeoutContext(ctx context.Context, cmd *exec.Cmd, timeout time.Duration) bool {
	if err := cmd.Start(); err != nil {
		return false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err == nil
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-done
		return false
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
		return false
	}
}

// WorkPath is the hidden partial file a render writes before the rename.
func WorkPath(file, output string) string {
	ext := filepath.Ext(file)
	stem := strings.TrimSuffix(output, filepath.Ext(output))
	return stem + ".part." + strconv.Itoa(os.Getpid()) + ext
}

// RunFFmpeg runs an ffmpeg argument list with its output in the take log.
func RunFFmpeg(paths Paths, args []string) bool {
	return RunFFmpegContext(context.Background(), paths, args)
}

// RunFFmpegContext is RunFFmpeg with cancellation.
func RunFFmpegContext(ctx context.Context, paths Paths, args []string) bool {
	Log(paths, "finalize: ffmpeg "+strings.Join(args, " "))
	logFile, err := os.OpenFile(paths.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return false
	}
	defer logFile.Close()
	cmd := exec.Command("ffmpeg", args...)
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	return RunWithTimeoutContext(ctx, cmd, 10*time.Minute)
}

// ValidVideo reports a finished file with a video stream and a real duration.
func ValidVideo(file string) bool {
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	video, err := RunStdoutWithin(20*time.Second, "ffprobe",
		"-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_type", "-of", "csv=p=0", file,
	)
	if err != nil || !strings.Contains(video, "video") {
		return false
	}
	return DurationOf(file) > 0
}
