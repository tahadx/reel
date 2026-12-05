package export

import (
	"os"
	"path/filepath"

	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// recordExport records one finished export variant on the project.
func (s *Service) recordExport(
	takeProject *project.Project,
	projectPath, input string,
	preset media.Preset,
	output string,
	width, height uint32,
) {
	presetKey := preset.Key()
	kept := make([]project.Export, 0, len(takeProject.Exports)+1)
	for _, entry := range takeProject.Exports {
		if entry.Preset != presetKey {
			kept = append(kept, entry)
		}
	}
	aspect := preset.Aspect()
	if preset.IsContainer() || preset == media.PresetGif {
		aspect = media.AspectLabel(takeProject.Source.Width, takeProject.Source.Height)
	}
	takeProject.Exports = append(kept, project.Export{
		Preset:    presetKey,
		Aspect:    aspect,
		Width:     width,
		Height:    height,
		Path:      media.ExportPathField(input, output),
		CreatedAt: project.ISO8601Now(),
	})
	takeProject.Normalize()
	if parent := filepath.Dir(projectPath); parent != "" {
		if !platform.PathExists(parent) {
			if err := os.MkdirAll(parent, 0o700); err != nil {
				s.logf("export: cannot create %s: %v", parent, err)
				return
			}
			_ = os.Chmod(parent, 0o700)
		}
	}
	if err := project.SaveProject(projectPath, *takeProject); err != nil {
		s.logf("export: cannot record %s in %s: %v", presetKey, projectPath, err)
	}
}
