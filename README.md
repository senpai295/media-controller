# media-controller

A small local server that shows what is playing on your computer and lets you control it from a compact always-on-top widget. It reads now-playing info from the operating system, streams it to any browser over WebSocket, and accepts playback commands back.

Supported platforms:

- **Windows 11** via the System Media Transport Controls (SMTC)
- **Linux** via MPRIS, using `playerctl`

## Features

- Live track title, artist, album, and cover art
- Play, pause, play/pause toggle, previous, next, stop, and seek
- Playback progress with position, duration, and remaining time
- System volume display (Linux)
- Always-on-top mini widget, launched automatically in an app-style browser window
- Single binary per platform, no runtime dependencies on the Go side

## How it works

```
 OS media session  ──►  media-controller (Go)  ──►  WebSocket /ws  ──►  popup.html (browser)
 (SMTC / MPRIS)    ◄──  control commands       ◄──
```

The server polls the current media session every 2 seconds. It sends a `now_playing` message when the track or status changes, and a `progress` message when the position, status, volume, or duration changes. Clients that connect late receive a snapshot immediately.

## Requirements

### Windows

- Windows 11 (Windows 10 should also work with SMTC support)
- Windows PowerShell 5.1 (the default `powershell.exe`)
- Google Chrome or Microsoft Edge, for the mini widget
- Go 1.23+ to build from source
- Optional: `rsrc` to embed the icon (`go install github.com/akavel/rsrc@latest`)

### Linux

- A desktop with an MPRIS-compatible player (Spotify, VLC, Chromium/Chrome, etc.)
- `playerctl`
- Google Chrome, for the mini widget
- Optional, for pinning the widget on X11: `wmctrl` and `xdotool`
- Go 1.23+ to build from source

## Build

```sh
make linux          # dist/linux/media-controller (Linux)
make windows        # dist/windows/media-controller.exe (console build)
make windows-gui    # dist/windows/media-controller-gui.exe (no console window)
make all            # all of the above
```

`make windows` and `make windows-gui` generate `rsrc_windows_amd64.syso` from `assets/media-controller.ico` first. If `rsrc` is not installed, the build stops with a message telling you how to install it. Run `make clean` to remove the generated `.syso` file.

Other targets:

```sh
make vet            # go vet for Linux and Windows
make test           # go test ./...
make run            # go run . (with the mini widget)
make run-headless   # go run . -no-mini
make dist-clean     # remove dist/ and the .syso file
```

## Run

```sh
./dist/linux\media-controller                 # Linux
dist\windows\media-controller.exe               # Windows
```

By default the server listens on `:18272` and opens the mini widget. Command-line flags:

| Flag           | Default  | Description                                  |
| -------------- | -------- | -------------------------------------------- |
| `-addr`        | `:18272` | HTTP and WebSocket listen address            |
| `-no-mini`     | `false`  | Do not launch the mini widget                |
| `-sysvol-poll` | `500ms`  | System volume poll interval; `0` disables it |

If the port is in use, the server exits with a message. Another instance may already be running, or you can pick a different port with `-addr`.

### Windows mini widget

`mini.ps1` finds Chrome or Edge, starts it in app mode with a dedicated profile, and titles the window "Media Controller" so it can be found and closed later. Stop it with:

```powershell
.\mini.ps1 -Stop                 # close the widget
.\mini.ps1 -Stop -StopBackend    # close the widget and the server
```

The launcher expects `mini.ps1` next to the executable, or one folder up.

### Linux mini widget

`mini.sh` opens the widget in a Chrome app window and, on X11, pins it above other windows. Run it with an optional URL:

```sh
./dist/mini.sh                                  # default URL
./dist/mini.sh http://localhost:18272/ui/popup.html
```

## HTTP endpoints

| Path          | Method    | Description                                                                                             |
| ------------- | --------- | ------------------------------------------------------------------------------------------------------- |
| `/ui/`        | GET       | Web UI (`popup.html`, `popup.js`, `popup.css`, `icon.svg`)                                              |
| `/ws`         | WebSocket | Live updates and control commands. Accepts an optional `?name=` query parameter for labeling the client |
| `/art?id=...` | GET       | Cover art from the cache                                                                                |
| `/clients`    | GET       | JSON list of connected WebSocket clients                                                                |
| `/healthz`    | GET, HEAD | Health check: connected clients, cached art count, last poll time                                       |

## WebSocket protocol

### Server to client

| Type             | Data                                                              | When                                                                      |
| ---------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------- |
| `connected`      | client info                                                       | Right after connecting                                                    |
| `now_playing`    | player, status, artist, title, album, art URL, duration, position | On track or status change, and on connect. `null` when nothing is playing |
| `progress`       | player, status, position, duration, remaining, volume             | On position, status, or duration change. `null` when nothing is playing   |
| `system_volume`  | volume, muted, source                                             | When the system volume changes                                            |
| `control_result` | `ok`, `error`                                                     | After each control command                                                |

### Client to server

Send a JSON message with `type: "control"` and a `data` object containing an `action`:

```json
{ "type": "control", "data": { "action": "play_pause" } }
{ "type": "control", "data": { "action": "position", "seconds": 42.5 } }
{ "type": "control", "data": { "action": "adjust_volume", "delta": 0.05 } }
```

| Action                                          | Extra fields             | Notes                                      |
| ----------------------------------------------- | ------------------------ | ------------------------------------------ |
| `play`, `pause`, `play_pause`, `toggle`, `stop` | none                     | `toggle` is an alias for `play_pause`      |
| `next`, `previous`, `prev`                      | none                     | `prev` is an alias for `previous`          |
| `position`                                      | `seconds` (non-negative) | Seek to an absolute position               |
| `set_volume`                                    | `volume` (0.0 to 1.0)    | Not yet implemented on Windows             |
| `adjust_volume`                                 | `delta`                  | Positive raises volume, negative lowers it |

## Platform notes

### Windows

Now-playing data comes from SMTC through a PowerShell script, which runs every 2 seconds and reads the current session's title, artist, album, playback status, and timeline. Position is extrapolated from the last timeline update while playing, because Windows does not advance it on its own. Many apps only report position occasionally, so without this the progress would appear frozen.

Cover art is not read by PowerShell. The server runs a separate helper, `mediaart.exe`, when the track changes. The helper reads the session's thumbnail and prints it as a `data:` URI, which the cache stores until the track changes. The helper lives in tools/mediaart/ and is built by make mediaart (or as part of make windows). Place `mediaart.exe` next to `media-controller.exe`. If the helper is missing or fails, the track displays without cover art.

Volume adjustment sends the system volume keys. Per-app volume and `set_volume` are not implemented on Windows yet.

### Linux

Now-playing data comes from `playerctl metadata`, which works with any MPRIS player. Cover art URLs are passed through when the player provides them.

## Troubleshooting

- **Widget opens but shows nothing**: check that a media app is playing. Browser media only appears if the page exposes a media session, which most video and music sites do.
- **No cover art on Windows**: some apps do not provide a thumbnail to Windows. Test with Chrome or Spotify. Look for `mediaart.exe` next to the server binary.
- **Progress does not move**: on Windows, the position is extrapolated only while the status is `Playing`. Check that the status shows as playing in the widget.
- **`listen ... address already in use`**: another instance is running. Stop it or use `-addr :0` (any free port) or a different port.
- **Widget does not appear on Linux**: install `wmctrl` or `xdotool` if you want it pinned, and make sure `google-chrome` is on the path.
- **Build fails with "rsrc not found"**: install `rsrc`, or build with `make linux` if you do not need a Windows icon.

## Project layout

```
main.go                       entry point, HTTP routes, mini widget launch
tools/mediaart/               cover-art helper (C#, built with dotnet)
internal/ws/hub.go            polling loop, client broadcast, progress logic
internal/ws/handler.go        WebSocket connections and control commands
internal/ws/art.go            cover art cache and /art handler
internal/ws/media_linux.go    playerctl-based metadata and controls
internal/ws/media_windows.go  SMTC-based metadata and controls
internal/ws/sysvol*.go        system volume reading and watching
web/                          popup UI (embedded into the binary)
mini.ps1 / mini.sh            widget launchers for Windows and Linux
assets/                       application icon
Makefile                      build targets
```

## Dependencies

- [gorilla/websocket](https://github.com/gorilla/websocket) v1.5.3

## License

MIT. See [LICENSE](LICENSE).
