package ws

import (
	"context"
	"math"
	"sync"
	"time"
)

type SystemVolumeState struct {
	SystemVolume       float64 `json:"system_volume"`
	Muted              bool    `json:"muted"`
	SystemVolumeSource string  `json:"system_volume_source,omitempty"`
}

type SystemVolumeReader interface {
	ReadSystemVolume(ctx context.Context) (SystemVolumeState, error)
}

type SystemVolumeWatcher struct {
	mu          sync.Mutex
	hasInit     bool
	last        SystemVolumeState
	lastPopupAt time.Time
	popupMinGap time.Duration
	reader      SystemVolumeReader
	hub         *Hub
	onPopup     func(SystemVolumeState)
}

func NewSystemVolumeWatcher(hub *Hub, reader SystemVolumeReader, onPopup func(SystemVolumeState)) *SystemVolumeWatcher {
	return &SystemVolumeWatcher{
		reader:      reader,
		hub:         hub,
		onPopup:     onPopup,
		popupMinGap: 900 * time.Millisecond,
	}
}
func (w *SystemVolumeWatcher) Run(ctx context.Context, interval time.Duration) {
	if w.reader == nil || w.hub == nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		w.pollOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *SystemVolumeWatcher) pollOnce(ctx context.Context) {
	cur, err := w.reader.ReadSystemVolume(ctx)
	if err != nil {
		return
	}
	if cur.SystemVolume < 0 {
		cur.SystemVolume = 0
	} else if cur.SystemVolume > 1 {
		cur.SystemVolume = 1
	}

	w.mu.Lock()
	changed := !w.hasInit ||
		math.Abs(cur.SystemVolume-w.last.SystemVolume) >= 0.01 ||
		cur.Muted != w.last.Muted ||
		cur.SystemVolumeSource != w.last.SystemVolumeSource
	w.last = cur
	w.hasInit = true
	w.mu.Unlock()

	if changed {
		w.hub.Broadcast(WSMessage{Type: "system_volume", Data: cur})
		now := time.Now()
		w.mu.Lock()
		shouldPopup := w.onPopup != nil && now.Sub(w.lastPopupAt) >= w.popupMinGap
		if shouldPopup {
			w.lastPopupAt = now
		}
		w.mu.Unlock()

		if shouldPopup {
			w.onPopup(cur)
		}

	}
}
