# Agent guide

This is the project guide for coding agents. It lives here instead of a root
`CLAUDE.md`/`AGENTS.md` because the plugin repository is copied verbatim into
the Omarchy plugin directory at install time; agent instruction files must not
be auto-activated in the shipped tree. Point an agent at this file explicitly.

Reel is an Omarchy bar plugin for screen recording (`io.github.tahadx.reel`): a QML bar widget and panel backed by a static Go engine in `cmd/reel` and `internal/`. The panel starts, pauses, discards, and manages takes; the engine owns capture, finalize, config, and state.

This repo is the plugin root. `omarchy plugin add` clones it directly into `~/.config/omarchy/plugins/io.github.tahadx.reel/`, so `manifest.json`, `install.sh`, `LICENSE`, `README.md`, `preview.png`, and `bin/` must stay at the repo root. The QML and its JavaScript live together in `ui/`; the manifest entry points are relative paths into that folder.

## Read these first

| File                | What it is                                                                             | When to read it                             |
| ------------------- | -------------------------------------------------------------------------------------- | ------------------------------------------- |
| `docs/design.md`    | **The design system.** Tokens, layout, panel anatomy, motion, copy, interaction rules. | Before any panel or visual change           |
| `docs/reference.md` | CLI, config keys, capture behavior, save pass, troubleshooting.                        | Before changing engine behavior or settings |
| `README.md`         | User-facing features, shortcuts, install, marketplace copy.                            | Before changing a user-visible feature      |
| `manifest.json`     | Plugin id, kinds, settings schema, defaults.                                           | Before adding or changing a setting         |

## Omarchy skills

Load only the skill matching your current task before touching code (do not load all of them). If your agent has no skill loader, read `~/.local/share/octomarchy/skills/<name>/SKILL.md` if present locally.

| Area                                              | Skill                  |
| ------------------------------------------------- | ---------------------- |
| Plugin manifest, kinds, entry points, marketplace | `omarchy-plugins`      |
| Omarchy CLI, themes, bar layout, user config      | `omarchy-system`       |
| QML, Quickshell, bar widgets, services            | `qml-quickshell`       |
| Panel and bar UI, spacing, states, motion         | `ui-ux`                |
| Hyprland binds, window rules, monitors            | `hyprland`             |
| JavaScript modules next to QML                    | `javascript-qml`       |
| Marketplace security review                       | `plugin-security`      |
| GitHub, PRs, marketplace issue workflow           | `github`               |
| Branches, commits, plugin updates                 | `git-workflow`         |
| Small diffs, validation, definition of done       | `software-engineering` |

## Architecture: an Omarchy bar plugin

Reel runs **inside `omarchy-shell`**, Omarchy's long-lived Quickshell process, as
the plugin `io.github.tahadx.reel`. It has two entry points: `ui/Panel.qml` (kind
`bar-widget`) and `ui/Service.qml` (kind `service`). `ui/Panel.qml` extends `qs.Ui`'s
`Panel`, so the shell owns the window, summon/hide, and key handling; the panel
is not an app of its own.

QML and the engine talk over **process boundaries**. `ui/Service.qml` runs
`reel status --json` and `reel recent --json --limit 20` on a timer through
Quickshell `Process`, which keeps the bar timer honest while the panel is closed.
The CLI owns the recording; QML only drives it and reads state.

The only socket is the engine's: `$XDG_RUNTIME_DIR/reel/recorder.sock`, which
`reel` uses to drive `gpu-screen-recorder` for pause/resume and live zoom. QML
never opens it.

```text
bar widget / panel    ui/Panel.qml + qs.Ui Panel + qs.Commons
        │  Quickshell Process: reel <command> --json   (no socket on this hop)
        ▼
bin/reel wrapper → bin/dist/reel-native   (Go engine, cmd/reel + internal/)
        │  Unix socket: $XDG_RUNTIME_DIR/reel/recorder.sock
        ▼
gpu-screen-recorder / wf-recorder / ffmpeg   (capture, then finalize save pass)
        │
        └── config   ~/.config/omarchy/reel.json
            runtime  $XDG_RUNTIME_DIR/reel/{state.json,saves/,reel.log,recorder.sock}
            takes    output dir
```

**Keep dependencies near zero:** QML, plain JS, and the shipped Go engine,
using only what Omarchy already ships (Quickshell, Qt, bash,
`gpu-screen-recorder` or its `wf-recorder` CPU fallback, `ffmpeg`). No new QML
import, Node runtime, npm package, or native module without asking first.

**Replacement bars:** the stock Omarchy bar gives a widget the live service. A
replacement bar (Station, for example) gives it a service-less facade whose
`bar.shell.serviceFor()` always returns `null`. `ui/Service.qml` publishes a live
reader and a closed action list through `ui/Bridge.js`, and `ui/Panel.qml` falls back
to it when `bar.shell.serviceFor()` returns nothing. Import `Bridge.js` at the
top level of both entry points; importing it from a nested QML type creates a
second `.pragma library` instance with no publisher.

To learn the host, read the shell's own code in `$OMARCHY_PATH/shell/`
(`/usr/share/omarchy/shell`):

- `shell.qml` — plugin loading, `summon`/`hide`/`toggle`, and the scoped `shell`
  API
- `Ui/Panel.qml`, `Ui/PanelHero.qml`, `Ui/PanelActionButton.qml`,
  `Ui/PanelController.qml` — the base panel Reel extends; read these before
  changing layout or focus behavior
- `plugins/panels/`, `plugins/bar/` — small plugins built the same way, one with
  a bar widget and a panel
- `Commons/{Style,Color,Util}.qml` — tokens; use these instead of a private
  palette
- `default/agents/skills/omarchy/plugins.md` — plugin safety rules; use
  `textFormat: Text.PlainText` for any dynamic text

Rules that follow from this:

- **State & paths:** user config lives in `~/.config/omarchy/reel.json`; runtime
  state, the recorder socket, and logs live under `$XDG_RUNTIME_DIR/reel/`.
- **Scope:** the panel is the only interface. There is no timeline, and no
  separate app or window. Save-pass effects belong in the save pass
  (`finalize.go` / `render.go`) and must be re-runnable from a project file once
  that lands.
- **Never block the shell:** QML must survive an engine error. Parse defensively,
  show `lastError`, never wait synchronously on a command.
- **Static binary:** `bin/dist/reel-native` is built by `scripts/refresh-dist` for
  linux/amd64 with `CGO_ENABLED=0`, `-trimpath`, and an empty linker build id.
  Its fingerprint covers `go.mod`, `go.sum`, `mise.toml`, `cmd/`, and `internal/`; CI
  verifies exact bytes. Never hand-edit it. The rebuild step is in
  Verification below.

## Repo layout

```text
manifest.json            plugin registration, kinds, settings schema
ui/Panel.qml             bar widget, panel, settings, history, take menu
ui/Service.qml           shell service and history shaping
ui/ShortcutOverlay.qml   recording-only shortcut toast and its Hyprland hook
ui/Shortcuts.js          pure bind/keymap/event helpers for that overlay
ui/Bridge.js             service-to-widget bridge for replacement bars
ui/Model.js              pure state and history helpers
ui/Countdown.qml         countdown overlay
ui/GuardedInput.qml      bounded-paste text field
ui/CarryStart.qml        steps the panel aside before a take drag starts
ui/tests/                QML tests for the UI helpers
install.sh               dependency check, engine install, bar widget, binds
cmd/reel/main.go         entry point; discovers the layout and wires every slice
internal/platform/       shared infrastructure: paths, exec, JSON, ffmpeg, theme
internal/config/         settings document and repository
internal/state/          recorder state and quarantine ledger
internal/capture/        geometry, monitors, clients, target normalization
internal/motion/         pure springs, samples, activity math
internal/project/        take project document and camera plan
internal/media/          share presets and preview frames
internal/effects/        click effects and camera filter
internal/history/        save jobs, recent takes, trash, rename
internal/zoom/           live zoom, recording zoom, auto-zoom refiner
internal/telemetry/      pointer telemetry capture, parsing, storage
internal/process/        child-process supervision and capture readiness
internal/webcam/         mpv overlay and camera device list
internal/export/         export, render, finalize, trim, canvas, variants
internal/recorder/       start/stop, capture process, encoder, audio, target
internal/status/         status document and state recovery
internal/doctor/         diagnostics, output folder, audio device list
internal/update/         plugin updater
internal/cli/            root command, slice wiring, result rendering
bin/                     shipped runtime helpers: reel, configure, uninstall, clipboard, binds
scripts/                 development-only: check, refresh-dist, lint-qml, test-qml, install.test.sh
docs/                    design.md (UI system), reference.md (CLI/config), development.md, bindings.md, contributing/agent-guide.md
preview.png              marketplace preview (shows the panel only)
```

## Ground rules & hard constraints

1. **Theme is the brand.** Use `Commons.Color.*`, `Style.*`, and `Util.alpha()`. Never add a private palette or hardcoded UI colors.
2. **Fixed frame, moving content.** The primary actions, settings tabs, and footer never scroll; only the page body scrolls.
3. **Panel, manifest, and engine stay in sync.** Every new setting requires a `manifest.json` schema entry, a `ui/Panel.qml` row, and engine support in the same change. Never render a UI row the engine cannot honor.
4. **Pointer behavior is sacred.** `cursor` on keeps today's baked pointer; `cursor` off keeps today's no-pointer take. Auto zoom can run without the pointer in the frame. Manual zoom and click effects require the pointer, so they are disabled while it is off. There is no capture mode. Cursor synthesis is a render choice (`cursorStyle=baked|synthetic`), and it strips the pointer only after telemetry starts.
5. **Zero new heavy dependencies.** Keep the engine static and self-contained. Do not add a large dependency or external runtime dependency without asking first.
6. **No symlinks anywhere.** `omarchy plugin validate .` rejects symlinks inside the plugin tree.
7. **Never edit installed files.** Do not touch `/usr/share/omarchy` or `~/.config/omarchy/plugins/io.github.tahadx.reel/` directly. Edit the checkout and run `./install.sh`.
8. **Git & push discipline.** Keep diffs small. Never push, force-push, or rewrite git history unless the user explicitly asks.
9. **Sync docs in the same commit.** Update `docs/design.md` for panel/UI changes, and `docs/reference.md` + `README.md` for CLI, config, or user-facing behavior changes. If docs and code disagree, fix both.

## Security & privacy

- **No shell interpolation:** Never interpolate user text into a shell command or `sh -c`. Pass queries, filenames, paths, and prompts via `stdin` or discrete `argv` elements.
- **Path validation:** Reject empty, `NUL`, and newline values whenever a path is expected.
- **Safe QML text rendering:** Always use `Text.PlainText` for dynamic or user-controlled strings; never use `Text.RichText`.
- **Permissions & network:** Preserve `0700` runtime/preview directory permissions and atomic file writes. No telemetry, analytics, or credential handling. The only automatic network access is the update check: the shell service runs `reel update --check` once at startup and then hourly, which runs `git fetch` against the plugin's `origin`, refuses remotes with embedded credentials, and caches the answer for an hour. The panel and footer only read that cached report. The explicit `reel update` delegates to `omarchy plugin update`.
- **Log & repo hygiene:** Log actions, never payloads, secrets, tokens, or environment dumps. Treat `~/.config/omarchy/reel.json`, recordings, and local notes as private—never commit them or paste them into issues/screenshots.

## Known pitfalls

- **Legacy config keys:** Older `~/.config/omarchy/reel.json` files may contain deprecated keys (`autoZoom`, `followMouse`, `spotlight`, `mode`). Ignore them silently—do not reuse those key names or delete user data.
- **Countdown quarantine:** Countdown captures are saved as `-untrimmed`. Keep them out of the history model and never trim them in place.
- **QML caching:** Opening the panel alone may serve cached QML. Run `omarchy-restart-shell` (or `./install.sh` when manifest/installer changes) before manual testing.
- **PATH shadowing:** `reel` on `PATH` may point to the installed plugin binary rather than your local build. Verify which binary you are invoking.
- **Single live desktop:** `./install.sh`, `omarchy theme set`, and `omarchy-restart-shell` mutate the live desktop session. Never run them from two checkouts simultaneously.

## Verification & Definition of Done

A change is done only when `scripts/check` passes. It is the single list CI
runs: format, vet, tests, shellcheck, the installer test, QML syntax and tests,
the plugin contract, and the dist fingerprint.

```sh
scripts/check
```

Rebuild the shipped binary when `cmd/`, `internal/`, `go.mod`, `go.sum`, or
`mise.toml` changed, and commit it with the source:

```sh
scripts/refresh-dist
```

The engine is split into vertical slices under `internal/`. Shared
infrastructure lives in `platform`. Each feature slice owns its repository
and service as files, not as layer packages. `cmd/reel/main.go` is the
composition root: `main` owns signals and the exit status, and `run` binds
every slice explicitly. Slices receive their sibling slices through their
constructors; they never construct each other. `internal/cli` owns the Cobra controllers and renders their results. The entry point
discovers the runtime layout, wires the slices, executes the command tree, and
maps the result to an exit status.

Tests must stay off the live desktop. `scripts/test-qml` forces the offscreen Qt
platform, and the test scripts set `REEL_NO_NOTIFY=1` so a failure path cannot
pop a notification. Keep both in any new test path; never let a test open a real
panel or window or call `omarchy-notification-send`.

### Live desktop testing (when UI or shell integration changes)

```sh
# Inspect runtime & CLI state
reel config
reel status
reel config apply '{"cursor":"off"}'

# Capture panel screenshot
omarchy-shell io.github.tahadx.reel open
grim /tmp/reel-panel.png
omarchy-shell io.github.tahadx.reel close
```

- **Surface coverage:** Test the panel, countdown, history, take menu, and settings tabs when modifying shared row or cursor code.
- **Synthetic input:** Only send keys with `wtype` after confirming the panel has focus; early keystrokes leak into the underlying window.
- **Debugging:** Inspect `$XDG_RUNTIME_DIR/reel/reel.log` and `reel status` if a take or panel state misbehaves.
- **Final report:** Always list files changed, commands run, verification evidence, and any deferred work.

## Commits

Every commit must have a description body, not just a subject line.

Subject: `type(area): summary` (50 characters or less). `type` is one of `feat`,
`fix`, `docs`, `refactor`, `test`, `chore`, `build`. `area` is the part touched:
`panel`, `settings`, `history`, `engine`, `finalize`, `recorder`, `cli`, `dist`,
`docs`, `ci`, `install`, `marketplace`. Then the summary. Body: what was wrong,
what the fix does, and how it was verified (build, tests,
`omarchy plugin validate .`, live panel check).

## Updating

`reel update` runs `omarchy plugin update io.github.tahadx.reel --yes`, then `./install.sh` from the updated checkout. The installer ends with `omarchy restart shell` so the new QML is loaded. Updates follow the repository's commits; there is no release pipeline. `reel update --check [--json] [--force]` fetches the origin and reports how many commits are waiting; the shell service runs it once at startup and then hourly, caching the answer for the hour, and the panel footer shows the cue. Reel uses Omarchy's plugin updater, so a copied development install (no `.git`, or a clone left dirty by the copy) is rejected just like any other non-git or dirty plugin. `reel swap-main` is the development recovery path: when the installed checkout is on a local branch, it stashes local changes, saves local main commits on a backup branch, checks out main tracking origin/main, and reinstalls. It is intentionally CLI-only; do not add it to the optional shortcut block.

## Marketplace

- Required at the repo root: `LICENSE`, `README.md`, `manifest.json`, `preview.png`.
- `preview.png` shows the panel only, not the full desktop.
- `omarchy plugin validate .` must pass, and the tree may hold no symlinks.
- No secrets, logs, recordings, or local config in the committed tree.
- The plugin id is `io.github.tahadx.reel`; keep it stable.
- Marketplace update verification: `omacom/omarchy-plugin-marketplace#15872`.

## Status

- **Shipped:** settings tabs (Recording, Visuals, Shortcuts), fixed tab strip, save-pass noise reduction, countdown quarantine, history actions (open/cut/export/share/trash/copy path), the theme canvas and share presets (`vertical`, `square`, `portrait`, `mp4`, `mkv`, `gif`), live/manual zoom, pause/resume, cursor capture, webcam corner overlay, recording-only shortcut toast, and bar states.
- **Open:** marketplace update verification at `omacom/omarchy-plugin-marketplace#15872`, pending maintainer review.
