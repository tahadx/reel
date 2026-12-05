package recorder

import "testing"

func TestParseAudioDevicesClassifiesIDs(t *testing.T) {
	raw := "default_output|Default output\n" +
		"alsa_output.pci.HiFi__Speaker__sink.monitor|Speaker monitor\n" +
		"app:firefox|Firefox output\n" +
		"default_input|Default input\n" +
		"alsa_input.usb-Mic|USB microphone\n" +
		"bluez_input.headset|Headset\n" +
		"weird.node|Mystery\n" +
		"standalone\n" +
		"|nameless\n" +
		"\n"
	devices := parseAudioDevices(raw)
	if len(devices) != 8 {
		t.Fatalf("got %d devices, want 8: %#v", len(devices), devices)
	}
	wantKinds := []string{"output", "output", "unknown", "input", "input", "input", "unknown", "unknown"}
	for index, want := range wantKinds {
		if devices[index].Kind != want {
			t.Errorf("device %d (%s) kind = %q, want %q", index, devices[index].ID, devices[index].Kind, want)
		}
	}
	if devices[1].Label != "Speaker monitor" {
		t.Errorf("label = %q", devices[1].Label)
	}
	if devices[7].ID != "standalone" || devices[7].Label != "standalone" {
		t.Errorf("standalone entry = %#v", devices[7])
	}
	if devices[2].ID != "app:firefox" || devices[2].Label != "Firefox output" {
		t.Errorf("application entry = %#v", devices[2])
	}
}

func TestWfAudioDeviceResolution(t *testing.T) {
	desktop := []struct {
		device string
		sink   string
		want   string
		ok     bool
	}{
		{"default_output", "alsa_output.speaker", "alsa_output.speaker.monitor", true},
		{"default_output", "", "", false},
		{"alsa_output.sink.monitor", "ignored", "alsa_output.sink.monitor", true},
		{"alsa_output.sink", "ignored", "alsa_output.sink.monitor", true},
		{"app:firefox|audio", "sink", "", false},
		{"", "sink", "", false},
	}
	for _, test := range desktop {
		got, ok := wfResolveDesktop(test.device, test.sink)
		if got != test.want || ok != test.ok {
			t.Errorf("wfResolveDesktop(%q, %q) = (%q, %t), want (%q, %t)",
				test.device, test.sink, got, ok, test.want, test.ok)
		}
	}

	microphone := []struct {
		device string
		source string
		want   string
		ok     bool
	}{
		{"default_input", "alsa_input.mic", "alsa_input.mic", true},
		{"default_input", "@DEFAULT_SOURCE@", "", false},
		{"default_input", "", "", false},
		{"alsa_input.mic", "ignored", "alsa_input.mic", true},
		{"", "", "", false},
	}
	for _, test := range microphone {
		got, ok := wfResolveMicrophone(test.device, test.source)
		if got != test.want || ok != test.ok {
			t.Errorf("wfResolveMicrophone(%q, %q) = (%q, %t), want (%q, %t)",
				test.device, test.source, got, ok, test.want, test.ok)
		}
	}
}

func TestWfDeviceExistsMatchesWholeAndPrefixedIDs(t *testing.T) {
	devices := "default_output|Default output\nalsa_input.usb|Mic\n\n"
	cases := []struct {
		id   string
		want bool
	}{
		{"default_output", true},
		{"alsa_input.usb", true},
		{"default", false},
		{"missing", false},
		{"", false},
	}
	for _, test := range cases {
		if got := wfDeviceExists(devices, test.id); got != test.want {
			t.Errorf("wfDeviceExists(%q) = %t, want %t", test.id, got, test.want)
		}
	}
}

func TestWfCRFDecreasesWithQuality(t *testing.T) {
	order := []string{"very_low", "low", "medium", "high", "very_high", "ultra"}
	for index := 1; index < len(order); index++ {
		if wfCRF(order[index-1]) <= wfCRF(order[index]) {
			t.Errorf("crf(%s)=%d is not above crf(%s)=%d",
				order[index-1], wfCRF(order[index-1]), order[index], wfCRF(order[index]))
		}
	}
}
