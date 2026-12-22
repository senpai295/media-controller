package ws

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type NowPlaying struct {
	Player      string   `json:"player"`
	Status      string   `json:"status"`
	Artist      string   `json:"artist"`
	Title       string   `json:"title"`
	Album       string   `json:"album"`
	ArtURL      string   `json:"art_url,omitempty"`
	URL         string   `json:"url,omitempty"`
	Volume      *float64 `json:"volume,omitempty"`
	PositionMs  int64    `json:"position_ms"`
	DurationMs  int64    `json:"duration_ms"`
	RemainingMs int64    `json:"remaining_ms"`
}

type ControlCommandAction string

const (
	ControlCMDActionPlay         ControlCommandAction = "play"
	ControlCMDActionPause        ControlCommandAction = "pause"
	ControlCMDActionPlayPause    ControlCommandAction = "play_pause"
	ControlCMDActionNext         ControlCommandAction = "next"
	ControlCMDActionPrev         ControlCommandAction = "previous"
	ControlCMDActionStop         ControlCommandAction = "stop"
	ControlCMDActionSeek         ControlCommandAction = "seek"
	ControlCMDActionPosition     ControlCommandAction = "position"
	ControlCMDActionSetVolume    ControlCommandAction = "set_volume"
	ControlCMDActionAdjustVolume ControlCommandAction = "adjust_volume"
)

type ControlCommand struct {
	Action  string   `json:"action"`
	Player  string   `json:"player,omitempty"`
	Seconds *float64 `json:"seconds,omitempty"`
	Volume  *float64 `json:"volume,omitempty"`
	Delta   *float64 `json:"delta,omitempty"`
}

func clampVolume(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func parseVolumePtr(raw string) *float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "n/a") {
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	clamped := clampVolume(v)
	return &clamped
}

var validPlayerName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func formatPlayerctlDelta(delta float64) string {
	val := strconv.FormatFloat(math.Abs(delta), 'f', 3, 64)
	val = strings.TrimRight(strings.TrimRight(val, "0"), ".")
	if val == "" {
		val = "0"
	}
	if delta < 0 {
		return val + "-"
	}
	return val + "+"
}
