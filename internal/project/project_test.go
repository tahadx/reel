package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDefaultProjectRoundTrip(t *testing.T) {
	project := DefaultProject()
	body, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{`"version":1`, `"fps":60`, `"style":"off"`, `"easing":"smoothstep"`, `"hideIdle":true`, `"exports":[]`, `"keyframes":[]`, `"clicks":[]`} {
		if !strings.Contains(text, want) {
			t.Fatalf("default project JSON missing %s: %s", want, text)
		}
	}
	var decoded Project
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Version != 1 || decoded.Source.FPS != 60 || decoded.Camera.Depth != 2 {
		t.Fatalf("round trip changed defaults: %+v", decoded)
	}
}

func TestProjectKeepsUnknownFields(t *testing.T) {
	var project Project
	if err := json.Unmarshal([]byte(`{"version":1,"future":{"x":1},"take":"a.mp4"}`), &project); err != nil {
		t.Fatal(err)
	}
	if project.Extra["future"] == nil {
		t.Fatalf("unknown field not kept: %+v", project.Extra)
	}
	body, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"future":{"x":1}`) {
		t.Fatalf("unknown field not written back: %s", body)
	}
}

func TestProjectNormalize(t *testing.T) {
	project := DefaultProject()
	project.Canvas.Radius = 999
	project.Canvas.Padding = "7%"
	project.Canvas.Background = "junk"
	project.Canvas.Shadow = "huge"
	project.Exports = []Export{{Width: 3, Height: 0, Preset: "nope", Aspect: ""}}
	project.TrimStart = -5
	project.Normalize()
	if project.Canvas.Radius != MaxCanvasRadius {
		t.Fatalf("radius = %d", project.Canvas.Radius)
	}
	if project.Canvas.Padding != "7" {
		t.Fatalf("padding = %q", project.Canvas.Padding)
	}
	if project.Canvas.Background != "theme" || project.Canvas.Shadow != "medium" {
		t.Fatalf("canvas = %+v", project.Canvas)
	}
	if project.Exports[0].Preset != "custom" || project.Exports[0].Aspect != "16:9" {
		t.Fatalf("export = %+v", project.Exports[0])
	}
	if project.Exports[0].Width != 4 || project.Exports[0].Height != 2 {
		t.Fatalf("export edges = %d,%d", project.Exports[0].Width, project.Exports[0].Height)
	}
	if project.TrimStart != 0 {
		t.Fatalf("trim = %v", project.TrimStart)
	}
}

func TestForTake(t *testing.T) {
	project := ForTake("../take.mp4", 1920, 1080, 60, 2.5)
	if project.Take != "../take.mp4" || project.Version != 1 {
		t.Fatalf("project = %+v", project)
	}
	if project.Source.FrameCount != 150 {
		t.Fatalf("frame count = %d", project.Source.FrameCount)
	}
	if project.CreatedAt == "" {
		t.Fatal("missing createdAt")
	}
}
