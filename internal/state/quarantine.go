package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/tahadx/reel/internal/platform"
)

const quarantineVersion = 1

// QuarantineKey is the canonical key for a capture. It falls back to the path
// as given when the file has already been moved.
func QuarantineKey(file string) string {
	if canonical, err := filepath.EvalSymlinks(file); err == nil {
		return canonical
	}
	return file
}

// platform.QuarantineCapture moves a raw capture out of the ordinary take list,
// keeping the ledger in step.
func QuarantineCaptureLedger(paths platform.Paths, file string) (string, error) {
	before := QuarantineKey(file)
	target, err := platform.QuarantineCapture(file)
	if err != nil {
		RecordQuarantine(paths, file, "countdown")
		return "", err
	}
	clearQuarantineKey(paths, before)
	return target, nil
}

// RecordQuarantine remembers that file is a raw capture that must not be
// shared.
func RecordQuarantine(paths platform.Paths, file, reason string) {
	key := QuarantineKey(file)
	entries := quarantineLedger(paths)
	for _, entry := range entries {
		if path, _ := entry["path"].(string); path == key {
			return
		}
	}
	entries = append(entries, map[string]any{
		"path":   key,
		"reason": reason,
		"at":     platform.NowSecs(),
	})
	if err := writeQuarantine(paths, entries); err != nil {
		platform.Log(paths, "quarantine: cannot record "+key+": "+err.Error())
	}
}

// ClearQuarantine forgets a capture once its countdown has been moved aside.
func ClearQuarantine(paths platform.Paths, file string) {
	clearQuarantineKey(paths, QuarantineKey(file))
}

func clearQuarantineKey(paths platform.Paths, key string) {
	entries := quarantineLedger(paths)
	before := len(entries)
	kept := entries[:0]
	for _, entry := range entries {
		if path, _ := entry["path"].(string); path != key {
			kept = append(kept, entry)
		}
	}
	if len(kept) == before {
		return
	}
	if err := writeQuarantine(paths, kept); err != nil {
		platform.Log(paths, "quarantine: cannot clear "+key+": "+err.Error())
	}
}

// BlockedQuarantine is every path that must stay out of history.
func BlockedQuarantine(paths platform.Paths) map[string]bool {
	blocked := make(map[string]bool)
	for _, entry := range quarantineLedger(paths) {
		if path, ok := entry["path"].(string); ok {
			blocked[path] = true
		}
	}
	return blocked
}

// IsQuarantined reports whether a file is recorded as withheld.
func IsQuarantined(paths platform.Paths, file string) bool {
	key := QuarantineKey(file)
	for _, entry := range quarantineLedger(paths) {
		if path, _ := entry["path"].(string); path == key {
			return true
		}
	}
	return false
}

// RetryQuarantine retries every recorded capture. Returns the old,new pairs so
// the caller can fix the state file.
func RetryQuarantine(paths platform.Paths) [][2]string {
	var recovered [][2]string
	for _, entry := range quarantineLedger(paths) {
		raw, ok := entry["path"].(string)
		if !ok {
			continue
		}
		file := raw
		if info, err := os.Stat(file); err != nil || info.IsDir() || platform.IsUntrimmed(file) {
			// Nothing left to protect: the file is gone, or a previous attempt
			// already moved it.
			clearQuarantineKey(paths, raw)
			continue
		}
		target, err := platform.QuarantineCapture(file)
		if err != nil {
			continue
		}
		platform.Log(paths, "quarantine: recovered "+raw+" -> "+target)
		clearQuarantineKey(paths, raw)
		recovered = append(recovered, [2]string{raw, target})
	}
	return recovered
}

func quarantineLedger(paths platform.Paths) []map[string]any {
	text, err := os.ReadFile(paths.Pending)
	if err != nil {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(text, &payload); err != nil {
		return nil
	}
	rawEntries, ok := payload["captures"].([]any)
	if !ok {
		return nil
	}
	entries := make([]map[string]any, 0, len(rawEntries))
	for _, raw := range rawEntries {
		if entry, ok := raw.(map[string]any); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

func writeQuarantine(paths platform.Paths, entries []map[string]any) error {
	if dir := filepath.Dir(paths.Pending); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		_ = os.Chmod(dir, 0o700)
	}
	body, err := json.Marshal(map[string]any{
		"version":  quarantineVersion,
		"captures": entries,
	})
	if err != nil {
		return err
	}
	return platform.WriteAtomic(paths.Pending, string(body))
}

// SortedQuarantinePaths is a stable view of the ledger, for tests and the
// history filter.
func SortedQuarantinePaths(paths platform.Paths) []string {
	blocked := BlockedQuarantine(paths)
	pathsOut := make([]string, 0, len(blocked))
	for path := range blocked {
		pathsOut = append(pathsOut, path)
	}
	sort.Strings(pathsOut)
	return pathsOut
}
