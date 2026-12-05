package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// CanonicalPath resolves symlinks and makes a path absolute.
func CanonicalPath(path string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return "", false
	}
	return absolute, true
}

// SamePath compares two cleaned paths.
func SamePath(one, other string) bool {
	return filepath.Clean(one) == filepath.Clean(other)
}

// SameFile compares two paths, falling back to their canonical forms.
func SameFile(one, other string) bool {
	if SamePath(one, other) {
		return true
	}
	canonicalOne, okOne := CanonicalPath(one)
	canonicalOther, okOther := CanonicalPath(other)
	return okOne && okOther && canonicalOne == canonicalOther
}

// InsideDir reports whether path is dir or below it.
func InsideDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// PathExists reports an existing path of any kind.
func PathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// DirExists reports an existing directory.
func DirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
