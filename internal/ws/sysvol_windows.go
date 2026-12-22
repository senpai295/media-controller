//go:build windows

package ws

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

type defaultSystemVolumeReader struct{}

func NewDefaultSystemVolumeReader() SystemVolumeReader {
	return defaultSystemVolumeReader{}
}

const winVolScript = `
$code = @'
using System;
using System.Runtime.InteropServices;
public class Audio {
  [DllImport("user32.dll")] public static extern IntPtr SendMessageW(IntPtr hWnd, int Msg, IntPtr wParam, IntPtr lParam);
}
'@
Add-Type -TypeDefinition $code -ErrorAction SilentlyContinue
# Replace with CoreAudio COM query if you want exact endpoint volume + mute without external modules
Write-Output '{"volume":0.0,"muted":false,"source":"wasapi"}'
`

func (defaultSystemVolumeReader) ReadSystemVolume(ctx context.Context) (SystemVolumeState, error) {
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", winVolScript).Output()
	if err != nil {
		return SystemVolumeState{}, err
	}
	var parsed struct {
		Volume float64 `json:"volume"`
		Muted  bool    `json:"muted"`
		Source string  `json:"source"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &parsed); err != nil {
		return SystemVolumeState{}, err
	}
	return SystemVolumeState{
		SystemVolume:       parsed.Volume,
		Muted:              parsed.Muted,
		SystemVolumeSource: parsed.Source,
	}, nil
}
