//go:build windows

package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type smtcSnapshot struct {
	Player     string `json:"player"`
	Status     string `json:"status"`
	Artist     string `json:"artist"`
	Title      string `json:"title"`
	Album      string `json:"album"`
	PositionMs int64  `json:"position_ms"`
	DurationMs int64  `json:"duration_ms"`
}

// Cover cache: one entry, keyed by the track that produced it.
var artState struct {
	mu  sync.Mutex
	key string
	url string
}

func runPowerShellJSON(ctx context.Context, script string) ([]byte, error) {
	pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		pCtx,
		"powershell",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", script,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return out.Bytes(), nil
}

const winrtPrelude = `
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager, Windows.Media.Control, ContentType = WindowsRuntime]
$asTaskOp = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
  $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -like 'IAsyncOperation*'
} | Select-Object -First 1
function Await-WinRT($op, [type]$resultType) {
  $task = $asTaskOp.MakeGenericMethod($resultType).Invoke($null, @($op))
  $task.Wait(-1) | Out-Null
  return $task.Result
}
$mgr = Await-WinRT ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager]::RequestAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager])
$session = $mgr.GetCurrentSession()
if ($null -eq $session) { exit 0 }
`

// smtcFetchScript runs after winrtPrelude. It reports track info and
// playback position only; cover art comes from mediaart.exe.
const smtcFetchScript = winrtPrelude + `
$props = Await-WinRT ($session.TryGetMediaPropertiesAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties])
$playback = $session.GetPlaybackInfo()
$timeline = $session.GetTimelineProperties()

$status = "Stopped"
if ($null -ne $playback) { $status = $playback.PlaybackStatus.ToString() }

$pos = $timeline.Position
if ($status -eq 'Playing') {
  $pos = $pos + ([DateTimeOffset]::UtcNow - $timeline.LastUpdatedTime)
}
if ($pos -gt $timeline.EndTime) { $pos = $timeline.EndTime }
if ($pos -lt [TimeSpan]::Zero) { $pos = [TimeSpan]::Zero }

$posMs = [int64]$pos.TotalMilliseconds
$durMs = [int64]$timeline.EndTime.TotalMilliseconds

[pscustomobject]@{
  player      = $session.SourceAppUserModelId
  status      = $status
  artist      = $props.Artist
  title       = $props.Title
  album       = $props.AlbumTitle
  position_ms = $posMs
  duration_ms = $durMs
} | ConvertTo-Json -Compress
`

func fetchSMTC(ctx context.Context) (NowPlaying, bool) {
	raw, err := runPowerShellJSON(ctx, smtcFetchScript)
	if err != nil {
		log.Printf("SMTC fetch failed: %v", err)
		return NowPlaying{}, false
	}
	if len(bytes.TrimSpace(raw)) == 0 { // nothing playing
		return NowPlaying{}, false
	}
	var snap smtcSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		log.Printf("SMTC parse failed: %v", err)
		return NowPlaying{}, false
	}

	np := NowPlaying{
		Player:     strings.TrimSpace(snap.Player),
		Status:     strings.TrimSpace(snap.Status),
		Artist:     strings.TrimSpace(snap.Artist),
		Title:      strings.TrimSpace(snap.Title),
		Album:      strings.TrimSpace(snap.Album),
		PositionMs: maxInt64(0, snap.PositionMs),
		DurationMs: maxInt64(0, snap.DurationMs),
	}
	if np.DurationMs > 0 && np.PositionMs <= np.DurationMs {
		np.RemainingMs = np.DurationMs - np.PositionMs
	}
	if np.Title == "" && np.Artist == "" && snap.Status == "" {
		return NowPlaying{}, false
	}
	return np, true
}

// mediaArtPath prefers mediaart.exe next to the running binary.
func mediaArtPath() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "mediaart.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "mediaart.exe"
}

// readCoverDataURI runs mediaart.exe. Any failure returns "" (no cover).
func readCoverDataURI(ctx context.Context) string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cctx, mediaArtPath())
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(out))
	if !strings.HasPrefix(s, "data:image/") {
		return ""
	}
	return s
}

func FetchNowPlaying(ctx context.Context) (NowPlaying, bool) {
	np, ok := fetchSMTC(ctx)
	if !ok {
		return NowPlaying{}, false
	}

	key := np.Player + "\x00" + np.Title + "\x00" + np.Artist

	artState.mu.Lock()
	if key == artState.key {
		np.ArtURL = artState.url
		artState.mu.Unlock()
		return np, true
	}
	artState.mu.Unlock()

	// New track: read the cover once and cache it (empty if none).
	url := readCoverDataURI(ctx)
	artState.mu.Lock()
	artState.key = key
	artState.url = url
	artState.mu.Unlock()

	np.ArtURL = url
	return np, true
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func ExecuteControl(ctx context.Context, cmd ControlCommand) error {
	action := strings.ToLower(strings.TrimSpace(cmd.Action))

	switch action {
	case "play", "pause", "play_pause", "toggle", "next", "previous", "prev", "stop":
		method := map[string]string{
			"play":       "TryPlayAsync()",
			"pause":      "TryPauseAsync()",
			"play_pause": "TryTogglePlayPauseAsync()",
			"toggle":     "TryTogglePlayPauseAsync()",
			"next":       "TrySkipNextAsync()",
			"previous":   "TrySkipPreviousAsync()",
			"prev":       "TrySkipPreviousAsync()",
			"stop":       "TryStopAsync()",
		}[action]

		script := winrtPrelude + fmt.Sprintf(`
$ok = Await-WinRT ($session.%s) ([bool])
if (-not $ok) { exit 2 }
`, method)
		_, err := runPowerShellJSON(ctx, script)
		return err

	case "position":
		if cmd.Seconds == nil || *cmd.Seconds < 0 {
			return errors.New("position requires non-negative seconds")
		}
		ticks := int64(*cmd.Seconds * 10_000_000)
		script := winrtPrelude + fmt.Sprintf(`
$ok = Await-WinRT ($session.TryChangePlaybackPositionAsync(%d)) ([bool])
if (-not $ok) { exit 2 }
`, ticks)
		_, err := runPowerShellJSON(ctx, script)
		return err

	case "set_volume":
		if cmd.Volume == nil || math.IsNaN(*cmd.Volume) || math.IsInf(*cmd.Volume, 0) {
			return errors.New("set_volume requires a finite volume")
		}
		// SMTC does not expose per-app volume; wire CoreAudio / nircmd / AudioDeviceCmdlets here.
		return errors.New("windows set_volume requires CoreAudio endpoint helper")

	case "adjust_volume":
		if cmd.Delta == nil || math.IsNaN(*cmd.Delta) || math.IsInf(*cmd.Delta, 0) {
			return errors.New("adjust_volume requires a finite delta")
		}
		steps := int(math.Round(math.Abs(*cmd.Delta) / 0.02))
		if steps < 1 {
			steps = 1
		}
		vk := byte(0xAF) // VK_VOLUME_UP
		if *cmd.Delta < 0 {
			vk = 0xAE // VK_VOLUME_DOWN
		}
		script := fmt.Sprintf(`
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class VolKey {
  [DllImport("user32.dll")] public static extern void keybd_event(byte bVk, byte bScan, uint dwFlags, UIntPtr dwExtraInfo);
}
"@
for ($i = 0; $i -lt %d; $i++) {
  [VolKey]::keybd_event(%d, 0, 0, [UIntPtr]::Zero)
  [VolKey]::keybd_event(%d, 0, 2, [UIntPtr]::Zero)
}
`, steps, vk, vk)
		_, err := runPowerShellJSON(ctx, script)
		return err

	default:
		return fmt.Errorf("unsupported action: %s", action)
	}
}
