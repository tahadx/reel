package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
	"github.com/tahadx/reel/internal/state"
)

func recordWriteState(t *testing.T, paths platform.Paths, takeState state.TakeState) {
	t.Helper()
	if err := state.SaveState(paths, takeState); err != nil {
		t.Fatal(err)
	}
}

func TestResolveCapturePaths(t *testing.T) {
	t.Run("legacy countdown capture is quarantined", func(t *testing.T) {
		root := t.TempDir()
		paths := platform.ForTest(root)
		file := filepath.Join(root, "reel-1.mp4")
		if err := os.WriteFile(file, []byte("raw"), 0o644); err != nil {
			t.Fatal(err)
		}

		capture, output, err := resolveCapturePaths(paths, file, "", 3)
		if err != nil {
			t.Fatal(err)
		}
		if capture != platform.UntrimmedPath(file) {
			t.Errorf("capture = %q, want %q", capture, platform.UntrimmedPath(file))
		}
		if output != file {
			t.Errorf("output = %q, want %q", output, file)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Error("the ordinary take name still exists")
		}
		if _, err := os.Stat(capture); err != nil {
			t.Errorf("quarantined file missing: %v", err)
		}
	})

	t.Run("plain take keeps its name", func(t *testing.T) {
		root := t.TempDir()
		paths := platform.ForTest(root)
		file := filepath.Join(root, "reel-1.mp4")
		if err := os.WriteFile(file, []byte("raw"), 0o644); err != nil {
			t.Fatal(err)
		}
		capture, output, err := resolveCapturePaths(paths, file, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if capture != file || output != file {
			t.Errorf("paths = (%q, %q), want (%q, %q)", capture, output, file, file)
		}
	})

	t.Run("an existing output is left alone", func(t *testing.T) {
		paths := platform.ForTest(t.TempDir())
		capture, output, err := resolveCapturePaths(
			paths, "/videos/take-untrimmed.mp4", "/videos/take.mp4", 3,
		)
		if err != nil {
			t.Fatal(err)
		}
		if capture != "/videos/take-untrimmed.mp4" || output != "/videos/take.mp4" {
			t.Errorf("paths = (%q, %q)", capture, output)
		}
	})

	t.Run("an untrimmed capture derives its ordinary name", func(t *testing.T) {
		paths := platform.ForTest(t.TempDir())
		capture, output, err := resolveCapturePaths(paths, "/videos/take-untrimmed.mp4", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if capture != "/videos/take-untrimmed.mp4" || output != "/videos/take.mp4" {
			t.Errorf("paths = (%q, %q)", capture, output)
		}
	})
}

func TestDeniedQuarantineKeepsTheOrdinaryName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	file := filepath.Join(videos, "reel-legacy.mp4")
	if err := os.WriteFile(file, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(videos, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(videos, 0o755) })

	if _, _, err := resolveCapturePaths(paths, file, "", 3); err == nil {
		t.Fatal("a denied quarantine did not fail")
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("the capture was moved out of the ordinary name")
	}
	if !state.IsQuarantined(paths, file) {
		t.Error("the withheld capture was not recorded in the ledger")
	}
}

func TestRemoveTakeArtifactsRemovesEverySidecar(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "previews"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	take := filepath.Join(videos, "reel-1.mp4")
	if err := os.WriteFile(take, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := platform.EnsureSidecarDir(take); err != nil {
		t.Fatal(err)
	}
	sidecar := platform.TelemetryPath(take)
	if err := os.WriteFile(sidecar, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	takeProject := project.ProjectPath(take)
	if err := os.WriteFile(takeProject, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyTelemetry := platform.LegacyTelemetryPath(take)
	if err := os.WriteFile(legacyTelemetry, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyProject := project.LegacyProjectPath(take)
	if err := os.WriteFile(legacyProject, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	zoom := strings.TrimSuffix(take, filepath.Ext(take)) + ".zoom.json"
	if err := os.WriteFile(zoom, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	preview := paths.PreviewPath(take)
	if err := os.MkdirAll(filepath.Dir(preview), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(preview, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyPreview := platform.LegacyPreviewPath(take)
	if err := os.WriteFile(legacyPreview, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeTakeArtifacts(paths, take)

	for name, path := range map[string]string{
		"take":             take,
		"sidecar":          sidecar,
		"project":          takeProject,
		"legacy telemetry": legacyTelemetry,
		"legacy project":   legacyProject,
		"zoom":             zoom,
		"preview":          preview,
		"legacy preview":   legacyPreview,
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s at %s was not removed", name, path)
		}
	}
	if _, err := os.Stat(platform.SidecarDir(take)); !os.IsNotExist(err) {
		t.Error("the sidecar folder was not removed")
	}
}

func TestSecondStartPressIsRefusedBeforeThePicker(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	recordWriteState(t, paths, state.IdleState())
	s := newRecorderService(paths)

	if _, err := s.startGuard(); err != nil {
		t.Fatalf("first start guard: %v", err)
	}
	if got := state.LoadStateOrIdle(paths).Status; got != state.StatusStarting {
		t.Fatalf("status = %q, want starting", got)
	}
	if _, err := s.startGuard(); err == nil || !strings.Contains(err.Error(), "already busy") {
		t.Errorf("second start guard error = %v, want already busy", err)
	}
}

func TestStartWaitsForThePreviousEncoderToStop(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	recordWriteState(t, paths, state.TakeState{
		Status:      state.StatusFinalizing,
		FinalizePID: os.Getpid(),
		FinalizeAt:  platform.NowSecs(),
	})
	s := newRecorderService(paths)

	_, err := s.startGuardWithin(150 * time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "still finishing") {
		t.Errorf("start guard error = %v, want still finishing", err)
	}
}

func TestRunningSaveDoesNotBlockANewTake(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	recordWriteState(t, paths, state.IdleState())
	s := newRecorderService(paths)
	for index := 0; index < 10; index++ {
		id, err := history.CreateSave(paths, "/tmp/take.capture.mp4", "/tmp/take.mp4", 0, platform.NowSecs())
		if err != nil {
			t.Fatal(err)
		}
		history.SetJobPID(paths, id, os.Getpid())
	}
	if got := history.CountJobs(paths); got != 10 {
		t.Fatalf("jobs = %d, want 10", got)
	}
	if _, err := s.startGuard(); err != nil {
		t.Errorf("running saves blocked a new take: %v", err)
	}
}
