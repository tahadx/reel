package media

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// VariantOfTake is the preset a finished take or export was written with. The
// suffix names (`take.vertical.mp4`, `take.gif`) come first, then the same-stem
// container pair, which the file name alone cannot distinguish from a source
// recording.
func VariantOfTake(take string) (Preset, bool) {
	if preset, ok := VariantOf(take); ok {
		return preset, true
	}
	return containerSibling(take)
}

// containerSibling resolves a `take.mp4` and `take.mkv` pair. The project
// sidecar points at the source; when there is no sidecar, the newer of the two
// is the export.
func containerSibling(take string) (Preset, bool) {
	ext := strings.ToLower(filepath.Ext(take))
	if ext != ".mp4" && ext != ".mkv" {
		return 0, false
	}
	sibling := strings.TrimSuffix(take, ext)
	if ext == ".mp4" {
		sibling += ".mkv"
	} else {
		sibling += ".mp4"
	}
	if !platform.IsRegularFile(sibling) {
		return 0, false
	}
	projectPath := project.ProjectPath(take)
	if platform.IsRegularFile(projectPath) {
		if loaded, err := project.LoadProject(projectPath); err == nil {
			source := project.TakePath(loaded, projectPath)
			if platform.SameFile(source, take) {
				return 0, false
			}
			if platform.SameFile(source, sibling) {
				return siblingPreset(ext), true
			}
		}
	}
	takeInfo, err := os.Stat(take)
	if err != nil {
		return 0, false
	}
	siblingInfo, err := os.Stat(sibling)
	if err != nil {
		return 0, false
	}
	if takeInfo.ModTime().After(siblingInfo.ModTime()) {
		return siblingPreset(ext), true
	}
	return 0, false
}

func siblingPreset(ext string) Preset {
	if ext == ".mp4" {
		return PresetMp4
	}
	return PresetMkv
}

// DefaultExportOutput is where an export lands when no name was given.
func DefaultExportOutput(take string, preset Preset) string {
	parent := filepath.Dir(take)
	if preset.IsContainer() {
		sourceExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(take), "."))
		if sourceExt == "gif" {
			// A GIF has no mp4/mkv marker to remove; keep its name and append
			// the target so it cannot collide with the take's own container.
			name := filepath.Base(take)
			return filepath.Join(parent, name+"."+preset.Extension())
		}
		stem := strings.TrimSuffix(filepath.Base(take), filepath.Ext(take))
		// Old append names (`take.mp4.mkv`) and natural names both reduce to
		// the same base before the target container is added.
		base := stem
		if ext := strings.ToLower(filepath.Ext(stem)); ext == ".mp4" || ext == ".mkv" || ext == ".gif" {
			base = strings.TrimSuffix(stem, filepath.Ext(stem))
		}
		return filepath.Join(parent, base+"."+preset.Extension())
	}
	stem := strings.TrimSuffix(filepath.Base(take), filepath.Ext(take))
	// A GIF's stem drops the .gif, which would make `take.gif -> take.web.mp4`
	// collide with the source take's Web export. Keep the marker.
	if strings.EqualFold(filepath.Ext(take), ".gif") {
		stem += ".gif"
	}
	if preset == PresetGif {
		return filepath.Join(parent, stem+".gif")
	}
	return filepath.Join(parent, stem+"."+preset.Key()+".mp4")
}

// LegacyContainerOutput is the append name used before container changes
// replaced the source suffix. Kept so an existing `take.mp4.mkv` still
// satisfies the MKV preset.
func LegacyContainerOutput(take string, preset Preset) string {
	parent := filepath.Dir(take)
	name := filepath.Base(take)
	return filepath.Join(parent, name+"."+preset.Extension())
}

// EnsureConvertible keeps an export from re-canvasing another export or
// rewriting the container a take already has.
func EnsureConvertible(input string, target Preset) error {
	sourceContainer, _ := ContainerOf(input)
	if _, isVariant := VariantOfTake(input); isVariant {
		var allowed bool
		switch sourceContainer {
		case "mp4":
			allowed = target == PresetMkv || target == PresetGif
		case "mkv":
			allowed = target == PresetMp4 || target == PresetGif
		case "gif":
			allowed = target == PresetMp4 || target == PresetMkv
		}
		if allowed {
			return nil
		}
		alternatives := "the other container or GIF"
		switch sourceContainer {
		case "mp4":
			alternatives = "MKV or GIF"
		case "mkv":
			alternatives = "MP4 or GIF"
		case "gif":
			alternatives = "MP4 or MKV"
		}
		if target.UsesCanvas() {
			return fmt.Errorf(
				"%s is already an export; re-canvasing it would add a second frame — convert it to %s instead",
				input, alternatives,
			)
		}
		container := sourceContainer
		if container == "" {
			container = "unknown"
		}
		return fmt.Errorf("%s is already an %s export; convert it to %s instead", input, container, alternatives)
	}

	if target.IsContainer() && target.Extension() == sourceContainer {
		other := "MP4"
		if target == PresetMp4 {
			other = "MKV"
		}
		return fmt.Errorf(
			"%s is already an %s take; export %s instead",
			input, strings.ToUpper(target.Extension()), other,
		)
	}
	return nil
}

// AspectLabel is the encoded size as a reduced aspect label. GIF keeps the
// take's shape, so it cannot use a fixed preset string.
func AspectLabel(width, height uint32) string {
	if width == 0 || height == 0 {
		return "16:9"
	}
	gcd := func(a, b uint32) uint32 {
		for b != 0 {
			a, b = b, a%b
		}
		if a < 1 {
			return 1
		}
		return a
	}
	divisor := gcd(width, height)
	return fmt.Sprintf("%d:%d", width/divisor, height/divisor)
}

// ExportPathField stores a path relative to the take when the export lands
// beside it.
func ExportPathField(input, output string) string {
	if filepath.Dir(output) == filepath.Dir(input) {
		return filepath.Base(output)
	}
	return output
}
