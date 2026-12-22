//go:build linux

package ws

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

type defaultSystemVolumeReader struct{}

func NewDefaultSystemVolumeReader() SystemVolumeReader {
	return defaultSystemVolumeReader{}
}

func (defaultSystemVolumeReader) ReadSystemVolume(ctx context.Context) (SystemVolumeState, error) {
	if _, err := exec.LookPath("pactl"); err == nil {
		return readWithPactl(ctx)
	}
	if _, err := exec.LookPath("wpctl"); err == nil {
		return readWithWpctl(ctx)
	}
	if _, err := exec.LookPath("amixer"); err == nil {
		return readWithAmixer(ctx)
	}
	return SystemVolumeState{}, errors.New("no volume CLI found (pactl, wpctl, or amixer)")
}

func readWithPactl(ctx context.Context) (SystemVolumeState, error) {
	volOut, err := exec.CommandContext(ctx, "pactl", "get-sink-volume", "@DEFAULT_SINK@").Output()
	if err != nil {
		return SystemVolumeState{}, err
	}
	muteOut, err := exec.CommandContext(ctx, "pactl", "get-sink-mute", "@DEFAULT_SINK@").Output()
	if err != nil {
		return SystemVolumeState{}, err
	}

	pct := parseFirstPercent(string(volOut))
	muted := strings.Contains(strings.ToLower(string(muteOut)), "yes")

	source := "pipewire/pulse"
	if nameOut, err := exec.CommandContext(ctx, "pactl", "get-default-sink").Output(); err == nil {
		if s := strings.TrimSpace(string(nameOut)); s != "" {
			source = s
		}
	}

	return SystemVolumeState{
		SystemVolume:       float64(pct) / 100.0,
		Muted:              muted,
		SystemVolumeSource: source,
	}, nil
}

func readWithWpctl(ctx context.Context) (SystemVolumeState, error) {
	out, err := exec.CommandContext(ctx, "wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@").Output()
	if err != nil {
		return SystemVolumeState{}, err
	}
	line := strings.TrimSpace(string(out))
	muted := strings.Contains(strings.ToUpper(line), "[MUTED]")

	fields := strings.Fields(line)
	var vol float64
	for _, f := range fields {
		if f == "Volume:" {
			continue
		}
		if v, err := strconv.ParseFloat(strings.TrimSuffix(f, ","), 64); err == nil {
			vol = v
			break
		}
	}

	return SystemVolumeState{
		SystemVolume:       vol,
		Muted:              muted,
		SystemVolumeSource: "pipewire",
	}, nil
}

func readWithAmixer(ctx context.Context) (SystemVolumeState, error) {
	out, err := exec.CommandContext(ctx, "amixer", "get", "Master").Output()
	if err != nil {
		return SystemVolumeState{}, err
	}
	text := string(out)
	pct := parseFirstPercent(text)
	muted := strings.Contains(text, "[off]")

	return SystemVolumeState{
		SystemVolume:       float64(pct) / 100.0,
		Muted:              muted,
		SystemVolumeSource: "alsa",
	}, nil
}

func parseFirstPercent(s string) int {
	for _, field := range strings.Fields(s) {
		trimmed := strings.Trim(field, "[](),")
		if strings.HasSuffix(trimmed, "%") {
			if n, err := strconv.Atoi(strings.TrimSuffix(trimmed, "%")); err == nil {
				return n
			}
		}
	}
	return 0
}
