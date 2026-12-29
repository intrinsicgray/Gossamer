# Gossamer

Gossamer is a lightweight Go backend for hybrid web/desktop applications. It
lets you write the interface with any web technology (plain HTML/CSS/JS, or
the output of any frontend framework or bundler) and ship it either as a
static website or as a native desktop application, with a small Go layer that
serves the assets, exposes a secure bridge to the frontend and hosts the
window.

## Philosophy

Gossamer is intentionally small and **frontend-agnostic**: it never compiles,
bundles or transforms your web assets. You bring a directory of already-built
static files and Gossamer copies, packs and serves them.

- **One self-contained pack.** Web assets, `config.json` and the icon live in a
  single `.gsres` file, either as a sidecar next to the executable or appended
  to it (onefile mode).
- **Pure Go, thin cgo boundary.** Everything except the native window is pure
  Go and cross-compilable; the cgo code is isolated in the `desktop` package.
- **Prebuilt runtimes.** The CLI embeds the desktop launchers for every target,
  so building for another platform needs no cgo cross-compiler.
- **Localhost + webview.** At runtime the launcher serves the pack on an
  ephemeral `127.0.0.1` port and opens a native webview on it. The frontend is a
  normal web app with a small JavaScript bridge and `window.__DESKTOP__ === true`.

## Installation

### Option 1 — `go install` (Go 1.23+)

```sh
go install github.com/intrinsicgray/gossamer/cmd/gossamer@latest
```

Installs `gossamer` into `$(go env GOPATH)/bin` (or `GOBIN`); make sure that
directory is in your `PATH`.

### Option 2 — release installer

Prebuilt packages are published for Linux (`linux-x64`, `linux-arm64`) and
Windows (`windows-x64`), so Go is not required.

**Linux** (installs to `~/.local/bin/gossamer`):

```sh
curl -fsSL https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.sh | sh
```

Set `GOSSAMER_INSTALL_DIR` to change the destination and `GOSSAMER_VERSION` to
pin a release.

**Windows** (installs to `%LOCALAPPDATA%\Programs\gossamer`):

```powershell
irm https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.ps1 | iex
```

Parameters: `.\install.ps1 -Version v0.1.0 -InstallDir C:\tools\gossamer`.

Both installers download the release `SHA256SUMS` file and verify the binary
checksum before replacing an existing installation.

## Quick start

### 1. Write a minimal app

Create a project directory and add `config.json` and `index.html`:

```sh
mkdir myapp && cd myapp
```

`config.json`:

```json
{
  "title": "My App",
  "author": "My Studio",
  "resolution": { "width": 1280, "height": 720 }
}
```

`index.html`:

```html
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>My App</title></head>
<body>
  <h1 id="hello">Hello</h1>
  <script>
    // In the desktop host, use the JavaScript bridge.
    if (window.__DESKTOP__ === true) {
      (async function () {
        const cfg = await window.getConfig();
        document.getElementById("hello").textContent = "Hello " + cfg.title;
      })();
    }
  </script>
</body>
</html>
```

### 2. Serve it during development

```sh
gossamer serve --dir .
```

Starts a localhost server, opens the browser and enables live reload: HTML
responses get a small SSE client injected and the page refreshes when files
change.

### 3. Build the desktop app

```sh
gossamer build --dir .
```

Produces `dist/my-app` and `dist/my-app.gsres` (sidecar). For a single-file
executable:

```sh
gossamer build --dir . --onefile
```

Run it directly (`./dist/my-app`). Use `--target windows-x64` to build for
another platform.

## Repository layout

```
config/        config.json parsing, validation and raw JSON preservation
filesystem/    per-OS user data directories, path sandboxing, safe filenames
ignore/        .gossamerignore parsing and path filtering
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
  original JSON bytes and exposes them via `RawJSON()`, so `window.getConfig()`
  in the frontend receives the file as written, including unknown fields. `MarshalJSON`
  also preserves the raw bytes when available.
- **`filesystem`** — resolves the per-user application directory:

  | OS | Location |
  |---|---|
  | Linux | `$XDG_DATA_HOME/<author>/<title>` or `~/.local/share/<author>/<title>` |
  | macOS | `~/Library/Application Support/<author>/<title>` |
  | Windows | `%LOCALAPPDATA%\<author>\<title>` |

  `SafeName` sanitizes path-unsafe characters, `SafePath` prevents path
  traversal outside a sandbox directory (including through symlinks that point
  outside it), and `KeyFilename` derives the storage file name for key/value
  bindings (`<title>.<hash>.dat`, where the hash covers the exact title/key
  pair, so distinct keys never collide). `WriteFileAtomic` writes files
  atomically; key files use `0600` permissions.
- **`ignore`** — parses the project-root `.gossamerignore` file
  (`Load`, `Parse`) and reports excluded paths via
  `(*Matcher).Excluded(rel, isDir)`. `FilterFS` wraps an `fs.FS` hiding
  excluded files, directories and directory entries. A missing ignore file
  yields an empty matcher; `.gossamerignore` itself is always excluded.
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
  `fs.FS` and `fs.ReadFileFS`; `Open` streams directly from the underlying
  pack stream (the file implements `io.ReadSeeker`) without loading the whole
  asset into memory, and `OpenPack` rejects TOC entries whose offset or size
  fall outside the pack.

  Opening helpers:

  - `pack.Open(filename)` — tries the running executable first, then the
    sidecar `filename` in the executable directory. Fully parametric.
  - `pack.OpenAuto()` — used by the launcher: tries the running executable
    (onefile), then the sidecar `<exe>.gsres` next to it (the `.exe` suffix
    stripped on Windows); it does not scan for arbitrary `*.gsres` files and
    errors if neither source exists.
- **`httpassets`** — HTTP handler for any `fs.FS`. Only `GET` and `HEAD` are
  allowed; directory-like URLs resolve to an index file (default
  `index.html`), and directory paths without a trailing slash redirect to
  `/path/` (301, query string preserved). By default
  `Access-Control-Allow-Origin` is set to the server's own origin
  (`http://<Host>`) and `Cross-Origin-Resource-Policy` to `same-origin`;
  `Options.CORS` accepts a custom origin, `*` (`CORSAny`) or `none`
  (`CORSDisabled`), and `Options.CrossOriginResourcePolicy` overrides the
  resource policy (e.g. `cross-origin`). Assets are opened with `fs.Open` and
  served with `http.ServeContent`, so `Range`/`206`/`416`, `HEAD` and
  conditional requests work for both `Dir` and `Pack` (non-seekable `fs.FS`
  implementations fall back to buffering). It also sets deterministic web MIME
  types (with `mime.TypeByExtension` fallback) and optional
  `Cache-Control: no-store` (`Options.NoCache`). `httpassets.Dir(root, opts)`
  is a shortcut around `os.DirFS(root)`.
- **`serve`** — development/embedded HTTP server. `serve.New(handler, opts)`
  accepts any handler (typically from `httpassets`). Requests pass through a
  Host header guard: the bind host, loopback names, IP literals and
  `Options.AllowedHosts` are accepted; other hostnames get `403` (DNS
  rebinding protection). With `LiveReload` enabled
  it injects a small SSE client script into full HTML documents in memory
  (matching tags with an ASCII-only case fold so non-ASCII bytes are preserved)
  and watches recursive directory paths (`WatchPaths`; files are rejected),
  broadcasting a reload after a debounce period. `Start` binds the listener (port `0` picks a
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
  JavaScript bridge, restricts navigation to the local server origin, navigates
  to the local URL and runs the UI loop. Subpackages `desktop/fullscreen`,
  `desktop/icon` and `desktop/navguard` contain the per-OS native helpers and
  the testable origin policy; `desktop/icon/ico` parses Windows `.ico` images.
  The Windows helpers preserve and restore the original window style when
  toggling fullscreen, and pass per-size raw icon images to User32 instead of
  the whole `.ico` file.
- **`cmd/gossamer`** — CLI with `serve` and `build` commands (Cobra).
- **`cmd/gossamer-runtime`** — desktop launcher: opens the pack with
  `pack.OpenAuto()`, parses `config.json`, computes the user data directory,
  serves the pack over `httpassets`/`serve`, and calls `desktop.Run`. Supports
  `--debug` to enable webview developer tools.

### Desktop JavaScript bridge

When running under the desktop host, the Go bindings are exposed as
asynchronous functions on `window`: each returns a `Promise`, so use `await`
(or `.then(...)`). Binding callbacks run on Go worker goroutines rather than on
the webview UI thread, so several calls may execute concurrently. UI changes
are dispatched back to the UI thread internally; the promise resolves to the
value described below, or rejects with the error.

```js
const cfg = await window.getConfig();
```

| Binding | Description |
|---|---|
| `window.getConfig()` | Resolves to the raw `config.json` JSON, including `data`. |
| `window.getTitle()` / `window.setTitle(title)` | Read/write the window title. |
| `window.getFullscreen()` / `window.setFullscreen(bool)` / `window.toggleFullscreen()` | Manage fullscreen. |
| `window.setKey(key, value)` / `window.getKey(key)` | Persist key/value strings in the app data directory (`getKey` resolves to `null` when absent). |
| `window.readFile(relPath)` | Read a UTF-8 text file inside the sandbox directory. |
| `window.writeFile(relPath, content)` | Write a UTF-8 text file inside the sandbox directory, creating parent directories. |
| `window.listFiles(relDir)` | List entry names in a sandbox subdirectory. |
| `window.setIcon(relPath)` | Replace the window icon with an image from the resource pack. |
| `window.quit()` | Close the application. |

Since the bindings are properties of `window`, the bare name (e.g.
`getConfig()`) also resolves to the same function, but `window.<name>()` is
clearer. All file access goes through `filesystem.SafePath`; paths escaping the
sandbox are rejected.

The webview is locked to the origin of the local server URL: navigations to
other origins are cancelled and new windows are blocked, so external pages
never load with the bridge injected. Bridge requests also carry a random
per-session token checked by the webview wrapper. This requires the
`webview_go` fork revision that provides `SetNavigationGuard` and
`SetBindingToken`, plus the asynchronous binding callback behaviour.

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

On Windows, build the launcher with `-ldflags="-H=windowsgui"` so packaged
applications run as GUI-subsystem executables without opening a console window.

Run tests:

```sh
# Pure Go packages (work anywhere):
go test ./config/... ./filesystem/... ./httpassets/... ./pack/... \
        ./runtime/... ./serve/... ./build/... ./cmd/gossamer/... \
        ./desktop/navguard/... ./desktop/icon/ico/...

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

The release workflow (`.github/workflows/release.yml`) runs on pushes to
`main` and on version tags (`v*`). On every push to `main` it builds the three
launchers (the Windows one with `-H=windowsgui`), commits them back to
`runtime/embedded/` when they change, compiles the CLI with the launchers
embedded, generates a `SHA256SUMS` file and uploads the `gossamer-release`
artifact. On version tags it additionally publishes a GitHub Release with the
`gossamer-runtime-*`, `gossamer-*` and `SHA256SUMS` assets. CI
(`.github/workflows/ci.yml`) runs on pushes to `main`, pull requests and version
tags: it checks formatting, vets and tests the pure packages (including
`desktop/navguard` and `desktop/icon/ico`), verifies that they never import
`desktop`/`webview_go`, and builds natively on Linux and Windows.

## CLI reference

### `gossamer serve`

| Flag | Default | Meaning |
|---|---|---|
| `--dir` | `.` | web directory to serve |
| `--host` | `127.0.0.1` | bind address |
| `--allowed-host` | — | additional hostname accepted in the `Host` header (repeatable) |
| `--port` | `0` | bind port (`0` picks a free port) |
| `--no-browser-open` | `false` | do not open the default browser |
| `--no-reload` | `false` | disable live reload (enabled by default) |
| `--verbose` | `false` | enable watcher logging |

### `gossamer build`

| Flag | Default | Meaning |
|---|---|---|
| `--dir` | `.` | web directory (must contain `config.json`) |
| `--out` | `dist` | output directory |
| `--name` | derived from `title` | output executable base name |
| `--target` | current platform | `linux-x64`, `linux-arm64`, `windows-x64` |
| `--onefile` | `false` | append the pack to the executable instead of a sidecar |

`--name` defaults to `config.json`'s `title` lowercased, spaces replaced with
`-` and unsafe characters with `_`. Built launchers accept `--debug` to open
webview developer tools; `gossamer --help` prints full usage.

### Ignoring files with `.gossamerignore`

Place a `.gossamerignore` file in the project root (the `--dir` directory) to
exclude files and directories from both `gossamer serve` and `gossamer build`.
Its syntax follows `.gitignore` conventions:

```gitignore
# comments and blank lines are ignored
*.log
node_modules/
/dist/
assets/**/*.map
!assets/keep.map
```

Supported syntax:

- patterns without `/` match a single path component at any depth
  (`*.log` also matches `sub/app.log`);
- a leading or embedded `/` anchors the pattern to the project root
  (`/dist/` matches only the root `dist` directory);
- a trailing `/` matches directories only (`node_modules/`);
- `*`, `?` and `[...]` match within one path component, `**` crosses
  directories;
- `!pattern` re-includes a path when a later rule matches (last matching rule
  wins), and `\` escapes the next character;
- CRLF line endings and escaped trailing spaces are handled.

Behaviour and limits:

- only the `.gossamerignore` in the project root is read; nested ignore files
  are not supported;
- `.gossamerignore` itself is always excluded from serving, copying and
  packing;
- if a directory is excluded, everything beneath it is excluded too; child
  `!` patterns cannot re-include files inside an excluded directory;
- with `gossamer serve`, excluded paths return `404`; the live-reload watcher
  is unchanged, so changes to excluded files may still trigger a reload;
- with `gossamer build`, excluded paths are omitted from `build.Web` copies
  and from desktop resource packs (both sidecar and onefile); the output
  directory exclusion still applies.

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
	// pack.OpenAuto() discovers the conventional <exe>.gsres sidecar.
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
