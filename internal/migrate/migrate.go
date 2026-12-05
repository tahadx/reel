// Package migrate performs Reel's one-time renames of its on-disk layout.
//
// The recordings folder is the user's history, so the move is conservative: it
// happens only while nothing is recording or saving, holds the action lock,
// never overwrites a file, and leaves the old folder in place when a conflict
// cannot be resolved. Preview cache names and the absolute paths in the runtime
// state are rewritten in the same pass.
package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// OutputFolder renames the legacy default folder, if the user is still on it.
func OutputFolder(paths platform.Paths) {
	legacy := platform.LegacyOutputDir()
	// The common case after the one-time move is one cheap stat per command.
	if !isDir(legacy) {
		return
	}
	configured := config.LoadSettings(paths).OutputDir
	migrate(paths, legacy, platform.DefaultOutputDir(), configured)
}

func migrate(paths platform.Paths, legacy, current, configured string) {
	// A custom folder is the user's choice and must never be renamed.
	if configured != "" && platform.ExpandHome(configured) != legacy {
		return
	}
	if !isDir(legacy) {
		return
	}

	// A status poll must never wait or fail because a take is starting or
	// saving. Skip this run; a later idle command retries.
	lock, ok := platform.TryAcquire(paths)
	if !ok {
		return
	}
	defer lock.Close()
	if busy(paths) {
		return
	}

	// On a case-insensitive filesystem the two names are the same directory.
	if sameFile(legacy, current) {
		clearConfiguredOutputDir(paths, configured)
		return
	}

	files := topLevelFiles(legacy)
	canonicalFiles := canonicalFiles(files)
	canonicalLegacy, canonicalLegacyOK := canonicalize(legacy)

	var moved [][2]string
	var fullyMoved bool
	switch {
	case !pathExists(current):
		fullyMoved = moveWhole(paths, legacy, current, files, &moved)
	case isDir(current) && dirIsEmpty(current):
		_ = os.Remove(current)
		fullyMoved = moveWhole(paths, legacy, current, files, &moved)
	case isDir(current):
		mergeInto(paths, legacy, current, &moved)
		fullyMoved = !pathExists(legacy)
	default:
		platform.Log(paths, "recordings folder: cannot migrate because "+current+" is not a directory")
		return
	}

	if len(moved) == 0 && !fullyMoved && pathExists(legacy) {
		// Every entry conflicted, so nothing changed. The old folder and its
		// state still agree; a later run can retry after the user resolves it.
		return
	}

	var replace replacements
	if fullyMoved {
		replace.dirs = append(replace.dirs, [2]string{legacy, current})
		if canonicalLegacyOK {
			if next, ok := canonicalize(current); ok && next != canonicalLegacy {
				replace.dirs = append(replace.dirs, [2]string{canonicalLegacy, next})
			}
		}
	}

	for _, pair := range moved {
		from, to := pair[0], pair[1]
		replace.files = append(replace.files, [2]string{from, to})
		if canonical, ok := canonicalFiles[from]; ok {
			if next, ok := canonicalize(to); ok && next != canonical {
				replace.files = append(replace.files, [2]string{canonical, next})
			}
		}
		if isTake(from) {
			replace.files = append(replace.files, movePreview(paths, from, to)...)
		}
		// A thumbnail written beside the take moves with the folder.
		replace.files = append(replace.files, [2]string{
			platform.LegacyPreviewPath(from),
			platform.LegacyPreviewPath(to),
		})
	}

	rewriteJSON(paths.State, replace)
	rewriteJSON(paths.Last, replace)
	rewriteJSON(paths.Pending, replace)
	clearConfiguredOutputDir(paths, configured)
	platform.Log(paths, "recordings folder: "+legacy+" -> "+current)
}

func busy(paths platform.Paths) bool {
	switch state.LoadStateOrIdle(paths).Status {
	case state.StatusStarting, state.StatusRecording, state.StatusPaused, state.StatusFinalizing:
		return true
	}
	return history.CountJobs(paths) > 0
}

func topLevelFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files
}

func canonicalFiles(files []string) map[string]string {
	canonical := make(map[string]string, len(files))
	for _, file := range files {
		if resolved, ok := canonicalize(file); ok {
			canonical[file] = resolved
		}
	}
	return canonical
}

// moveWhole moves the whole folder in one rename. Failure leaves the old folder
// intact.
func moveWhole(paths platform.Paths, legacy, current string, files []string, moved *[][2]string) bool {
	if err := os.Rename(legacy, current); err != nil {
		platform.Log(paths, "recordings folder: cannot move "+legacy+" to "+current+": "+err.Error())
		return false
	}
	for _, file := range files {
		*moved = append(*moved, [2]string{file, filepath.Join(current, filepath.Base(file))})
	}
	return true
}

// mergeInto merges into an existing folder without overwriting anything.
// Conflicts stay in the old folder, and the caller leaves the state pointing at
// them.
func mergeInto(paths platform.Paths, source, target string, moved *[][2]string) {
	entries, err := os.ReadDir(source)
	if err != nil {
		return
	}
	for _, entry := range entries {
		from := filepath.Join(source, entry.Name())
		to := filepath.Join(target, entry.Name())
		// Never follow a symlinked directory while merging: the move must stay
		// inside the recordings folder.
		isFile := entry.Type().IsRegular()
		isDir := entry.Type().IsDir()
		if !pathExists(to) {
			if err := os.Rename(from, to); err != nil {
				platform.Log(paths, "recordings folder: cannot move "+from+" to "+to+": "+err.Error())
				continue
			}
			if isFile {
				*moved = append(*moved, [2]string{from, to})
			}
			continue
		}
		if isDir {
			if info, err := os.Lstat(to); err == nil && info.IsDir() {
				mergeInto(paths, from, to, moved)
				_ = os.Remove(from)
				continue
			}
		}
		platform.Log(paths, "recordings folder: left "+from+" because "+to+" already exists")
	}
	_ = os.Remove(source)
}

// movePreview moves the cached preview for a take to the key the new path
// hashes to.
func movePreview(paths platform.Paths, from, to string) [][2]string {
	var pairs [][2]string
	for _, pair := range [][2]string{
		{paths.PreviewPath(from), paths.PreviewPath(to)},
		{paths.CachePreviewPath(from), paths.CachePreviewPath(to)},
	} {
		source, target := pair[0], pair[1]
		if !platform.IsRegularFile(source) {
			continue
		}
		if !pathExists(target) {
			if err := os.Rename(source, target); err != nil {
				if err := platform.CopyFile(source, target); err != nil {
					continue
				}
				_ = os.Remove(source)
			}
		}
		if pathExists(target) {
			pairs = append(pairs, [2]string{source, target})
		}
	}
	return pairs
}

func rewriteJSON(path string, replace replacements) {
	if len(replace.dirs) == 0 && len(replace.files) == 0 {
		return
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return
	}
	if !replaceStrings(value, replace) {
		return
	}
	body, err := json.Marshal(value)
	if err != nil {
		return
	}
	_ = platform.WriteAtomic(path, string(body))
}

// replacements holds the path pairs a state file may name. Directory pairs also
// match their children, because a state file can name a capture that no longer
// exists on disk. File pairs only match exactly, so a take name that is a
// prefix of another take name cannot be rewritten by accident.
type replacements struct {
	dirs  [][2]string
	files [][2]string
}

func replaceStrings(value any, replace replacements) bool {
	switch typed := value.(type) {
	case []any:
		changed := false
		for index, item := range typed {
			if text, ok := item.(string); ok {
				if next, ok := replacementFor(text, replace); ok {
					typed[index] = next
					changed = true
				}
				continue
			}
			changed = replaceStrings(item, replace) || changed
		}
		return changed
	case map[string]any:
		changed := false
		for key, item := range typed {
			if text, ok := item.(string); ok {
				if next, ok := replacementFor(text, replace); ok {
					typed[key] = next
					changed = true
				}
				continue
			}
			changed = replaceStrings(item, replace) || changed
		}
		return changed
	default:
		return false
	}
}

func replacementFor(value string, replace replacements) (string, bool) {
	for _, pair := range replace.files {
		if pair[0] == value {
			return pair[1], true
		}
	}
	return replacePrefix(value, replace.dirs)
}

func replacePrefix(value string, dirs [][2]string) (string, bool) {
	for _, pair := range dirs {
		old, next := pair[0], pair[1]
		if value == old {
			return next, true
		}
		if rest, ok := strings.CutPrefix(value, old+"/"); ok {
			return next + "/" + rest, true
		}
	}
	return "", false
}

// clearConfiguredOutputDir clears a stored outputDir that only repeated the old
// default. The empty value keeps following the XDG Videos folder on the next
// machine or session.
func clearConfiguredOutputDir(paths platform.Paths, configured string) {
	if configured == "" || !platform.IsRegularFile(paths.Config) {
		return
	}
	settings := config.LoadSettings(paths)
	if settings.OutputDir != configured {
		return
	}
	settings.OutputDir = ""
	if err := config.SaveSettings(paths, settings); err != nil {
		platform.Log(paths, "recordings folder: cannot update "+paths.Config+": "+err.Error())
	}
}

func sameFile(left, right string) bool {
	leftInfo, err := os.Stat(left)
	if err != nil {
		return false
	}
	rightInfo, err := os.Stat(right)
	if err != nil {
		return false
	}
	return os.SameFile(leftInfo, rightInfo)
}

func canonicalize(path string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	return resolved, true
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirIsEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) == 0
}

func isTake(file string) bool {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(file), ".")) {
	case "mp4", "mkv":
		return true
	default:
		return false
	}
}
