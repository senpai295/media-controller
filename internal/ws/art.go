package ws

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxArtBytes = 5 * 1024 * 1024 // 5 MB

type cachedArt struct {
	data        []byte
	contentType string
}

type ArtCache struct {
	mu      sync.RWMutex
	entries map[string]cachedArt // key: sha256(sourceURL)
}

func NewArtCache() *ArtCache {
	return &ArtCache{
		entries: make(map[string]cachedArt),
	}
}

func artKey(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return hex.EncodeToString(sum[:])
}

func isAllowedTempPath(resolved string) bool {
	allowedDirs := []string{
		os.TempDir(),
		"/tmp",
		"/var/tmp",
	}

	for _, dir := range allowedDirs {
		cleanDir, err := filepath.EvalSymlinks(filepath.Clean(dir))
		if err != nil {
			cleanDir = filepath.Clean(dir)
		}
		rel, err := filepath.Rel(cleanDir, resolved)
		if err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." {
			return true
		}
	}
	return false
}

func resolveSafeFileURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "file" {
		return "", errors.New("not a file URL")
	}

	rawPath, err := url.PathUnescape(u.Path)
	if err != nil {
		return "", err
	}

	cleanPath := filepath.Clean(rawPath)
	resolved, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return "", err
	}

	if !isAllowedTempPath(resolved) {
		return "", errors.New("art path outside allowed temp directories")
	}
	return resolved, nil
}

// CacheFromURL reads and caches a file:// image once; returns the /art token if valid.
func (c *ArtCache) CacheFromURL(rawURL string) (string, bool) {
	if rawURL == "" {
		return "", false
	}

	if !strings.HasPrefix(rawURL, "file://") {
		// Already an http(s) URL or data URI
		return rawURL, true
	}

	key := artKey(rawURL)

	c.mu.RLock()
	if _, ok := c.entries[key]; ok {
		c.mu.RUnlock()
		return "/art?id=" + key, true
	}
	c.mu.RUnlock()

	resolved, err := resolveSafeFileURL(rawURL)
	if err != nil {
		return "", false
	}

	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxArtBytes {
		return "", false
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", false
	}

	sniffLen := min(len(data), 512)
	contentType := http.DetectContentType(data[:sniffLen])
	if !strings.HasPrefix(contentType, "image/") {
		return "", false
	}

	c.mu.Lock()
	// Simple bounded eviction if cache grows large
	if len(c.entries) >= 64 {
		clear(c.entries)
	}
	c.entries[key] = cachedArt{
		data:        data,
		contentType: contentType,
	}
	c.mu.Unlock()

	return "/art?id=" + key, true
}

func (c *ArtCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}

	c.mu.RLock()
	entry, ok := c.entries[id]
	c.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", entry.contentType)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = bytes.NewReader(entry.data).WriteTo(w)
}

func (c *ArtCache) Count() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}
