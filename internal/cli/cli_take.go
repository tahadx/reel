package cli

import (
	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/recorder"
)

func addTakeCommands(root *cobra.Command, svc *Engine) {
	start := &cobra.Command{
		Use:   "start",
		Short: "Start a recording, selecting a target and beginning immediately.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			started, err := svc.Recorder.Start(cmd.Context(), startArgs(cmd))
			return startResult(started, err)
		},
	}
	addStartFlags(start)

	toggle := &cobra.Command{
		Use:   "toggle",
		Short: "Start a recording, or stop the one in progress.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			started, err := svc.Recorder.Toggle(cmd.Context(), startArgs(cmd))
			return startResult(started, err)
		},
	}
	addStartFlags(toggle)

	stop := &cobra.Command{
		Use:   "stop",
		Short: "Stop the take and save it, or discard it.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			discard, _ := cmd.Flags().GetBool("discard")
			output, err := svc.Recorder.Stop(discard)
			if err != nil {
				return err
			}
			return startResult(output, nil)
		},
	}
	stop.Flags().Bool("discard", false, "Discard the take instead of saving it.")

	pause := &cobra.Command{
		Use:   "pause",
		Short: "Pause the recorder.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Recorder.Pause()
		},
	}

	resume := &cobra.Command{
		Use:   "resume",
		Short: "Resume a paused recorder.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Recorder.Resume()
		},
	}

	togglePause := &cobra.Command{
		Use:   "toggle-pause",
		Short: "Pause a recording, or resume it when already paused.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Recorder.TogglePause()
		},
	}

	root.AddCommand(start, toggle, stop, pause, resume, togglePause)
}

func addStartFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.String("target", "", "Capture target, skipping the picker.")
	flags.String("desktop-audio", "", "Desktop/system audio: on or off.")
	flags.String("microphone-audio", "", "Microphone audio: on or off.")
	flags.String("mic", "", "Alias for --microphone-audio.")
	flags.String("noise-reduction", "", "Microphone noise reduction: on or off.")
	flags.String("noise-cancellation", "", "Alias for --noise-reduction.")
	flags.String("desktop-device", "", "Audio device for desktop audio capture.")
	flags.String("microphone-device", "", "Audio device for microphone capture.")
	flags.String("cursor", "", "Draw the cursor: on or off.")
	flags.String("webcam", "", "Webcam corner: on or off.")
	flags.String("webcam-device", "", "Camera device for the webcam corner.")
	flags.String("countdown", "", "Countdown seconds before recording.")
	flags.String("fps", "", "Frame rate.")
	flags.String("quality", "", "Quality preset.")
	flags.String("codec", "", "Video codec.")
	flags.String("resolution", "", "Capture resolution.")
	flags.String("container", "", "Output container.")
	flags.String("output-dir", "", "Recordings folder.")
	flags.String("filename-prefix", "", "Prefix for the saved filename.")
	flags.String("manual-zoom", "", "Manual zoom during recording: on or off.")
	flags.Float64("zoom-max", 0, "Maximum manual zoom depth.")
	flags.String("auto-zoom", "", "Auto zoom the saved take: on or off.")
	flags.String("click-effects", "", "Click effect: off, ripple, or halo.")
}

func startArgs(cmd *cobra.Command) recorder.StartArgs {
	return recorder.StartArgs{
		Target:            optionalString(cmd, "target"),
		DesktopAudio:      optionalString(cmd, "desktop-audio"),
		MicrophoneAudio:   stringAlias(cmd, "microphone-audio", "mic"),
		NoiseCancellation: stringAlias(cmd, "noise-reduction", "noise-cancellation"),
		DesktopDevice:     optionalString(cmd, "desktop-device"),
		MicrophoneDevice:  optionalString(cmd, "microphone-device"),
		Cursor:            optionalString(cmd, "cursor"),
		Webcam:            optionalString(cmd, "webcam"),
		WebcamDevice:      optionalString(cmd, "webcam-device"),
		Countdown:         optionalString(cmd, "countdown"),
		FPS:               optionalString(cmd, "fps"),
		Quality:           optionalString(cmd, "quality"),
		Codec:             optionalString(cmd, "codec"),
		Resolution:        optionalString(cmd, "resolution"),
		Container:         optionalString(cmd, "container"),
		OutputDir:         optionalString(cmd, "output-dir"),
		FilenamePrefix:    optionalString(cmd, "filename-prefix"),
		ManualZoom:        optionalString(cmd, "manual-zoom"),
		ZoomMax:           optionalFloat(cmd, "zoom-max"),
		AutoZoom:          optionalString(cmd, "auto-zoom"),
		ClickEffects:      optionalString(cmd, "click-effects"),
	}
}
