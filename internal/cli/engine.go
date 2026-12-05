package cli

import (
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/doctor"
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/recorder"
	"github.com/tahadx/reel/internal/status"
	"github.com/tahadx/reel/internal/update"
	"github.com/tahadx/reel/internal/webcam"
	"github.com/tahadx/reel/internal/zoom"
)

// Engine is the set of feature slices the command tree drives. main wires it,
// so every dependency is explicit at the process entry point.
type Engine struct {
	Paths    platform.Paths
	Config   *config.Service
	Doctor   *doctor.Service
	Export   *export.Service
	History  *history.Service
	Recorder *recorder.Service
	Status   *status.Service
	Update   *update.Service
	Webcam   *webcam.Service
	Zoom     *zoom.Service
}
