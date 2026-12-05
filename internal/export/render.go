package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tahadx/reel/internal/effects"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// SourcePass is the source-space part of a render: click effects first, then
// the camera, so the effects zoom with the picture underneath them. The export
// pass reuses it before it scales the frame into a canvas. An empty field means
// that part is absent.
type SourcePass struct {
	Camera  string
	Effects string
	Sendcmd string
	ASS     string
}

// Combined is the effects and camera in render order.
func (p SourcePass) Combined() string {
	if p.Effects != "" && p.Camera != "" {
		return p.Effects + "," + p.Camera
	}
	if p.Effects != "" {
		return p.Effects
	}
	return p.Camera
}

// Cleanup removes the generated scripts. Safe to call more than once.
func (p SourcePass) Cleanup() {
	if p.Sendcmd != "" {
		platform.RemoveQuiet(p.Sendcmd)
	}
	if p.ASS != "" {
		platform.RemoveQuiet(p.ASS)
	}
}

// SourcePass builds the source-space filter graph and writes its generated
// scripts. The caller owns the result and must call Cleanup when the render
// finishes.
func (s *Service) SourcePass(takeProject project.Project, width, height uint32, fps float64) (SourcePass, error) {
	sendcmdPath := filepath.Join(s.paths.Runtime, fmt.Sprintf("render-%d.sendcmd", os.Getpid()))
	camera := effects.BuildCameraFilter(
		takeProject.Camera,
		width,
		height,
		fps,
		takeProject.Source.Duration,
		sendcmdPath,
	)

	var pass SourcePass
	if camera != nil && camera.Sendcmd != "" {
		if err := os.WriteFile(sendcmdPath, []byte(camera.Sendcmd), 0o644); err != nil {
			return SourcePass{}, fmt.Errorf("cannot write %s: %w", sendcmdPath, err)
		}
		pass.Sendcmd = sendcmdPath
	}
	if camera != nil {
		pass.Camera = camera.Graph
	}

	// motion.Click effects are shapes over the source frames, so they are composited
	// before the camera and zoom with the picture underneath them.
	effectsPath := filepath.Join(s.paths.Runtime, fmt.Sprintf("render-%d.ass", os.Getpid()))
	if script, ok := effects.SubtitleScript(
		takeProject.Ripples,
		width,
		height,
		takeProject.Source.Duration,
		platform.ThemeAccent(),
	); ok {
		if err := os.WriteFile(effectsPath, []byte(script), 0o644); err != nil {
			// An unwritable effect script must not cost the take its camera,
			// let alone the save.
			s.logf("render: click effects skipped: cannot write %s: %v", effectsPath, err)
		} else {
			pass.Effects = effects.ASSFilter(effectsPath)
			pass.ASS = effectsPath
		}
	}

	return pass, nil
}

// Render renders a project's take and returns the written path as the
// command's text.
func (s *Service) Render(ctx context.Context, args RenderArgs) (platform.Result, error) {
	takeProject, err := project.LoadProject(args.Project)
	if err != nil {
		return platform.Result{}, err
	}
	input := project.TakePath(takeProject, args.Project)
	if !platform.IsRegularFile(input) {
		return platform.Result{}, fmt.Errorf("the take for this project is missing at %s", input)
	}
	output := args.Output
	if output == "" {
		output = project.RenderedPath(input)
	}
	if output == input {
		return platform.Result{}, errors.New("a re-render cannot overwrite the original take")
	}
	if _, err := s.RenderTake(ctx, takeProject, input, output, 0, false); err != nil {
		if ctx.Err() != nil {
			return platform.Result{}, ctx.Err()
		}
		return platform.Result{}, err
	}
	return platform.Result{Text: output}, nil
}

// RenderTake renders input to output with the project's camera. trimStart is
// only non-zero for the hidden save pass, which reads the raw capture; a
// re-render already points at the saved take. The result says whether the
// project's click effects made it into the output, so the caller never writes
// a project describing a look the take does not have.
func (s *Service) RenderTake(ctx context.Context, takeProject project.Project, input, output string, trimStart float64, noiseCancellation bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !platform.IsRegularFile(input) {
		return false, fmt.Errorf("recording is missing at %s", input)
	}
	width := takeProject.Source.Width
	height := takeProject.Source.Height
	if width == 0 || height == 0 {
		return false, errors.New("the project has no source width and height")
	}
	fps := 60.0
	if platform.Finite(takeProject.Source.FPS) && takeProject.Source.FPS > 0 {
		fps = takeProject.Source.FPS
	}

	pass, err := s.SourcePass(takeProject, width, height, fps)
	if err != nil {
		return false, err
	}
	effectWritten := pass.Effects != ""

	work := platform.WorkPath(input, output)
	ext := strings.TrimPrefix(filepath.Ext(output), ".")
	trim := 0.0
	hasTrim := false
	if platform.Finite(trimStart) && trimStart > 0 {
		trim = trimStart
		hasTrim = true
	}
	audioPresent := platform.HasAudioStream(input)
	filter := audioFilter(noiseCancellation)
	cameraGraph := pass.Camera
	fullGraph := pass.Combined()

	attempt := func(useAudio bool, graph string) bool {
		args := []string{"-y"}
		if hasTrim {
			args = append(args, "-ss", fmt.Sprintf("%.3f", trim))
		}
		args = append(args, "-i", input)
		if graph != "" {
			args = append(args, "-vf", graph)
		}
		args = append(args,
			"-c:v", "libx264",
			"-preset", "veryfast",
			"-crf", "20",
			"-pix_fmt", "yuv420p",
		)
		if useAudio {
			args = append(args,
				"-af", filter,
				"-c:a", "aac",
				"-b:a", "192k",
				"-ar", "48000",
			)
		} else {
			args = append(args, "-an")
		}
		if ext == "mp4" {
			args = append(args, "-movflags", "+faststart")
		}
		args = append(args, work)
		return platform.RunFFmpegContext(ctx, s.paths, args)
	}

	ok := attempt(audioPresent, fullGraph)
	effectsApplied := effectWritten
	if !ok && audioPresent {
		s.logf("render: retrying without audio for %s", input)
		ok = attempt(false, fullGraph)
	}
	if !ok && effectWritten {
		// A missing libass build or an unusable script must cost only the
		// effects, never the camera path and never the take.
		s.logf("render: click effects failed, retrying without them for %s", input)
		effectsApplied = false
		ok = attempt(audioPresent, cameraGraph)
		if !ok && audioPresent {
			ok = attempt(false, cameraGraph)
		}
	}

	pass.Cleanup()
	if ok && platform.ValidVideo(work) {
		if err := os.Rename(work, output); err != nil {
			return false, fmt.Errorf("cannot move the rendered take to %s: %w", output, err)
		}
		return effectsApplied, nil
	}
	platform.RemoveQuiet(work)
	reason := "ffmpeg failed"
	if ok {
		reason = "output failed validation"
	}
	s.logf("render: %s for %s", reason, input)
	return false, errors.New("the render pass failed")
}
