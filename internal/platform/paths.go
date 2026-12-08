package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Paths is Reel's runtime layout.
type Paths struct {
	Runtime          string
	State            string
	Last             string
	Lock             string
	Log              string
	PIDFile          string
	Socket           string
	Starting         string
	Cancel           string
	ReplayState      string
	ReplayPID        string
	ReplaySocket     string
	WebcamPID        string
	PAModules        string
	SessionTelemetry string
	ZoomFactor       string
	Saves            string
	Update           string
	ConfigDir        string
	Config           string
	Previews         string
	LegacyPreviews   string
	Pending          string
}

// ForTest is a Paths rooted in a temporary directory.
func ForTest(root string) Paths {
	return Paths{
		Runtime:          root,
		State:            filepath.Join(root, "state.json"),
		Last:             filepath.Join(root, "last.json"),
		Lock:             filepath.Join(root, "lock"),
		Log:              filepath.Join(root, "reel.log"),
		PIDFile:          filepath.Join(root, "reel.pid"),
		Socket:           filepath.Join(root, "reel.sock"),
		Starting:         filepath.Join(root, "starting.pid"),
		Cancel:           filepath.Join(root, "cancel"),
		ReplayState:      filepath.Join(root, "replay.json"),
		ReplayPID:        filepath.Join(root, "replay.pid"),
		ReplaySocket:     filepath.Join(root, "replay.sock"),
		WebcamPID:        filepath.Join(root, "webcam.pid"),
		PAModules:        filepath.Join(root, "pa-modules"),
		SessionTelemetry: filepath.Join(root, "session.telemetry.jsonl"),
		ZoomFactor:       filepath.Join(root, "zoom-factor"),
		Saves:            filepath.Join(root, "saves"),
		Update:           filepath.Join(root, "update.json"),
		ConfigDir:        filepath.Join(root, "config"),
		Config:           filepath.Join(root, "config.json"),
		Previews:         filepath.Join(root, "previews"),
		LegacyPreviews:   filepath.Join(root, "cache-previews"),
		Pending:          filepath.Join(root, "pending-quarantine.json"),
	}
}

// Discover resolves the runtime, state, config, and cache locations.
func Discover() Paths {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/tmp"
	}

	runtime := ""
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			runtime = filepath.Join(dir, "reel")
		}
	}
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		stateHome = filepath.Join(home, ".local", "state")
	}
	if runtime == "" {
		runtime = filepath.Join(stateHome, "omarchy", "reel", "run")
	}
	// Runtime state can live on a tmpfs that disappears at logout, so the
	// ledger of captures that still need trimming is kept in the durable state
	// directory instead.
	pending := filepath.Join(stateHome, "omarchy", "reel", "pending-quarantine.json")

	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		cacheHome = filepath.Join(home, ".cache")
	}
	configDir := filepath.Join(configHome, "omarchy")

	paths := Paths{
		Runtime:          runtime,
		State:            filepath.Join(runtime, "state.json"),
		Last:             filepath.Join(runtime, "last.json"),
		Lock:             filepath.Join(runtime, "lock"),
		Log:              filepath.Join(runtime, "reel.log"),
		PIDFile:          filepath.Join(runtime, "recorder.pid"),
		Socket:           filepath.Join(runtime, "recorder.sock"),
		Starting:         filepath.Join(runtime, "starting"),
		Cancel:           filepath.Join(runtime, "cancel"),
		ReplayState:      filepath.Join(runtime, "replay.json"),
		ReplayPID:        filepath.Join(runtime, "replay.pid"),
		ReplaySocket:     filepath.Join(runtime, "replay.sock"),
		WebcamPID:        filepath.Join(runtime, "webcam.pid"),
		PAModules:        filepath.Join(runtime, "pa.modules"),
		SessionTelemetry: filepath.Join(runtime, "session.telemetry.jsonl"),
		ZoomFactor:       filepath.Join(runtime, "zoom-factor"),
		Saves:            filepath.Join(runtime, "saves"),
		Update:           filepath.Join(runtime, "update.json"),
		Config:           filepath.Join(configDir, "reel.json"),
		ConfigDir:        configDir,
		// Previews used to live in the cache, where a cache wipe erased the
		// history thumbnails. They now sit beside the user's other Reel data.
		LegacyPreviews: filepath.Join(cacheHome, "reel", "previews"),
		Previews:       filepath.Join(home, ".reel", "previews"),
		Pending:        pending,
	}

	return paths
}

// Prepare creates the runtime, save, preview, and config folders and migrates
// legacy previews. Discover stays pure so a test can build a layout without
// touching the home directory.
func Prepare(paths Paths) {
	_ = os.MkdirAll(paths.Runtime, 0o700)
	_ = os.Chmod(paths.Runtime, 0o700)
	_ = os.MkdirAll(paths.Saves, 0o700)
	_ = os.Chmod(paths.Saves, 0o700)
	_ = os.MkdirAll(paths.Previews, 0o700)
	_ = os.Chmod(filepath.Dir(paths.Previews), 0o700)
	_ = os.Chmod(paths.Previews, 0o700)
	MigrateLegacyPreviews(paths)
	if dir := filepath.Dir(paths.Pending); dir != "" {
		_ = os.MkdirAll(dir, 0o700)
		_ = os.Chmod(dir, 0o700)
	}
}

// PreviewPath is the preview cache path for a take, keyed by its full path.
func (p Paths) PreviewPath(file string) string {
	return filepath.Join(p.Previews, PreviewFileName(file))
}

// CachePreviewPath is the pre-~/.reel preview location.
func (p Paths) CachePreviewPath(file string) string {
	return filepath.Join(p.LegacyPreviews, PreviewFileName(file))
}

// LegacyPreviewPath is the old location next to the recording.
func LegacyPreviewPath(file string) string {
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	return base + "-preview.jpg"
}

// MigrateLegacyPreviews moves previews out of the old cache folder the first
// time Reel runs after an upgrade.
func MigrateLegacyPreviews(paths Paths) {
	entries, err := os.ReadDir(paths.LegacyPreviews)
	if err != nil {
		return
	}
	for _, entry := range entries {
		source := filepath.Join(paths.LegacyPreviews, entry.Name())
		if entry.IsDir() {
			continue
		}
		target := filepath.Join(paths.Previews, entry.Name())
		if _, err := os.Stat(target); err == nil {
			continue
		}
		if err := os.Rename(source, target); err != nil {
			if copyErr := CopyFile(source, target); copyErr == nil {
				_ = os.Remove(source)
			}
		}
	}
	// Leave no empty directory behind; a failed move keeps it for next time.
	_ = os.Remove(paths.LegacyPreviews)
}

func CopyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return err
	}
	return output.Close()
}

// UntrimmedPath is the name a raw capture gets before its countdown is
// trimmed.
func UntrimmedPath(file string) string {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	ext := filepath.Ext(file)
	parent := filepath.Dir(file)
	if ext == "" {
		return filepath.Join(parent, stem+"-untrimmed")
	}
	return filepath.Join(parent, stem+"-untrimmed"+ext)
}

// CapturePath is where the encoder writes before the save pass.
func CapturePath(file string) string {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	ext := filepath.Ext(file)
	parent := filepath.Dir(file)
	if ext == "" {
		return filepath.Join(parent, stem+".capture")
	}
	return filepath.Join(parent, stem+".capture"+ext)
}

// SidecarDir is the hidden folder beside a saved take for its sidecars.
func SidecarDir(file string) string {
	return filepath.Join(filepath.Dir(file), ".reel")
}

// EnsureSidecarDir creates the hidden sidecar folder and keeps it owner-only.
func EnsureSidecarDir(file string) (string, error) {
	dir := SidecarDir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// TelemetryPath is <take-stem>.telemetry.jsonl in the sidecar folder.
func TelemetryPath(file string) string {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	return filepath.Join(SidecarDir(file), stem+".telemetry.jsonl")
}

// LegacyTelemetryPath is the old visible telemetry path beside the take.
func LegacyTelemetryPath(file string) string {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	return filepath.Join(filepath.Dir(file), stem+".telemetry.jsonl")
}

// TrimmedPath is the normal name a quarantined raw capture would be saved
// under.
func TrimmedPath(file string) string {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	stem = strings.TrimSuffix(stem, "-untrimmed")
	ext := filepath.Ext(file)
	if ext == "" {
		return filepath.Join(filepath.Dir(file), stem)
	}
	return filepath.Join(filepath.Dir(file), stem+ext)
}

// QuarantinePath is a free -untrimmed name. If a stale quarantine already
// owns the first name, number it before the marker.
func QuarantinePath(file string) string {
	first := UntrimmedPath(file)
	if _, err := os.Stat(first); errors.Is(err, os.ErrNotExist) {
		return first
	}
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	ext := filepath.Ext(file)
	parent := filepath.Dir(file)
	for suffix := 2; ; suffix++ {
		name := fmt.Sprintf("%s-%d-untrimmed", stem, suffix)
		if ext != "" {
			name += ext
		}
		candidate := filepath.Join(parent, name)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
}

// QuarantineCapture moves a raw capture out of the ordinary take name.
func QuarantineCapture(file string) (string, error) {
	target := QuarantinePath(file)
	if err := os.Rename(file, target); err != nil {
		return "", err
	}
	return target, nil
}

// IsUntrimmed reports a raw capture that never made it through the trim.
func IsUntrimmed(file string) bool {
	stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	return strings.HasSuffix(strings.ToLower(stem), "-untrimmed")
}

// IsPartial reports a file that is not a finished take: either a save pass
// that died before the rename, or an encoder capture waiting for its save
// pass.
func IsPartial(file string) bool {
	name := strings.ToLower(filepath.Base(file))
	return strings.Contains(name, ".part.") || strings.Contains(name, ".capture.")
}

// PreviewFileName is the cache key for a take's preview.
func PreviewFileName(file string) string {
	path := file
	if canonical, err := filepath.EvalSymlinks(file); err == nil {
		path = canonical
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return fmt.Sprintf("%s-%016x-preview.jpg", stem, PathHash(path))
}

// PathHash is FNV-1a, kept stable across builds and languages.
func PathHash(path string) uint64 {
	hash := uint64(0xcbf29ce484222325)
	for index := 0; index < len(path); index++ {
		hash ^= uint64(path[index])
		hash *= 0x100000001b3
	}
	return hash
}

// NowSecs is the wall clock in whole seconds.
func NowSecs() int64 {
	return time.Now().Unix()
}

// NowMillis is the wall clock in milliseconds.
func NowMillis() uint64 {
	return uint64(time.Now().UnixMilli())
}

// LogStamp is "2026-10-20 23:59:59".
func LogStamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

// FileStamp is "2026-10-20_23-59-59".
func FileStamp() string {
	return time.Now().Format("2006-01-02_15-04-05")
}

// Log appends one line to the take log.
func Log(paths Paths, message string) {
	LogTo(paths.Log, message)
}

func LogTo(log, message string) {
	file, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "[%s] %s\n", LogStamp(), message)
}

// ResetLog starts a new take's log without erasing the previous one. It
// rotates once the file is large.
func ResetLog(paths Paths) {
	const limit = 4 * 1024 * 1024
	if info, err := os.Stat(paths.Log); err == nil && info.Size() > limit {
		ext := filepath.Ext(paths.Log)
		_ = os.Rename(paths.Log, strings.TrimSuffix(paths.Log, ext)+".log.1")
	}
	file, err := os.OpenFile(paths.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_ = file.Close()
	}
}

// WriteAtomic replaces path with body through a synced temporary file.
func WriteAtomic(path, body string) error {
	dir := filepath.Dir(path)
	if dir == "" {
		return errors.New("state path has no parent directory")
	}
	file, err := os.CreateTemp(dir, ".reel-*")
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	tmp := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := file.WriteString(body); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.WriteString("\n"); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	cleanup = false
	return nil
}

func ReadPID(path string) (int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, false
	}
	return pid, true
}

// WritePID writes a pid file atomically.
func WritePID(path string, pid int) error {
	return WriteAtomic(path, strconv.Itoa(pid))
}

// RemoveQuiet removes a file and ignores a missing one.
func RemoveQuiet(path string) {
	_ = os.Remove(path)
}

// Signal numbers Reel forwards to the tools it supervises.
const (
	SIGINT  = syscall.SIGINT
	SIGTERM = syscall.SIGTERM
	SIGKILL = syscall.SIGKILL
	SIGUSR2 = syscall.SIGUSR2
)

// Kill sends sig to pid. A non-positive pid is a no-op.
func Kill(pid int, sig syscall.Signal) bool {
	if pid <= 0 {
		return false
	}
	return unix.Kill(pid, sig) == nil
}

// Alive reports whether pid is still running.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return Kill(pid, 0)
}

// Lock is an exclusive lock held for the lifetime of the guard.
type Lock struct {
	file *os.File
}

// Acquire takes the runtime lock, waiting up to five seconds.
func Acquire(paths Paths) (*Lock, error) {
	file, err := os.OpenFile(paths.Lock, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, errors.New("cannot open the Reel lock")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return &Lock{file: file}, nil
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return nil, errors.New("Another Reel action is still running.")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TryAcquire takes the runtime lock without waiting. Background work uses this
// so a status poll is never delayed or failed by an action that is already
// running.
func TryAcquire(paths Paths) (*Lock, bool) {
	file, err := os.OpenFile(paths.Lock, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, false
	}
	return &Lock{file: file}, true
}

func (l *Lock) Close() error {
	return l.file.Close()
}
