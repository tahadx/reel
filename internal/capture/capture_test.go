package capture

import (
	"testing"
)

func TestNormalizeTarget(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{name: "monitor", raw: "monitor:DP-1", want: "monitor:DP-1", ok: true},
		{name: "portal", raw: "portal", want: "portal", ok: true},
		{name: "region", raw: "region:1920x1080+-10+-20", want: "region:1920x1080+-10+-20", ok: true},
		{name: "picker shape", raw: "10,20 1280x720", want: "region:1280x720+10+20", ok: true},
		{name: "bare geometry", raw: "1280x720+0+0", want: "region:1280x720+0+0", ok: true},
		{name: "too small", raw: "region:8x8+0+0", ok: false},
		{name: "empty monitor", raw: "monitor:", ok: false},
		{name: "junk", raw: "hello", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeTarget(tt.raw)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("NormalizeTarget(%q) = %q, %v; want %q, %v", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseGeometry(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		w, h uint64
		x, y int64
		ok   bool
	}{
		{name: "positive", raw: "1920x1080+10+20", w: 1920, h: 1080, x: 10, y: 20, ok: true},
		{name: "negative offsets", raw: "800x600+-100+-200", w: 800, h: 600, x: -100, y: -200, ok: true},
		{name: "missing offset", raw: "1920x1080", ok: false},
		{name: "junk", raw: "x", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, h, x, y, ok := ParseGeometry(tt.raw)
			if ok != tt.ok || w != tt.w || h != tt.h || x != tt.x || y != tt.y {
				t.Fatalf("ParseGeometry(%q) = %d,%d,%d,%d,%v", tt.raw, w, h, x, y, ok)
			}
		})
	}
}

func TestCaptureBoundsClampCenter(t *testing.T) {
	bounds := FrameBounds(1000, 500)
	x, y := bounds.ClampCenter(0, 0, 2)
	if x != 250 || y != 125 {
		t.Fatalf("clamped centre = %v,%v; want 250,125", x, y)
	}
	x, y = bounds.ClampCenter(9999, 9999, 2)
	if x != 750 || y != 375 {
		t.Fatalf("clamped centre = %v,%v; want 750,375", x, y)
	}
	if bounds.Contains(1000, 10) {
		t.Fatal("right edge must be outside the capture")
	}
}

func TestRecordedPoint(t *testing.T) {
	x, y := RecordedPoint(10, 10, 2, 1000, 500, true)
	if x != 20 || y != 20 {
		t.Fatalf("attached point = %v,%v; want 20,20", x, y)
	}
	x, y = RecordedPoint(10, 10, 2, 1000, 500, false)
	if x != 10 || y != 10 {
		t.Fatalf("detached point = %v,%v; want 10,10", x, y)
	}
}
