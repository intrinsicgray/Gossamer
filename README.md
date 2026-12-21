# Gossamer

Gossamer is a lightweight Go backend for hybrid web/desktop applications. It
lets you write the interface with any web technology (plain HTML/CSS/JS, or
the output of any frontend framework or bundler) and ship it either as a
static website or as a native desktop application, with a small Go layer that
serves the assets, exposes a secure bridge to the frontend and hosts the
window.

## Philosophy

Gossamer is intentionally small and **frontend-agnostic**:

- **No frontend toolchain.** Gossamer does not compile, bundle, minify or
  transform web assets. You bring a directory of already-built static files;
  Gossamer copies, packs and serves them. Use whatever frontend stack you like.
- **One self-contained resource pack.** Web assets, `config.json` and the app
  icon are stored in a single binary pack (`.gsres`). The same pack can be a
  sidecar file next to the executable or appended to the executable itself
  (onefile mode), without rewriting any byte of the launcher.
- **Pure Go library, thin cgo boundary.** Everything except the native window
  (`desktop`) is pure Go, cross-compilable and easy to test. The cgo code is
  isolated in a single package that wraps a native webview, so the CLI and the
  build pipeline stay pure Go.
- **Prebuilt desktop runtimes.** The `gossamer` CLI embeds the compiled
  desktop launchers for each supported target, so building an app for another
  platform is a pure-Go operation: no cross-compiler for cgo is needed on
  the developer machine.
- **Localhost + webview.** At runtime the launcher opens the pack, serves the
  assets on an ephemeral `127.0.0.1` port and points a native webview at it.
  The frontend is a normal web app; it gains a small JavaScript bridge and a
  `window.__DESKTOP__ === true` marker when running in the desktop host.
- **Small, explicit configuration.** A single `config.json` describes title,
  author, version, icon, window resolution, fullscreen and an opaque `data`
  payload passed through to the frontend unchanged.

## Repository layout

```
config/        config.json parsing, validation and raw JSON preservation
filesystem/    per-OS user data directories, path sandboxing, safe filenames
pack/          .gsres resource pack format: writer, reader, fs.FS adapter
httpassets/    http.Handler serving an fs.FS (or a directory) with MIME types
serve/         development HTTP server: watcher, SSE live reload, browser open
build/         web asset copy and desktop packaging (sidecar / onefile)
runtime/       embedded prebuilt launchers for each target (embed.FS)
desktop/       cgo native window, JavaScript bridge, icon and fullscreen
cmd/gossamer/          CLI (serve, build) built with Cobra
cmd/gossamer-runtime/  desktop launcher embedded into built applications
examples/minimal-web/  minimal web app example
```

### Package details

- **`config`** — parses and validates `config.json`. Missing or zero resolution
  defaults to `1280x720`, a missing `data` defaults to `{}`. It keeps the
  original JSON bytes and exposes them via `RawJSON()`, so `getConfig()` in the
  frontend receives the file as written, including unknown fields. `MarshalJSON`
  also preserves the raw bytes when available.
- **`filesystem`** — resolves the per-user application directory:

  | OS | Location |
  |---|---|
  | Linux | `$XDG_DATA_HOME/<author>/<title>` or `~/.local/share/<author>/<title>` |
  | macOS | `~/Library/Application Support/<author>/<title>` |
  | Windows | `%LOCALAPPDATA%\<author>\<title>` |

  `SafeName` sanitizes path-unsafe characters, `SafePath` prevents path
  traversal outside a sandbox directory, and `KeyFilename` derives the storage
  file name for key/value bindings (`<title>.<key>.dat`).
- **`pack`** — implements the `.gsres` resource pack. Layout (little-endian):

  ```
  [Header 16B][TOC N*36B][Blob_0]...[Blob_N-1][Footer 12B]
  ```

  The header stores a magic (`RESH`), version, flags, entry count and the
  TOC offset; each 36-byte TOC entry stores the SHA-1 hash of the
  slash-separated asset path, the blob offset and size; the footer (`RESF`)
  points back to the header. All offsets are **negative relative to EOF**, so a
  pack can be placed at the end of an executable or in a sidecar file. Entries
  are written in sorted order for deterministic builds. `Pack` implements
  `fs.FS` and `fs.ReadFileFS`.

  Opening helpers:

  - `pack.Open(filename)` — tries the running executable first, then the
    sidecar `filename` in the executable directory. Fully parametric.
  - `pack.OpenAuto()` — used by the launcher: tries the running executable
    (onefile), then `<exe>.gsres` next to it (the `.exe` suffix stripped on
    Windows), then the only `*.gsres` file in the directory; errors if there
    are none or multiple ambiguous packs.
- **`httpassets`** — HTTP handler for any `fs.FS`. Only `GET` and `HEAD` are
  allowed; directory-like URLs resolve to an index file (default
  `index.html`). It sets CORS headers, deterministic web MIME types (with
  `mime.TypeByExtension` fallback) and optional `Cache-Control: no-store`
  (`Options.NoCache`). `httpassets.Dir(root, opts)` is a shortcut around
  `os.DirFS(root)`.
- **`serve`** — development/embedded HTTP server. `serve.New(handler, opts)`
  accepts any handler (typically from `httpassets`). With `LiveReload` enabled
  it injects a small SSE client script into HTML responses in memory and watches
  recursive directory paths (`WatchPaths`; files are rejected), broadcasting a
  reload after a debounce period. `Start` binds the listener (port `0` picks a
  free port), `URL()` reports the actual address, `Reload()` broadcasts
  manually, `Wait()` blocks until exit, `Shutdown` is graceful and idempotent,
  and `Run(ctx)` starts and blocks until cancellation. It can also open the
  default browser (`OpenBrowser`).
- **`build`** — `Web(src, out)` copies a web directory tree preserving file
  modes. `Desktop(DesktopOptions)` validates `config.json`, resolves the target
  and writes:
  - sidecar mode (default): the runtime launcher as `<Name><suffix>` plus a
    pack named `<Name>.gsres` (or `PackName`);
  - onefile mode: the runtime launcher followed by the pack bytes in the same
    executable.

  `Name` is the executable base name without OS suffix; targets are
  `linux-x64`, `linux-arm64` and `windows-x64` (`.exe`). `desktopFrom` is the
  internal testable variant taking an `fs.FS` of runtime binaries.
- **`runtime`** — registry of supported targets (`TargetInfo`, `SupportedTargets`,
  `Lookup`, `CurrentTarget`) and embedded launcher binaries (`Read`, `Extract`,
  `Files`, `ReadFrom`, `ExtractFrom`). `runtime/embedded/` contains a README in
  development and the compiled `gossamer-runtime-<target>` binaries at release
  time.
- **`desktop`** — the only cgo package. Opens the native webview
  (`github.com/intrinsicgray/webview_go`, an Intrinsicgray fork using
  WebKitGTK 4.1 on Linux), sets title/size, optionally applies the icon and
  fullscreen state, inits `window.__DESKTOP__ = true;`, registers the
  JavaScript bridge, navigates to the local URL and runs the UI loop.
  Subpackages `desktop/fullscreen` and `desktop/icon` contain the per-OS
  native helpers (GTK on Linux, Cocoa on macOS, User32 on Windows).
- **`cmd/gossamer`** — CLI with `serve` and `build` commands (Cobra).
- **`cmd/gossamer-runtime`** — desktop launcher: opens the pack with
  `pack.OpenAuto()`, parses `config.json`, computes the user data directory,
  serves the pack over `httpassets`/`serve`, and calls `desktop.Run`. Supports
  `--debug` to enable webview developer tools.

### Desktop JavaScript bridge

When running under the desktop host the frontend can call these Go bindings
(via the webview's promise-based bridge):

| Binding | Description |
|---|---|
| `getConfig()` | Returns the raw `config.json` JSON, including `data`. |
| `getTitle()` / `setTitle(title)` | Read/write the window title. |
| `getFullscreen()` / `setFullscreen(bool)` / `toggleFullscreen()` | Manage fullscreen. |
| `setKey(key, value)` / `getKey(key)` | Persist key/value strings in the app data directory (`getKey` returns `null` when absent). |
| `readFile(relPath)` | Read a UTF-8 text file inside the sandbox directory. |
| `writeFile(relPath, content)` | Write a UTF-8 text file inside the sandbox directory, creating parent directories. |
| `listFiles(relDir)` | List entry names in a sandbox subdirectory. |
| `setIcon(relPath)` | Replace the window icon with an image from the resource pack. |
| `quit()` | Close the application. |

All file access goes through `filesystem.SafePath`; paths escaping the sandbox
are rejected.

### Example `config.json`

```json
{
  "title": "My App",
  "author": "My Studio",
  "version": "1.0.0",
  "icon": "icon.png",
  "resolution": {
    "width": 1280,
    "height": 720
  },
  "fullscreen": false,
  "data": {
    "theme": "dark"
  }
}
```

`title` and `author` are required; `resolution`, `version`, `icon`,
`fullscreen` and `data` are optional.

## Installation

### Option 1 — `go install`

If you have Go 1.23 or newer installed, install the CLI with the standard Go
toolchain:

```sh
go install github.com/intrinsicgray/gossamer/cmd/gossamer@latest
```

The binary is installed as `gossamer` in `$(go env GOPATH)/bin` (or `GOBIN` if
set). Make sure that directory is in your `PATH`. Release tags of the module
include the prebuilt desktop launchers, so the installed CLI is
self-contained. You can also pin a specific version, e.g.
`@v0.1.0`.

### Option 2 — release installer

Prebuilt packages are published as GitHub Release assets for Linux
(`linux-x64`, `linux-arm64`) and Windows (`windows-x64`), so you do not need Go
to install the CLI.

**Linux** (installs to `~/.local/bin/gossamer` by default):

```sh
curl -fsSL https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.sh | sh
```

Set `GOSSAMER_INSTALL_DIR` to change the destination (e.g.
`GOSSAMER_INSTALL_DIR=/usr/local/bin`, with the required permissions) and
`GOSSAMER_VERSION` to install a specific release tag. Make sure the install
directory is in your `PATH`; the script prints a reminder if it is not. On
macOS (or other unsupported OS/architectures) the script points you to
`go install`.

**Windows** (PowerShell; installs to `%LOCALAPPDATA%\Programs\gossamer\gossamer.exe`
and adds it to your user `PATH`):

```powershell
irm https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.ps1 | iex
```

You can also run the script with parameters:
`.\install.ps1 -Version v0.1.0 -InstallDir C:\tools\gossamer`.

## Building from source

To work on Gossamer itself or compile from a checkout, you need a C toolchain
only if you want the cgo desktop packages (`desktop` and
`cmd/gossamer-runtime`). Requirements:

- Go 1.23 or newer (the module declares `go 1.23`).
- For the **pure Go** packages and the `gossamer` CLI: no C toolchain needed.
- For the **desktop package and `gossamer-runtime`**, a cgo toolchain and the
  platform webview dependencies:
  - **Linux (Debian/Ubuntu):**
    `sudo apt-get install libgtk-3-dev libwebkit2gtk-4.1-dev`
    (pkg-config packages `gtk+-3.0` and `webkit2gtk-4.1`).
  - **macOS:** Xcode command line tools (Cocoa/WebKit frameworks).
  - **Windows:** a MinGW/CGO-capable Go toolchain; the WebView2 headers and
    import libraries are bundled in the `webview_go` module.

Build the CLI:

```sh
go build -o gossamer ./cmd/gossamer
```

The CLI embeds the runtime binaries from `runtime/embedded/`. In a development
checkout that directory only contains `README.md`; to produce a fully
self-contained CLI, build the launchers first and place them there (or use the
`gossamer-release` artifact from the release workflow):

```sh
# On a machine with the desktop dependencies:
go build -trimpath -ldflags="-s -w" -o runtime/embedded/gossamer-runtime-linux-x64 ./cmd/gossamer-runtime
go build -o gossamer ./cmd/gossamer
```

Build the launcher directly:

```sh
go build -o gossamer-runtime ./cmd/gossamer-runtime
```

Run tests:

```sh
# Pure Go packages (work anywhere):
go test ./config/... ./filesystem/... ./httpassets/... ./pack/... \
        ./runtime/... ./serve/... ./build/... ./cmd/gossamer/...

# Everything, including the cgo desktop packages (needs the native deps):
go test ./...
```

Cross-compile a pure CLI binary:

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o gossamer.exe ./cmd/gossamer
```

### Supported desktop targets

| Target | GOOS/GOARCH | Launcher binary |
|---|---|---|
| `linux-x64` | `linux/amd64` | `gossamer-runtime-linux-x64` |
| `linux-arm64` | `linux/arm64` | `gossamer-runtime-linux-arm64` |
| `windows-x64` | `windows/amd64` | `gossamer-runtime-windows-x64.exe` |

The release workflow (`.github/workflows/release.yml`) runs on version tags
(`v*`). It builds the three launchers, downloads them into `runtime/embedded/`,
compiles the CLI with the launchers embedded, and publishes a GitHub Release
with the `gossamer-runtime-*` and `gossamer-*` assets. CI
(`.github/workflows/ci.yml`) also runs on version tags only: it checks
formatting, vets and tests the pure packages, verifies that they never import
`desktop`/`webview_go`, and builds natively on Linux and Windows.

## Using the CLI

### Development server

From the repository root:

```sh
go run ./cmd/gossamer serve --dir examples/minimal-web
```

The browser opens automatically. Useful flags:

```sh
gossamer serve --dir ./web --host 127.0.0.1 --port 8080
gossamer serve --dir ./web --no-browser-open
gossamer serve --dir ./web --no-reload --verbose
```

| Flag | Default | Meaning |
|---|---|---|
| `--dir` | `.` | web directory to serve |
| `--host` | `127.0.0.1` | bind address |
| `--port` | `0` | bind port (`0` picks a free port) |
| `--no-browser-open` | `false` | do not open the default browser |
| `--no-reload` | `false` | disable live reload (enabled by default) |
| `--verbose` | `false` | enable watcher logging |

### Building applications

Build a desktop app for the current platform as a sidecar distribution:

```sh
gossamer build --dir ./web --out ./dist
```

This produces (on Linux) `dist/<name>` and `dist/<name>.gsres`, where `<name>`
comes from `--name` or is derived from `config.json`'s `title` (lowercased,
spaces replaced with `-`, unsafe characters replaced with `_`).

Build a single-file executable:

```sh
gossamer build --dir ./web --out ./dist --onefile --name myapp
```

Build for another target (uses the embedded launcher):

```sh
gossamer build --dir ./web --out ./dist --target windows-x64 --onefile
```

Copy only the static web assets for hosting:

```sh
gossamer build --dir ./web --out ./dist --web
# -> dist/web/...
```

| Flag | Default | Meaning |
|---|---|---|
| `--dir` | `.` | web directory (must contain `config.json` for desktop builds) |
| `--out` | `dist` | output directory |
| `--name` | derived from `title` | output executable base name |
| `--target` | current platform | `linux-x64`, `linux-arm64`, `windows-x64` |
| `--onefile` | `false` | append the pack to the executable instead of a sidecar |
| `--web` | `false` | only copy web assets into `<out>/web` |

Run a built sidecar app:

```sh
./dist/myapp
```

Place the executable and its `.gsres` pack in the same directory. For onefile
builds the executable is self-contained. The launcher accepts `--debug` to open
webview developer tools, and `gossamer --help` / `gossamer <command> --help`
print full usage and flag documentation.

## Using Gossamer as a Go library

Module path: `github.com/intrinsicgray/gossamer`.

### Custom development server

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/intrinsicgray/gossamer/httpassets"
	"github.com/intrinsicgray/gossamer/serve"
)

func main() {
	handler := httpassets.New(os.DirFS("./web"), httpassets.Options{NoCache: true})
	srv := serve.New(handler, serve.Options{
		Host:        "127.0.0.1",
		Port:        8080,
		OpenBrowser: true,
		LiveReload:  true,
		WatchPaths:  []string{"./web"},
		Logf: func(format string, args ...any) {
			log.Printf(format, args...)
		},
	})

	if err := srv.Start(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Serving at", srv.URL())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
```

Alternatively `srv.Run(ctx)` starts the server and blocks until `ctx` is
canceled, performing a graceful shutdown with a 5-second timeout.

### Packaging and reading packs programmatically

```go
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/intrinsicgray/gossamer/filesystem"
	"github.com/intrinsicgray/gossamer/pack"
)

func main() {
	// Create a pack with the standard extension.
	f, err := os.Create("demo.gsres")
	if err != nil {
		log.Fatal(err)
	}
	if err := pack.Write("./web", f); err != nil {
		log.Fatal(err)
	}
	f.Close()

	// Read a pack from a specific file. In a launcher, pack.Open(filename)
	// opens the pack appended to the executable or a sidecar next to it, and
	// pack.OpenAuto() also discovers the sidecar automatically.
	pf, err := os.Open("demo.gsres")
	if err != nil {
		log.Fatal(err)
	}
	defer pf.Close()
	p, err := pack.OpenPack(pf)
	if err != nil {
		log.Fatal(err)
	}

	cfgJSON, err := p.ReadFile("config.json") // Pack implements fs.FS
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(cfgJSON))

	dir, err := filesystem.UserDataDir("My Studio", "My App")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("user data:", dir)
}
```

### Building a distribution from Go

```go
package main

import (
	"log"

	"github.com/intrinsicgray/gossamer/build"
)

func main() {
	// Static web output only.
	if err := build.Web("./web", "./dist/web"); err != nil {
		log.Fatal(err)
	}

	// Desktop sidecar distribution for Linux x64.
	err := build.Desktop(build.DesktopOptions{
		SrcDir: "./web",
		OutDir: "./dist",
		Name:   "myapp",
		Target: "linux-x64",
	})
	if err != nil {
		log.Fatal(err)
	}

	// Onefile distribution for Windows x64.
	err = build.Desktop(build.DesktopOptions{
		SrcDir:  "./web",
		OutDir:  "./dist-windows",
		Name:    "myapp",
		Target:  "windows-x64",
		OneFile: true,
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

### Opening a resource pack and launching the desktop shell

This mirrors what `cmd/gossamer-runtime` does internally:

```go
package main

import (
	"context"
	"log"

	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/desktop"
	"github.com/intrinsicgray/gossamer/filesystem"
	"github.com/intrinsicgray/gossamer/httpassets"
	"github.com/intrinsicgray/gossamer/pack"
	"github.com/intrinsicgray/gossamer/serve"
)

func main() {
	p, err := pack.OpenAuto()
	if err != nil {
		log.Fatal(err)
	}
	defer p.Close()

	raw, err := p.ReadFile(config.FileName)
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		log.Fatal(err)
	}

	sandboxDir, err := filesystem.UserDataDir(cfg.Author, cfg.Title)
	if err != nil {
		log.Fatal(err)
	}

	srv := serve.New(
		httpassets.New(p, httpassets.Options{NoCache: true}),
		serve.Options{Host: "127.0.0.1", Port: 0},
	)
	if err := srv.Start(); err != nil {
		log.Fatal(err)
	}
	defer srv.Shutdown(context.Background())

	if err := desktop.Run(desktop.Options{
		Config:     cfg,
		Assets:     p,
		SandboxDir: sandboxDir,
		URL:        srv.URL() + "/",
	}); err != nil {
		log.Fatal(err)
	}
}
```

## License and third-party components

Gossamer is distributed under the MIT License; see `LICENSE.md`. Third-party
components and their licenses are listed in `NOTICE.md` (fsnotify, Cobra,
webview_go and related dependencies).
