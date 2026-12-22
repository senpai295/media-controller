#!/usr/bin/env bash
set -euo pipefail

URL="${1:-http://localhost:18272/ui/popup.html}"
PROFILE="/tmp/media-widget-profile"

google-chrome \
  --app="$URL" \
  --class=media-widget \
  --window-size=340,260 \
  --user-data-dir="$PROFILE" \
  --no-first-run \
  --disable-features=TranslateUI \
  >/dev/null 2>&1 &

CHROME_PID=$!

pin_x11() {
  for _ in $(seq 1 20); do
    if command -v wmctrl >/dev/null 2>&1; then
      # Match by title first, then WM_CLASS
      if wmctrl -r "Media Controller" -b add,above,sticky 2>/dev/null; then
        return 0
      fi
      if wmctrl -x -r "media-widget" -b add,above,sticky 2>/dev/null; then
        return 0
      fi
    fi

    if command -v xdotool >/dev/null 2>&1; then
      local wid
      wid=$(xdotool search --sync --onlyvisible --pid "$CHROME_PID" 2>/dev/null | tail -n 1 || true)
      if [ -n "$wid" ]; then
        if command -v xprop >/dev/null 2>&1; then
          xprop -id "$wid" -f _NET_WM_STATE 32a -set _NET_WM_STATE "_NET_WM_STATE_ABOVE,_NET_WM_STATE_STICKY" 2>/dev/null || true
        fi
        xdotool windowraise "$wid" 2>/dev/null || true
        return 0
      fi
    fi
    sleep 0.25
  done
}

if [ "${XDG_SESSION_TYPE:-}" = "x11" ]; then
  pin_x11
fi