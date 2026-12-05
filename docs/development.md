# Development

Reel is a Go engine plus an Omarchy QML plugin. The plugin ships a prebuilt
engine, so a normal install does not need Go.

## Layout

- `go.mod`, `cmd/reel/main.go`, and `internal/` — the entry point and the
  engine, including its CLI tree. `main.go` wires every slice explicitly.
- `internal/platform/` — shared infrastructure: paths, exec, JSON, ffmpeg, theme.
- `internal/config/` — the settings document and its service.
- `internal/state/` — recorder state and the quarantine ledger.
- `internal/capture/` — geometry, monitors, clients, and target normalization.
- `internal/motion/` — pure springs, samples, and activity math.
- `internal/project/` — the take project document and camera plan.
- `internal/media/` — share presets and preview frames.
- `internal/effects/` — click effects and the camera filter.
- `internal/history/` — save jobs, recent takes, trash, and rename.
- `internal/zoom/` — live zoom, recording zoom, and the auto-zoom refiner.
- `internal/telemetry/` — pointer telemetry capture, parsing, and storage.
- `internal/process/` — child-process supervision and capture readiness.
- `internal/webcam/` — the mpv overlay and camera device list.
- `internal/export/` — export, render, finalize, trim, canvas, and variants.
- `internal/recorder/` — start/stop, capture process, encoder, audio, and target.
- `internal/status/` — the status document and state recovery.
- `ui/Panel.qml`, `ui/GuardedInput.qml`, `ui/Service.qml`, and `ui/Model.js` —
  the bar widget, bounded-paste text field, background service, and pure
  JavaScript helpers.
- `bin/dist/reel-native` — the committed static linux/amd64 engine.
- `bin/dist/reel-native.fingerprint` — source fingerprint for the local hook.
- `scripts/refresh-dist` — rebuilds the committed engine from this tree.
- `bin/clipboard` — the bounded clipboard reader used by the name fields.
- `THIRD-PARTY.md` and `licenses/` — notices for the linked engine.
- `scripts/` — `check`, `refresh-dist`, `lint-qml`, `test-qml`, and the
  installer regression test. These are development-only and are not installed.
- `ui/tests/` — QML tests for the UI helpers.

The engine is split into vertical slices under `internal/`. `internal/platform`
holds shared infrastructure. Each feature slice owns its document or
repository and its service as files, not as layer packages. `cmd/reel/main.go`
is the composition root: `main` owns the process boundary and `run` binds
every slice explicitly and executes the command tree. The CLI owns the Cobra
controllers that drive the slices. Slices receive their sibling slices through
their constructors; they never construct each other.

`main` owns signal handling and the exit status. The first SIGINT,
SIGTERM, or SIGHUP cancels the command: a take in progress is saved through
the normal stop path, an arming take is cancelled, and ffmpeg work dies with
the context. A second signal exits immediately. Status `0` means success,
`130` means cancellation, and `1` is an error.

```text
cmd/reel/main.go       composition root, signals, exit status
internal/cli/          root command, result rendering
internal/platform/     paths, exec, JSON, ffmpeg, theme, notifications
internal/config/       settings document and repository
internal/state/        recorder state and quarantine ledger
internal/project/      take project document and camera plan
internal/capture/      geometry, monitors, clients, target normalization
internal/motion/       pure springs, samples, activity math
internal/media/        share presets, previews, export variants
internal/effects/      click effects and camera filter
internal/history/      save jobs, recent takes, trash, rename
internal/zoom/         live zoom, recording zoom, auto-zoom refiner
internal/telemetry/    pointer telemetry capture, parsing, storage
internal/process/      child-process supervision and capture readiness
internal/webcam/       mpv overlay and camera device list
internal/export/       export, render, finalize, trim, canvas, variants
internal/recorder/     start/stop, capture process, encoder, audio, target
internal/status/       status document and state recovery
internal/doctor/       diagnostics, output folder, audio device list
internal/update/       plugin updater
```

Do not add `controller`/`service`/`repo` layer packages.

The documents the engine reads and writes are typed: `Settings`, `TakeState`
(with a `Status` enum), `Job`, and `LastTake`. Each keeps unknown fields in an
`Extra` map, so a hand-edited or newer document survives a load and save. Add a
field to the struct and tag it; do not reach for `map[string]any`.


## Build and test

The Go toolchain is pinned by `mise.toml`; `go.mod` records the same language
version. Run `mise install` once, then the commands below use the pinned
toolchain. The shipped build is static for linux/amd64 and needs no C toolchain.

```sh
mise install
go build ./cmd/reel
scripts/check
```

Without mise activation, prefix the Go commands with `mise exec --`.

`go build ./cmd/reel` builds a host binary for local work. `scripts/check` is the
single check list CI and the pre-push hook share:

```sh
gofmt -l cmd internal
go vet ./...
go test -race ./... -count=1
shellcheck -x install.sh bin/configure bin/uninstall bin/reel bin/clipboard \
  scripts/check scripts/refresh-dist scripts/lint-qml scripts/test-qml \
  scripts/install.test.sh
bash scripts/install.test.sh
scripts/lint-qml
scripts/test-qml
omarchy plugin validate .
scripts/refresh-dist --print-fingerprint
```

Steps that need a tool the host lacks skip with a message. `scripts/lint-qml`
checks QML syntax; unresolved Omarchy imports are expected outside the shell.
`scripts/test-qml` runs the QML tests in `ui/tests/` offscreen.
`scripts/install.test.sh` exercises the installer.

Enable the local hooks once:

```sh
git config core.hooksPath .githooks
```

`pre-commit` rebuilds `bin/dist` and stages the binary and fingerprint whenever
a commit stages engine inputs, so the engine is never a separate manual commit.
`pre-push` runs `scripts/check`; CI runs the same script and then rebuilds the
committed engine to compare exact bytes.

## Shipped engine

The pre-commit hook runs this automatically when engine inputs are staged:

```sh
scripts/refresh-dist
```

It builds `./cmd/reel` for linux/amd64 with `CGO_ENABLED=0`, copies the binary
to `bin/dist/reel-native`, writes a source fingerprint, and prints its version.
The hook stages both files in the same commit as the source change.

CI is the byte-level authority. It rebuilds the committed engine on its pinned
Go toolchain and fails unless the rebuilt bytes are identical to
`bin/dist/reel-native`. The workflow records the engine SHA-256 in the job
summary, so the shipped binary has a public reproducibility witness tied to the
commit. If a local build differs from the CI build, download the `reel-dist`
artifact from that CI run and commit it.

The local pre-push hook compares the source fingerprint instead of bytes,
because host toolchains can produce different binaries. `-trimpath` and an
empty linker build id normalize the paths and build metadata.

The static build does not depend on the host libc.

The committed engine targets linux/amd64. On another architecture, build
`./cmd/reel` for the host, place the binary at `bin/dist/reel-native`, and run
`./install.sh`.
