//go:build linux

package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var (
	widgetMu      sync.Mutex
	widgetRunning bool
)

func focusExistingWidget(ctx context.Context) bool {
	cCtx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()

	if _, err := exec.LookPath("wmctrl"); err == nil {
		if err := exec.CommandContext(cCtx, "wmctrl", "-a", "Media Controller").Run(); err == nil {
			return true
		}
	}
	if _, err := exec.LookPath("xdotool"); err == nil {
		out, err := exec.CommandContext(cCtx, "xdotool", "search", "--name", "Media Controller").Output()
		if err == nil && len(out) > 0 {
			_ = exec.CommandContext(cCtx, "xdotool", "windowactivate", "--sync", string(out)).Run()
			return true
		}
	}
	return false
}

func popupVolumeWidget(ctx context.Context, widgetURL string, stop context.CancelFunc) {

	if focusExistingWidget(ctx) {
		return
	}

	widgetMu.Lock()
	if widgetRunning {
		widgetMu.Unlock()
		return
	}
	widgetRunning = true
	widgetMu.Unlock()

	go startMiniWidget(ctx, widgetURL, stop)
}

func startMiniWidget(ctx context.Context, widgetURL string, onClose func()) {
	defer func() {
		widgetMu.Lock()
		widgetRunning = false
		widgetMu.Unlock()
	}()

	time.Sleep(250 * time.Millisecond)

	exePath, err := os.Executable()
	if err != nil {
		log.Printf("mini widget executable lookup failed: %v", err)
		return
	}
	dir := filepath.Dir(exePath)

	var cmd *exec.Cmd
	var cleanup func()
	script := filepath.Join(dir, "mini.sh")
	if _, err := os.Stat(script); err == nil {
		cmd = exec.CommandContext(ctx, "bash", script, widgetURL)
	} else {
		browser, err := exec.LookPath("google-chrome")
		if err != nil {
			browser, err = exec.LookPath("chromium")
		}
		if err != nil {
			log.Printf("mini widget: no supported browser found")
			return
		}
		profileDir, err := os.MkdirTemp("", "media-widget-*")
		if err != nil {
			log.Printf("mini widget temp profile failed: %v", err)
			return
		}
		cleanup = func() { _ = os.RemoveAll(profileDir) }

		cmd = exec.CommandContext(
			ctx,
			browser,
			"--app="+widgetURL,
			"--class=media-widget",
			"--window-size=340,260",
			"--user-data-dir="+profileDir,
			"--no-first-run",
			"--disable-features=TranslateUI",
		)
	}
	if cleanup != nil {
		defer cleanup()
	}

	if err := cmd.Start(); err != nil {
		log.Printf("mini widget start failed: %v", err)
		return
	}

	if err := cmd.Wait(); err != nil {
		log.Printf("mini widget exited with error: %v", err)
	}
	if ctx.Err() == nil && onClose != nil {
		onClose()
	}
}
