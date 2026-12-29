package recorder

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/process"
	"github.com/tahadx/reel/internal/state"
)

// ReplayService owns the long-lived gpu-screen-recorder process that keeps the
// last few seconds in a rolling buffer. It never writes a take until the user
// asks for one, then hands the saved file to the ordinary save pass.
type ReplayService struct {
	paths    platform.Paths
	recorder *Service
	export   *export.Service
}

func NewReplay(paths platform.Paths, recorder *Service, exportSvc *export.Service) *ReplayService {
	return &ReplayService{paths: paths, recorder: recorder, export: exportSvc}
}

// ReplayArgs carries the explicit flags for `reel replay start`. A nil pointer
// means the stored setting wins.
type ReplayArgs struct {
	Target  *string
	Seconds *int64
	Storage *string
	FPS     *int64
}

func (s *ReplayService) logf(format string, args ...any) {
	platform.Log(s.paths, fmt.Sprintf(format, args...))
}

func (s *ReplayService) notify(urgency, message string) {
	platform.Notify("Reel", message, urgency)
}

// Start arms the replay buffer, restarting an armed buffer when its length,
// storage, or monitor changed. It is idempotent for the same settings.
func (s *ReplayService) Start(ctx context.Context, args ReplayArgs) (string, error) {
	if !platform.ToolAvailable("gpu-screen-recorder") {
		message := "The replay buffer needs gpu-screen-recorder. The CPU fallback cannot keep a rolling buffer."
		return "", s.failStart(message)
	}

	settings := resolveSettings(s.paths, StartArgs{})
	seconds := settings.ReplayLengthSeconds()
	if args.Seconds != nil {
		seconds = min(max(*args.Seconds, 2), 3600)
	}
	storage := settings.ReplayStorageValue()
	if args.Storage != nil {
		storage = replayStorageValue(*args.Storage)
	}
	fps, err := replayFrames(settings, args.FPS)
	if err != nil {
		s.logf("replay: %s", err)
		// A live buffer keeps its record: a bad option must not make an armed
		// encoder look stopped while it is still running.
		if current, ok := state.LoadReplay(s.paths); ok && current.Armed && platform.Alive(current.PID) {
			return "", err
		}
		return "", s.failStart(err.Error())
	}
	signature := replaySignature(settings, fps)

	rawTarget := "focused"
	if args.Target != nil && strings.TrimSpace(*args.Target) != "" {
		rawTarget = strings.TrimSpace(*args.Target)
	}
	choice, err := s.recorder.ResolveTarget(rawTarget)
	if err != nil {
		return "", s.failStart(err.Error())
	}
	if choice.Kind != "monitor" {
		return "", s.failStart("The replay buffer can only capture a monitor. Choose a monitor and try again.")
	}

	if current, ok := state.LoadReplay(s.paths); ok && current.Armed {
		if platform.Alive(current.PID) {
			if current.Seconds == seconds && current.Storage == storage &&
				current.Target == choice.Target && current.Signature == signature {
				return "", nil
			}
			s.logf("replay: settings changed, restarting the buffer")
			s.stopProcess(current)
		} else {
			state.ClearReplay(s.paths)
		}
	}
	// A start interrupted after spawning the encoder leaves a pid but no
	// record. Stop that process before adding a second buffer.
	if pid, ok := platform.ReadPID(s.paths.ReplayPID); ok && pid > 0 && platform.Alive(pid) {
		s.logf("replay: stopping an untracked buffer pid=%d", pid)
		s.stopProcess(state.ReplayState{PID: pid})
	}

	if err := prepareOutputDir(settings.OutputDir); err != nil {
		return "", s.failStart(err.Error())
	}
	staging := replayStagingDir(settings.OutputDir)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", s.failStart(fmt.Sprintf("Cannot create the replay buffer folder %s: %v", staging, err))
	}
	cleanReplayStaging(staging)

	platform.RemoveQuiet(s.paths.ReplaySocket)
	platform.RemoveQuiet(s.paths.ReplayPID)

	argv, err := replayCaptureArgs(settings, choice.Target, staging, s.paths.ReplaySocket, seconds, storage, fps)
	if err != nil {
		return "", s.failStart(err.Error())
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	logFile, err := os.OpenFile(s.paths.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", s.failStart(fmt.Sprintf("Cannot open the Reel log: %v", err))
	}
	defer logFile.Close()

	s.logf(
		"replay: starting %s target=%s seconds=%d fps=%d storage=%s",
		"gpu-screen-recorder", choice.Target, seconds, fps, storage,
	)
	cmd := exec.Command("gpu-screen-recorder", argv...)
	cmd.Env = append(os.Environ(), recorderEnv()...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return "", s.failStart(fmt.Sprintf("The replay buffer did not start: %v", err))
	}
	pid := cmd.Process.Pid
	// The encoder outlives this command; the next `reel replay stop` owns it.
	// Waiting in a goroutine lets a failed launch be noticed at once without
	// keeping the CLI alive for the whole buffer.
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	_ = platform.WritePID(s.paths.ReplayPID, pid)

	if !waitForReplay(s.paths.ReplaySocket, done, 10*time.Second) {
		select {
		case <-done:
		default:
			s.stopProcess(state.ReplayState{PID: pid})
		}
		message := fmt.Sprintf("The replay buffer did not start. See %s", s.paths.Log)
		return "", s.failStart(message)
	}

	replay := state.ReplayState{
		Armed:       true,
		PID:         pid,
		Seconds:     seconds,
		Storage:     storage,
		FPS:         fps,
		Target:      choice.Target,
		TargetKind:  choice.Kind,
		TargetLabel: choice.Monitor,
		StartedAt:   platform.NowSecs(),
		Signature:   signature,
	}
	if err := state.SaveReplay(s.paths, replay); err != nil {
		s.stopProcess(replay)
		return "", s.failStart(fmt.Sprintf("The replay buffer started but its state could not be written: %v", err))
	}
	s.logf("replay: armed pid=%d", pid)
	return "", nil
}

// Stop drops the buffer without saving it.
func (s *ReplayService) Stop() error {
	replay, ok := state.LoadReplay(s.paths)
	if !ok || !replay.Armed {
		if pid, found := platform.ReadPID(s.paths.ReplayPID); found && pid > 0 {
			replay.PID = pid
			s.stopProcess(replay)
		}
		state.ClearReplay(s.paths)
		return nil
	}
	s.stopProcess(replay)
	state.ClearReplay(s.paths)
	s.logf("replay: stopped")
	return nil
}

// Ensure arms the buffer when the user's setting asks for it. It is the login
// path: a shell reload restarts the encoder while the saved intent remains on.
func (s *ReplayService) Ensure(ctx context.Context) error {
	settings := config.LoadSettings(s.paths)
	if !settings.ReplayEnabled() {
		return nil
	}
	// Start is idempotent, and it restarts an armed buffer whose settings no
	// longer match the stored ones.
	_, err := s.Start(ctx, ReplayArgs{})
	return err
}

// Save asks the encoder for the whole buffer, then publishes it through the
// normal save pass. It returns the final take path before finalize runs.
func (s *ReplayService) Save(ctx context.Context) (string, error) {
	replay, ok := state.LoadReplay(s.paths)
	if !ok || !replay.Armed || !platform.Alive(replay.PID) {
		if ok {
			replay.Armed = false
			replay.Error = "The replay buffer is not running."
			_ = state.SaveReplay(s.paths, replay)
		}
		return "", errors.New("The replay buffer is not running.")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	saved, err := requestReplaySave(s.paths.ReplaySocket, 2*time.Minute)
	if err != nil {
		replay.Error = err.Error()
		_ = state.SaveReplay(s.paths, replay)
		return "", err
	}
	if !platform.IsRegularFile(saved) {
		message := "The replay buffer returned a file that does not exist."
		replay.Error = message
		_ = state.SaveReplay(s.paths, replay)
		return "", errors.New(message)
	}

	settings := config.LoadSettings(s.paths)
	outputDir := replayOutputDir(&settings)
	if err := prepareOutputDir(outputDir); err != nil {
		return "", err
	}
	container := settings.Container
	if ext := strings.TrimPrefix(filepath.Ext(saved), "."); ext != "" {
		container = ext
	}
	output := uniqueRecording(outputDir, container, settings.FilenamePrefix)
	capture := platform.CapturePath(output)
	if err := moveReplay(saved, capture); err != nil {
		return "", fmt.Errorf("The replay could not be moved into the recordings folder: %w", err)
	}

	startedAt := platform.NowSecs() - replay.Seconds
	jobID, _ := history.CreateReplay(s.paths, capture, output, startedAt)
	noise := settings.MicrophoneAudio && settings.NoiseCancellation
	preview := s.paths.PreviewPath(output)
	jobPID, spawnErr := s.export.SpawnFinalize(export.FinalizeArgs{
		File:              capture,
		Output:            output,
		Preview:           preview,
		TrimStart:         0,
		StartedAt:         startedAt,
		Target:            replay.Target,
		TargetKind:        replay.TargetKind,
		TargetLabel:       replay.TargetLabel,
		NoiseCancellation: noise,
		Job:               jobID,
		AutoZoom:          false,
		AutoZoomDepth:     2,
		ClickEffects:      "off",
		Notification:      "Replay saved",
		NoTelemetry:       true,
	})
	if spawnErr != nil {
		if jobID != "" {
			history.RemoveJob(s.paths, jobID)
		}
		message := fmt.Sprintf("The replay was captured, but its save job could not start: %v", spawnErr)
		replay.Error = message
		_ = state.SaveReplay(s.paths, replay)
		return "", errors.New(message)
	}
	if jobID != "" {
		history.SetJobPID(s.paths, jobID, jobPID)
	}

	replay.Error = ""
	replay.LastSaved = output
	_ = state.SaveReplay(s.paths, replay)
	s.logf("replay: saved %s from %s", output, saved)
	return output, nil
}

// Status reports the buffer for `reel replay status`.
func (s *ReplayService) Status(asJSON bool) platform.Result {
	replay := state.ReconcileReplay(s.paths)
	view := replayView(replay)
	if asJSON {
		return platform.Result{JSON: view}
	}
	if !replay.Armed {
		if replay.Error != "" {
			return platform.Result{Text: "Replay buffer off: " + replay.Error}
		}
		return platform.Result{Text: "Replay buffer off."}
	}
	storage := "RAM"
	if replay.Storage == "disk" {
		storage = "disk"
	}
	label := replay.TargetLabel
	if label == "" {
		label = replay.Target
	}
	frames := ""
	if replay.FPS > 0 {
		frames = fmt.Sprintf(" · %d fps", replay.FPS)
	}
	return platform.Result{Text: fmt.Sprintf(
		"Replay buffer on · last %s%s · %s · %s",
		replayLengthLabel(replay.Seconds), frames, storage, label,
	)}
}

// failStart records a visible error and returns it to the caller.
func (s *ReplayService) failStart(message string) error {
	replay, _ := state.LoadReplay(s.paths)
	replay.Armed = false
	replay.PID = 0
	replay.Error = message
	_ = state.SaveReplay(s.paths, replay)
	s.logf("replay: %s", message)
	s.notify("critical", message)
	return errors.New(message)
}

// stopProcess asks the encoder to exit. Replay mode drops the buffer on
// SIGINT, so this never publishes a file.
func (s *ReplayService) stopProcess(replay state.ReplayState) {
	if replay.PID <= 0 {
		return
	}
	platform.Kill(replay.PID, platform.SIGINT)
	if !process.WaitForExit(replay.PID, 3*time.Second) {
		s.logf("replay: encoder ignored SIGINT, escalating to SIGKILL")
		platform.Kill(replay.PID, platform.SIGKILL)
		process.WaitForExit(replay.PID, time.Second)
	}
	platform.RemoveQuiet(s.paths.ReplaySocket)
	platform.RemoveQuiet(s.paths.ReplayPID)
}

// replayFrames resolves the buffer's frame rate. Zero is the default and
// follows the recording frame rate; the panel's three presets are pinned with an
// explicit value. An unsupported value fails visibly instead of being rounded to
// a different rate than the user asked for.
func replayFrames(settings *config.Settings, override *int64) (int64, error) {
	if override == nil {
		return settings.ReplayFrames()
	}
	copy := *settings
	copy.ReplayFPS = *override
	return copy.ReplayFrames()
}

// replayCaptureArgs builds the gpu-screen-recorder replay invocation. CBR is
// deliberate: the man page recommends it for replays, and a predictable bitrate
// keeps the RAM estimate and the buffer window stable.
func replayCaptureArgs(settings *config.Settings, target, dir, socket string, seconds int64, storage string, fps int64) ([]string, error) {
	monitor, ok := strings.CutPrefix(target, "monitor:")
	if !ok || monitor == "" {
		return nil, errors.New("The replay buffer can only capture a monitor.")
	}
	cursor := "no"
	if settings.Cursor {
		cursor = "yes"
	}
	argv := []string{
		"-w", monitor,
		"-c", settings.Container,
		"-f", strconv.FormatInt(fps, 10),
		"-fm", "cfr",
		"-k", settings.Codec,
		"-q", strconv.FormatInt(replayBitrate(settings.Quality), 10),
		"-bm", "cbr",
		"-cursor", cursor,
		"-fallback-cpu-encoding", "yes",
		"-r", strconv.FormatInt(seconds, 10),
		"-replay-storage", storage,
		"-restart-replay-on-save", "no",
		"-ipc", socket,
		"-o", dir,
	}
	if needsCPUEncoder() {
		argv = append(argv, "-encoder", "cpu")
	}
	if settings.Resolution != "0x0" {
		argv = append(argv, "-s", settings.Resolution)
	}

	var devices string
	if settings.DesktopAudio {
		devices += settings.EffectiveDesktopDevice()
	}
	if settings.MicrophoneAudio {
		if devices != "" {
			devices += "|"
		}
		devices += settings.EffectiveMicrophoneDevice()
	}
	if devices != "" {
		argv = append(argv, "-a", devices, "-ac", "aac")
	}
	return argv, nil
}

// replayBitrate maps Reel's quality words onto CBR kilobits per second. The
// buffer is continuous, so these are deliberately lighter than a take's QP
// encode: 20 Mbps is still high quality for a 1440p replay and roughly halves
// the display GPU's media-engine work compared with 40.
func replayBitrate(quality string) int64 {
	switch quality {
	case "very_low":
		return 4_000
	case "low":
		return 6_000
	case "medium":
		return 10_000
	case "high":
		return 14_000
	case "ultra":
		return 30_000
	default:
		return 20_000
	}
}

// replaySignature fingerprints the capture options that require a fresh
// encoder when they change. The buffer length, storage, and target are compared
// separately.
func replaySignature(settings *config.Settings, fps int64) string {
	return strings.Join([]string{
		strconv.FormatInt(fps, 10),
		settings.Quality,
		settings.Codec,
		settings.Resolution,
		settings.Container,
		strconv.FormatBool(settings.Cursor),
		strconv.FormatBool(settings.DesktopAudio),
		strconv.FormatBool(settings.MicrophoneAudio),
		settings.EffectiveDesktopDevice(),
		settings.EffectiveMicrophoneDevice(),
	}, "|")
}

func replayStorageValue(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "disk") {
		return "disk"
	}
	return "ram"
}

func replayStagingDir(outputDir string) string {
	return filepath.Join(outputDir, ".reel-replay")
}

// replayOutputDir resolves the recordings folder. The raw settings keep
// OutputDir empty when the user chose the XDG default, which is not a path any
// mkdir can use.
func replayOutputDir(settings *config.Settings) string {
	return settings.RecordingsDir()
}

// cleanReplayStaging removes replays that were saved but never handed to the
// save pass, such as after a crash. They are only written by this feature.
func cleanReplayStaging(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		// Disk mode writes its rolling segments into a gsr-replay-*.gsr
		// directory; gpu-screen-recorder removes it on a clean exit, but a
		// crash or SIGKILL leaves it behind.
		if entry.IsDir() {
			if strings.HasPrefix(name, "gsr-replay-") && strings.HasSuffix(name, ".gsr") {
				_ = os.RemoveAll(filepath.Join(dir, name))
			}
			continue
		}
		if !strings.HasPrefix(name, "Replay_") {
			continue
		}
		platform.RemoveQuiet(filepath.Join(dir, name))
	}
}

// waitForReplay waits for the IPC socket, failing fast when the encoder exits.
func waitForReplay(socket string, done <-chan struct{}, timeout time.Duration) bool {
	exists := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	process.WaitUntil(timeout, func() bool {
		select {
		case <-done:
			return true
		default:
		}
		return exists(socket)
	})
	return exists(socket)
}

// moveReplay moves the saved clip into the hidden capture name. The staging
// folder is inside the recordings folder, so the rename stays on one device.
func moveReplay(source, target string) error {
	if err := os.Rename(source, target); err == nil {
		return nil
	}
	if err := platform.CopyFile(source, target); err != nil {
		return err
	}
	platform.RemoveQuiet(source)
	return nil
}

// requestReplaySave sends one IPC request and returns the saved path. The
// encoder replies only after it has written the file, so the deadline covers
// the whole mux.
func requestReplaySave(socket string, timeout time.Duration) (string, error) {
	conn, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return "", errors.New("The replay buffer is not answering. Restart it and try again.")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	request, err := json.Marshal(map[string]any{
		"id":   1,
		"name": "save-replay",
	})
	if err != nil {
		return "", err
	}
	if _, err := conn.Write(append(request, '\n')); err != nil {
		return "", fmt.Errorf("The replay buffer did not accept the save request: %w", err)
	}

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return "", fmt.Errorf("The replay buffer did not answer the save request: %w", err)
	}
	var reply struct {
		ID     int             `json:"id"`
		Result string          `json:"result"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return "", errors.New("The replay buffer returned an answer Reel could not read.")
	}
	if reply.Result != "ok" {
		message := strings.TrimSpace(string(reply.Data))
		if message == "" || message == "null" {
			message = "The replay buffer could not save the clip."
		}
		return "", errors.New(strings.Trim(message, `"`))
	}
	var saved string
	if err := json.Unmarshal(reply.Data, &saved); err != nil || saved == "" {
		return "", errors.New("The replay buffer saved a clip but did not name it.")
	}
	return saved, nil
}

// replayView is the document the panel reads. Availability is a live tool
// check, not part of the stored state.
func replayView(replay state.ReplayState) map[string]any {
	return map[string]any{
		"armed":       replay.Armed,
		"available":   platform.ToolAvailable("gpu-screen-recorder"),
		"pid":         replay.PID,
		"seconds":     replay.Seconds,
		"storage":     replay.Storage,
		"fps":         replay.FPS,
		"target":      replay.Target,
		"targetKind":  replay.TargetKind,
		"targetLabel": replay.TargetLabel,
		"startedAt":   replay.StartedAt,
		"lastSaved":   replay.LastSaved,
		"error":       replay.Error,
	}
}

func replayLengthLabel(seconds int64) string {
	if seconds%60 == 0 && seconds >= 60 {
		return strconv.FormatInt(seconds/60, 10) + "m"
	}
	return strconv.FormatInt(seconds, 10) + "s"
}
