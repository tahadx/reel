package recorder

import (
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/status"
	"github.com/tahadx/reel/internal/webcam"
	"github.com/tahadx/reel/internal/zoom"
)

// newRecorderService mirrors the wiring in cmd/reel for tests.
func newRecorderService(paths platform.Paths) *Service {
	zoomSvc := zoom.New(paths)
	return New(paths, status.New(paths, zoomSvc), zoomSvc, webcam.New(paths), export.New(paths))
}
