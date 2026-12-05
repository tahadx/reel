package platform

import (
	"strconv"
	"strings"
	"time"
)

// HasAudioStream probes a media file for an audio track.
func HasAudioStream(file string) bool {
	out, err := RunStdoutWithin(20*time.Second, "ffprobe",
		"-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_type", "-of", "csv=p=0", file,
	)
	return err == nil && strings.Contains(out, "audio")
}

// DurationOf probes a media file's duration in seconds.
func DurationOf(file string) float64 {
	out, err := RunStdoutWithin(20*time.Second, "ffprobe",
		"-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", file,
	)
	if err != nil {
		return 0
	}
	line, _, _ := strings.Cut(out, "\n")
	value, err := strconv.ParseFloat(strings.TrimSpace(line), 64)
	if err != nil {
		return 0
	}
	return value
}
