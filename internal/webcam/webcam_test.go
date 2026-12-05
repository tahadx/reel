package webcam

import "testing"

func TestOverlayAddressBelongsToTheSpawnedPlayer(t *testing.T) {
	clients := []webcamClient{
		{PID: 41, Title: "WebcamOverlay", Address: "0xstale"},
		{PID: 42, Title: "WebcamOverlay", Address: "0xcurrent"},
		{PID: 43, Title: "Something else", Address: "0xother"},
	}
	if got := overlayAddress(clients, 42); got != "0xcurrent" {
		t.Errorf("overlayAddress = %q, want 0xcurrent", got)
	}
	// A window left over from an earlier take must not stand in for a camera
	// that never opened.
	if got := overlayAddress(clients[:1], 42); got != "" {
		t.Errorf("stale overlay matched: %q", got)
	}
	// When the compositor cannot report a pid, the title still matches.
	if got := overlayAddress([]webcamClient{{PID: 0, Title: "WebcamOverlay", Address: "0xanon"}}, 42); got != "0xanon" {
		t.Errorf("anonymous overlay = %q", got)
	}
	// An empty address cannot be dispatched to.
	if got := overlayAddress([]webcamClient{{PID: 42, Title: "WebcamOverlay", Address: ""}}, 42); got != "" {
		t.Errorf("empty address matched: %q", got)
	}
}

func TestOverlayRectSizesAndCorners(t *testing.T) {
	cases := []struct {
		name                   string
		x, y, width, height    int64
		size                   string
		camX, camY, camW, camH int64
		ok                     bool
	}{
		{"medium", 0, 0, 1920, 1080, "medium", 1640, 770, 240, 270, true},
		{"small", 0, 0, 1920, 1080, "small", 1708, 846, 172, 194, true},
		{"large", 0, 0, 1920, 1080, "large", 1556, 675, 324, 365, true},
		{"offset monitor", 10, 20, 1920, 1080, "medium", 1650, 790, 240, 270, true},
		{"narrow output caps the height", 0, 0, 600, 2000, "medium", 175, 1527, 385, 433, true},
		{"tiny rectangle", 0, 0, 80, 80, "medium", 0, 0, 0, 0, false},
		{"zero rectangle", 0, 0, 0, 0, "small", 0, 0, 0, 0, false},
	}
	for _, test := range cases {
		camX, camY, camW, camH, ok := overlayRect(test.x, test.y, test.width, test.height, test.size)
		if ok != test.ok || camX != test.camX || camY != test.camY || camW != test.camW || camH != test.camH {
			t.Errorf("%s: overlayRect = (%d, %d, %d, %d, %t), want (%d, %d, %d, %d, %t)",
				test.name, camX, camY, camW, camH, ok, test.camX, test.camY, test.camW, test.camH, test.ok)
		}
	}
}
