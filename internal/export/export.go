package export

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// Service owns export, render, and the save pass for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

func (s *Service) logf(format string, args ...any) {
	platform.Log(s.paths, fmt.Sprintf(format, args...))
}

func (s *Service) notify(urgency, message string) {
	platform.Notify("Reel", message, urgency)
}

// RenderArgs carries the flags for `reel render`.
type RenderArgs struct {
	Project string
	Output  string
}

// Args carries the flags for `reel export`.
type Args struct {
	Take    string
	Project string
	Preset  string
	Output  string
	JSON    bool
	Detach  bool
	Replace bool
}

// JobArgs carries the flags for the internal `__export` job.
type JobArgs struct {
	Source  string
	Project string
	Preset  string
	Output  string
	Job     string
	Replace bool
}

// FinalizeArgs carries the flags for the internal `__finalize` job.
type FinalizeArgs struct {
	File              string
	Output            string
	TrimStart         float64
	Preview           string
	StartedAt         int64
	Target            string
	TargetKind        string
	TargetLabel       string
	NoiseCancellation bool
	Project           string
	Telemetry         string
	Job               string
	AutoZoom          bool
	AutoZoomDepth     float64
	ClickEffects      string
	Notification      string
	// NoTelemetry keeps an out-of-band save (the replay buffer) from borrowing
	// the live take's session telemetry. Replay clips have no telemetry of
	// their own, so they must not inherit another take's pointer path.
	NoTelemetry bool
}

// Run puts a finished take on a themed canvas and encodes it at the size a
// chat, a feed, or a slide deck expects. It returns the result the CLI prints.
func (s *Service) Run(ctx context.Context, args Args) (platform.Result, error) {
	preset, ok := media.ParsePreset(args.Preset)
	if !ok {
		return platform.Result{}, fmt.Errorf("unknown export preset: %s", args.Preset)
	}
	takeProject, projectPath, input, err := s.resolveExport(args)
	if err != nil {
		return platform.Result{}, err
	}
	output := args.Output
	if output == "" {
		output = media.DefaultExportOutput(input, preset)
	}
	if err := validateExportConversion(input, output, preset); err != nil {
		return platform.Result{}, err
	}
	if s.exportRunningFor(output) {
		return platform.Result{}, fmt.Errorf(
			"an export to %s is already running; wait for it to finish", output,
		)
	}
	if err := validateExportDestination(input, output, preset, args.Replace); err != nil {
		return platform.Result{}, err
	}
	if parent := filepath.Dir(output); !dirExists(parent) {
		return platform.Result{}, fmt.Errorf("the export folder does not exist: %s", parent)
	}
	if s.exportJobCount() >= 2 {
		return platform.Result{}, errors.New("two exports are already running; wait for one to finish")
	}

	id, err := history.CreateExport(s.paths, input, output, preset.Key(), platform.NowSecs())
	if err != nil {
		return platform.Result{}, err
	}
	if args.Detach {
		projectArg := projectPath
		if !platform.IsRegularFile(projectArg) {
			projectArg = ""
		}
		if err := s.spawnExport(input, projectArg, preset.Key(), output, id, args.Replace); err != nil {
			history.RemoveJob(s.paths, id)
			return platform.Result{}, err
		}
		// spawnExport reports no pid, so the job keeps its zero pid until the
		// child removes it. The startup grace window in history.ReconcileJobs keeps
		// a zero-pid export alive while it starts.
		if args.JSON {
			return platform.Result{
				JSON: map[string]any{
					"job":    id,
					"preset": preset.Key(),
					"output": output,
				},
			}, nil
		}
		return platform.Result{Text: fmt.Sprintf("Exporting %s (job %s)", preset.Key(), id)}, nil
	}

	history.SetJobPID(s.paths, id, os.Getpid())
	width, height, err := s.renderExportAndRecord(ctx, &takeProject, projectPath, input, preset, output)
	history.RemoveJob(s.paths, id)
	if err != nil {
		if ctx.Err() != nil {
			return platform.Result{}, ctx.Err()
		}
		return platform.Result{}, err
	}

	if args.JSON {
		return platform.Result{
			JSON: map[string]any{
				"job":    id,
				"preset": preset.Key(),
				"output": output,
				"width":  width,
				"height": height,
			},
		}, nil
	}
	return platform.Result{Text: output}, nil
}

// RunJob renders one detached export job. The job record is removed on
// both success and failure so the panel never keeps a stale exporting row.
// Everything it would print goes to the job log instead.
func (s *Service) RunJob(ctx context.Context, args JobArgs) error {
	preset, ok := media.ParsePreset(args.Preset)
	if !ok {
		return fmt.Errorf("unknown export preset: %s", args.Preset)
	}
	fail := func(err error) error {
		history.RemoveJob(s.paths, args.Job)
		return err
	}
	if !platform.IsRegularFile(args.Source) {
		return fail(fmt.Errorf("the take does not exist: %s", args.Source))
	}
	if err := validateExportConversion(args.Source, args.Output, preset); err != nil {
		return fail(err)
	}
	if err := validateExportDestination(args.Source, args.Output, preset, args.Replace); err != nil {
		return fail(err)
	}
	takeProject, projectPath, err := s.loadExportProject(args.Source, args.Project)
	if err != nil {
		// The job leaves the record in place when the project cannot be loaded;
		// reconcile drops it once this process exits.
		return err
	}
	_, _, err = s.renderExportAndRecord(ctx, &takeProject, projectPath, args.Source, preset, args.Output)
	history.RemoveJob(s.paths, args.Job)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *Service) resolveExport(args Args) (project.Project, string, string, error) {
	if args.Project != "" {
		takeProject, err := project.LoadProject(args.Project)
		if err != nil {
			return project.Project{}, "", "", err
		}
		input := project.TakePath(takeProject, args.Project)
		if !platform.IsRegularFile(input) {
			return project.Project{}, "", "", fmt.Errorf(
				"the take for this project is missing at %s", input,
			)
		}
		return takeProject, args.Project, input, nil
	}
	if args.Take == "" {
		return project.Project{}, "", "", errors.New("give a take to export, or pass --project")
	}
	if !platform.IsRegularFile(args.Take) {
		return project.Project{}, "", "", fmt.Errorf("the take does not exist: %s", args.Take)
	}
	takeProject, projectPath, err := s.loadExportProject(args.Take, "")
	if err != nil {
		return project.Project{}, "", "", err
	}
	return takeProject, projectPath, args.Take, nil
}

// loadExportProject loads the sidecar project, an explicit project, or a probed
// default. A take without pointer telemetry has no sidecar; it can still be
// exported.
func (s *Service) loadExportProject(source, explicit string) (project.Project, string, error) {
	if explicit != "" && platform.IsRegularFile(explicit) {
		takeProject, err := project.LoadProject(explicit)
		if err != nil {
			return project.Project{}, "", err
		}
		return takeProject, explicit, nil
	}
	sidecar := project.ProjectPath(source)
	if platform.IsRegularFile(sidecar) {
		takeProject, err := project.LoadProject(sidecar)
		if err != nil {
			return project.Project{}, "", err
		}
		return takeProject, sidecar, nil
	}
	width, height, fps, duration, err := probeSource(source)
	if err != nil {
		return project.Project{}, "", err
	}
	takeProject := project.ForTake(project.RelativeTake(source), width, height, fps, duration)
	takeProject.Normalize()
	return takeProject, sidecar, nil
}

func (s *Service) renderExportAndRecord(
	ctx context.Context,
	takeProject *project.Project,
	projectPath, input string,
	preset media.Preset,
	output string,
) (uint32, uint32, error) {
	width, height, err := s.renderExport(ctx, takeProject, input, preset, output)
	if err != nil {
		return 0, 0, err
	}
	takeProject.Canvas.Enabled = takeProject.Canvas.Enabled || preset.UsesCanvas()
	s.recordExport(takeProject, projectPath, input, preset, output, width, height)
	// Make or refresh the cover before the job record clears, so the finished
	// row lands with a real frame instead of the placeholder. A failure is
	// harmless: `reel thumbnails` will retry when history next opens.
	preview := s.paths.PreviewPath(output)
	platform.RemoveQuiet(preview)
	if !media.MakePreview(ctx, output, preview, 0.2) {
		s.logf("export: no cover for %s", output)
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	return width, height, nil
}

func (s *Service) exportJobCount() int {
	count := 0
	for _, job := range history.ListJobs(s.paths) {
		if job.IsExport() {
			count++
		}
	}
	return count
}

// exportRunningFor reports whether another detached export already targets
// this output. Two jobs for the same path would race to replace the same
// `.part` file.
func (s *Service) exportRunningFor(output string) bool {
	target, targetOK := platform.CanonicalPath(output)
	for _, job := range history.ListJobs(s.paths) {
		if !job.IsExport() || job.Output == "" {
			continue
		}
		if platform.SamePath(job.Output, output) {
			return true
		}
		if !targetOK {
			continue
		}
		if candidate, ok := platform.CanonicalPath(job.Output); ok && candidate == target {
			return true
		}
	}
	return false
}

// renderExport renders the take into output. It returns the actual encoded
// size, which can be smaller than the preset when a plain scale refuses to
// upscale.
func (s *Service) renderExport(
	ctx context.Context,
	takeProject *project.Project,
	input string,
	preset media.Preset,
	output string,
) (uint32, uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if !platform.IsRegularFile(input) {
		return 0, 0, fmt.Errorf("recording is missing at %s", input)
	}
	sourceWidth := takeProject.Source.Width
	sourceHeight := takeProject.Source.Height
	if sourceWidth == 0 || sourceHeight == 0 {
		return 0, 0, errors.New("the project has no source width and height")
	}
	fps := takeProject.Source.FPS
	if !platform.Finite(fps) || fps <= 0 {
		fps = 60
	}
	duration := takeProject.Source.Duration
	if !platform.Finite(duration) || duration <= 0 {
		duration = platform.DurationOf(input)
	}
	if duration <= 0 {
		return 0, 0, errors.New("the take has no duration")
	}

	pass, err := s.SourcePass(*takeProject, sourceWidth, sourceHeight, fps)
	if err != nil {
		return 0, 0, err
	}
	canvas := takeProject.Canvas
	canvas.Enabled = preset.UsesCanvas()
	useCanvas := canvas.Enabled
	var canvasPlan *media.CanvasPlan
	if useCanvas {
		planned := media.Plan(sourceWidth, sourceHeight, preset, canvas)
		canvasPlan = &planned
	}
	plainWidth, plainHeight := media.PlainSize(sourceWidth, sourceHeight, preset)
	outWidth, outHeight := plainWidth, plainHeight
	if canvasPlan != nil {
		outWidth, outHeight = canvasPlan.CanvasWidth, canvasPlan.CanvasHeight
	}

	var mask, shadow string
	if canvasPlan != nil {
		var maskErr error
		mask, shadow, maskErr = s.ensureMasks(ctx, canvas, *canvasPlan)
		if maskErr != nil {
			s.logf("export: canvas mask skipped: %v", maskErr)
			mask, shadow = "", ""
		}
	}

	// The work file must carry the output container, not the take's. A GIF
	// export from an MP4 take would otherwise be muxed as MP4.
	work := platform.WorkPath(output, output)
	args := []string{"-y", "-i", input}
	inputs := 1

	background := ""
	if useCanvas {
		background = backgroundImage(canvas, input)
	}
	fpsArg := strconv.FormatFloat(fps, 'f', 3, 64)
	durationArg := strconv.FormatFloat(duration, 'f', 3, 64)

	var backgroundIndex *int
	if background != "" {
		args = append(args, "-loop", "1", "-framerate", fpsArg, "-i", background)
		index := inputs
		inputs++
		backgroundIndex = &index
	}
	var maskIndex *int
	if mask != "" {
		args = append(args, "-loop", "1", "-framerate", fpsArg, "-i", mask)
		index := inputs
		inputs++
		maskIndex = &index
	}
	var shadowIndex *int
	if shadow != "" {
		args = append(args, "-loop", "1", "-framerate", fpsArg, "-i", shadow)
		index := inputs
		shadowIndex = &index
	}

	source := "[0:v]"
	if graph := pass.Combined(); graph != "" {
		// The camera/effect graph does not carry a trailing comma, and the
		// canvas chain below starts with `scale=`.
		source += graph + ","
	}
	chains := make([]string, 0, 8)
	canvasOut := "out"

	if canvasPlan != nil {
		plan := *canvasPlan
		chains = append(chains, fmt.Sprintf(
			"%sscale=%d:%d:flags=lanczos,format=rgba[fg]",
			source, plan.FitWidth, plan.FitHeight,
		))

		if maskIndex != nil {
			chains = append(chains, fmt.Sprintf("[%d:v]format=gray[roundmask]", *maskIndex))
			chains = append(chains, "[fg][roundmask]alphamerge[rounded]")
		} else {
			chains = append(chains, "[fg]null[rounded]")
		}

		if backgroundIndex != nil {
			chains = append(chains, fmt.Sprintf(
				"[%d:v]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1[bg]",
				*backgroundIndex, plan.CanvasWidth, plan.CanvasHeight, plan.CanvasWidth, plan.CanvasHeight,
			))
		} else {
			chains = append(chains, fmt.Sprintf(
				"color=c=0x%s:s=%dx%d:r=%s:d=%s[bg]",
				strings.TrimPrefix(backgroundHex(canvas), "#"),
				plan.CanvasWidth, plan.CanvasHeight, fpsArg, durationArg,
			))
		}

		blur, dy, hasShadow := shadowMetrics(canvas.Shadow)
		if shadowIndex != nil && hasShadow {
			pad := blur + dy
			// `alphamerge` takes its alpha from the mask, so the shadow's
			// opacity has to live in the mask itself. `color@0.35` drops its
			// alpha on a yuv frame and would paint an opaque black slab.
			chains = append(chains, fmt.Sprintf("[%d:v]format=gray,lut='val*0.35'[shadowmask]", *shadowIndex))
			chains = append(chains, fmt.Sprintf(
				"color=c=black:s=%dx%d:r=%s:d=%s[shadowcolor]",
				plan.FitWidth+pad*2, plan.FitHeight+pad*2, fpsArg, durationArg,
			))
			chains = append(chains, "[shadowcolor][shadowmask]alphamerge[shadow]")
			chains = append(chains, fmt.Sprintf(
				"[bg][shadow]overlay=x=%d:y=%d:shortest=1[base]",
				int64(plan.X)-int64(pad), int64(plan.Y)+int64(dy)-int64(pad),
			))
		} else {
			chains = append(chains, "[bg]null[base]")
		}

		chains = append(chains, fmt.Sprintf(
			"[base][rounded]overlay=x=%d:y=%d:shortest=1,format=yuv420p[%s]",
			plan.X, plan.Y, canvasOut,
		))
	} else {
		chains = append(chains, fmt.Sprintf(
			"%sscale=%d:%d:flags=lanczos,setsar=1,format=yuv420p[%s]",
			source, plainWidth, plainHeight, canvasOut,
		))
	}

	if preset == media.PresetGif {
		// The take was already scaled to the 720 long edge by media.PlainSize.
		chains = append(chains, fmt.Sprintf("[%s]fps=15,split[gif_a][gif_b]", canvasOut))
		chains = append(chains, "[gif_a]palettegen[palette]")
		chains = append(chains, "[gif_b][palette]paletteuse[gif]")
		canvasOut = "gif"
	}

	args = append(args, "-filter_complex", strings.Join(chains, ";"))
	args = append(args, "-map", "["+canvasOut+"]")
	if preset == media.PresetGif {
		args = append(args, "-an", "-loop", "0", "-c:v", "gif")
	} else {
		args = append(args, "-map", "0:a?", "-c:a", "aac", "-b:a", "192k")
		if preset.Extension() == "mp4" {
			args = append(args, "-movflags", "+faststart")
		}
		args = append(args,
			"-c:v", "libx264",
			"-preset", "veryfast",
			"-crf", preset.CRF(),
			"-pix_fmt", "yuv420p",
		)
	}
	args = append(args, "-t", durationArg, work)

	ok := platform.RunFFmpegContext(ctx, s.paths, args)
	pass.Cleanup()
	if !ok || !platform.ValidVideo(work) {
		platform.RemoveQuiet(work)
		return 0, 0, errors.New("the export pass failed")
	}
	if err := os.Rename(work, output); err != nil {
		return 0, 0, fmt.Errorf("cannot move the export to %s: %w", output, err)
	}
	return outWidth, outHeight, nil
}

func probeSource(take string) (uint32, uint32, float64, float64, error) {
	output, err := platform.RunStdoutWithin(20*time.Second, "ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate:format=duration",
		"-of", "json",
		take,
	)
	if err != nil {
		return 0, 0, 0, 0, errors.New("ffprobe is needed to export a take without a project")
	}
	var value struct {
		Streams []struct {
			Width     float64 `json:"width"`
			Height    float64 `json:"height"`
			FrameRate string  `json:"r_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal([]byte(output), &value); err != nil {
		return 0, 0, 0, 0, err
	}
	var width, height uint32
	frameRate := ""
	if len(value.Streams) > 0 {
		stream := value.Streams[0]
		width = uint32(stream.Width)
		height = uint32(stream.Height)
		frameRate = stream.FrameRate
	}
	if width == 0 || height == 0 {
		return 0, 0, 0, 0, fmt.Errorf("the take has no video dimensions: %s", take)
	}
	fps := parseRate(frameRate)
	if !platform.Finite(fps) || fps <= 0 {
		fps = 60
	}
	duration, err := strconv.ParseFloat(value.Format.Duration, 64)
	if err != nil || !platform.Finite(duration) {
		duration = 0
	}
	return width, height, fps, duration, nil
}

func parseRate(value string) float64 {
	numText, denText, found := strings.Cut(value, "/")
	if !found {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0
		}
		return parsed
	}
	num, err := strconv.ParseFloat(numText, 64)
	if err != nil {
		num = 0
	}
	den, err := strconv.ParseFloat(denText, 64)
	if err != nil {
		den = 1
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
