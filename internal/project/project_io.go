package project

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tahadx/reel/internal/platform"
)

// ProjectPath is <take-stem>.project.json in the hidden sidecar folder.
func ProjectPath(take string) string {
	stem := strings.TrimSuffix(filepath.Base(take), filepath.Ext(take))
	return filepath.Join(platform.SidecarDir(take), stem+".project.json")
}

// LegacyProjectPath is the old visible project path beside the take.
func LegacyProjectPath(take string) string {
	stem := strings.TrimSuffix(filepath.Base(take), filepath.Ext(take))
	return filepath.Join(filepath.Dir(take), stem+".project.json")
}

// RelativeTake is the take name as stored in a project one level below it.
func RelativeTake(take string) string {
	return "../" + filepath.Base(take)
}

// RenderedPath is <take-stem>.rendered.<ext>, next to the take.
func RenderedPath(take string) string {
	stem := strings.TrimSuffix(filepath.Base(take), filepath.Ext(take))
	ext := filepath.Ext(take)
	if ext == "" {
		return filepath.Join(filepath.Dir(take), stem+".rendered")
	}
	return filepath.Join(filepath.Dir(take), stem+".rendered"+ext)
}

// LexicalNormalize resolves . and .. without touching the filesystem.
func LexicalNormalize(path string) string {
	clean := filepath.Clean(path)
	if path != "" && strings.HasSuffix(path, "/") && !strings.HasSuffix(clean, "/") {
		clean += "/"
	}
	return clean
}

// LoadProject reads and validates a project sidecar.
func LoadProject(path string) (Project, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Project{}, fmt.Errorf("cannot read the project at %s: %w", path, err)
	}
	var project Project
	if err := json.Unmarshal(text, &project); err != nil {
		return Project{}, fmt.Errorf("cannot parse the project at %s: %w", path, err)
	}
	if project.Version != ProjectVersion {
		return Project{}, fmt.Errorf(
			"unsupported project version %d at %s (expected %d)",
			project.Version, path, ProjectVersion,
		)
	}
	project.Normalize()
	return project, nil
}

// SaveProject writes a project sidecar atomically.
func SaveProject(path string, project Project) error {
	body, err := json.MarshalIndent(project, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(path, string(body))
}

// TakePath resolves the take a project points at.
func TakePath(project Project, projectPath string) string {
	if filepath.IsAbs(project.Take) {
		return project.Take
	}
	return LexicalNormalize(filepath.Join(filepath.Dir(projectPath), project.Take))
}
