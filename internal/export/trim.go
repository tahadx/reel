package export

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// firstGOPHasDiscard reports whether the capture's first GOP is marked for
// discard, which means the pre-trim frames have to be rebuilt.
func firstGOPHasDiscard(file string) bool {
	out, err := platform.RunStdoutWithin(20*time.Second, "ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-read_intervals", "%+0.2",
		"-show_entries", "packet=flags",
		"-of", "csv=p=0",
		file,
	)
	return err == nil && strings.Contains(out, "D")
}

// videoKeyframes lists a take's keyframe times in seconds.
func videoKeyframes(file string) ([]float64, bool) {
	out, err := platform.RunStdoutWithin(120*time.Second, "ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-skip_frame", "nokey",
		"-show_entries", "frame=pts_time",
		"-of", "csv=p=0",
		file,
	)
	if err != nil {
		return nil, false
	}
	var times []float64
	for _, line := range strings.Split(out, "\n") {
		text := strings.TrimRight(strings.TrimSpace(line), ",")
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || !platform.Finite(value) || value < 0 {
			continue
		}
		times = append(times, value)
	}
	sort.Float64s(times)
	deduped := times[:0]
	for _, value := range times {
		if len(deduped) > 0 && math.Abs(deduped[len(deduped)-1]-value) < 1e-4 {
			continue
		}
		deduped = append(deduped, value)
	}
	if len(deduped) == 0 {
		return nil, false
	}
	return deduped, true
}

// trimSplit is where a take with a discard-marked first GOP can hand over to a
// stream copy: the first keyframe after the trim. ok=false means re-encoding
// the whole take is simpler (a very short take, or no keyframe data).
func trimSplit(sourceEnd, trim float64, keyframes []float64) (float64, bool) {
	split := 0.0
	found := false
	for _, key := range keyframes {
		if key > trim+0.005 {
			split = key
			found = true
			break
		}
	}
	if !found {
		return 0, false
	}
	if split > trim+0.05 && split < sourceEnd-0.05 {
		return split, true
	}
	return 0, false
}

// concatQuote anchors a concat list entry to an absolute path and escapes the
// single quotes the demuxer uses for quoting.
func concatQuote(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = path
	}
	return strings.ReplaceAll(absolute, "'", "'\\''")
}

// trimmedSave trims a discard-marked take without re-encoding the whole video.
//
// The first GOP has to be rebuilt because the capture marks the pre-trim
// frames for discard. Re-encoding just the stretch up to the next keyframe
// gives a clean start; everything after it is stream-copied from the raw
// capture and joined with the processed audio in one pass.
func (s *Service) trimmedSave(ctx context.Context, file, work string, trim float64, filter string, audioPresent bool) bool {
	sourceEnd := platform.DurationOf(file)
	if sourceEnd <= trim+0.1 {
		return false
	}
	keyframes, ok := videoKeyframes(file)
	if !ok {
		return false
	}
	split, ok := trimSplit(sourceEnd, trim, keyframes)
	if !ok {
		return false
	}

	name := strings.TrimSuffix(filepath.Base(work), filepath.Ext(work))
	if name == "" {
		name = "reel-save"
	}
	dir := filepath.Join(filepath.Dir(work), "."+name+"-parts")
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}

	head := filepath.Join(dir, "head.mp4")
	headArgs := []string{
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-ss", fmt.Sprintf("%.3f", trim),
		"-i", file,
		"-t", fmt.Sprintf("%.3f", split-trim),
		"-map", "0:v:0",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "20",
		"-pix_fmt", "yuv420p",
		"-an",
		head,
	}
	if !platform.RunFFmpegContext(ctx, s.paths, headArgs) {
		_ = os.RemoveAll(dir)
		return false
	}

	list := fmt.Sprintf(
		"file '%s'\nfile '%s'\ninpoint %.3f\noutpoint %.3f\n",
		concatQuote(head),
		concatQuote(file),
		split,
		sourceEnd,
	)
	listPath := filepath.Join(dir, "segments.txt")
	if err := os.WriteFile(listPath, []byte(list), 0o644); err != nil {
		_ = os.RemoveAll(dir)
		return false
	}

	audioPath := ""
	if audioPresent {
		candidate := filepath.Join(dir, "audio.m4a")
		args := []string{
			"-y",
			"-hide_banner",
			"-loglevel", "error",
			"-ss", fmt.Sprintf("%.3f", trim),
			"-i", file,
			"-vn",
			"-af", filter,
			"-c:a", "aac",
			"-b:a", "192k",
			"-ar", "48000",
			candidate,
		}
		if platform.RunFFmpegContext(ctx, s.paths, args) {
			audioPath = candidate
		} else {
			s.logf("finalize: trimmed save could not process audio; saving video only")
		}
	}

	args := []string{
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-f", "concat",
		"-safe", "0",
		"-i", listPath,
	}
	if audioPath != "" {
		args = append(args,
			"-i", audioPath,
			"-map", "0:v:0",
			"-map", "1:a:0",
			"-c", "copy",
		)
	} else {
		args = append(args,
			"-map", "0:v:0",
			"-c", "copy",
			"-an",
		)
	}
	if filepath.Ext(work) == ".mp4" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, work)
	ok = platform.RunFFmpegContext(ctx, s.paths, args)
	_ = os.RemoveAll(dir)
	return ok
}

// savedNotificationArgv is the saved-take toast. Clicking the card runs the
// first action, Open, like Omarchy's own recorder. --with appends the take to
// every action, so Open keeps the player flags it needs and Cut gets the bare
// path.
func savedNotificationArgv(title, minutes, preview, file string) []string {
	if strings.TrimSpace(title) == "" {
		title = "Recording saved"
	}
	args := []string{title, minutes, "-t", "10000"}
	if preview != "" {
		args = append(args, "--image", preview)
	}
	args = append(args,
		"--action", "Open", "mpv", "--force-window=yes", "--",
		"--action", "Cut", "omacut",
	)
	args = append(args, "--with", file)
	return args
}

// audioFilter trims the first frame, mutes the PipeWire pop, optionally
// reduces microphone noise, and normalizes the audio.
func audioFilter(noiseCancellation bool) string {
	filter := "volume=enable='lt(t,0.4)':volume=0,afade=t=in:st=0.4:d=0.05"
	if noiseCancellation {
		// Opt-in and only requested for takes that captured the microphone.
		// Denoise before loudnorm so the normalizer measures clean speech.
		filter += ",afftdn=nf=-30"
	}
	filter += ",loudnorm=I=-14:TP=-1.5:LRA=11"
	return filter
}

// finalizeVideo trims the first frame, mutes the PipeWire pop, optionally
// reduces microphone noise, normalizes the audio, and either stream-copies the
// video or re-encodes it. The source is left untouched until the finished file
// has been validated and moved into place.
func (s *Service) finalizeVideo(ctx context.Context, file string, trimStart float64, output string, noiseCancellation bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !platform.IsRegularFile(file) {
		return errors.New("recording is missing")
	}
	ext := strings.TrimPrefix(filepath.Ext(file), ".")
	work := platform.WorkPath(file, output)

	needsVideoReencode := firstGOPHasDiscard(file)

	audioPresent := platform.HasAudioStream(file)
	srcDuration := platform.DurationOf(file)
	trim := "0.1"
	if trimStart > 0 {
		trim = fmt.Sprintf("%.3f", trimStart)
	}
	if srcDuration > 0 && srcDuration < 0.8 {
		s.logf("finalize: short take (%vs), dropping audio", srcDuration)
		audioPresent = false
		if srcDuration < 0.4 {
			trim = "0"
		}
	}

	filter := audioFilter(noiseCancellation)

	// A capture whose first GOP carries discard flags needs a rebuilt head, but
	// re-encoding the whole video made long takes spend minutes in the save
	// pass. Rebuild only the head and stream-copy the rest.
	ok := false
	if needsVideoReencode {
		trimValue, err := strconv.ParseFloat(trim, 64)
		if err != nil {
			trimValue = 0
		}
		saved := s.trimmedSave(ctx, file, work, trimValue, filter, audioPresent)
		if saved && platform.ValidVideo(work) {
			ok = true
		} else {
			platform.RemoveQuiet(work)
			s.logf("finalize: trimmed save failed for %s; re-encoding the whole take", file)
		}
	}

	attempt := func(useAudio bool) bool {
		args := []string{
			"-y",
			"-ss", trim,
			"-i", file,
		}
		if needsVideoReencode {
			args = append(args,
				"-c:v", "libx264",
				"-preset", "veryfast",
				"-crf", "20",
				"-pix_fmt", "yuv420p",
			)
		} else {
			args = append(args, "-c:v", "copy")
		}
		if useAudio {
			args = append(args,
				"-af", filter,
				"-c:a", "aac",
				"-b:a", "192k",
				"-ar", "48000",
			)
		} else {
			args = append(args, "-an")
		}
		if ext == "mp4" {
			args = append(args, "-movflags", "+faststart")
		}
		args = append(args, work)
		return platform.RunFFmpegContext(ctx, s.paths, args)
	}

	if !ok {
		ok = attempt(audioPresent)
		if !ok && audioPresent {
			s.logf("finalize: retrying without audio for %s", file)
			ok = attempt(false)
		}
	}

	if ok && platform.ValidVideo(work) {
		if err := os.Rename(work, output); err != nil {
			return fmt.Errorf("cannot move the finished take to %s: %w", output, err)
		}
		return nil
	}
	platform.RemoveQuiet(work)
	reason := "ffmpeg failed"
	if ok {
		reason = "output failed validation"
	}
	s.logf("finalize: %s for %s", reason, file)
	return errors.New("the final pass failed")
}

// quarantineBeforeSave moves a countdown capture aside before the save pass.
// Split out so the denied-rename path is testable without running ffmpeg.
func (s *Service) quarantineBeforeSave(file, output string, trimStart float64, quarantined bool) (string, string, bool, error) {
	// A capture that already has its own .capture name is out of history and
	// away from the take name, so it needs no second move. An empty output is
	// the legacy in-place caller.
	staged := output != "" && file != output
	if quarantined || staged || trimStart <= 0 || platform.IsUntrimmed(file) {
		return file, output, quarantined, nil
	}
	capture, err := state.QuarantineCaptureLedger(s.paths, file)
	if err == nil {
		return capture, file, true, nil
	}
	message := fmt.Sprintf(
		"The countdown capture could not be quarantined before saving: %v. "+
			"The original file is kept at %s and withheld from history and sharing "+
			"until it can be moved aside.",
		err, file,
	)
	// A save runs beside the recorder now. Only touch a state that has no live
	// take; a recording must never lose its state to a stale save error.
	current := state.LoadStateOrIdle(s.paths).Status
	if current == state.StatusIdle || current == state.StatusFinalizing {
		_ = state.SaveState(s.paths, state.LoadStateOrIdle(s.paths).IdleKeepingCapture(message))
	}
	s.notify("critical", message)
	return file, output, quarantined, errors.New(message)
}
