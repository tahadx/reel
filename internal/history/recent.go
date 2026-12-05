package history

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// Service owns the take library for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

func (s *Service) outputDir() string {
	return config.LoadSettings(s.paths).RecordingsDir()
}

func (s *Service) logf(format string, args ...any) {
	platform.Log(s.paths, fmt.Sprintf(format, args...))
}

// MaxRecentTakes is the largest recent list the panel can request. The service
// asks for 20; the cap keeps a bad --limit from producing an unbounded JSON
// document for the shell process.
const MaxRecentTakes = 100

// recentTake is one finished recording in the recordings folder.
type recentTake struct {
	path     string
	preview  string
	duration float64
	size     int64
	mtime    int64
	// variant is the preset this file was exported with, when it is an export.
	variant string
	// exports are the preset keys whose default output already exists beside
	// this file.
	exports []string
}

// Recent lists the takes and GIF exports in the recordings folder, newest
// first.
func (s *Service) Recent(asJSON bool, limit int) platform.Result {
	if limit < 0 {
		limit = 0
	}
	if limit > MaxRecentTakes {
		limit = MaxRecentTakes
	}
	takes := s.recentTakes(limit)

	if asJSON {
		recordings := make([]map[string]any, 0, len(takes))
		for _, take := range takes {
			recordings = append(recordings, map[string]any{
				"path":     take.path,
				"preview":  take.preview,
				"duration": platform.JSONFloat(take.duration),
				"size":     take.size,
				"mtime":    take.mtime,
				"variant":  take.variant,
				"exports":  take.exports,
			})
		}
		return platform.Result{JSON: map[string]any{"recordings": recordings}}
	}

	if len(takes) == 0 {
		return platform.Result{Text: "No recordings yet."}
	}
	lines := make([]string, 0, len(takes))
	for _, take := range takes {
		lines = append(lines, take.path+"\t"+platform.FormatFloat(take.duration))
	}
	return platform.Result{Text: strings.Join(lines, "\n")}
}

// Thumbnails fills in thumbnails that were lost before previews moved out of
// the cache. It runs from the panel when history opens, so the repair never
// delays a row from appearing.
func (s *Service) Thumbnails(ctx context.Context, limit int) platform.Result {
	takes := s.recentTakes(limit)
	made := 0
	for _, take := range takes {
		if ctx.Err() != nil {
			break
		}
		if take.preview != "" {
			continue
		}
		preview := s.paths.PreviewPath(take.path)
		seek := math.Min(0.2, math.Max(take.duration/2, 0))
		if media.MakePreview(ctx, take.path, preview, seek) {
			made++
		}
	}
	if made > 0 {
		s.logf("thumbnails: generated %d", made)
	}
	if made == 0 {
		return platform.Result{Text: "No missing previews."}
	}
	return platform.Result{Text: "Generated " + strconv.Itoa(made) + " preview(s)."}
}

// recentTakes scans the recordings folder. A capture whose quarantine was
// denied keeps its ordinary name, so the durable ledger is checked as well as
// the name.
func (s *Service) recentTakes(limit int) []recentTake {
	if limit < 0 {
		limit = 0
	}
	dir := s.outputDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	withheld := state.BlockedQuarantine(s.paths)

	type candidate struct {
		mtime int64
		path  string
	}
	files := make([]candidate, 0, len(entries))
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
		if ext != "mp4" && ext != "mkv" && ext != "gif" {
			continue
		}
		// Raw captures that still carry the countdown never belong in history.
		// They stay on disk under a -untrimmed name and the failure notice
		// points at them. Half-written save passes are skipped too.
		if platform.IsUntrimmed(path) || platform.IsPartial(path) {
			continue
		}
		if withheld[state.QuarantineKey(path)] {
			continue
		}
		mtime := info.ModTime().Unix()
		if mtime < 0 {
			mtime = 0
		}
		files = append(files, candidate{mtime: mtime, path: path})
	}

	sort.SliceStable(files, func(i, j int) bool {
		return files[i].mtime > files[j].mtime
	})
	if len(files) > limit {
		files = files[:limit]
	}

	takes := make([]recentTake, 0, len(files))
	for _, file := range files {
		preview, _ := s.takePreview(file.path)
		size := int64(0)
		if info, err := os.Stat(file.path); err == nil {
			size = info.Size()
		}
		variant := ""
		if preset, ok := media.VariantOfTake(file.path); ok {
			variant = preset.Key()
		}
		exports := make([]string, 0, len(media.Presets))
		for _, preset := range media.Presets {
			if platform.IsRegularFile(media.DefaultExportOutput(file.path, preset)) ||
				(preset.IsContainer() && platform.IsRegularFile(media.LegacyContainerOutput(file.path, preset))) {
				exports = append(exports, preset.Key())
			}
		}
		takes = append(takes, recentTake{
			path:     file.path,
			preview:  preview,
			duration: platform.DurationOf(file.path),
			size:     size,
			mtime:    file.mtime,
			variant:  variant,
			exports:  exports,
		})
	}
	return takes
}

// takePreview is the cached preview for a take, adopting a preview written next
// to the recording or left in the old cache folder by an older Reel version.
func (s *Service) takePreview(file string) (string, bool) {
	cached := s.paths.PreviewPath(file)
	if platform.IsRegularFile(cached) {
		return cached, true
	}
	if adopted, ok := adoptPreview(s.paths.CachePreviewPath(file), cached); ok {
		return adopted, true
	}
	return adoptPreview(platform.LegacyPreviewPath(file), cached)
}

// adoptPreview moves an older preview into the durable preview folder so the
// take keeps its thumbnail after an upgrade. On failure the old path is
// returned, which still lets the panel show the image.
func adoptPreview(legacy, cached string) (string, bool) {
	if !platform.IsRegularFile(legacy) {
		return "", false
	}
	if os.Rename(legacy, cached) == nil {
		return cached, true
	}
	if platform.CopyFile(legacy, cached) == nil {
		platform.RemoveQuiet(legacy)
		return cached, true
	}
	return legacy, true
}
