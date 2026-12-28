# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

All commands run from `src/`:

```bash
# Run during development
go run main.go

# macOS: suppress -lobjc duplicate linker warning
CGO_LDFLAGS="-Wl,-w" go run main.go

# Build check (no output binary)
go build ./...

# Tests (also run in CI, Linux job, before the build)
go test ./...

# CLI mode: any argument skips the GUI
go run . [-width 1280] [-height 800] [-out <folder>] <source folder>

# Package into distributable app with icon
go run fyne.io/tools/cmd/fyne@latest package -name FrameFit -icon icon.png

# Tidy dependencies
go mod tidy
```

Tests live in `src/main_test.go`: input validation, flag parsing, a CLI run and a GUI run on generated images.

## Architecture

Single-file Go app (`src/main.go`) with a [Fyne](https://fyne.io/) GUI and a headless CLI mode. The module path is `github.com/DanieleBelfiore/frame-fit/src`, so `go run github.com/DanieleBelfiore/frame-fit/src@latest <folder>` works from anywhere (the `frame-fit` skill in `claude-skills` uses it): keep `src/` as the main package. The cascade classifier binary (`src/facefinder`) is embedded at compile time via `//go:embed`.

### Processing pipeline

`onStartPressed` (GUI) or `runCLI` (arguments present) → `validateJob` → `runProcessing` (goroutine) → per-image goroutines (semaphore-limited to `maxConcurrentImages = 5`) → `processImage`

`processImage` branches on aspect ratio:
- **Portrait** (`imgH >= imgW`) → `processPortrait`: blurred+darkened fill as background, fitted+feathered foreground overlaid center
- **Landscape** → `processLandscape`: tries `detectFaces` first; if faces found uses `faceAwareCrop` (centers on face bounding box); otherwise falls back to `smartcrop`

### Cancellation

`runProcessing` accepts a `context.Context`. The Stop button calls `cancelFn()`. Each goroutine checks `ctx.Err()` before processing. The UI goroutine checks `ctx.Err()` after `wg.Wait()` to distinguish stopped vs completed.

### UI updates from goroutines

Progress and status change only inside `fyne.Do`, called from the background goroutine: since Fyne 2.6 widgets may be touched only on the main thread. `TestGUIRunUpdatesWidgetsThroughFyneDo` checks it.

### Key constraints
- Source and destination must differ (enforced in `validateJob`, shared by GUI and CLI)
- CLI exit codes: 0 all done, 1 some images failed, 2 bad arguments
- Dimensions capped at `maxDimension = 10000` px
- Output directory structure mirrors source (relative paths preserved)
- `src/framefit` is the compiled dev binary — do not commit it

## Release

Every push to `main` may release: `.github/workflows/build.yml` computes the version from the commit prefixes since the last tag, builds for all three platforms, then creates the tag and a release with the zipped artifacts. Rules of the prefixes: `README.md`, "Automated Builds".
