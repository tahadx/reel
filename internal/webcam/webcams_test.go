package webcam

import (
	"reflect"
	"testing"
)

func TestParseOmarchyCameras(t *testing.T) {
	list := "/dev/video0  Some Camera: (usb-0000:00:14.0-1)\n" +
		"/dev/video2\tAnother Camera: (usb-2)\n" +
		"\n"
	got := parseOmarchyCameras(list)
	want := [][2]string{
		{"/dev/video0", "Some Camera"},
		{"/dev/video2", "Another Camera"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseOmarchyCameras = %#v, want %#v", got, want)
	}
}

func TestParseOmarchyCamerasFallsBackToTheNode(t *testing.T) {
	got := parseOmarchyCameras("/dev/video0\n")
	want := [][2]string{{"/dev/video0", "/dev/video0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseOmarchyCameras = %#v, want %#v", got, want)
	}
}

func TestParseGSRCameras(t *testing.T) {
	list := "/dev/video0|Some Camera\n" +
		"/dev/video2|Another Camera\n" +
		"plain\n" +
		"|missing id\n"
	got := parseGSRCameras(list)
	want := [][2]string{
		{"/dev/video0", "Some Camera"},
		{"/dev/video2", "Another Camera"},
		{"plain", "plain"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseGSRCameras = %#v, want %#v", got, want)
	}
}
