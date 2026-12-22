const isHttp = location.protocol === "http:" || location.protocol === "https:";
const SERVER_HTTP = isHttp ? location.origin : "http://localhost:18272";
const wsProto = location.protocol === "https:" ? "wss:" : "ws:";
const WS_HOST = isHttp ? location.host : "localhost:18272";
const WS_URL = `${wsProto}//${WS_HOST}/ws?name=linux-widget`;

const el = {
  art: document.getElementById("art"),
  artFallback: document.getElementById("art-fallback"),
  player: document.getElementById("player"),
  status: document.getElementById("status"),
  title: document.getElementById("title"),
  artist: document.getElementById("artist"),
  seek: document.getElementById("seek"),
  pos: document.getElementById("pos"),
  dur: document.getElementById("dur"),
  prev: document.getElementById("prev"),
  playPause: document.getElementById("play-pause"),
  next: document.getElementById("next"),
  volume: document.getElementById("volume"),
  volSource: document.getElementById("vol-source"),
  volPct: document.getElementById("vol-pct"),
  sysVolume: document.getElementById("sys-volume"),
  sysVolPct: document.getElementById("sys-vol-pct"),
  sysVolSource: document.getElementById("sys-vol-source"),
  sysMute: document.getElementById("sys-mute"),
  error: document.getElementById("error"),
};

const volRow =
  el.volume?.closest(".volume-row, .vol-row, .volume, [data-volume-row]") ||
  el.volume?.parentElement ||
  null;

const sysVolRow =
  document.getElementById("sys-vol-row") ||
  el.sysVolume?.closest(
    ".w11-vol, .sys-volume-row, .system-volume, [data-sys-volume-row]",
  ) ||
  el.sysVolume?.parentElement ||
  null;

let ws = null;
let currentPlayer = "";
let durationMs = 0;
let isDraggingSeek = false;
let isDraggingVol = false;
let isDraggingSysVol = false;
let volTimer = null;
let sysVolTimer = null;
let isSysMuted = false;

let sysVolPopupTimer = null;
let lastSysVol = null;
let lastSysMuted = null;
let hasInitializedSysVol = false;

function setVolumeVisible(visible) {
  if (!volRow) return;
  volRow.classList.toggle("hidden", !visible);
  volRow.style.display = visible ? "" : "none";
}

function setSystemVolumeVisible(visible) {
  if (!sysVolRow) return;
  sysVolRow.classList.toggle("hidden", !visible);
  sysVolRow.style.display = visible ? "" : "none";
}

function notifySystemVolumeChanged(pct, muted, source, popupMs = 2200) {
  isSysMuted = Boolean(muted);
  syncSystemVolumeUI(pct, isSysMuted, source);
  showSystemVolumePopup(popupMs);
}

function showSystemVolumePopup(popupMs = 2200) {
  if (!sysVolRow) return;
  setSystemVolumeVisible(true);
  sysVolRow.classList.add("is-popup");

  clearTimeout(sysVolPopupTimer);
  sysVolPopupTimer = setTimeout(() => {
    sysVolRow.classList.remove("is-popup");
    if (!isDraggingSysVol) {
      setSystemVolumeVisible(false);
    }
  }, popupMs);
}

function syncSeekFill() {
  if (!el.seek) return;
  const max = Number(el.seek.max) || 0;
  const val = Number(el.seek.value) || 0;
  const pct = max > 0 ? Math.max(0, Math.min(100, (val / max) * 100)) : 0;
  el.seek.style.setProperty("--seek-fill", `${pct}%`);
}

function syncSystemVolumeUI(pct, muted = false, source = "") {
  const clamped = Math.max(0, Math.min(100, Number(pct) || 0));
  if (sysVolRow) {
    sysVolRow.style.setProperty("--fill", `${clamped}%`);
    sysVolRow.classList.toggle("muted", Boolean(muted));
  }
  if (el.sysVolume) el.sysVolume.value = clamped;
  if (el.sysVolPct) el.sysVolPct.textContent = muted ? "Muted" : `${clamped}%`;
  if (el.sysMute) {
    el.sysMute.textContent = muted
      ? "🔇"
      : clamped > 50
        ? "🔊"
        : clamped > 0
          ? "🔉"
          : "🔈";
  }
  if (el.sysVolSource && source) el.sysVolSource.textContent = source;
}

function resetSystemVolume() {
  isDraggingSysVol = false;
  clearTimeout(sysVolTimer);
  clearTimeout(sysVolPopupTimer);
  hasInitializedSysVol = false;
  lastSysVol = null;
  lastSysMuted = null;

  if (el.sysVolume) el.sysVolume.disabled = true;
  syncSystemVolumeUI(0, false, "");
  if (el.sysVolSource) el.sysVolSource.textContent = "";
  if (sysVolRow) sysVolRow.classList.remove("is-popup");
  setSystemVolumeVisible(false);
}

function updateSystemVolume(p) {
  if (!el.sysVolume || !p) return;

  const vol =
    typeof p.system_volume === "number"
      ? p.system_volume
      : typeof p.sys_volume === "number"
        ? p.sys_volume
        : null;

  if (typeof vol === "number") {
    const clampedVol = Math.max(0, Math.min(1, vol));
    const pct = Math.round(clampedVol * 100);
    const muted = Boolean(p.muted);
    const source = p.system_volume_source || "system";

    const changed =
      hasInitializedSysVol &&
      (Math.abs(clampedVol - lastSysVol) >= 0.005 || muted !== lastSysMuted);

    lastSysVol = clampedVol;
    lastSysMuted = muted;
    hasInitializedSysVol = true;

    el.sysVolume.disabled = false;

    if (changed || isDraggingSysVol) {
      notifySystemVolumeChanged(
        pct,
        muted,
        source,
        isDraggingSysVol ? 2500 : 2200,
      );
    } else if (!isDraggingSysVol) {
      syncSystemVolumeUI(pct, muted, source);
    } else if (el.sysVolSource) {
      el.sysVolSource.textContent = source;
    }
  } else if (!ws || ws.readyState !== WebSocket.OPEN) {
    resetSystemVolume();
  }
}

function resetToDefaultPlayer() {
  currentPlayer = "";
  durationMs = 0;
  isDraggingSeek = false;
  isDraggingVol = false;
  clearTimeout(volTimer);

  el.player.textContent = "default";
  el.title.textContent = "Untitled";
  el.artist.textContent = "—";
  el.art.removeAttribute("src");
  el.art.style.display = "none";
  el.artFallback.style.display = "block";

  el.pos.textContent = "0:00";
  el.dur.textContent = "—";
  el.seek.disabled = true;
  el.seek.max = 0;
  el.seek.value = 0;
  syncSeekFill();

  el.volSource.textContent = "";
  setVolumeVisible(false);
  resetSystemVolume();
  setStatus("");
}

function formatTime(ms) {
  if (!ms || ms < 0) return "0:00";
  const totalSec = Math.floor(ms / 1000);
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

function showError(msg) {
  if (!msg) {
    el.error.classList.add("hidden");
    el.error.textContent = "";
    return;
  }
  el.error.textContent = msg;
  el.error.classList.remove("hidden");
  resetToDefaultPlayer();
}

function sendControl(payload) {
  if (!ws || ws.readyState !== WebSocket.OPEN) {
    showError("WebSocket disconnected");
    return;
  }
  const data = { ...payload };
  if (currentPlayer && !data.player) {
    data.player = currentPlayer;
  }
  ws.send(JSON.stringify({ type: "control", data }));
}

function updateNowPlaying(np) {
  if (!np) return;
  currentPlayer = np.player || "";
  el.player.textContent = currentPlayer || "unknown";
  el.title.textContent = np.title || "Untitled";
  el.artist.textContent =
    [np.artist, np.album].filter(Boolean).join(" • ") || "—";

  setStatus(np.status);

  if (np.art_url) {
    const src = /^(https?:|data:)/.test(np.art_url)
  ? np.art_url
  : `${SERVER_HTTP}${np.art_url}`;
    el.art.src = src;
    el.art.style.display = "block";
    el.artFallback.style.display = "none";
  } else {
    el.art.style.display = "none";
    el.artFallback.style.display = "block";
  }

  updateProgress(np);
}

function setStatus(status) {
  const s = (status || "").toLowerCase();
  el.status.className = "status-dot";
  if (s === "playing") {
    el.status.classList.add("playing");
    el.playPause.textContent = "⏸";
  } else if (s === "paused") {
    el.status.classList.add("paused");
    el.playPause.textContent = "▶";
  } else {
    el.playPause.textContent = "⏯";
  }
}

function updateProgress(p) {
  if (!p) return;
  setStatus(p.status);

  durationMs = p.duration_ms || 0;
  el.pos.textContent = formatTime(p.position_ms || 0);

  if (durationMs > 0) {
    el.dur.textContent = formatTime(durationMs);
    el.seek.disabled = false;
    el.seek.max = Math.floor(durationMs / 1000);
    if (!isDraggingSeek) {
      el.seek.value = Math.floor((p.position_ms || 0) / 1000);
    }
  } else {
    el.dur.textContent = "—";
    el.seek.disabled = true;
    el.seek.value = 0;
  }
  syncSeekFill();

  if (typeof p.volume === "number" && !isDraggingVol) {
    const pct = Math.round(p.volume * 100);
    el.volume.value = pct;
    el.volPct.textContent = `${pct}%`;
    setVolumeVisible(true);
  } else if (
    typeof p.volume !== "number" &&
    (!ws || ws.readyState !== WebSocket.OPEN)
  ) {
    setVolumeVisible(false);
  }
  el.volSource.textContent = p.volume_source ? `(${p.volume_source})` : "";

  updateSystemVolume(p);
}

function connect() {
  setVolumeVisible(false);
  resetSystemVolume();
  ws = new WebSocket(WS_URL);

  ws.onopen = () => {
    showError("");
  };

  ws.onmessage = (event) => {
    let msg;
    try {
      msg = JSON.parse(event.data);
    } catch {
      return;
    }

    if (msg.type === "now_playing") {
      updateNowPlaying(msg.data);
    } else if (msg.type === "progress") {
      updateProgress(msg.data);
    } else if (msg.type === "system_volume") {
      updateSystemVolume(msg.data);
    } else if (msg.type === "control_result") {
      if (msg.data && msg.data.ok === false) {
        showError(msg.data.error || "Control command failed");
      } else {
        showError("");
      }
    }
  };

  ws.onerror = () => {
    showError(`Cannot reach ${wsProto}//${WS_HOST}/ws`);
  };

  ws.onclose = () => {
    resetToDefaultPlayer();
    el.player.textContent = "disconnected";
    setTimeout(connect, 2000);
  };
}

el.prev.addEventListener("click", () => sendControl({ action: "previous" }));
el.playPause.addEventListener("click", () =>
  sendControl({ action: "play_pause" }),
);
el.next.addEventListener("click", () => sendControl({ action: "next" }));

el.seek.addEventListener("input", () => {
  isDraggingSeek = true;
  el.pos.textContent = formatTime(Number(el.seek.value) * 1000);
  syncSeekFill();
});

el.seek.addEventListener("change", () => {
  sendControl({ action: "position", seconds: Number(el.seek.value) });
  isDraggingSeek = false;
  syncSeekFill();
});

el.volume.addEventListener("input", () => {
  isDraggingVol = true;
  const pct = Number(el.volume.value);
  el.volPct.textContent = `${pct}%`;

  clearTimeout(volTimer);
  volTimer = setTimeout(() => {
    sendControl({ action: "set_volume", volume: pct / 100 });
  }, 60);
});

el.volume.addEventListener("change", () => {
  clearTimeout(volTimer);
  sendControl({ action: "set_volume", volume: Number(el.volume.value) / 100 });
  isDraggingVol = false;
});

el.sysVolume?.addEventListener("input", () => {
  isDraggingSysVol = true;
  const pct = Number(el.sysVolume.value);
  notifySystemVolumeChanged(
    pct,
    false,
    el.sysVolSource?.textContent || "",
    2500,
  );

  clearTimeout(sysVolTimer);
  sysVolTimer = setTimeout(() => {
    sendControl({ action: "set_system_volume", volume: pct / 100 });
  }, 60);
});

el.sysVolume?.addEventListener("change", () => {
  clearTimeout(sysVolTimer);
  const pct = Number(el.sysVolume.value);
  notifySystemVolumeChanged(
    pct,
    false,
    el.sysVolSource?.textContent || "",
    2200,
  );
  sendControl({ action: "set_system_volume", volume: pct / 100 });
  isDraggingSysVol = false;
});

el.sysMute?.addEventListener("click", () => {
  const nextMuted = !isSysMuted;
  const pct = Number(el.sysVolume?.value || 0);
  notifySystemVolumeChanged(
    pct,
    nextMuted,
    el.sysVolSource?.textContent || "",
    2200,
  );
  sendControl({ action: "toggle_system_mute" });
});

connect();
