//go:build linux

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

func parseMicrosToMs(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	us, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || us < 0 {
		return 0
	}
	return us / 1000
}

func FetchNowPlaying(ctx context.Context) (nowPlaying NowPlaying, connected bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	format := "{{playerName}}\t{{status}}\t{{artist}}\t{{title}}\t{{album}}\t{{xesam:url}}\t{{mpris:artUrl}}\t{{volume}}\t{{position}}\t{{mpris:length}}"
	cmd := exec.CommandContext(ctx, "playerctl", "metadata", "--format", format)

	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return NowPlaying{}, false
	}

	parts := strings.Split(strings.TrimRight(out.String(), "\r\n"), "\t")
	if len(parts) < 4 {
		return nowPlaying, false
	}

	np := NowPlaying{
		Player: strings.TrimSpace(parts[0]),
		Status: strings.TrimSpace(parts[1]),
		Artist: strings.TrimSpace(parts[2]),
		Title:  strings.TrimSpace(parts[3]),
	}
	if len(parts) > 4 {
		np.Album = strings.TrimSpace(parts[4])
	}
	if len(parts) > 5 {
		np.URL = strings.TrimSpace(parts[5])
	}
	if len(parts) > 6 {
		np.ArtURL = strings.TrimSpace(parts[6])
	}
	if len(parts) > 7 {
		np.Volume = parseVolumePtr(parts[7])
	}
	if len(parts) > 8 {
		np.PositionMs = parseMicrosToMs(parts[8])
	}
	if len(parts) > 9 {
		np.DurationMs = parseMicrosToMs(parts[9])
	}

	if np.DurationMs > 0 && np.PositionMs <= np.DurationMs {
		np.RemainingMs = np.DurationMs - np.PositionMs
	}

	if np.Title == "" && np.Artist == "" && np.Status == "" {
		return nowPlaying, false
	}

	if len(np.Player) < 1 {
		return nowPlaying, false

	}

	if strings.HasPrefix(strings.ToLower(np.Player), "chromium") || np.Volume == nil {
		if sinkVol := QuerySinkVolume(ctx); sinkVol != nil {
			np.Volume = sinkVol
		}
	}
	return np, true
}
func ExecuteControl(ctx context.Context, cmd ControlCommand) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	action := strings.ToLower(strings.TrimSpace(cmd.Action))
	var args []string

	if cmd.Player != "" {
		if !validPlayerName.MatchString(cmd.Player) {
			return errors.New("invalid player name")
		}
		args = append(args, "--player", cmd.Player)
	}

	switch ControlCommandAction(action) {
	case ControlCMDActionPlay:
		args = append(args, "play")
	case ControlCMDActionPause:
		args = append(args, "pause")
	case ControlCMDActionPlayPause:
		args = append(args, "play-pause")
	case ControlCMDActionNext:
		args = append(args, "next")
	case ControlCMDActionPrev:
		args = append(args, "previous")
	case ControlCMDActionStop:
		args = append(args, "stop")
	case ControlCMDActionSeek:
		if cmd.Seconds == nil {
			return errors.New("seek requires seconds")
		}
		sec := strconv.FormatFloat(*cmd.Seconds, 'f', -1, 64)
		if !strings.HasPrefix(sec, "-") && !strings.HasPrefix(sec, "+") {
			sec = "+" + sec
		}
		args = append(args, "position", sec)
	case ControlCMDActionPosition:
		if cmd.Seconds == nil || *cmd.Seconds < 0 {
			return errors.New("position requires non-negative seconds")
		}
		args = append(args, "position", strconv.FormatFloat(*cmd.Seconds, 'f', -1, 64))
	case ControlCMDActionSetVolume:
		if cmd.Volume == nil || math.IsNaN(*cmd.Volume) || math.IsInf(*cmd.Volume, 0) {
			return errors.New("set_volume requires a finite volume")
		}
		vol := clampVolume(*cmd.Volume)
		return applyVolumeWithFallback(ctx, cmd.Player, false, vol, 0)

	case ControlCMDActionAdjustVolume:
		if cmd.Delta == nil || math.IsNaN(*cmd.Delta) || math.IsInf(*cmd.Delta, 0) {
			return errors.New("adjust_volume requires a finite delta")
		}
		return applyVolumeWithFallback(ctx, cmd.Player, true, 0, *cmd.Delta)
	default:
		return fmt.Errorf("unsupported action: %s", action)
	}

	execCmd := exec.CommandContext(ctx, "playerctl", args...)
	if out, err := execCmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}
