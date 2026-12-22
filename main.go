package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/senpai295/media-controller/internal/ws"
)

//go:embed web/*
var embeddedWebFS embed.FS

func uiHandler() http.Handler {
	sub, err := fs.Sub(embeddedWebFS, "web")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/ui/", http.FileServer(http.FS(sub)))
}

func httpBaseURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		if strings.HasPrefix(addr, ":") {
			return "http://127.0.0.1" + addr
		}
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func waitForListen(ctx context.Context, addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d := net.Dialer{Timeout: 150 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s", addr)
}

type healthResponse struct {
	OK         bool   `json:"ok"`
	Clients    int    `json:"clients"`
	CachedArt  int    `json:"cached_art"`
	LastPollAt string `json:"last_poll_at,omitempty"`
	PollAgeMs  *int64 `json:"poll_age_ms,omitempty"`
}

func main() {
	addr := flag.String("addr", ":18272", "HTTP/WebSocket listen address")
	noMini := flag.Bool("no-mini", false, "do not auto-launch the always-on-top mini widget")
	sysVolPoll := flag.Duration("sysvol-poll", 500*time.Millisecond, "system volume poll interval (0 to disable)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	artCache := ws.NewArtCache()
	hub := ws.NewHub(artCache)
	go hub.StartNowPlayingTicker(ctx, 2*time.Second)

	mux := http.NewServeMux()
	mux.Handle("/ui/", uiHandler())
	mux.HandleFunc("/ws", ws.HandleConnections(hub))
	mux.Handle("/art", artCache)
	mux.HandleFunc("/clients", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(hub.Clients())
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		lastPoll := hub.LastPollAt()
		resp := healthResponse{
			OK:        true,
			Clients:   hub.ClientCount(),
			CachedArt: artCache.Count(),
		}
		if !lastPoll.IsZero() {
			resp.LastPollAt = lastPoll.UTC().Format(time.RFC3339Nano)
			ageMs := time.Since(lastPoll).Milliseconds()
			resp.PollAgeMs = &ageMs
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_ = json.NewEncoder(w).Encode(resp)
	})

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			log.Fatalf("listen %s: address already in use (another media-controller instance may already be running; try -addr :0 or stop the existing process)", *addr)
		}
		log.Fatal(fmt.Errorf("listen %s: %w", *addr, err))
	}

	srv := &http.Server{
		Handler: mux,
	}

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	dialAddr := ln.Addr().String()
	widgetURL := httpBaseURL(dialAddr) + "/ui/popup.html"

	var miniMu sync.Mutex
	miniStarted := false
	launchMiniOnce := func() {
		miniMu.Lock()
		if miniStarted {
			miniMu.Unlock()
			return
		}
		miniStarted = true
		miniMu.Unlock()

		go func() {
			if err := waitForListen(ctx, dialAddr, 3*time.Second); err != nil {
				log.Printf("widget wait failed: %v", err)
				return
			}
			startMiniWidget(ctx, widgetURL, stop)
		}()
	}

	if !*noMini {
		launchMiniOnce()
	}

	if *sysVolPoll > 0 {
		startedAt := time.Now()
		sysVolWatcher := ws.NewSystemVolumeWatcher(
			hub,
			ws.NewDefaultSystemVolumeReader(),
			func(st ws.SystemVolumeState) {
				if time.Since(startedAt) < 1500*time.Millisecond {
					return
				}
				if !*noMini {
					launchMiniOnce()
				}
				popupVolumeWidget(ctx, widgetURL, stop)
			},
		)
		go sysVolWatcher.Run(ctx, *sysVolPoll)
	}

	log.Printf("Server listening on %s (/ui/, /ws, /art, /clients, /healthz)", ln.Addr().String())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("Serve error:", err)
	}
	<-shutdownDone
}
