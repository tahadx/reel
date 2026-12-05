package telemetry

import (
	"strings"
	"testing"
)

func TestParseTelemetry(t *testing.T) {
	input := strings.Join([]string{
		`{"type":"start","capture":{"kind":"monitor","target":"monitor:eDP-1","monitor":"eDP-1","width":1920,"height":1080},"fps":60,"t":0}`,
		`{"type":"move","t":0.5,"x":10,"y":20}`,
		`{"type":"button","t":1.0,"x":100,"y":100,"state":"down","button":"left"}`,
		`{"type":"button","t":1.1,"x":101,"y":101,"state":"up","button":"left"}`,
		`not json`,
		`{"type":"stop","t":2.0}`,
		`{"type":"video","offset":0.5}`,
	}, "\n")

	telemetry := ParseTelemetry([]byte(input))
	if telemetry.Width != 1920 || telemetry.Height != 1080 || telemetry.FPS != 60 {
		t.Fatalf("capture = %dx%d @%v", telemetry.Width, telemetry.Height, telemetry.FPS)
	}
	if telemetry.Capture.Kind != "monitor" || telemetry.Capture.Monitor != "eDP-1" {
		t.Fatalf("capture block = %+v", telemetry.Capture)
	}
	if len(telemetry.Clicks) != 1 {
		t.Fatalf("clicks = %d", len(telemetry.Clicks))
	}
	if got := telemetry.Clicks[0].T; got < 0.499 || got > 0.501 {
		t.Fatalf("click time = %v; want 0.5", got)
	}
	if len(telemetry.Samples) != 1 || telemetry.Samples[0].T != 0 {
		t.Fatalf("samples = %+v", telemetry.Samples)
	}
	if got := telemetry.StopT; got < 1.499 || got > 1.501 {
		t.Fatalf("stop = %v; want 1.5", got)
	}
	if got := telemetry.ZoomAt(0.6); got != 1 {
		t.Fatalf("zoom at 0.6 = %v", got)
	}
}

func TestParseTelemetryKeepsTruncatedClick(t *testing.T) {
	input := strings.Join([]string{
		`{"type":"start","capture":{"width":1920,"height":1080},"fps":60,"t":0}`,
		`{"type":"button","t":1.0,"x":100,"y":100,"state":"down","button":"left"}`,
		`{"type":"move","t":1.1,"x":102,"y":101}`,
	}, "\n")
	telemetry := ParseTelemetry([]byte(input))
	if len(telemetry.Clicks) != 1 {
		t.Fatalf("truncated click lost: %+v", telemetry.Clicks)
	}
}

func TestTelemetryDropsPreVideoEvents(t *testing.T) {
	input := strings.Join([]string{
		`{"type":"button","t":0.1,"x":100,"y":100,"state":"down","button":"left"}`,
		`{"type":"button","t":0.2,"x":100,"y":100,"state":"up","button":"left"}`,
		`{"type":"video","offset":0.5}`,
	}, "\n")
	telemetry := ParseTelemetry([]byte(input))
	if len(telemetry.Clicks) != 0 {
		t.Fatalf("pre-video click kept: %+v", telemetry.Clicks)
	}
}
