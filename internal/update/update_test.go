package update

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestCredentialURLsAreRefused(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://github.com/tahadx/reel.git", false},
		{"git@github.com:tahadx/reel.git", false},
		{"ssh://git@github.com/tahadx/reel.git", false},
		{"https://token@github.com/tahadx/reel.git", true},
		{"https://user:secret@github.com/tahadx/reel.git", true},
		{"https://github.com/tahadx/reel.git?access_token=abc", true},
		{"ssh://user:secret@example.com/reel.git", true},
		{"https::https://token@github.com/tahadx/reel.git", true},
		{"https::https://github.com/tahadx/reel.git?access_token=abc", true},
		{"https://[::1]/reel.git", false},
	}
	for _, test := range cases {
		if got := credentialBearingURL(test.url); got != test.want {
			t.Errorf("credentialBearingURL(%q) = %v, want %v", test.url, got, test.want)
		}
	}
}

func TestUpdateCacheOnlyLastsAnHourForTheSameCommit(t *testing.T) {
	report := updateReport{Current: "abc1234", Latest: "def5678", Available: true, Behind: 2, CheckedAt: 1000}
	if !updateCacheIsFresh(report, "abc1234", 1000+3599) {
		t.Error("cache inside the hour should be fresh")
	}
	if updateCacheIsFresh(report, "abc1234", 1000+3600) {
		t.Error("cache at the hour should be stale")
	}
	if updateCacheIsFresh(report, "fedcba9", 1000+10) {
		t.Error("a new HEAD should invalidate the cache")
	}
}

func TestUpdateReportRoundTripsThroughTheCacheFormat(t *testing.T) {
	report := updateReport{Current: "abc1234", Latest: "def5678", Available: true, Behind: 2, CheckedAt: 1000}
	body, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, `"checkedAt":1000`) {
		t.Fatalf("cache body missing checkedAt: %s", text)
	}
	if !strings.Contains(text, `"behind":2`) {
		t.Fatalf("cache body missing behind: %s", text)
	}
	var parsed updateReport
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed != report {
		t.Fatalf("round trip = %+v, want %+v", parsed, report)
	}
}

func TestUpdateCacheReadsWhatItWrites(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	report := updateReport{Current: "abc1234", Latest: "def5678", Available: true, Behind: 3, CheckedAt: 42}
	body, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := platform.WriteAtomic(paths.Update, string(body)); err != nil {
		t.Fatal(err)
	}
	cached, ok := readUpdateCache(paths)
	if !ok {
		t.Fatal("cache was not read")
	}
	if cached != report {
		t.Fatalf("cached = %+v, want %+v", cached, report)
	}
}

func TestHelperTransportDetection(t *testing.T) {
	cases := map[string]bool{
		"https::https://github.com/tahadx/reel.git": true,
		"ext::ssh -i key host":                      true,
		"https://github.com/tahadx/reel.git":        false,
		"ssh://git@github.com/tahadx/reel.git":      false,
		"git@github.com:tahadx/reel.git":            false,
	}
	for url, want := range cases {
		if got := helperTransport(url); got != want {
			t.Errorf("helperTransport(%q) = %v, want %v", url, got, want)
		}
	}
}
