package export

import (
	"os"
	"os/exec"
	"strconv"
)

// SpawnFinalize starts the internal save pass without keeping the caller
// alive. It returns the child's pid. The job record, not the spawning command,
// owns the work from here.
func (s *Service) SpawnFinalize(args FinalizeArgs) (int, error) {
	argv := []string{
		"__finalize",
		"--file", args.File,
		"--output", args.Output,
		"--preview", args.Preview,
		"--trim-start", strconv.FormatFloat(args.TrimStart, 'f', 3, 64),
		"--started-at", strconv.FormatInt(args.StartedAt, 10),
		"--target", args.Target,
		"--target-kind", args.TargetKind,
		"--target-label", args.TargetLabel,
		"--auto-zoom-depth", strconv.FormatFloat(args.AutoZoomDepth, 'f', 3, 64),
	}
	if args.ClickEffects != "" && args.ClickEffects != "off" {
		argv = append(argv, "--click-effects", args.ClickEffects)
	}
	if args.NoiseCancellation {
		argv = append(argv, "--noise-cancellation")
	}
	if args.AutoZoom {
		argv = append(argv, "--auto-zoom")
	}
	if args.Project != "" {
		argv = append(argv, "--project", args.Project)
	}
	if args.Telemetry != "" {
		argv = append(argv, "--telemetry", args.Telemetry)
	}
	if args.Job != "" {
		argv = append(argv, "--job", args.Job)
	}
	if args.Notification != "" {
		argv = append(argv, "--notification", args.Notification)
	}
	if args.NoTelemetry {
		argv = append(argv, "--no-telemetry")
	}
	return s.spawnDetached(argv)
}

// spawnExport starts a detached export job.
func (s *Service) spawnExport(source, projectPath, preset, output, job string, replace bool) error {
	argv := []string{
		"__export",
		"--source", source,
		"--preset", preset,
		"--output", output,
		"--job", job,
	}
	if projectPath != "" {
		argv = append(argv, "--project", projectPath)
	}
	if replace {
		argv = append(argv, "--replace")
	}
	_, err := s.spawnDetached(argv)
	return err
}

// spawnDetached runs this binary in a child that outlives the caller, with its
// output in the take log.
func (s *Service) spawnDetached(argv []string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(s.paths.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()

	cmd := exec.Command(exe, argv...)
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
	}()
	return pid, nil
}
