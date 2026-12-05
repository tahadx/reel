package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ToolAvailable reports whether a program is on PATH.
func ToolAvailable(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

// RunResult is a finished child process.
type RunResult struct {
	Stdout string
	Stderr string
}

// Run executes a short command and captures its trimmed output.
func Run(program string, args ...string) (RunResult, error) {
	cmd := exec.Command(program, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := RunResult{
		Stdout: strings.TrimSpace(stdout.String()),
		Stderr: strings.TrimSpace(stderr.String()),
	}
	if err != nil {
		return result, commandError(program, result.Stderr, err)
	}
	return result, nil
}

// RunContext executes a short command and cancels it with ctx.
func RunContext(ctx context.Context, program string, args ...string) (RunResult, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := RunResult{
		Stdout: strings.TrimSpace(stdout.String()),
		Stderr: strings.TrimSpace(stderr.String()),
	}
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, commandError(program, result.Stderr, err)
	}
	return result, nil
}

// RunStdout runs a command and returns its output when it succeeds.
func RunStdout(program string, args ...string) (string, error) {
	output, err := Run(program, args...)
	if err != nil {
		return "", err
	}
	return output.Stdout, nil
}

// RunStdoutWithin runs a short command and gives up after timeout, killing it.
func RunStdoutWithin(timeout time.Duration, program string, args ...string) (string, error) {
	return runStdoutWithin(context.Background(), program, args, nil, timeout, true)
}

// RunStdoutWithinContext is RunStdoutWithin with cancellation.
func RunStdoutWithinContext(ctx context.Context, timeout time.Duration, program string, args ...string) (string, error) {
	return runStdoutWithin(ctx, program, args, nil, timeout, true)
}

// RunStdoutWithinEnv is RunStdoutWithin with extra environment variables.
func RunStdoutWithinEnv(envs []string, timeout time.Duration, program string, args ...string) (string, error) {
	return runStdoutWithin(context.Background(), program, args, envs, timeout, true)
}

// RunStdoutWithinEnvContext is RunStdoutWithinEnv with cancellation.
func RunStdoutWithinEnvContext(ctx context.Context, envs []string, timeout time.Duration, program string, args ...string) (string, error) {
	return runStdoutWithin(ctx, program, args, envs, timeout, true)
}

// RunStdoutWithinAny keeps the output even when the program exits nonzero.
func RunStdoutWithinAny(timeout time.Duration, program string, args ...string) (string, error) {
	return runStdoutWithin(context.Background(), program, args, nil, timeout, false)
}

func runStdoutWithin(parent context.Context, program string, args, envs []string, timeout time.Duration, requireSuccess bool) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), envs...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	output := strings.TrimSpace(stdout.String())
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("%s timed out after %s", program, timeout)
	}
	if parent.Err() != nil {
		return "", parent.Err()
	}
	if err != nil {
		if !requireSuccess {
			return output, nil
		}
		return "", commandError(program, strings.TrimSpace(stderr.String()), err)
	}
	return output, nil
}

// RunOK runs a command for its exit status only.
func RunOK(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	return cmd.Run()
}

// commandError keeps the failing program and its stderr on the error chain.
func commandError(program, stderr string, err error) error {
	if stderr == "" {
		return fmt.Errorf("%s: %w", program, err)
	}
	return fmt.Errorf("%s: %w: %s", program, err, stderr)
}
