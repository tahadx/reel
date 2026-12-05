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
	"github.com/tahadx/reel/internal/config"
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
	// The second signal must kill immediately: restore the default handler once
	// the first cancellation starts unwinding the command. The process exits
	// after run returns, so the success path never needs to call stop.
	go func() {
		<-ctx.Done()
		stop()
	}()

	err := run(ctx)
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		os.Exit(130)
	}

	_, _ = fmt.Fprintln(os.Stderr, "reel:", err)
	os.Exit(1)
}

// run binds every slice explicitly and executes the command tree.
func run(ctx context.Context) error {
	paths := platform.Discover()
	platform.Prepare(paths)
	// The default recordings folder was `Reel`; move it once, before any
	// command reads the history or resolves the folder.
	migrate.OutputFolder(paths)

	zoomSvc := zoom.New(paths)
	statusSvc := status.New(paths, zoomSvc)
	exportSvc := export.New(paths)
	webcamSvc := webcam.New(paths)

	engine := &cli.Engine{
		Paths:    paths,
		Config:   config.New(paths),
		Doctor:   doctor.New(paths),
		Export:   exportSvc,
		History:  history.New(paths),
		Recorder: recorder.New(paths, statusSvc, zoomSvc, webcamSvc, exportSvc),
		Status:   statusSvc,
		Update:   update.New(paths, statusSvc),
		Webcam:   webcamSvc,
		Zoom:     zoomSvc,
	}

	return cli.NewRootCmd(engine, version).ExecuteContext(ctx)
}
