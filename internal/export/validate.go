package export

import (
	"errors"
	"fmt"

	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
)

// validateExportConversion rejects an export that would rewrite the source
// take or add a second frame to an existing export.
func validateExportConversion(input, output string, preset media.Preset) error {
	if platform.SamePath(output, input) {
		return errors.New("an export cannot overwrite the original take")
	}
	return media.EnsureConvertible(input, preset)
}

// validateExportDestination refuses to publish over a file the user did not
// ask to replace, including the name an older build used for containers.
func validateExportDestination(input, output string, preset media.Preset, replace bool) error {
	if pathExists(output) && !replace {
		return fmt.Errorf("%s already exists; pass --replace to replace it", output)
	}
	if pathExists(output) {
		if _, ok := media.VariantOfTake(output); !ok {
			return fmt.Errorf("%s is a source take; choose another export name", output)
		}
	}
	if preset.IsContainer() && !replace {
		legacy := media.LegacyContainerOutput(input, preset)
		if !platform.SamePath(legacy, output) && platform.IsRegularFile(legacy) {
			return fmt.Errorf(
				"%s already exists under the old name; delete it or pass --replace to create %s",
				legacy, output,
			)
		}
	}
	return nil
}
