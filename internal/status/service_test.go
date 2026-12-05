package status

import (
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/zoom"
)

// newStatusService mirrors the wiring in cmd/reel for tests.
func newStatusService(paths platform.Paths) *Service {
	return New(paths, zoom.New(paths))
}
