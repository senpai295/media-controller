//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func popupVolumeWidget(ctx context.Context, widgetURL string, stop context.CancelFunc) {
	cCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	script := `$ws = New-Object -ComObject WScript.Shell; [void]$ws.AppActivate('Media Controller')`
	if err := exec.CommandContext(cCtx, "powershell", "-NoProfile", "-Command", script).Run(); err == nil {
		return
	}
	go startMiniWidget(ctx, widgetURL, stop)
}

func startMiniWidget(ctx context.Context, widgetURL string, onClose func()) {
	time.Sleep(400 * time.Millisecond)

	
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exePath)

	script := filepath.Join(dir, "mini.ps1")
	if _, err := os.Stat(script); err != nil {
		script = filepath.Join(dir, "..", "mini.ps1")
	}
	if _, err := os.Stat(script); err != nil {
		return
	}

	cmd := exec.CommandContext(
		ctx,
		"powershell.exe",
		"-NoProfile",
		"-WindowStyle", "Hidden",
		"-ExecutionPolicy", "Bypass",
		"-File", script,
		"-NoBackend",
		"-WaitForExit",
		"-Url", widgetURL,
	)

	if err := cmd.Start(); err != nil {
		log.Printf("mini widget start failed: %v", err)
		return
	}

	_ = cmd.Wait()
	if ctx.Err() == nil && onClose != nil {
		onClose()
	}
}
