# 0002 – Wails v3 for the desktop application

- Status: accepted
- Date: 2026-11-21

## Context

The application is a cross-platform desktop assistant (macOS, Windows,
Linux): main window, system tray icon, native notifications, several windows
eventually. The backend is written in Go, chosen for its simplicity, its
compilation into a single binary and wazero, the dependency-free Wasm
runtime used for the plugins (see 0003). The interface has to be rich and
partly generated on the fly, which pushes towards web technologies.

Options considered:

- **Electron**: mature ecosystem, but a Node.js backend (two languages on
  the server side or a Go subprocess), heavy binaries, embedded Chromium.
- **Tauri**: native WebView and light binaries, but a Rust backend, whereas
  the rest of the project is in Go.
- **Wails v2**: Go and native WebView, but a single window and no system
  tray.
- **Wails v3**: Go and native WebView, multiple windows, system tray, native
  menus, services bound to the frontend with generation of typed bindings.
  Stable version 3.0.0 on 26 October 2026, 3.1.0 on 1 November 2026.

## Decision

The application uses Wails v3 (3.1.0 at the start of the project), with a
React frontend in strict TypeScript. The TypeScript bindings are generated
from the Go services and are never edited by hand. The project follows the
Wails v3 conventions: `Taskfile.yml` and a `build/` folder per system.

## Consequences

- A single language on the backend side; the logic stays in Go, testable
  without an interface.
- Light binaries, but rendering depends on the system's WebView (WebKit on
  macOS and Linux, WebView2 on Windows): the interface tests must cover all
  three.
- On Linux, a dependency on GTK 4 and WebKitGTK 6.0 at compile time.
- Wails v3 is recent: watch the fixes, pin the version of the CLI and of the
  runtime (`@wailsio/runtime`) and check what it offers for signing and
  updates before writing in-house code.
- Wails remains an adapter (`internal/adapters/wails`): the domain does not
  depend on it (see 0001).
