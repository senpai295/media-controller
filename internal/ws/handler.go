package ws

import (
	"encoding/json"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
)

type incomingMessage struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func (c *Client) writeJSON(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return c.conn.WriteMessage(websocket.TextMessage, payload)
}

var (
	nextClientID uint64
	upgrader     = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}
)

func HandleConnections(hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Println("Upgrade error:", err)
			return
		}

		name := r.URL.Query().Get("name")
		if name == "" {
			name = "anonymous"
		}

		client := &Client{
			ID:          atomic.AddUint64(&nextClientID, 1),
			Name:        name,
			RemoteAddr:  conn.RemoteAddr().String(),
			UserAgent:   r.UserAgent(),
			ConnectedAt: time.Now(),
			conn:        conn,
		}

		hub.Register(client)
		log.Printf("Client #%d connected | name=%s addr=%s", client.ID, client.Name, client.RemoteAddr)

		defer func() {
			hub.Unregister(client.ID)
			_ = conn.Close()
			log.Printf("Client #%d disconnected | name=%s", client.ID, client.Name)
		}()

		done := make(chan struct{})
		defer close(done)

		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(pongWait))
			return nil
		})

		go func() {
			ticker := time.NewTicker(pingPeriod)
			defer ticker.Stop()

			for {
				select {
				case <-ticker.C:
					client.writeMu.Lock()
					_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
					err := conn.WriteMessage(websocket.PingMessage, nil)
					client.writeMu.Unlock()
					if err != nil {
						log.Printf("Ping error (client #%d): %v", client.ID, err)
						return
					}
				case <-done:
					return
				}
			}
		}()

		// Send welcome + immediate now_playing and progress snapshots if available
		_ = client.writeJSON(WSMessage{
			Type: "connected",
			Data: client,
		})
		if np, ok := FetchNowPlaying(r.Context()); ok {
			hub.mu.RLock()
			artCache := hub.art
			hub.mu.RUnlock()

			if np.ArtURL != "" && artCache != nil {
				if rewritten, ok := artCache.CacheFromURL(np.ArtURL); ok {
					np.ArtURL = rewritten
				} else {
					np.ArtURL = ""
				}
			}

			_ = client.writeJSON(WSMessage{
				Type: "now_playing",
				Data: np,
			})
			_ = client.writeJSON(WSMessage{
				Type: "progress",
				Data: np.progressPayload(),
			})
		}

		for {
			messageType, message, err := conn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					log.Printf("Read error (client #%d): %v", client.ID, err)
				}
				break
			}

			if messageType == websocket.TextMessage {
				var incoming incomingMessage
				if err := json.Unmarshal(message, &incoming); err == nil && incoming.Type == "control" {
					var ctrl ControlCommand
					if err := json.Unmarshal(incoming.Data, &ctrl); err != nil {
						_ = client.writeJSON(WSMessage{
							Type: "control_result",
							Data: map[string]any{
								"ok":    false,
								"error": "invalid control payload",
							},
						})
						continue
					}

					if err := ExecuteControl(r.Context(), ctrl); err != nil {
						_ = client.writeJSON(WSMessage{
							Type: "control_result",
							Data: map[string]any{
								"ok":     false,
								"action": ctrl.Action,
								"error":  err.Error(),
							},
						})
						continue
					}

					hub.RequestRefresh()
					_ = client.writeJSON(WSMessage{
						Type: "control_result",
						Data: map[string]any{
							"ok":     true,
							"action": ctrl.Action,
						},
					})
					continue
				}

			} else {
				client.writeMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
				err := conn.WriteMessage(messageType, message)
				client.writeMu.Unlock()
				if err != nil {
					break
				}
			}
		}
	}
}
