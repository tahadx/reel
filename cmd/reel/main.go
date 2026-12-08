// Command reel is the screen recorder engine for the Omarchy plugin.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/tahadx/reel/internal/cli"
	"github.com/tahadx/reel/internal/doctor"
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/migrate"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/recorder"
	"github.com/tahadx/reel/internal/status"
	"github.com/tahadx/reel/internal/update"
	"github.com/tahadx/reel/internal/webcam"
	"github.com/tahadx/reel/internal/zoom"
)

// version is the engine version. Release builds may override it with
// -ldflags "-X main.version=<version>".
var version = "0.6.1"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-ctx.Done()
		stop()
	}()

	if err := run(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}

		_, _ = fmt.Fprintln(os.Stderr, "reel:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	paths := platform.Discover()
	platform.Prepare(paths)
	migrate.OutputFolder(paths)

	zoomSvc := zoom.New(paths)
	statusSvc := status.New(paths, zoomSvc)
	exportSvc := export.New(paths)
	webcamSvc := webcam.New(paths)
	recorderSvc := recorder.New(paths, statusSvc, zoomSvc, webcamSvc, exportSvc)

	engine := &cli.Engine{
		Paths:    paths,
		Doctor:   doctor.New(paths),
		Export:   exportSvc,
		History:  history.New(paths),
		Recorder: recorderSvc,
		Replay:   recorder.NewReplay(paths, recorderSvc, exportSvc),
		Status:   statusSvc,
		Update:   update.New(paths, statusSvc),
		Webcam:   webcamSvc,
		Zoom:     zoomSvc,
	}

	return cli.NewRootCmd(engine, version).ExecuteContext(ctx)
}
