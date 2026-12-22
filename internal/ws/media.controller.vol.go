package ws

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func queryPlayerctlVolume(ctx context.Context, player string) (float64, bool) {
	qCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	args := []string{}
	if player != "" {
		args = append(args, "--player", player)
	}
	args = append(args, "volume")

	out, err := exec.CommandContext(qCtx, "playerctl", args...).Output()
	if err != nil {
		return 0, false
	}
	ptr := parseVolumePtr(string(out))
	if ptr == nil {
		return 0, false
	}
	return *ptr, true
}

func runAudioServerVolume(ctx context.Context, isAdjust bool, target float64, delta float64) error {
	// 1. PipeWire (wpctl)
	if _, err := exec.LookPath("wpctl"); err == nil {
		wCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		var arg string
		if isAdjust {
			pct := int(math.Round(math.Abs(delta) * 100))
			if pct == 0 && delta != 0 {
				pct = 1
			}
			if delta < 0 {
				arg = fmt.Sprintf("%d%%-", pct)
			} else {
				arg = fmt.Sprintf("%d%%+", pct)
			}
		} else {
			arg = strconv.FormatFloat(clampVolume(target), 'f', 2, 64)
		}

		cmd := exec.CommandContext(wCtx, "wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", arg)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else if len(bytes.TrimSpace(out)) > 0 {
			// Fall through to pactl if wpctl failed on this setup
			_ = out
		}
	}

	// 2. PulseAudio / PipeWire-Pulse (pactl)
	if _, err := exec.LookPath("pactl"); err == nil {
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		var arg string
		if isAdjust {
			pct := int(math.Round(math.Abs(delta) * 100))
			if pct == 0 && delta != 0 {
				pct = 1
			}
			if delta < 0 {
				arg = fmt.Sprintf("-%d%%", pct)
			} else {
				arg = fmt.Sprintf("+%d%%", pct)
			}
		} else {
			pct := int(math.Round(clampVolume(target) * 100))
			arg = fmt.Sprintf("%d%%", pct)
		}

		cmd := exec.CommandContext(pCtx, "pactl", "set-sink-volume", "@DEFAULT_SINK@", arg)
		if out, err := cmd.CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return fmt.Errorf("pactl failed: %w: %s", err, msg)
			}
			return fmt.Errorf("pactl failed: %w", err)
		}
		return nil
	}

	return errors.New("playerctl volume did not stick and neither wpctl nor pactl is available")
}

func applyVolumeWithFallback(ctx context.Context, player string, isAdjust bool, target float64, delta float64) error {
	var args []string
	if player != "" {
		args = append(args, "--player", player)
	}
	if isAdjust {
		args = append(args, "volume", formatPlayerctlDelta(delta))
	} else {
		args = append(args, "volume", strconv.FormatFloat(target, 'f', 3, 64))
	}

	before, hadBefore := queryPlayerctlVolume(ctx, player)

	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, mprisErr := exec.CommandContext(pCtx, "playerctl", args...).CombinedOutput()

	if mprisErr == nil {
		// Give D-Bus a brief moment to reflect the change, then confirm it stuck.
		time.Sleep(80 * time.Millisecond)
		after, hadAfter := queryPlayerctlVolume(ctx, player)

		if !hadBefore || !hadAfter {
			return nil
		}
		if isAdjust {
			if math.Abs(delta) < 1e-6 || math.Abs(after-before) > 1e-3 {
				return nil
			}
		} else {
			if math.Abs(after-target) <= 0.02 || math.Abs(after-before) > 1e-3 {
				return nil
			}
		}
	}

	// MPRIS either failed or ignored the write -> fall back to wpctl / pactl
	if err := runAudioServerVolume(ctx, isAdjust, target, delta); err != nil {
		if mprisErr != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return fmt.Errorf("playerctl: %w (%s); fallback: %v", mprisErr, msg, err)
			}
			return fmt.Errorf("playerctl: %w; fallback: %v", mprisErr, err)
		}
		return err
	}
	return nil
}

func QuerySinkVolume(ctx context.Context) *float64 {
	// 1. PipeWire (wpctl): prints e.g. "Volume: 0.65" or "Volume: 0.65 [MUTED]"
	if _, err := exec.LookPath("wpctl"); err == nil {
		wCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		if out, err := exec.CommandContext(wCtx, "wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@").Output(); err == nil {
			fields := strings.Fields(string(out))
			if len(fields) >= 2 {
				if v, err := strconv.ParseFloat(fields[1], 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
					clamped := clampVolume(v)
					return &clamped
				}
			}
		}
	}

	// 2. PulseAudio / PipeWire-Pulse (pactl): prints e.g. "... /  65% / ..."
	if _, err := exec.LookPath("pactl"); err == nil {
		pCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		if out, err := exec.CommandContext(pCtx, "pactl", "get-sink-volume", "@DEFAULT_SINK@").Output(); err == nil {
			raw := string(out)
			if idx := strings.Index(raw, "%"); idx > 0 {
				start := idx - 1
				for start >= 0 && (raw[start] >= '0' && raw[start] <= '9') {
					start--
				}
				if pct, err := strconv.ParseFloat(raw[start+1:idx], 64); err == nil {
					v := clampVolume(pct / 100.0)
					return &v
				}
			}
		}
	}

	return nil
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return math.Abs(*a-*b) <= 0.005
}
