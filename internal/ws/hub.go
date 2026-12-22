package ws

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type WSMessage struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type ProgressPayload struct {
	Player      string   `json:"player"`
	Status      string   `json:"status"`
	Volume      *float64 `json:"volume,omitempty"`
	PositionMs  int64    `json:"position_ms"`
	DurationMs  int64    `json:"duration_ms"`
	RemainingMs int64    `json:"remaining_ms"`
}

type nowPlayingKey struct {
	Player string
	Status string
	Artist string
	Title  string
	Album  string
	URL    string
	ArtURL string
}

func (np NowPlaying) metaKey() nowPlayingKey {
	return nowPlayingKey{
		Player: np.Player,
		Status: np.Status,

		Artist: np.Artist,
		Title:  np.Title,
		Album:  np.Album,
		URL:    np.URL,
		ArtURL: np.ArtURL,
	}
}

func (np NowPlaying) progressPayload() ProgressPayload {
	var vol *float64
	if np.Volume != nil {
		v := *np.Volume
		vol = &v
	}
	return ProgressPayload{
		Player:      np.Player,
		Status:      np.Status,
		PositionMs:  np.PositionMs,
		Volume:      vol,
		DurationMs:  np.DurationMs,
		RemainingMs: np.RemainingMs,
	}
}

type Hub struct {
	mu         sync.RWMutex
	clients    map[uint64]*Client
	art        *ArtCache
	refreshCh  chan struct{}
	lastPollNs atomic.Int64
}

func NewHub(art *ArtCache) *Hub {
	return &Hub{
		clients:   make(map[uint64]*Client),
		art:       art,
		refreshCh: make(chan struct{}, 1),
	}
}

func (h *Hub) SetArtCache(art *ArtCache) {
	h.mu.Lock()
	h.art = art
	h.mu.Unlock()
}

func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	h.clients[c.ID] = c
	h.mu.Unlock()
}

// Helper method:
func (h *Hub) RequestRefresh() {
	select {
	case h.refreshCh <- struct{}{}:
	default:
	}
}

func (h *Hub) Unregister(id uint64) {
	h.mu.Lock()
	delete(h.clients, id)
	h.mu.Unlock()
}

func (h *Hub) Clients() []*Client {
	h.mu.RLock()
	defer h.mu.RUnlock()

	out := make([]*Client, 0, len(h.clients))
	for _, c := range h.clients {
		out = append(out, c)
	}
	return out
}

func (h *Hub) Broadcast(msg WSMessage) {
	payload, err := json.Marshal(msg)
	if err != nil {
		log.Println("Broadcast marshal error:", err)
		return
	}

	targets := h.Clients()
	for _, c := range targets {
		c.writeMu.Lock()
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
		err := c.conn.WriteMessage(websocket.TextMessage, payload)
		c.writeMu.Unlock()

		if err != nil {
			log.Printf("Broadcast write error (client #%d): %v", c.ID, err)
		}
	}
}

func (h *Hub) BroadcastJSON(msgType string, data any) {
	if h == nil {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		log.Println("BroadcastJSON data marshal error:", err)
		return
	}
	h.Broadcast(WSMessage{
		Type: msgType,
		Data: raw, // change to `data` if WSMessage.Data is `any` / `interface{}`
	})
}

func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) SetLastPoll(t time.Time) {
	if t.IsZero() {
		h.lastPollNs.Store(0)
		return
	}
	h.lastPollNs.Store(t.UTC().UnixNano())
}

func (h *Hub) LastPollAt() time.Time {
	ns := h.lastPollNs.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns).UTC()
}

// StartNowPlayingTicker polls playerctl on interval, emits now_playing only when
// metadata/status/art changes, and emits progress separately on playback ticks or seeks.
func (h *Hub) StartNowPlayingTicker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	const seekJumpThresholdMs int64 = 2500

	var (
		hasLast      bool
		lastMeta     nowPlayingKey
		lastProgress ProgressPayload
	)

	emit := func() {

		np, ok := FetchNowPlaying(ctx)
		if !ok {
			if hasLast {
				hasLast = false
				lastMeta = nowPlayingKey{}
				lastProgress = ProgressPayload{}
				h.Broadcast(WSMessage{Type: "now_playing", Data: nil})
				h.Broadcast(WSMessage{Type: "progress", Data: nil})
			}
			return
		}

		h.mu.RLock()
		artCache := h.art
		h.mu.RUnlock()

		if np.ArtURL != "" && artCache != nil {
			if rewritten, ok := artCache.CacheFromURL(np.ArtURL); ok {
				np.ArtURL = rewritten
			} else {
				np.ArtURL = ""
			}
		}

		meta := np.metaKey()
		prog := np.progressPayload()

		metaChanged := !hasLast || meta != lastMeta
		if metaChanged {
			lastMeta = meta
			h.Broadcast(WSMessage{
				Type: "now_playing",
				Data: np,
			})
		}

		volumeChanged := !floatPtrEqual(prog.Volume, lastProgress.Volume)

		shouldEmitProgress := !hasLast ||
			meta.Status != lastMeta.Status ||
			volumeChanged ||
			prog.DurationMs != lastProgress.DurationMs ||
			(prog.Status == "Playing" && prog.PositionMs != lastProgress.PositionMs) ||
			absInt64(prog.PositionMs-lastProgress.PositionMs) > seekJumpThresholdMs

		if metaChanged || shouldEmitProgress {
			lastProgress = prog
			h.Broadcast(WSMessage{
				Type: "progress",
				Data: prog,
			})
		}

		hasLast = true
	}

	// Send initial state once on startup
	emit()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			emit()
		case <-h.refreshCh:
			emit()
		}
	}
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
