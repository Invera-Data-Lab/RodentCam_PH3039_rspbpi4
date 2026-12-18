(() => {
  // ---- Login session ------------------------------------------------------
  // If the session expires or is revoked, any API call returns 401: send the
  // user to the login page once, then come back here.
  const rawFetch = window.fetch.bind(window);
  let redirectingToLogin = false;
  window.fetch = async (input, init) => {
    const res = await rawFetch(input, init);
    const url = typeof input === "string" ? input : input.url;
    if (res.status === 401 && url.startsWith("/api/") && !redirectingToLogin) {
      redirectingToLogin = true;
      location.href = `/login?next=${encodeURIComponent(location.pathname + location.search)}`;
    }
    return res;
  };

  (async () => {
    try {
      const res = await rawFetch("/api/me");
      if (!res.ok) return;
      const me = await res.json();
      if (!me.user) return; // login not enabled on this Pi
      document.getElementById("userName").textContent = me.user;
      document.getElementById("userBox").classList.remove("hidden");
    } catch { /* offline: header just stays without the user box */ }
  })();

  document.getElementById("btnLogout").addEventListener("click", async () => {
    try {
      await rawFetch("/api/logout", { method: "POST" });
    } finally {
      location.replace("/login");
    }
  });

  // Top header & module tabs
  const statusDot = document.getElementById("statusDot");
  const hostLabel = document.getElementById("hostLabel");
  const metricEnv = document.getElementById("metricEnv");
  const metricTemp = document.getElementById("metricTemp");
  const metricDisk = document.getElementById("metricDisk");
  const metricViewers = document.getElementById("metricViewers");
  const navDotCam = document.getElementById("navDotCam");
  const navDotSensor = document.getElementById("navDotSensor");
  const navDotGsm = document.getElementById("navDotGsm");
  const navDotAudio = document.getElementById("navDotAudio");

  // Camera viewfinder & controls
  const video = document.getElementById("video");
  const videoOverlay = document.getElementById("videoOverlay");
  const overlayTitle = document.getElementById("overlayTitle");
  const overlaySub = document.getElementById("overlaySub");
  const btnReconnect = document.getElementById("btnReconnect");
  const vfRecDot = document.getElementById("vfRecDot");
  const vfRecText = document.getElementById("vfRecText");
  const vfSpec = document.getElementById("vfSpec");
  const vfHdrTag = document.getElementById("vfHdrTag");
  const vfGrid = document.getElementById("vfGrid");
  const vfReticle = document.getElementById("vfReticle");
  const evNeedle = document.getElementById("evNeedle");
  const shutterFlash = document.getElementById("shutterFlash");
  const readoutAf = document.getElementById("readoutAf");
  const readoutShutter = document.getElementById("readoutShutter");
  const readoutGain = document.getElementById("readoutGain");
  const readoutBitrate = document.getElementById("readoutBitrate");
  const readoutAwb = document.getElementById("readoutAwb");
  const btnPower = document.getElementById("btnPower");
  const powerLabel = document.getElementById("powerLabel");
  const btnHdrQuick = document.getElementById("btnHdrQuick");
  const btnGrid = document.getElementById("btnGrid");
  const btnReticle = document.getElementById("btnReticle");
  const btnFullscreen = document.getElementById("btnFullscreen");
  const modePhoto = document.getElementById("modePhoto");
  const modeVideo = document.getElementById("modeVideo");
  const btnShutter = document.getElementById("btnShutter");
  const btnThumb = document.getElementById("btnThumb");
  const thumbImg = document.getElementById("thumbImg");
  const thumbPlaceholder = document.getElementById("thumbPlaceholder");
  const btnReset = document.getElementById("btnReset");
  const btnRefreshRec = document.getElementById("btnRefreshRec");
  const settingsForm = document.getElementById("settingsForm");
  const formActions = document.getElementById("formActions");
  const recordingsList = document.getElementById("recordingsList");

  // SHT45 Temp Sensor elements
  const sensorDot = document.getElementById("sensorDot");
  const sensorChip = document.getElementById("sensorChip");
  const sensorState = document.getElementById("sensorState");
  const shtTemp = document.getElementById("shtTemp");
  const shtHum = document.getElementById("shtHum");
  const shtDew = document.getElementById("shtDew");
  const shtTempRange = document.getElementById("shtTempRange");
  const shtHumRange = document.getElementById("shtHumRange");
  const shtSamples = document.getElementById("shtSamples");
  const shtBus = document.getElementById("shtBus");
  const shtAddr = document.getElementById("shtAddr");
  const shtHealth = document.getElementById("shtHealth");
  const sparkTempLine = document.getElementById("sparkTempLine");
  const sparkTempArea = document.getElementById("sparkTempArea");
  const sparkHumLine = document.getElementById("sparkHumLine");
  const sparkRange = document.getElementById("sparkRange");

  // GSM & GPS elements
  const gsmDot = document.getElementById("gsmDot");
  const gsmDevChip = document.getElementById("gsmDevChip");
  const gsmErrorBanner = document.getElementById("gsmErrorBanner");
  const gsmCsq = document.getElementById("gsmCsq");
  const gsmDbm = document.getElementById("gsmDbm");
  const gsmOperator = document.getElementById("gsmOperator");
  const gsmReg = document.getElementById("gsmReg");
  const gsmSimNum = document.getElementById("gsmSimNum");
  const gsmSimStatus = document.getElementById("gsmSimStatus");
  const gsmSignalPct = document.getElementById("gsmSignalPct");
  const gsmSignalFill = document.getElementById("gsmSignalFill");
  const gsmModel = document.getElementById("gsmModel");
  const gsmImei = document.getElementById("gsmImei");
  const gsmUpdated = document.getElementById("gsmUpdated");
  const btnGsmRefresh = document.getElementById("btnGsmRefresh");

  const gpsDot = document.getElementById("gpsDot");
  const gpsFixChip = document.getElementById("gpsFixChip");
  const btnCopyCoords = document.getElementById("btnCopyCoords");
  const osmExternalLink = document.getElementById("osmExternalLink");
  const osmMapEl = document.getElementById("osmMap");
  const mapPlaceholder = document.getElementById("mapPlaceholder");
  const mapPhTitle = document.getElementById("mapPhTitle");
  const mapPhSub = document.getElementById("mapPhSub");
  const gpsLat = document.getElementById("gpsLat");
  const gpsLon = document.getElementById("gpsLon");
  const gpsAlt = document.getElementById("gpsAlt");
  const gpsSats = document.getElementById("gpsSats");
  const gpsHdop = document.getElementById("gpsHdop");
  const gpsUtc = document.getElementById("gpsUtc");

  // SMS Tester elements
  const smsFromNum = document.getElementById("smsFromNum");
  const smsForm = document.getElementById("smsForm");
  const smsTo = document.getElementById("smsTo");
  const smsMessage = document.getElementById("smsMessage");
  const smsWordCounter = document.getElementById("smsWordCounter");
  const btnSmsSample = document.getElementById("btnSmsSample");
  const btnSmsSend = document.getElementById("btnSmsSend");
  const smsHistory = document.getElementById("smsHistory");

  // AudioMoth elements
  const amDot = document.getElementById("amDot");
  const amModeChip = document.getElementById("amModeChip");
  const amErrorBanner = document.getElementById("amErrorBanner");
  const amFwVer = document.getElementById("amFwVer");
  const amFwDesc = document.getElementById("amFwDesc");
  const amBattery = document.getElementById("amBattery");
  const amUsbId = document.getElementById("amUsbId");
  const amTime = document.getElementById("amTime");
  const amDrift = document.getElementById("amDrift");
  const amUid = document.getElementById("amUid");
  const amHidDev = document.getElementById("amHidDev");
  const amAlsa = document.getElementById("amAlsa");
  const amProduct = document.getElementById("amProduct");
  const amUpdated = document.getElementById("amUpdated");
  const btnAmSyncTime = document.getElementById("btnAmSyncTime");
  const btnAmRefresh = document.getElementById("btnAmRefresh");
  const amMicChip = document.getElementById("amMicChip");
  const amMicHint = document.getElementById("amMicHint");
  const btnAmRecord = document.getElementById("btnAmRecord");
  const amWaveWrap = document.getElementById("amWaveWrap");
  const amWaveBars = document.getElementById("amWaveBars");
  const amWaveStats = document.getElementById("amWaveStats");
  const amWavDownload = document.getElementById("amWavDownload");
  const amAudioPlayer = document.getElementById("amAudioPlayer");

  const toastEl = document.getElementById("toast");

  let pc = null;
  let whepResourceUrl = null;
  let reconnectTimer = null;
  let cameraEnabled = true;
  let currentSettings = null;
  let formDirty = false;
  let toastTimer = null;
  let captureMode = "photo";
  let recStartedAt = null;
  let recTimerHandle = null;
  let lastSnapUrl = null;
  // Leaflet map: created once on the first GPS fix, then only the marker moves
  // (no iframe reloads, no re-render of the whole map on every 6 s poll).
  let gpsMap = null;
  let gpsMarker = null;
  let lastMarkerLatLng = null;
  let hadGpsFix = false;
  let lastSmsKey = "";
  let lastCoordsText = "";

  function toast(msg, isError = false) {
    toastEl.textContent = msg;
    toastEl.classList.toggle("error", isError);
    toastEl.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.add("hidden"), 3000);
  }

  function formatBytes(b) {
    if (!b || b <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    const i = Math.min(units.length - 1, Math.floor(Math.log(b) / Math.log(1024)));
    return `${(b / Math.pow(1024, i)).toFixed(i >= 2 ? 1 : 0)} ${units[i]}`;
  }

  function formatLens(dpt) {
    const v = Number(dpt);
    if (v <= 0.05) return "0.0 dpt (∞)";
    const cm = Math.round(100 / v);
    return `${v.toFixed(1)} dpt (~${cm} cm)`;
  }

  function formatDuration(sec) {
    const h = String(Math.floor(sec / 3600)).padStart(2, "0");
    const m = String(Math.floor((sec % 3600) / 60)).padStart(2, "0");
    const s = String(Math.floor(sec % 60)).padStart(2, "0");
    return `${h}:${m}:${s}`;
  }

  function countWords(text) {
    const t = text.trim();
    return t ? t.split(/\s+/).length : 0;
  }

  // =========================================================================
  // TOP-LEVEL MODULE NAVIGATION (Camera | Temp Sensor | GSM & GPS)
  // =========================================================================
  function switchView(name) {
    document.querySelectorAll(".nav-pill").forEach((b) => {
      b.classList.toggle("active", b.dataset.view === name);
    });
    document.querySelectorAll(".view").forEach((v) => {
      v.classList.toggle("active", v.id === `view-${name}`);
    });
    if (name === "sensor") pollSensor();
    if (name === "gsm") {
      // The map was laid out while this tab was hidden; re-measure it.
      if (gpsMap) setTimeout(() => gpsMap.invalidateSize(), 0);
      pollGSM();
    }
    if (name === "audiomoth") pollAudioMoth();
  }

  document.querySelectorAll(".nav-pill").forEach((btn) => {
    btn.addEventListener("click", () => switchView(btn.dataset.view));
  });

  // =========================================================================
  // VIEW 1: CAMERA MODULE 3 + WEBRTC
  // =========================================================================
  // While Rodent-client's recorder owns the camera the console cannot open it, so show the
  // recorder's newest frame (written about once a second) instead of the WebRTC stream.
  const pipePreview = document.getElementById("pipePreview");
  const pipePreviewNote = document.getElementById("pipePreviewNote");
  let pipePreviewTimer = null;
  function refreshPipePreview() { pipePreview.src = `/api/pipeline/preview.jpg?t=${Date.now()}`; }
  async function startPipePreview() {
    if (pipePreviewTimer) return;
    if (pc) await stopStream();
    video.classList.add("hidden");
    pipePreview.classList.remove("hidden");
    pipePreviewNote.classList.remove("hidden");
    setOverlay(false);
    refreshPipePreview();
    pipePreviewTimer = setInterval(refreshPipePreview, 1000);
  }
  function stopPipePreview() {
    if (!pipePreviewTimer) return;
    clearInterval(pipePreviewTimer);
    pipePreviewTimer = null;
    pipePreview.classList.add("hidden");
    pipePreviewNote.classList.add("hidden");
    video.classList.remove("hidden");
  }

  function setOverlay(visible, title = "", sub = "", showReconnect = false) {
    videoOverlay.classList.toggle("hidden", !visible);
    if (title) overlayTitle.textContent = title;
    if (sub) overlaySub.textContent = sub;
    btnReconnect.classList.toggle("hidden", !showReconnect);
  }

  function updateSliderLabels() {
    const lens = Number(document.getElementById("lensPosition").value);
    const bright = Number(document.getElementById("brightness").value);
    document.getElementById("lensPositionVal").textContent = formatLens(lens);
    document.getElementById("brightnessVal").textContent = `${bright >= 0 ? "+" : ""}${bright.toFixed(2)}`;
    document.getElementById("contrastVal").textContent = Number(document.getElementById("contrast").value).toFixed(2);
    document.getElementById("saturationVal").textContent = Number(document.getElementById("saturation").value).toFixed(2);
    document.getElementById("sharpnessVal").textContent = Number(document.getElementById("sharpness").value).toFixed(1);
    document.getElementById("fpsVal").textContent = `${document.getElementById("fps").value} fps`;
    document.getElementById("bitrateVal").textContent = `${Number(document.getElementById("bitrateMbps").value).toFixed(1)} Mbps`;

    const manual = document.getElementById("afMode").value === "manual";
    document.getElementById("lensField").style.opacity = manual ? "1" : "0.45";
    const pct = 50 + bright * 40;
    evNeedle.style.left = `${Math.max(8, Math.min(92, pct))}%`;
  }

  function updateReadouts(s) {
    if (!s) return;
    const afMap = { continuous: "AF-C", auto: "AF-S", manual: `MF ${Number(s.lensPosition).toFixed(1)}` };
    readoutAf.textContent = afMap[s.afMode] || "AF-C";
    readoutShutter.textContent = s.shutter > 0 ? `${s.shutter} µs` : "SHUTTER AUTO";
    readoutGain.textContent = s.gain > 0 ? `GAIN ${Number(s.gain).toFixed(1)}×` : "GAIN AUTO";
    readoutBitrate.textContent = `${(s.bitrate / 1_000_000).toFixed(1)} Mbps`;
    readoutAwb.textContent = s.awb === "auto" ? "AWB" : s.awb.toUpperCase();
    vfSpec.textContent = `${s.height}p / ${s.fps}`;
    vfHdrTag.classList.toggle("hidden", !s.hdr);
    btnHdrQuick.classList.toggle("active", !!s.hdr);
  }

  function populateForm(s) {
    if (!s) return;
    document.getElementById("afMode").value = s.afMode;
    document.getElementById("afRange").value = s.afRange;
    document.getElementById("afSpeed").value = s.afSpeed;
    document.getElementById("lensPosition").value = s.lensPosition;
    document.getElementById("hdr").checked = !!s.hdr;
    document.getElementById("hFlip").checked = !!s.hFlip;
    document.getElementById("vFlip").checked = !!s.vFlip;
    document.getElementById("exposure").value = s.exposure;
    document.getElementById("awb").value = s.awb;
    document.getElementById("shutter").value = s.shutter;
    document.getElementById("gain").value = s.gain;
    document.getElementById("brightness").value = s.brightness;
    document.getElementById("contrast").value = s.contrast;
    document.getElementById("saturation").value = s.saturation;
    document.getElementById("sharpness").value = s.sharpness;
    const resKey = `${s.width}x${s.height}`;
    const resEl = document.getElementById("resolution");
    if ([...resEl.options].some((o) => o.value === resKey)) resEl.value = resKey;
    document.getElementById("fps").value = s.fps;
    document.getElementById("bitrateMbps").value = (s.bitrate / 1_000_000).toFixed(1);
    updateSliderLabels();
    updateReadouts(s);
  }

  function readFormSettings() {
    const [w, h] = document.getElementById("resolution").value.split("x").map(Number);
    return {
      width: w,
      height: h,
      fps: Number(document.getElementById("fps").value),
      bitrate: Math.round(Number(document.getElementById("bitrateMbps").value) * 1_000_000),
      afMode: document.getElementById("afMode").value,
      afRange: document.getElementById("afRange").value,
      afSpeed: document.getElementById("afSpeed").value,
      lensPosition: Number(document.getElementById("lensPosition").value),
      hdr: document.getElementById("hdr").checked,
      hFlip: document.getElementById("hFlip").checked,
      vFlip: document.getElementById("vFlip").checked,
      exposure: document.getElementById("exposure").value,
      shutter: Number(document.getElementById("shutter").value) || 0,
      gain: Number(document.getElementById("gain").value) || 0,
      awb: document.getElementById("awb").value,
      brightness: Number(document.getElementById("brightness").value),
      contrast: Number(document.getElementById("contrast").value),
      saturation: Number(document.getElementById("saturation").value),
      sharpness: Number(document.getElementById("sharpness").value),
      record: currentSettings ? !!currentSettings.record : false,
    };
  }

  function setCaptureMode(mode) {
    captureMode = mode;
    modePhoto.classList.toggle("active", mode === "photo");
    modeVideo.classList.toggle("active", mode === "video");
    const isRec = currentSettings ? !!currentSettings.record : false;
    btnShutter.classList.toggle("video-mode", mode === "video");
    btnShutter.classList.toggle("recording", mode === "video" && isRec);
  }

  function updatePowerUI(enabled, recording) {
    cameraEnabled = enabled;
    btnPower.classList.toggle("active", enabled);
    btnPower.classList.toggle("power-off", !enabled);
    powerLabel.textContent = enabled ? "ON" : "OFF";
    btnShutter.disabled = !enabled;

    if (recording) {
      if (captureMode !== "video") setCaptureMode("video");
      if (!recStartedAt) {
        recStartedAt = Date.now();
        clearInterval(recTimerHandle);
        recTimerHandle = setInterval(() => {
          vfRecText.textContent = formatDuration((Date.now() - recStartedAt) / 1000);
        }, 500);
      }
      vfRecDot.className = "rec-dot recording";
      vfRecText.textContent = formatDuration((Date.now() - recStartedAt) / 1000);
    } else {
      recStartedAt = null;
      clearInterval(recTimerHandle);
      vfRecDot.className = enabled ? "rec-dot" : "rec-dot off";
      vfRecText.textContent = enabled ? "LIVE" : "OFF";
    }
    btnShutter.classList.toggle("recording", captureMode === "video" && recording);
  }

  async function stopStream() {
    clearTimeout(reconnectTimer);
    if (whepResourceUrl) {
      fetch(whepResourceUrl, { method: "DELETE" }).catch(() => {});
      whepResourceUrl = null;
    }
    if (pc) {
      pc.onconnectionstatechange = null;
      pc.ontrack = null;
      pc.close();
      pc = null;
    }
    video.srcObject = null;
  }

  function scheduleReconnect(delayMs = 2000) {
    clearTimeout(reconnectTimer);
    if (!cameraEnabled) return;
    reconnectTimer = setTimeout(() => {
      if (cameraEnabled) startWebRTC();
    }, delayMs);
  }

  async function startWebRTC() {
    await stopStream();
    if (!cameraEnabled) {
      setOverlay(true, "Camera is Off", "Tap the power button on the left rail to turn on.");
      return;
    }
    setOverlay(true, "Connecting stream...", "WebRTC hardware H.264 feed");
    try {
      pc = new RTCPeerConnection({ iceServers: [] });
      pc.addTransceiver("video", { direction: "recvonly" });
      pc.ontrack = (ev) => {
        if (ev.streams && ev.streams[0]) {
          video.srcObject = ev.streams[0];
          video.play().catch(() => {});
          setOverlay(false);
        }
      };
      pc.onconnectionstatechange = () => {
        if (!pc) return;
        const st = pc.connectionState;
        if (st === "connected") {
          setOverlay(false);
        } else if (st === "disconnected" || st === "failed" || st === "closed") {
          if (cameraEnabled) {
            setOverlay(true, "Reconnecting...", "Stream paused briefly", true);
            scheduleReconnect(2000);
          }
        }
      };
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      await new Promise((resolve) => {
        if (pc.iceGatheringState === "complete") return resolve();
        const timer = setTimeout(resolve, 1200);
        pc.onicegatheringstatechange = () => {
          if (pc && pc.iceGatheringState === "complete") {
            clearTimeout(timer);
            resolve();
          }
        };
      });
      const res = await fetch("/api/whep", {
        method: "POST",
        headers: { "Content-Type": "application/sdp" },
        body: pc.localDescription.sdp,
      });
      if (!res.ok) throw new Error(`Waiting for stream (HTTP ${res.status})`);
      const loc = res.headers.get("Location");
      if (loc) whepResourceUrl = loc;
      const answerSdp = await res.text();
      await pc.setRemoteDescription({ type: "answer", sdp: answerSdp });
    } catch (err) {
      setOverlay(true, "Waiting for camera...", err.message, true);
      scheduleReconnect(2500);
    }
  }

  async function pushSettings(payload, msg) {
    const res = await fetch("/api/settings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    formDirty = false;
    currentSettings = data.settings;
    populateForm(data.settings);
    updatePowerUI(data.cameraEnabled, data.settings.record);
    if (msg) toast(msg);
    return data;
  }

  async function loadRecordings() {
    try {
      const res = await fetch("/api/recordings");
      const items = await res.json();
      if (!items.length) {
        recordingsList.innerHTML = `<p class="empty-note">No photos or videos yet. Press the shutter in PHOTO or VIDEO mode; files are saved on the Pi in /var/lib/rodentcam/recordings.</p>`;
        return;
      }
      recordingsList.innerHTML = "";
      for (const item of items) {
        const row = document.createElement("div");
        row.className = "rec-item";
        row.innerHTML = `
          <div class="rec-meta">
            <div class="rec-name" title="${item.name}">${item.name}</div>
            <div class="rec-info">${formatBytes(item.sizeBytes)} • ${new Date(item.modTime).toLocaleString()}</div>
          </div>
          <div class="rec-btns">
            <a class="rec-action" href="/api/recordings/${encodeURIComponent(item.name)}" download>Save</a>
            <button type="button" class="rec-action del" data-del="${item.name}">Del</button>
          </div>`;
        row.querySelector("[data-del]").addEventListener("click", async () => {
          if (!confirm(`Delete "${item.name}"?`)) return;
          const del = await fetch(`/api/recordings/${encodeURIComponent(item.name)}`, { method: "DELETE" });
          if (del.ok) {
            toast(`Deleted ${item.name}`);
            loadRecordings();
          } else {
            toast("Delete failed", true);
          }
        });
        recordingsList.appendChild(row);
      }
    } catch {
      recordingsList.innerHTML = `<p class="empty-note">Could not load recordings.</p>`;
    }
  }

  // Take a snapshot of the live frame and save it on the Pi
  // (/var/lib/rodentcam/recordings, next to the videos). It then appears in
  // the Clips list, where "Save" downloads it to this device.
  async function takeSnapshot() {
    if (!video.videoWidth || !video.videoHeight) {
      toast("No live frame yet", true);
      return;
    }
    shutterFlash.classList.add("flash");
    requestAnimationFrame(() => setTimeout(() => shutterFlash.classList.remove("flash"), 60));
    const canvas = document.createElement("canvas");
    canvas.width = video.videoWidth;
    canvas.height = video.videoHeight;
    canvas.getContext("2d").drawImage(video, 0, 0);
    const dataUrl = canvas.toDataURL("image/jpeg", 0.93);
    lastSnapUrl = dataUrl;
    thumbImg.src = dataUrl;
    thumbImg.classList.remove("hidden");
    thumbPlaceholder.classList.add("hidden");

    try {
      const blob = await (await fetch(dataUrl)).blob();
      const res = await fetch("/api/photos", {
        method: "POST",
        headers: { "Content-Type": "image/jpeg" },
        body: blob,
      });
      if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || `HTTP ${res.status}`);
      const item = await res.json();
      toast(`Photo saved on Pi: ${item.name}`);
      loadRecordings();
    } catch (err) {
      toast(`Could not save photo on Pi: ${err.message}`, true);
    }
  }

  async function toggleRecord() {
    if (!currentSettings) return;
    const nextRec = !currentSettings.record;
    try {
      await pushSettings({ ...readFormSettings(), record: nextRec }, nextRec ? "Recording started" : "Recording saved");
      if (!nextRec) loadRecordings();
    } catch (err) {
      toast(`Record failed: ${err.message}`, true);
    }
  }

  function selectCamTab(tabName) {
    document.querySelectorAll(".panel-tab").forEach((b) => b.classList.toggle("active", b.dataset.tab === tabName));
    document.querySelectorAll(".tab-panel").forEach((p) => p.classList.toggle("active", p.id === `tab-${tabName}`));
    formActions.classList.toggle("hidden", tabName === "recordings");
    if (tabName === "recordings") loadRecordings();
  }
  document.querySelectorAll(".panel-tab").forEach((btn) => btn.addEventListener("click", () => selectCamTab(btn.dataset.tab)));

  btnPower.addEventListener("click", async () => {
    const next = !cameraEnabled;
    btnPower.disabled = true;
    try {
      const res = await fetch("/api/camera/power", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: next }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      currentSettings = data.settings;
      updatePowerUI(data.cameraEnabled, data.settings.record);
      toast(next ? "Camera turned on" : "Camera turned off");
      if (next) setTimeout(() => startWebRTC(), 700);
      else {
        await stopStream();
        setOverlay(true, "Camera is Off", "Tap the power button on the left rail to turn on.");
      }
    } catch (err) {
      toast(`Power toggle failed: ${err.message}`, true);
    } finally {
      btnPower.disabled = false;
    }
  });

  btnHdrQuick.addEventListener("click", async () => {
    const hdrBox = document.getElementById("hdr");
    hdrBox.checked = !hdrBox.checked;
    try {
      await pushSettings(readFormSettings(), hdrBox.checked ? "HDR enabled" : "HDR disabled");
      if (cameraEnabled) setTimeout(() => startWebRTC(), 600);
    } catch (err) {
      hdrBox.checked = !hdrBox.checked;
      toast(`HDR toggle failed: ${err.message}`, true);
    }
  });

  btnGrid.addEventListener("click", () => {
    const hidden = vfGrid.classList.toggle("hidden");
    btnGrid.classList.toggle("active", !hidden);
  });
  btnReticle.addEventListener("click", () => {
    const hidden = vfReticle.classList.toggle("hidden");
    btnReticle.classList.toggle("active", !hidden);
  });
  btnFullscreen.addEventListener("click", () => {
    const wrap = document.getElementById("videoWrap");
    if (!document.fullscreenElement) wrap.requestFullscreen?.();
    else document.exitFullscreen?.();
  });
  modePhoto.addEventListener("click", () => setCaptureMode("photo"));
  modeVideo.addEventListener("click", () => setCaptureMode("video"));
  btnShutter.addEventListener("click", () => (captureMode === "photo" ? takeSnapshot() : toggleRecord()));
  btnThumb.addEventListener("click", () => {
    if (lastSnapUrl && captureMode === "photo") {
      const w = window.open();
      if (w) w.document.write(`<title>Snapshot</title><body style="margin:0;background:#0f172a;display:flex;align-items:center;justify-content:center;min-height:100vh"><img src="${lastSnapUrl}" style="max-width:100%;max-height:100vh"></body>`);
    } else {
      selectCamTab("recordings");
    }
  });

  settingsForm.addEventListener("input", () => {
    formDirty = true;
    updateSliderLabels();
  });
  settingsForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    try {
      await pushSettings(readFormSettings(), "Settings applied");
      if (cameraEnabled) setTimeout(() => startWebRTC(), 600);
    } catch (err) {
      toast(`Apply failed: ${err.message}`, true);
    }
  });
  btnReset.addEventListener("click", async () => {
    try {
      const res = await fetch("/api/settings/reset", { method: "POST" });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      formDirty = false;
      currentSettings = data.settings;
      populateForm(data.settings);
      updatePowerUI(data.cameraEnabled, data.settings.record);
      toast("Defaults restored");
      if (cameraEnabled) setTimeout(() => startWebRTC(), 600);
    } catch (err) {
      toast(`Reset failed: ${err.message}`, true);
    }
  });
  btnReconnect.addEventListener("click", () => startWebRTC());
  btnRefreshRec.addEventListener("click", () => loadRecordings());

  // =========================================================================
  // VIEW 2: ADAFRUIT SHT45 TEMP & HUMIDITY
  // =========================================================================
  function buildSparkPath(values, width, height, padY, minVal, maxVal) {
    if (!values.length) return { line: "", area: "" };
    const span = Math.max(0.5, maxVal - minVal);
    const stepX = values.length > 1 ? width / (values.length - 1) : 0;
    const pts = values.map((v, i) => {
      const x = values.length > 1 ? i * stepX : width / 2;
      const norm = (v - minVal) / span;
      const y = height - padY - norm * (height - padY * 2);
      return [x, Math.max(padY, Math.min(height - padY, y))];
    });
    const line = pts.map((p, i) => `${i === 0 ? "M" : "L"}${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(" ");
    const area = pts.length > 1 ? `${line} L${pts[pts.length - 1][0].toFixed(1)},${height} L${pts[0][0].toFixed(1)},${height} Z` : "";
    return { line, area };
  }

  async function pollSensor() {
    try {
      const res = await fetch("/api/sensor");
      if (!res.ok) return;
      const s = await res.json();

      sensorChip.textContent = `I2C • ${s.address || "0x44"}`;
      shtBus.textContent = s.bus || "/dev/i2c-1";
      shtAddr.textContent = s.address || "0x44";

      if (s.connected && typeof s.temperatureC === "number" && typeof s.humidityPct === "number") {
        sensorDot.className = "sensor-dot ok";
        navDotSensor.className = "nav-dot ok";
        shtHealth.textContent = "OK (CRC verified)";
        shtTemp.innerHTML = `${s.temperatureC.toFixed(2)}<small>°C</small>`;
        shtHum.innerHTML = `${s.humidityPct.toFixed(1)}<small>%</small>`;
        shtDew.innerHTML = `${(s.dewPointC ?? 0).toFixed(1)}<small>°C</small>`;
        metricEnv.textContent = `${s.temperatureC.toFixed(1)}°C • ${s.humidityPct.toFixed(0)}%`;
        metricEnv.classList.remove("hidden");
        const tStr = s.updatedAt ? new Date(s.updatedAt).toLocaleTimeString() : "live";
        sensorState.textContent = `Live • ${tStr}`;

        const hist = Array.isArray(s.history) ? s.history : [];
        shtSamples.textContent = `${hist.length} sample${hist.length === 1 ? "" : "s"}`;
        if (hist.length >= 1) {
          const temps = hist.map((r) => r.temperatureC);
          const hums = hist.map((r) => r.humidityPct);
          shtTempRange.textContent = `Min ${Math.min(...temps).toFixed(1)}° • Max ${Math.max(...temps).toFixed(1)}°`;
          shtHumRange.textContent = `Min ${Math.min(...hums).toFixed(1)}% • Max ${Math.max(...hums).toFixed(1)}%`;

          if (hist.length >= 2) {
            const tp = buildSparkPath(temps, 640, 170, 14, Math.min(...temps) - 0.5, Math.max(...temps) + 0.5);
            const hp = buildSparkPath(hums, 640, 170, 14, Math.max(0, Math.min(...hums) - 2), Math.min(100, Math.max(...hums) + 2));
            sparkTempLine.setAttribute("d", tp.line);
            sparkTempArea.setAttribute("d", tp.area);
            sparkHumLine.setAttribute("d", hp.line);
            sparkRange.textContent = `Live • ${hist.length} points (2 s interval)`;
          }
        }
      } else {
        sensorDot.className = "sensor-dot warn";
        navDotSensor.className = "nav-dot warn";
        shtHealth.textContent = s.error || "Disconnected";
        shtTemp.innerHTML = `--.--<small>°C</small>`;
        shtHum.innerHTML = `--.-<small>%</small>`;
        shtDew.innerHTML = `--.-<small>°C</small>`;
        metricEnv.classList.add("hidden");
        sensorState.textContent = s.error ? `Not detected (${s.error})` : "Waiting for SHT45...";
      }
    } catch {
      sensorDot.className = "sensor-dot err";
    }
  }

  // =========================================================================
  // VIEW 3: WAVESHARE SIM868 GSM + GPS (OPENSTREETMAP) + SMS TESTER
  // =========================================================================
  // Show (lat, lon) on the map without reloading it. The map is built on the
  // first call; later calls move the marker only when the position actually
  // changed, and pan only when the marker would leave the visible area, so a
  // user's own zoom/pan is kept.
  const MARKER_MOVE_MIN_M = 1; // ignore sub-metre GPS jitter
  function updateGpsMap(lat, lon) {
    if (typeof L === "undefined") return; // Leaflet failed to load
    const ll = L.latLng(lat, lon);

    if (!gpsMap) {
      gpsMap = L.map(osmMapEl, { zoomControl: true, attributionControl: true }).setView(ll, 17);
      L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
        maxZoom: 19,
        // OSM blocks tile requests that carry no Referer (HTTP 403 "access blocked").
        referrerPolicy: "strict-origin-when-cross-origin",
        attribution: '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> contributors',
      }).addTo(gpsMap);
      gpsMarker = L.marker(ll, { title: "Pi GPS position" }).addTo(gpsMap);
      lastMarkerLatLng = ll;
      // The container may have been hidden until now; let Leaflet measure it.
      setTimeout(() => gpsMap.invalidateSize(), 0);
      return;
    }

    if (lastMarkerLatLng && gpsMap.distance(lastMarkerLatLng, ll) < MARKER_MOVE_MIN_M) return;
    gpsMarker.setLatLng(ll);
    lastMarkerLatLng = ll;
    if (!gpsMap.getBounds().pad(-0.2).contains(ll)) gpsMap.panTo(ll);
  }

  function renderGSM(g) {
    if (!g) return;
    gsmDevChip.textContent = g.device || "/dev/ttyUSB0";
    if (g.simNumber) {
      gsmSimNum.textContent = g.simNumber;
      smsFromNum.textContent = g.simNumber;
    }

    if (g.error) {
      gsmErrorBanner.textContent = g.error;
      gsmErrorBanner.classList.remove("hidden");
    } else {
      gsmErrorBanner.classList.add("hidden");
    }

    if (g.connected) {
      gsmDot.className = g.registered && g.signalOk ? "sensor-dot ok" : "sensor-dot warn";
      navDotGsm.className = g.registered ? "nav-dot ok" : "nav-dot warn";
    } else {
      gsmDot.className = "sensor-dot err";
      navDotGsm.className = "nav-dot warn";
    }

    // Signal
    if (g.signalRssi >= 0 && g.signalRssi <= 31) {
      gsmCsq.innerHTML = `${g.signalRssi}<small>/31</small>`;
      const dbmStr = typeof g.signalDbm === "number" ? `${g.signalDbm} dBm` : "";
      gsmDbm.textContent = `${dbmStr} • ${g.signalOk ? "Good (≥10)" : "Weak (<10)"}`;
      const pct = Math.max(0, Math.min(100, g.signalPercent || 0));
      gsmSignalPct.textContent = `${pct}% (${g.signalRssi}/31)`;
      gsmSignalFill.style.width = `${Math.max(4, pct)}%`;
      gsmSignalFill.className = `signal-fill ${g.signalOk ? "ok" : "low"}`;
    } else {
      gsmCsq.innerHTML = `--<small>/31</small>`;
      gsmDbm.textContent = "No signal";
      gsmSignalPct.textContent = "0%";
      gsmSignalFill.style.width = "0%";
      gsmSignalFill.className = "signal-fill";
    }

    gsmOperator.textContent = g.operator || (g.connected ? "Searching..." : "Offline");
    gsmReg.textContent = g.registration || (g.connected ? "Checking..." : "No modem link");
    gsmSimStatus.textContent = g.simStatus ? `SIM: ${g.simStatus}` : "SIM: —";
    gsmModel.textContent = g.model || "—";
    gsmImei.textContent = g.imei || "—";
    gsmUpdated.textContent = g.updatedAt ? new Date(g.updatedAt).toLocaleTimeString() : "—";

    // GPS + OpenStreetMap
    const gps = g.gps || {};
    gpsSats.textContent = `${gps.satsUsed || 0} used / ${gps.satsInView || 0} in view`;
    gpsUtc.textContent = gps.utcTime || "—";
    gpsHdop.textContent = typeof gps.hdop === "number" ? gps.hdop.toFixed(2) : "—";
    gpsAlt.textContent = typeof gps.altitudeM === "number" ? `${gps.altitudeM.toFixed(1)} m` : "—";

    if (gps.hasFix && typeof gps.latitude === "number" && typeof gps.longitude === "number") {
      const lat = gps.latitude;
      const lon = gps.longitude;
      gpsDot.className = "sensor-dot ok";
      gpsFixChip.textContent = "3D FIX";
      gpsFixChip.className = "chip ok";
      gpsLat.textContent = lat.toFixed(6);
      gpsLon.textContent = lon.toFixed(6);
      lastCoordsText = `${lat.toFixed(6)}, ${lon.toFixed(6)}`;
      hadGpsFix = true;

      osmMapEl.classList.remove("hidden");
      mapPlaceholder.classList.add("hidden");
      updateGpsMap(lat, lon);
      osmExternalLink.href = `https://www.openstreetmap.org/?mlat=${lat.toFixed(6)}&mlon=${lon.toFixed(6)}#map=17/${lat.toFixed(6)}/${lon.toFixed(6)}`;
      osmExternalLink.classList.remove("hidden");
      btnCopyCoords.classList.remove("hidden");
    } else if (hadGpsFix && gpsMap) {
      // Fix dropped (e.g. a cloud or a hand over the antenna): keep the map and
      // the last known position on screen instead of blanking it.
      gpsDot.className = gps.powered ? "sensor-dot warn" : "sensor-dot";
      gpsFixChip.textContent = gps.powered ? "NO FIX · LAST KNOWN" : "OFFLINE · LAST KNOWN";
      gpsFixChip.className = "chip warn";
    } else {
      gpsDot.className = gps.powered ? "sensor-dot warn" : "sensor-dot";
      gpsFixChip.textContent = gps.powered ? "ACQUIRING" : "OFFLINE";
      gpsFixChip.className = `chip ${gps.powered ? "warn" : ""}`;
      gpsLat.textContent = "—";
      gpsLon.textContent = "—";
      osmMapEl.classList.add("hidden");
      mapPlaceholder.classList.remove("hidden");
      osmExternalLink.classList.add("hidden");
      btnCopyCoords.classList.add("hidden");
      mapPhTitle.textContent = gps.powered
        ? `Acquiring GPS fix (${gps.satsInView || 0} satellites in view)...`
        : "Waiting for SIM868 GNSS module...";
      mapPhSub.textContent = "Place the GPS antenna near a window or outdoors for a clear view of the sky (1–3 min cold start).";
    }

    // Recent SMS history: only rebuild the list when it actually changed,
    // so it does not flicker on every poll.
    const list = Array.isArray(g.recentSms) ? g.recentSms : [];
    const smsKey = JSON.stringify(list);
    if (smsKey === lastSmsKey) return;
    lastSmsKey = smsKey;
    if (!list.length) {
      smsHistory.innerHTML = `<p class="empty-note">No test SMS sent during this session.</p>`;
    } else {
      smsHistory.innerHTML = "";
      for (const item of list) {
        const div = document.createElement("div");
        div.className = `sms-item ${item.success ? "" : "fail"}`;
        const ts = item.timestamp ? new Date(item.timestamp).toLocaleTimeString() : "";
        const statusTxt = item.success
          ? `Sent (${item.words}w${item.reference ? `, ref ${item.reference}` : ""})`
          : `Failed: ${item.error || "error"}`;
        // Build with textContent: number and message are user input.
        const top = document.createElement("div");
        top.className = "sms-item-top";
        const toSpan = document.createElement("span");
        toSpan.textContent = `To: ${item.to ?? ""}`;
        const tsSpan = document.createElement("span");
        tsSpan.textContent = ts;
        top.append(toSpan, tsSpan);
        const msg = document.createElement("div");
        msg.className = "sms-item-msg";
        msg.textContent = item.message ?? "";
        const meta = document.createElement("div");
        meta.className = "sms-item-meta";
        meta.textContent = statusTxt;
        div.append(top, msg, meta);
        smsHistory.appendChild(div);
      }
    }
  }

  async function pollGSM() {
    try {
      const res = await fetch("/api/gsm");
      if (!res.ok) return;
      renderGSM(await res.json());
    } catch {
      gsmDot.className = "sensor-dot err";
    }
  }

  btnGsmRefresh.addEventListener("click", async () => {
    btnGsmRefresh.disabled = true;
    btnGsmRefresh.textContent = "Polling...";
    try {
      const res = await fetch("/api/gsm/refresh", { method: "POST" });
      if (res.ok) {
        renderGSM(await res.json());
        toast("SIM868 status refreshed");
      }
    } catch {
      toast("Modem refresh failed", true);
    } finally {
      btnGsmRefresh.disabled = false;
      btnGsmRefresh.textContent = "Refresh";
    }
  });

  btnCopyCoords.addEventListener("click", () => {
    if (!lastCoordsText) return;
    navigator.clipboard?.writeText(lastCoordsText);
    toast(`Copied ${lastCoordsText}`);
  });

  function updateSmsCounter() {
    const words = countWords(smsMessage.value);
    smsWordCounter.textContent = `${words} / 20 words`;
    const over = words > 20;
    smsWordCounter.classList.toggle("over", over);
    btnSmsSend.disabled = over || words === 0;
  }

  smsMessage.addEventListener("input", updateSmsCounter);
  btnSmsSample.addEventListener("click", () => {
    smsMessage.value = "RodentCam Pi 4 SIM868 diagnostic test message OK.";
    updateSmsCounter();
  });

  smsForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const words = countWords(smsMessage.value);
    if (words === 0 || words > 20) {
      toast("Message must be between 1 and 20 words", true);
      return;
    }
    btnSmsSend.disabled = true;
    btnSmsSend.textContent = "Sending...";
    try {
      const res = await fetch("/api/gsm/sms", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ to: smsTo.value.trim(), message: smsMessage.value.trim() }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      toast("Test SMS sent!");
      smsMessage.value = "";
      updateSmsCounter();
      pollGSM();
    } catch (err) {
      toast(`SMS failed: ${err.message}`, true);
      pollGSM();
    } finally {
      btnSmsSend.textContent = "Send Test SMS";
      updateSmsCounter();
    }
  });

  // =========================================================================
  // VIEW 4: AUDIOMOTH 1.2.0 ACOUSTIC / ULTRASONIC LOGGER
  // =========================================================================
  function renderAudioMoth(a) {
    if (!a) return;
    amModeChip.textContent = (a.mode || "OFFLINE").toUpperCase();
    amModeChip.className = `chip ${a.connected ? "ok" : "warn"}`;

    if (a.error) {
      amErrorBanner.textContent = a.error;
      amErrorBanner.classList.remove("hidden");
    } else {
      amErrorBanner.classList.add("hidden");
    }

    if (a.connected && !a.error) {
      amDot.className = "sensor-dot ok";
      navDotAudio.className = "nav-dot ok";
    } else if (a.connected) {
      amDot.className = "sensor-dot warn";
      navDotAudio.className = "nav-dot warn";
    } else {
      amDot.className = "sensor-dot err";
      navDotAudio.className = "nav-dot warn";
    }

    amFwVer.textContent = a.firmwareVersion ? `v${a.firmwareVersion}` : (a.connected ? "Detected" : "—");
    amFwDesc.textContent = a.firmwareDesc || (a.connected ? a.mode : "Not connected");
    amBattery.textContent = a.batteryState || "—";
    amUsbId.textContent = a.usbId ? `USB ${a.usbId}` : "USB 16d0:06f3";
    amTime.textContent = a.deviceTimeUtc || "—";
    if (typeof a.clockDriftSec === "number") {
      const sign = a.clockDriftSec >= 0 ? "+" : "";
      amDrift.textContent = Math.abs(a.clockDriftSec) <= 2 ? "Synced with Pi" : `Drift: ${sign}${a.clockDriftSec} s`;
    } else {
      amDrift.textContent = "Drift: —";
    }

    amUid.textContent = a.uid || "—";
    amHidDev.textContent = a.hidDevice || "—";
    amProduct.textContent = a.product || "—";
    amUpdated.textContent = a.updatedAt ? new Date(a.updatedAt).toLocaleTimeString() : "—";
    btnAmSyncTime.disabled = !a.hidDevice;

    if (a.alsaAvailable) {
      amAlsa.textContent = a.alsaCard || "Available";
      amMicChip.textContent = "USB MIC READY";
      amMicChip.className = "chip ok";
      btnAmRecord.disabled = false;
      amMicHint.textContent = "AudioMoth USB Microphone mode detected! Click 'Record 4s Sample' to capture live audio, inspect signal levels, and play it back.";
    } else {
      amAlsa.textContent = "Not active (HID mode)";
      amMicChip.textContent = a.connected ? "HID LOGGER MODE" : "OFFLINE";
      amMicChip.className = "chip";
      btnAmRecord.disabled = true;
    }
  }

  async function pollAudioMoth() {
    try {
      const res = await fetch("/api/audiomoth");
      if (!res.ok) return;
      renderAudioMoth(await res.json());
    } catch {
      amDot.className = "sensor-dot err";
    }
  }

  btnAmRefresh.addEventListener("click", async () => {
    btnAmRefresh.disabled = true;
    btnAmRefresh.textContent = "Scanning...";
    try {
      const res = await fetch("/api/audiomoth/refresh", { method: "POST" });
      if (res.ok) {
        renderAudioMoth(await res.json());
        toast("AudioMoth status refreshed");
      }
    } catch {
      toast("Refresh failed", true);
    } finally {
      btnAmRefresh.disabled = false;
      btnAmRefresh.textContent = "Refresh";
    }
  });

  btnAmSyncTime.addEventListener("click", async () => {
    btnAmSyncTime.disabled = true;
    btnAmSyncTime.textContent = "Syncing...";
    try {
      const res = await fetch("/api/audiomoth/sync-time", { method: "POST" });
      const data = await res.json();
      if (data.status) renderAudioMoth(data.status);
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      toast("AudioMoth clock synced (LED blinked!)");
    } catch (err) {
      toast(`Clock sync failed: ${err.message}`, true);
    } finally {
      btnAmSyncTime.textContent = "Sync Clock & Blink LED";
      btnAmSyncTime.disabled = false;
    }
  });

  btnAmRecord.addEventListener("click", async () => {
    btnAmRecord.disabled = true;
    btnAmRecord.textContent = "Recording 4s...";
    try {
      const res = await fetch("/api/audiomoth/record", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ durationSec: 4 }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);

      amWaveWrap.classList.remove("hidden");
      amWaveBars.innerHTML = "";
      for (const v of data.waveform || []) {
        const bar = document.createElement("span");
        bar.className = "wave-bar";
        bar.style.height = `${Math.max(8, Math.round(v * 100))}%`;
        amWaveBars.appendChild(bar);
      }
      amWaveStats.textContent = `${data.sampleRate / 1000} kHz • Peak ${data.peakDbfs} dBFS • RMS ${data.rmsDbfs} dBFS`;
      const url = `/api/audiomoth/files/${encodeURIComponent(data.fileName)}`;
      amAudioPlayer.src = url;
      amWavDownload.href = url;
      amWavDownload.download = data.fileName;
      toast("Audio sample captured!");
    } catch (err) {
      toast(`Capture failed: ${err.message}`, true);
    } finally {
      btnAmRecord.textContent = "Record 4s Sample";
      btnAmRecord.disabled = false;
    }
  });

  // =========================================================================
  // GLOBAL STATUS POLLER & BOOT
  // =========================================================================
  async function pollStatus() {
    try {
      const res = await fetch("/api/status");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();

      hostLabel.textContent = `${data.system.hostname || location.hostname}.local`;
      if (typeof data.system.cpuTempC === "number") {
        metricTemp.textContent = `CPU ${data.system.cpuTempC.toFixed(1)}°C`;
      }
      if (data.system.diskFreeBytes) {
        metricDisk.textContent = `SD ${formatBytes(data.system.diskFreeBytes)}`;
      }
      const v = data.stream.readerCount || 0;
      metricViewers.textContent = `${v} ${v === 1 ? "viewer" : "viewers"}`;

      const wasEnabled = cameraEnabled;
      currentSettings = data.settings;
      updatePowerUI(data.cameraEnabled, data.settings.record);
      if (!formDirty) populateForm(data.settings);

      statusDot.className = "status-dot";
      navDotCam.className = "nav-dot";
      if (!data.stream.online) {
        statusDot.classList.add("err");
        navDotCam.classList.add("warn");
      } else if (!data.cameraEnabled) {
        statusDot.classList.add("off");
        navDotCam.classList.add("warn");
      } else if (data.stream.ready) {
        statusDot.classList.add("live");
        navDotCam.classList.add("ok");
      }

      if (data.gsm) {
        navDotGsm.className = data.gsm.connected && data.gsm.registered ? "nav-dot ok" : "nav-dot warn";
      }
      if (data.audiomoth) {
        navDotAudio.className = data.audiomoth.connected && !data.audiomoth.error ? "nav-dot ok" : "nav-dot warn";
      }

      if (data.pipelinePreview) {
        await startPipePreview();
        return;
      }
      stopPipePreview();

      if (data.cameraEnabled && !pc && data.stream.ready) {
        startWebRTC();
      } else if (!data.cameraEnabled && (pc || wasEnabled)) {
        await stopStream();
        setOverlay(true, "Camera is Off", "Tap the power button on the left rail to turn on.");
      }
    } catch {
      statusDot.className = "status-dot err";
    }
  }

  window.addEventListener("beforeunload", () => stopStream());
  updateSmsCounter();

  pollStatus().then(() => {
    if (cameraEnabled) startWebRTC();
  });
  pollSensor();
  pollGSM();
  pollAudioMoth();
  setInterval(pollStatus, 4000);
  setInterval(pollSensor, 2000);
  setInterval(pollGSM, 6000);
  setInterval(pollAudioMoth, 5000);
})();
