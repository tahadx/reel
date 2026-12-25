# Reel

Reel is a screen recorder for [Omarchy](https://omarchy.org). It lives in the
bar, records a window, monitor, or selected area, and keeps your takes in a
history you can open, trim with Omacut, or copy its path.

It uses `gpu-screen-recorder` for capture, with Omarchy's `wf-recorder` CPU
fallback when the GPU recorder is missing or cannot capture the machine, and
keeps its state separate from Omarchy's stock recorder, so both can be used
without stepping on each other.

![Reel panel](preview.png)

## Features

- Pick a window, monitor, or region with Omarchy's picker; recording starts
  after the countdown. `Shift+R` skips the picker and records the focused
  monitor at once.
- Pause and resume without ending the file (GPU takes; the CPU fallback records
  continuously).
- Optional replay buffer (off by default): keep the last 15s–1h of the focused
  monitor in memory or on disk, then save it with one press. **Buffer frame
  rate** defaults to **Default**, which follows the Recording frame rate; a
  pinned 30 fps uses less of the display GPU when an always-on encoder should
  not compete with a game, and 60/120 pin it higher. The buffer also uses a
  light CBR bitrate. It runs beside a normal take, and each saved clip lands in
  history like any take. Needs `gpu-screen-recorder`; the CPU fallback cannot
  keep a rolling buffer.
- Manual zoom during a take with touchpad pinch, `Ctrl+Alt` keyboard binds, or
  `Ctrl+Scroll`, capped at 2× by default; it is enabled while **Record the
  pointer** is on.
- Optional auto zoom in the save pass: clicks become camera blocks that use the
  same spring as manual zoom, and every take with telemetry writes an editable
  `project.json` into a hidden `.reel/` folder for re-rendering.
- Optional click effects in the save pass: a premium theme-accent ripple or
  halo is drawn at each click, follows the auto zoom camera, and stays on the
  clicked content when manual zoom magnified a monitor take.
- Silent by default, like Omarchy's recorder; desktop audio and microphone are
  opt-in. Optional microphone noise reduction, pointer capture, 30/60/120 fps,
  quality presets, codec and resolution limits, MP4/MKV, and a webcam corner
  overlay with a camera picker.
- A bar mark for the resting, recording, paused, closing, and replay-armed
  states.
- Start the next take while earlier takes are still being saved; each save runs
  as its own job, so several can land beside a recording.
- Recording history with previews, open in `mpv`, cut in Omacut, an actions
  menu with export, rename, share, and trash, path copy, and drag-out to drop
  the video into another app. Missing thumbnails are rebuilt from the take.
- Share exports: render a finished take as a vertical (9:16), square (1:1), or
  portrait (4:5) clip on a canvas that follows the active Omarchy theme, or as
  an MP4/MKV container change or a GIF. The original take is never replaced.
- Keyboard-first panel.

## Requirements

- Omarchy with the Quattro shell (`omarchy-shell`).
- `gpu-screen-recorder` (recommended) or `wf-recorder`, and `ffmpeg` (which
  provides `ffprobe`). Without `gpu-screen-recorder`, Reel records with
  `wf-recorder` on the CPU: pause, portal capture, and resolution limits are
  unavailable on that path.
- Omarchy's `omarchy-capture-region` picker and `slurp` for selection.
- `grim` for still previews.
- `mpv` for history playback and the webcam overlay.
- `wl-clipboard` for the history path-copy action and bounded pastes in the
  name fields.
- LocalSend for sharing takes through `omarchy share`.
- Optional: `omacut` for cutting takes.
- Linux x86_64 for the prebuilt engine. Other architectures must build from
  source; see [Development](docs/development.md).

Install these with Omarchy's package installer: `gpu-screen-recorder`,
`wf-recorder` (the CPU fallback), `ffmpeg`, `grim`, `slurp`, `mpv`, and
`wl-clipboard`.

`omacut` is optional: takes still open in `mpv` without it, but the Cut action
needs it.

## Install

```sh
omarchy plugin add https://github.com/tahadx/reel --enable
```

That installs the plugin and enables the widget. The shell service links the
`reel` command on startup.

**Run `install.sh` after installing if you want the optional Hyprland
keybindings:**

```sh
~/.config/omarchy/plugins/io.github.tahadx.reel/install.sh
```

The installer also checks the core dependencies. It asks before adding the
shortcuts; `--yes` adds them and `--no-binds` skips them.

If `omarchy-shell` is not running when the installer reaches the plugin step,
it keeps going, restarts the shell at the end, and checks the plugin again once
the shell is up. If the shell still cannot answer, it says so and exits nonzero
instead of leaving the install half-finished without a message.

Stop an active take before installing or updating. A plugin reload tears down
the panel process that keeps the recorder's telemetry listener alive; the take
would keep recording without pointer data, so auto zoom would drop out for the
rest of it. The installer refuses while Reel is recording or saving.

### Updating

```sh
reel update
```

`reel update` runs `omarchy plugin update io.github.tahadx.reel --yes`, then the
installer from the updated checkout. It follows the repository's latest commit;
there are no release downloads. The installer relinks the `reel` command,
rechecks dependencies, and restarts the Omarchy shell so the new widget is
loaded.

Reel also checks for newer commits by itself: once when the shell starts and
then once an hour. The check fetches the plugin's git origin and compares
commits, and a result is cached for the hour. A waiting update shows in the panel
footer; click the cue or press `Shift+U` to open the updater. `reel update
--check` prints the answer, `--json` prints it for the panel, and `--force`
ignores the cache.

Reel uses Omarchy's plugin updater, so the installed plugin must be a git
checkout. A development copy made with `./install.sh` is not a git checkout, or
is a clone left dirty by the copy, and `reel update` rejects it the same way
Omarchy does. Use a git-managed install to receive updates.

If a development install is stuck on a local branch, put it back on the
mainstream:

```sh
reel swap-main
```

It fetches `origin/main`, stashes local changes, saves local `main` commits on a
backup branch, checks out `main` tracking `origin/main`, and reinstalls. It
prompts first; `--yes` skips the prompt. It is a terminal command for development
work rather than a keybinding, because it rewrites the installed checkout.

Pass `--binds` to add or refresh the optional Hyprland shortcuts without
prompting:

```sh
reel update --binds
```

If the command is unavailable, run the two steps directly:

```sh
omarchy plugin update io.github.tahadx.reel
~/.config/omarchy/plugins/io.github.tahadx.reel/install.sh
```

Re-running the installer is safe. It only writes the shortcut block when you
accept at the prompt or pass `--yes`; `--no-binds` skips it explicitly.

### Default shortcuts

These are the shortcuts Reel offers to install. **They are not set by
default**: nothing is written to your Hyprland config unless you answer `y` at
the installer prompt or run it with `--yes`.

| Shortcut | Action |
| --- | --- |
| `Super + R` | Start or stop a take |
| `Super + Shift + R` | Open or close the Reel panel |
| `Super + Alt + O` | Pause or resume |
| `Ctrl + Alt + =` / `Ctrl + Alt + -` | Zoom in / out during a take |
| `Ctrl + Alt + 0` | Reset zoom to 1× |
| `Ctrl + Alt + 8` | Toggle between 1× and the zoom depth |
| `Ctrl + Scroll` | Zoom in / out during a take (no shortcut block needed) |
| `Ctrl + Alt + Scroll` | Zoom in / out during a take, from the optional shortcut block |
| `Ctrl + Alt + ←/→/↑/↓` | Pan the zoomed view during a take (hold to keep moving) |
| `Ctrl + Alt + Shift + ←/→/↑/↓` | Pan three times as far |

The full block, ready to copy, is in
[docs/bindings.md](docs/bindings.md).

Touchpad pinch zoom needs no shortcut: Reel registers it at the start of each
take. The zoom binds only act while a take is recording.

They are added as a marked block in `~/.config/hypr/bindings.lua`; run
`hyprctl reload` after adding them. The block uses key names, so the shortcuts
follow the active keyboard layout. Delete the block to remove them.

If `~/.local/bin` is not on your `PATH`, add it.

CLI options, files, uninstall, and troubleshooting are in
[docs/reference.md](docs/reference.md). The visual language is in
[docs/design.md](docs/design.md).

## Usage and keyboard shortcuts

Click the Reel mark in the bar to open the panel. Left-click toggles it,
right-click starts or pauses (or saves the replay buffer while it is armed), and
middle-click opens the recordings folder.

1. Press **Record** or click the preview, then click a window or monitor, or
   drag an area. `Shift+R` records the focused monitor directly, with no
   picker.
2. After the countdown (0 by default), Reel records. The panel closes so it
   does not appear in the take.

Pause or resume from the panel, the bar's right-click action, or `p`. Open
history from the **History** tab in the panel's navigation strip, or with
`Shift+H`. Drag a take row into another app to copy the video file there.
Opening a take in `mpv` or cutting it in Omacut closes the panel; opening the
recordings folder does too.

### Replay buffer

Turn on **Replay buffer** in Settings → **Recording** → **Replay** to keep the
last few seconds of the focused monitor ready without writing a file. Buffer
length is a preset or a custom 2–3600 seconds, frame rate is **Default** (follows
the Recording frame rate) or a pinned 30, 60, or 120, and storage is RAM
(default) or disk. **Save** in the panel, `b`, the bar's right-click, or
`reel replay save` publishes the whole buffer as a take; the buffer keeps
rolling after a save, and a normal recording runs beside it. The bar shows a
small accent dot while the buffer is armed. Replay clips are plain captures:
auto zoom, click effects, and the webcam corner are not built into a rolling
buffer. All replay options live on `reel replay` in the CLI; see
[docs/reference.md](docs/reference.md).

Press `e` on a selected take, or choose **Export** from its actions menu, to
make a share-ready clip. **Vertical**, **Square**, and **Portrait** put the take
on a canvas using the active theme's background, with padding, rounded corners,
and a soft shadow. **MP4** and **MKV** change the container at the source size,
and the menu offers whichever one is the opposite of the take; **GIF** is
silent and 15 fps. The result lands beside the take as
`<take>.<preset>.<ext>` (or `<take>.gif`), and the original file is untouched.
A take can export each preset once; an existing variant is disabled in the menu
and the CLI refuses it unless `--replace` is passed. A finished export is a
leaf: it can only be converted to the other container or **GIF**, never
re-canvased.
While an export renders, history shows a row for it like a take in the save
pass; up to two exports can run at once, and finished exports appear in history
like any other clip (including GIF), with a real cover generated before the row
lands.
`reel export <take> --preset vertical` does the same from a terminal.

A window is recorded as its **visible screen rectangle**, not an isolated
toplevel surface. Overlapping windows and window movement can appear in the
take. Monitors and dragged areas record exactly those screen pixels.

| Key | Action |
| --- | --- |
| `↑` / `↓` or `j` / `k` | Move between rows |
| `←` / `→` or `h` / `l` | Move horizontally; cycle the focused option |
| `Enter` / `Space` | Activate the selected action |
| `Tab` / `Shift+Tab` | Move between sections |
| `Esc` | Cancel the picker or countdown; go back, then close |
| `q` | Close the panel |
| `Shift+H` | Open or close history |
| `r` | Start or stop a take |
| `Shift+R` | Record the focused monitor, with no picker |
| `p` | Pause or resume |
| `b` | Save the replay buffer |
| `d` | Discard the current take (press twice) |
| `s` | Open or close settings |
| `a` | Open the selected take's actions menu |
| `e` | Export the selected take for sharing |
| `t` | Cut the selected take in Omacut |
| `x` / `Delete` | Trash the selected take (press twice) |
| `u` | Share the selected take with LocalSend |
| `n` | Rename the selected take |
| `c` | Copy the selected take's path |
| `o` | Open the recordings folder and close the panel |

### Zoom during a take

Manual zoom is on by default (Settings → **Manual zoom**). It needs **Record the
pointer** on, because the compositor magnifies the screen live; with the pointer
off the row is disabled and the take records at 1×. It only acts while a take is
recording; pausing or stopping resets the view to 1×.

- Touchpad pinch zooms at the pointer. Once already zoomed, a pinch that reads
  as a pan moves the viewport instead of changing the factor. With the opt-in
  `zoomFollow push` camera a pinch only zooms.
- `Ctrl + Alt + =` / `Ctrl + Alt + -` zoom in and out, `Ctrl + Alt + 0` resets,
  and `Ctrl + Alt + 8` toggles between 1× and the zoom depth.
- `Ctrl + Scroll` zooms in and out, smoothly: each notch moves the target and
  a short in-compositor ease glides the camera to it instead of stepping. Reel
  registers it when the take starts and removes it when the take ends, so
  Ctrl+scroll keeps its normal meaning in applications the rest of the time.
  `Ctrl + Alt + Scroll` also works when the optional shortcut block is
  installed.
- Monitor takes use the attached rigid camera: the point under the pointer is
  pinned to the middle of the crop, so the subject keeps the whole frame around
  it instead of being pushed against the edge. Moving the pointer pans that
  view. The zoom transition itself is the new spring, so the frame glides into
  the new depth instead of stepping. `Ctrl + Alt + ←/→/↑/↓` also pans from the
  keyboard (hold to keep moving, `Shift` for a longer step). A nudge moves the
  view about 60 px at the default depth (`reel config set panStep 30` or `120`
  changes it). Panning never changes the zoom depth, and it stays inside the
  recorded monitor. Set
  `reel config set zoomFollow push` for the stable detached camera instead: the
  frame holds still while the pointer moves and only pans when the pointer
  reaches the edge. A take with **Auto zoom** or **Click effects** on always
  uses the attached camera, so those save-pass effects stay aligned with what
  was clicked. Window and area takes keep the camera detached, so the pointer stays
  where it really is instead of being pulled to the screen centre and out of a
  small capture.

Zoom depth is 2× by default; `reel config set zoomMax 1.5`, `2.5`, or `3`
changes it. The keyboard and pan controls come from the optional shortcut
block; `Ctrl + Scroll` and touchpad pinch are registered by Reel when a take
starts. If you already have your own two-finger pinch binding, Reel overrides it
for the take and reloads your config afterwards so it comes back.

**Noise reduction** is off by default. Turn it on in Settings → **Recording**
with the microphone enabled; Reel reduces steady background noise during the
save pass, before the take is normalized. It only runs for takes that captured
the microphone. It uses FFmpeg's noise reduction, so EasyEffects is not
required.

**Record the pointer** lives in Settings → **Visuals** and controls whether the
pointer appears in the take. Reel keeps local pointer telemetry for later
save-pass work whenever the pointer is on or **Auto zoom** is on. **Manual zoom**
and **Click effects** need the pointer, so they are disabled while it is off.
That needs read access to `/dev/input`; add your user to the `input` group and
log in again. If the devices cannot be read, the take still records without
pointer telemetry.

**Auto zoom** sits below **Manual zoom** in Settings → **Visuals**, a single
on/off switch that is off by default. Turn it on and a press starts a short 2×
zoom block; a drag that begins with the press is followed smoothly until the
pointer settles. The block eases in over 0.6 s on the same spring as manual
zoom; the move starts 0.6 s before the click and lands on it, so it glides
instead of snapping. Every
button press inside the capture counts, so selecting text, moving a window, or
scrubbing a slider zooms and keeps the action in frame. Clicks outside a window
or area take are ignored, and the zoomed crop is always clamped inside the
capture. When a press only focuses a window, the block follows the part of the
screen that changes — the text you are typing and the caret next to it —
instead of zooming into an empty area.
The zoom works whether or not the pointer is shown; **Record the pointer**
controls only the visible pointer. Reel needs read access to `/dev/input` to see
the clicks; without it the take still saves, just without the automatic zoom.
If the camera pass itself fails, the take is still saved without the zoom and
the reason stays in the recorder log.

**Click effects** sits below **Record the pointer** in the Pointer section of
Settings → **Visuals**. It is off by default; pick **Ripple** or **Halo** to
draw a premium theme-accent effect at every click in the saved file. Ripple is
the signature ring and glow, Halo is a soft lens-like bloom. The row is disabled
while **Record the pointer** is off, and the engine leaves the effect off for
those takes. Effects are drawn for short taps — released within 280 ms and
within 15 px — so a drag zooms without drawing an effect. The effects are built
in the save pass from the same pointer telemetry as auto zoom, run when
**Click effects** is on, and follow the camera when a click zooms. The active
Omarchy accent is used, with a dark hairline so the effect reads on both light
and dark content. The choice is stored in the take's `project.json`, so
`reel render` reproduces the same effect even after a theme change.

**Show shortcuts** is the last switch in Settings → **Visuals**. While a take is
recording, turning it on shows a small animated card at the bottom of the screen
whenever you press an Omarchy shortcut — the keys and the action from the same
list Super+K shows, for example `SUPER + K` / `Keybindings`. Keycode binds read
as the symbol the leading keyboard layout prints, so `code:21` shows as
`SUPER + ^` on JIS. The hook is active
only for the length of the take, writes no keystrokes, and never takes keyboard
focus or clicks. It needs Hyprland 0.57+ with Lua events; without it the take
still records normally, just without the card.

Every saved take with telemetry writes a `project.json` into a hidden `.reel/`
folder beside it, even when auto zoom is off. The folder is owner-only and its
files are removed when the take is trashed. `reel render --project <path>`
renders the take again with the camera path in that file. The default output is
`<take-stem>.rendered.<ext>`, and the original take is never replaced. The
project schema and the keyframe fields are in
[docs/reference.md](docs/reference.md#re-rendering-a-take).

The settings page covers all capture options and the filename prefix. History
takes open in `mpv`; **Cut** sends the selected take to Omacut for trimming.

Takes are saved in the recordings folder, `~/Videos/reel` by default. Closing
the panel with `q` or `Esc` does not stop an active take; use `r` or the stop
action.

## Development

Build and test from the repository root:

```sh
mise install
go build ./cmd/reel
scripts/check
```

The Go version is pinned in `mise.toml`; without mise activation, prefix the Go
commands with `mise exec --`.

The plugin ships `bin/dist/reel-native`, so users do not need a Go toolchain.
[Development](docs/development.md) covers the prebuilt engine and
`scripts/refresh-dist`. Agent instructions live in
[docs/contributing/agent-guide.md](docs/contributing/agent-guide.md); they are
not a root `AGENTS.md`/`CLAUDE.md` because the plugin directory is copied
verbatim at install time.

## License

Reel is MIT. The static engine also links third-party Go modules and the Go
standard library; their notices are mapped in
[THIRD-PARTY.md](THIRD-PARTY.md) and shipped under `licenses/`. The development
install copies the notices into the installed plugin tree.
