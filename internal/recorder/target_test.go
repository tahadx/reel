package recorder

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/platform"
)

func fakePicker(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "omarchy-capture-region")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestPickWithStaysQuietOnEscape(t *testing.T) {
	fakePicker(t, "exit 1")

	raw, picked, err := pickWith(context.Background())
	if err != nil {
		t.Fatalf("cancelled pick returned an error: %v", err)
	}
	if picked || raw != "" {
		t.Errorf("cancelled pick = (%q, %t), want empty and not picked", raw, picked)
	}
}

func TestPickWithReportsABrokenPicker(t *testing.T) {
	fakePicker(t, "exit 2")

	if _, picked, err := pickWith(context.Background()); err == nil || picked ||
		!strings.Contains(err.Error(), "could not be started") {
		t.Errorf("broken picker = (picked %t, err %v), want a start error", picked, err)
	}
}

func TestPickerCancelled(t *testing.T) {
	_, exitOne := platform.Run("sh", "-c", "exit 1")
	_, exitTwo := platform.Run("sh", "-c", "exit 2")
	_, exitZero := platform.Run("sh", "-c", "exit 0")

	cases := []struct {
		name   string
		result platform.RunResult
		err    error
		want   bool
	}{
		{"escape exits 1 with no selection", platform.RunResult{}, exitOne, true},
		{"a real picker failure is not a cancel", platform.RunResult{}, exitTwo, false},
		{"a start failure is not a cancel", platform.RunResult{}, errors.New("start failed"), false},
		{"a successful pick is not a cancel", platform.RunResult{Stdout: "10,20 1280x720"}, exitZero, false},
	}
	for _, test := range cases {
		if got := pickerCancelled(test.result, test.err); got != test.want {
			t.Errorf("%s: pickerCancelled() = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestParseCaptureOptions(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		monitors []string
		portal   bool
	}{
		{
			name:     "physical outputs and portal",
			text:     "eDP-2|2880x1620\nDP-1|2560x1440\n/dev/video0|1920x1080@30hz|mjpeg\nportal\n",
			monitors: []string{"eDP-2", "DP-1"},
			portal:   true,
		},
		{
			name:     "headless session lists only the portal",
			text:     "portal\n",
			monitors: nil,
			portal:   true,
		},
		{
			name:     "blank lines and cameras",
			text:     "\n /dev/video2|Cam\n\n",
			monitors: nil,
			portal:   false,
		},
		{
			name:     "bare names without a size are ignored",
			text:     "DP-1\nportal\n",
			monitors: nil,
			portal:   true,
		},
	}
	for _, test := range cases {
		options := parseCaptureOptions(test.text)
		if options.portal != test.portal {
			t.Errorf("%s: portal = %t, want %t", test.name, options.portal, test.portal)
		}
		if strings.Join(options.monitors, ",") != strings.Join(test.monitors, ",") {
			t.Errorf("%s: monitors = %v, want %v", test.name, options.monitors, test.monitors)
		}
	}
}

func TestPortalChoiceWords(t *testing.T) {
	plain := portalChoice("", "")
	if plain.Target != "portal" || plain.Kind != "portal" || plain.Warning != "" {
		t.Errorf("plain portal = %#v", plain)
	}
	if plain.Label != "Portal · pick a source in the system dialog" {
		t.Errorf("plain label = %q", plain.Label)
	}

	fallback := portalChoice("DP-2", "DP-2 is a virtual output with no KMS connector.")
	if fallback.Label != "DP-2 · portal" || fallback.Monitor != "DP-2" {
		t.Errorf("fallback = %#v", fallback)
	}
	if !strings.Contains(fallback.Warning, "DP-2 is a virtual output") ||
		!strings.Contains(fallback.Warning, "system portal picker") {
		t.Errorf("fallback warning = %q", fallback.Warning)
	}
}

func TestResolvePortalTarget(t *testing.T) {
	s := newRecorderService(platform.ForTest(t.TempDir()))
	choice, err := s.ResolveTarget("portal")
	if err != nil {
		t.Fatalf("resolve portal: %v", err)
	}
	if choice.Target != "portal" || choice.Kind != "portal" || choice.Warning != "" {
		t.Errorf("choice = %#v", choice)
	}
}

func TestResolveRegionTargetFarFromEveryMonitor(t *testing.T) {
	s := newRecorderService(platform.ForTest(t.TempDir()))
	choice, err := s.ResolveTarget("region:1280x720+-50000+-50000")
	if err != nil {
		t.Fatalf("resolve region: %v", err)
	}
	if choice.Target != "region:1280x720+-50000+-50000" {
		t.Errorf("target = %q", choice.Target)
	}
	if choice.Kind != "region" {
		t.Errorf("kind = %q, want region", choice.Kind)
	}
	if choice.Label != "Selected area · 1280 × 720" {
		t.Errorf("label = %q", choice.Label)
	}
	if !strings.Contains(choice.Warning, "pixels inside the selected area") {
		t.Errorf("warning = %q", choice.Warning)
	}
}

func TestResolveRejectsTinyAndMalformedTargets(t *testing.T) {
	s := newRecorderService(platform.ForTest(t.TempDir()))
	cases := []struct {
		raw  string
		want string
	}{
		{"4,4 4x4", "could not be read"},
		{"region:4x4+1+2", "could not be read"},
		{"nonsense", "could not be read"},
		{"monitor:", "could not be read"},
	}
	for _, test := range cases {
		_, err := s.ResolveTarget(test.raw)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("ResolveTarget(%q) error = %v, want %q", test.raw, err, test.want)
		}
	}
}

func TestValidateTarget(t *testing.T) {
	s := newRecorderService(platform.ForTest(t.TempDir()))
	if err := s.ValidateTarget("portal"); err != nil {
		t.Errorf("portal target = %v", err)
	}
	if err := s.ValidateTarget("region:4x4+0+0"); err == nil ||
		!strings.Contains(err.Error(), "too small") {
		t.Errorf("tiny target error = %v", err)
	}
	if err := s.ValidateTarget("region:nonsense"); err == nil ||
		!strings.Contains(err.Error(), "malformed") {
		t.Errorf("malformed target error = %v", err)
	}
	if err := s.ValidateTarget("region:1280x720+-50000+-50000"); err == nil ||
		!strings.Contains(err.Error(), "no longer on a connected monitor") {
		t.Errorf("off-screen target error = %v", err)
	}
}

func TestTargetGeometryRegion(t *testing.T) {
	x, y, width, height, ok := capture.TargetGeometry("region:1280x720+-100+-40")
	if !ok || x != -100 || y != -40 || width != 1280 || height != 720 {
		t.Errorf("geometry = (%d, %d, %d, %d, %t)", x, y, width, height, ok)
	}
	if _, _, _, _, ok := capture.TargetGeometry("region:nonsense"); ok {
		t.Error("malformed region reported geometry")
	}
	if _, _, _, _, ok := capture.TargetGeometry("portal"); ok {
		t.Error("portal reported geometry")
	}
}

func TestTargetExclusionAndWindowLabels(t *testing.T) {
	cases := []struct {
		class string
		title string
		want  bool
	}{
		{"io.github.tahadx.reel", "Reel", true},
		{"fuzzel", "launcher", true},
		{"firefox", "Inbox", false},
		{"omarchy-menu", "anything", true},
		{"firefox", "Reel · Inbox", true},
		{"firefox", "Reel - Inbox", true},
	}
	for _, test := range cases {
		if got := targetExcluded(test.class, test.title); got != test.want {
			t.Errorf("targetExcluded(%q, %q) = %t, want %t", test.class, test.title, got, test.want)
		}
	}

	labels := []struct {
		class string
		title string
		want  string
	}{
		{"", "", "Window"},
		{"firefox", "", "Firefox"},
		{"firefox", "Inbox", "Firefox · Inbox"},
		{"órg", "", "Órg"},
	}
	for _, test := range labels {
		if got := windowLabel(test.class, test.title); got != test.want {
			t.Errorf("windowLabel(%q, %q) = %q, want %q", test.class, test.title, got, test.want)
		}
	}
}
