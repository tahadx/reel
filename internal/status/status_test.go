package status

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// deadPID is above the usual Linux pid limit, so it is never a live process.
const deadPID = 1 << 30

func writeState(t *testing.T, paths platform.Paths, takeState state.TakeState) {
	t.Helper()
	if err := state.SaveState(paths, takeState); err != nil {
		t.Fatal(err)
	}
}

func stateStatus(t *testing.T, paths platform.Paths) state.TakeState {
	t.Helper()
	takeState, ok := state.LoadState(paths)
	if !ok {
		t.Fatal("state file was not readable")
	}
	return takeState
}

func TestReplayBufferAppearsInStatus(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := state.SaveReplay(paths, state.ReplayState{
		Armed:       true,
		PID:         os.Getpid(),
		Seconds:     30,
		Storage:     "ram",
		FPS:         60,
		Target:      "monitor:DP-1",
		TargetKind:  "monitor",
		TargetLabel: "DP-1",
	}); err != nil {
		t.Fatal(err)
	}
	svc := newStatusService(paths)
	document := svc.statusDocument(state.IdleState())
	body, err := document.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"armed":true`) ||
		!strings.Contains(string(body), `"seconds":30`) ||
		!strings.Contains(string(body), `"fps":60`) {
		t.Fatalf("status JSON = %s", body)
	}
	svc.Reconcile()
	replay, _ := state.LoadReplay(paths)
	if !replay.Armed {
		t.Fatal("a live replay buffer was reconciled away")
	}
}

func TestDeadReplayBufferIsReleased(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := state.SaveReplay(paths, state.ReplayState{
		Armed:   true,
		PID:     deadPID,
		Seconds: 30,
	}); err != nil {
		t.Fatal(err)
	}
	newStatusService(paths).Reconcile()
	replay, ok := state.LoadReplay(paths)
	if !ok {
		t.Fatal("replay state was removed instead of kept with an error")
	}
	if replay.Armed {
		t.Fatal("a dead replay buffer is still armed")
	}
	if !strings.Contains(replay.Error, "stopped unexpectedly") {
		t.Fatalf("error = %q", replay.Error)
	}
}

func TestDeadFinalizeJobReturnsToIdle(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		File:        filepath.Join(paths.Runtime, "missing.mp4"),
		FinalizePID: deadPID,
		FinalizeAt:  platform.NowSecs() - 30,
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusIdle {
		t.Fatalf("status = %q, want idle", takeState.Status)
	}
	if !strings.Contains(takeState.Error, "save pass") {
		t.Fatalf("error = %q, want the save pass wording", takeState.Error)
	}
}

func TestDeadSaveNamesUntrimmedFootage(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	raw := filepath.Join(paths.Runtime, "reel-1-untrimmed.mp4")
	if err := os.WriteFile(raw, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		File:        raw,
		Output:      filepath.Join(paths.Runtime, "reel-1.mp4"),
		FinalizePID: deadPID,
		FinalizeAt:  platform.NowSecs() - 30,
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusIdle {
		t.Fatalf("status = %q, want idle", takeState.Status)
	}
	if !strings.Contains(takeState.Error, "Untrimmed") {
		t.Fatalf("error = %q, want the untrimmed wording", takeState.Error)
	}
}

func TestDeadRecorderQuarantinesALegacyCountdown(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	file := filepath.Join(paths.Runtime, "reel-legacy.mp4")
	if err := os.WriteFile(file, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeState(t, paths, state.TakeState{
		Status:    state.StatusRecording,
		File:      file,
		TrimStart: 3,
		PID:       deadPID,
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusIdle {
		t.Fatalf("status = %q, want idle", takeState.Status)
	}
	if !strings.HasSuffix(takeState.File, "-untrimmed.mp4") {
		t.Fatalf("capture = %q, want -untrimmed.mp4", takeState.File)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("original capture still exists: %v", err)
	}
	if _, err := os.Stat(takeState.File); err != nil {
		t.Fatalf("quarantined capture missing: %v", err)
	}
	if takeState.Output != file {
		t.Fatalf("output = %q, want %q", takeState.Output, file)
	}
	if !strings.Contains(takeState.Error, "Untrimmed") {
		t.Fatalf("error = %q, want the untrimmed wording", takeState.Error)
	}
}

func TestNewFinalizeJobGetsAGracePeriod(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		File:        filepath.Join(paths.Runtime, "take.mp4"),
		FinalizePID: 0,
		FinalizeAt:  platform.NowSecs(),
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusFinalizing {
		t.Fatalf("status = %q, want finalizing during the grace window", takeState.Status)
	}
}

func TestLiveFinalizeJobStaysFinalizing(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		File:        filepath.Join(paths.Runtime, "take.mp4"),
		FinalizePID: os.Getpid(),
		FinalizeAt:  platform.NowSecs() - 30,
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusFinalizing {
		t.Fatalf("status = %q, want finalizing for a live save", takeState.Status)
	}
}

func TestLiveSaveJobReleasesAStaleFinalizingState(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	file := filepath.Join(paths.Runtime, "take.capture.mp4")
	output := filepath.Join(paths.Runtime, "take.mp4")
	id, err := history.CreateSave(paths, file, output, 0, platform.NowSecs())
	if err != nil {
		t.Fatal(err)
	}
	history.SetJobPID(paths, id, os.Getpid())
	writeState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		File:        file,
		FinalizePID: 0,
		FinalizeAt:  platform.NowSecs() - 30,
	})

	newStatusService(paths).Reconcile()

	takeState := stateStatus(t, paths)
	if takeState.Status != state.StatusIdle {
		t.Fatalf("status = %q, want idle", takeState.Status)
	}
	if takeState.File != file {
		t.Fatalf("file = %q, want %q", takeState.File, file)
	}
	if count := history.CountJobs(paths); count != 1 {
		t.Fatalf("jobs = %d, want the live save to survive", count)
	}
}

func TestStatusJSONAddsNowElapsedActiveAndLast(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeState(t, paths, state.TakeState{Status: state.StatusIdle})
	if err := state.SaveLast(paths, state.LastTake{
		Path:    "/videos/reel-1.mp4",
		Preview: "/previews/reel-1.jpg",
	}); err != nil {
		t.Fatal(err)
	}

	result := newStatusService(paths).Current(true)
	document, ok := result.JSON.(Document)
	if !ok {
		t.Fatalf("status JSON = %#v", result.JSON)
	}
	if document.Now <= 0 {
		t.Fatalf("now = %d", document.Now)
	}
	if document.Elapsed != 0 {
		t.Fatalf("elapsed = %d, want 0", document.Elapsed)
	}
	if document.Active {
		t.Fatal("active = true, want false")
	}
	if document.Last == nil || document.Last.Path != "/videos/reel-1.mp4" {
		t.Fatalf("last = %#v", document.Last)
	}
}

func TestStatusJSONTreatsNullStateAsIdle(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := os.WriteFile(paths.State, []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := newStatusService(paths).Current(true)
	document, ok := result.JSON.(Document)
	if !ok {
		t.Fatalf("status JSON = %#v", result.JSON)
	}
	if document.Status != state.StatusIdle {
		t.Fatalf("status = %q, want idle", document.Status)
	}
}

func TestStatusText(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeState(t, paths, state.TakeState{Status: state.StatusIdle})
	if got := newStatusService(paths).Current(false).Text; got != "Idle" {
		t.Fatalf("status text = %q, want Idle", got)
	}
	writeState(t, paths, state.TakeState{
		Status:    state.StatusRecording,
		StartedAt: platform.NowSecs() - 65,
		PID:       os.Getpid(),
	})
	if got := newStatusService(paths).Current(false).Text; !strings.HasPrefix(got, "Recording 00:01:0") {
		t.Fatalf("recording text = %q", got)
	}
}

func TestReconcileStopsOrphanedWarmupEncoder(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	encoder := exec.Command("sleep", "30")
	if err := encoder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = encoder.Process.Kill()
		_, _ = encoder.Process.Wait()
	})

	// The arming supervisor is gone, but the encoder it started is still live.
	if err := platform.WritePID(paths.Starting, deadPID); err != nil {
		t.Fatal(err)
	}
	writeState(t, paths, state.TakeState{
		Status: state.StatusStarting,
		PID:    encoder.Process.Pid,
		File:   filepath.Join(paths.Saves, "take.capture.mp4"),
	})

	newStatusService(paths).Reconcile()

	loaded, ok := state.LoadState(paths)
	if !ok || loaded.Status != state.StatusIdle {
		t.Fatalf("state = %+v, want idle", loaded)
	}

	// Reap the test child: Reconcile signals it, but only this process can
	// collect the zombie before Alive reports it gone.
	wait := make(chan error, 1)
	go func() { wait <- encoder.Wait() }()
	select {
	case err := <-wait:
		_ = err
	case <-time.After(3 * time.Second):
		t.Fatal("orphaned warmup encoder is still running")
	}
	if platform.Alive(encoder.Process.Pid) {
		t.Fatal("orphaned warmup encoder is still running")
	}
}
