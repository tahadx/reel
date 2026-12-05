package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// backgroundHex is the canvas fill: the live theme background, an explicit
// project color, or the fallback the contract names.
func backgroundHex(canvas project.Canvas) string {
	value := strings.TrimSpace(canvas.Background)
	if value == "theme" {
		return platform.ThemeColor("background", "#1e1e2e")
	}
	if color, ok := platform.ValidColor(value); ok {
		return color
	}
	return "#1e1e2e"
}

// backgroundImage resolves a canvas image relative to the take unless it is
// absolute. A missing image is not an error: the export falls back to the
// theme color.
func backgroundImage(canvas project.Canvas, take string) string {
	raw := strings.TrimSpace(canvas.Image)
	if raw == "" {
		return ""
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(take), path)
	}
	if platform.IsRegularFile(path) {
		return path
	}
	return ""
}

// shadowMetrics is the blur radius and downward offset of the shadow, in
// output pixels.
func shadowMetrics(style string) (uint32, uint32, bool) {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "small":
		return 8, 6, true
	case "large":
		return 28, 16, true
	case "none":
		return 0, 0, false
	default:
		return 16, 10, true
	}
}

// ensureMasks generates the rounded-corner mask and, when the shadow is on,
// the blurred shadow mask. A failed shadow only costs the shadow; the caller
// degrades the visual layers independently.
func (s *Service) ensureMasks(ctx context.Context, canvas project.Canvas, plan media.CanvasPlan) (string, string, error) {
	blur, dy, hasShadow := shadowMetrics(canvas.Shadow)
	if !hasShadow {
		mask, err := s.ensureMask(ctx, plan.Radius, plan.FitWidth, plan.FitHeight)
		return mask, "", err
	}
	mask, err := s.ensureMask(ctx, plan.Radius, plan.FitWidth, plan.FitHeight)
	if err != nil {
		return "", "", err
	}
	if mask == "" {
		return "", "", nil
	}
	pad := blur + dy
	shadow := shadowPath(s.paths, plan.FitWidth, plan.FitHeight, plan.Radius, blur, pad)
	if !platform.IsRegularFile(shadow) {
		args := []string{
			"-y",
			"-i", mask,
			"-vf", fmt.Sprintf("pad=iw+2*%d:ih+2*%d:%d:%d:color=black,boxblur=%d:2", pad, pad, pad, pad, blur),
			"-frames:v", "1",
			shadow,
		}
		if !platform.RunFFmpegContext(ctx, s.paths, args) {
			s.logf("export: shadow mask could not be generated")
			return mask, "", nil
		}
		setOwnerOnly(shadow)
	}
	return mask, shadow, nil
}

func (s *Service) ensureMask(ctx context.Context, radius, width, height uint32) (string, error) {
	if radius == 0 {
		return "", nil
	}
	path := maskPath(s.paths, width, height, radius)
	if platform.IsRegularFile(path) {
		return path, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	expression := fmt.Sprintf(
		"format=gray,geq=lum='255*if(lte(hypot(max(%d-X,0)+max(X-(%d-1-%d),0),max(%d-Y,0)+max(Y-(%d-1-%d),0)),%d),1,0)'",
		radius, width, radius, radius, height, radius, radius,
	)
	args := []string{
		"-y",
		"-f", "lavfi",
		"-i", fmt.Sprintf("color=c=black:s=%dx%d:r=1", width, height),
		"-vf", expression,
		"-frames:v", "1",
		path,
	}
	if !platform.RunFFmpegContext(ctx, s.paths, args) {
		return "", errors.New("the rounded mask could not be generated")
	}
	setOwnerOnly(path)
	return path, nil
}

func maskPath(paths platform.Paths, width, height, radius uint32) string {
	return filepath.Join(paths.Runtime, "masks", fmt.Sprintf("%dx%d-r%d.png", width, height, radius))
}

func shadowPath(paths platform.Paths, width, height, radius, blur, pad uint32) string {
	return filepath.Join(paths.Runtime, "masks", fmt.Sprintf(
		"%dx%d-r%d-shadow%d-p%d.png", width, height, radius, blur, pad,
	))
}

func setOwnerOnly(path string) {
	_ = os.Chmod(path, 0o600)
}
