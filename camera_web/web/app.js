(() => {
  const video = document.getElementById("video");
  const videoOverlay = document.getElementById("videoOverlay");
  const overlayTitle = document.getElementById("overlayTitle");
  const overlaySub = document.getElementById("overlaySub");
  const btnReconnect = document.getElementById("btnReconnect");
  const statusDot = document.getElementById("statusDot");
  const hostLabel = document.getElementById("hostLabel");
  const metricEnv = document.getElementById("metricEnv");
  const metricTemp = document.getElementById("metricTemp");
  const metricDisk = document.getElementById("metricDisk");
  const metricViewers = document.getElementById("metricViewers");

  // SHT45 Environment card
  const sensorDot = document.getElementById("sensorDot");
  const sensorChip = document.getElementById("sensorChip");
  const sensorState = document.getElementById("sensorState");
  const shtTemp = document.getElementById("shtTemp");
  const shtHum = document.getElementById("shtHum");
  const shtDew = document.getElementById("shtDew");
  const sparkTempLine = document.getElementById("sparkTempLine");
  const sparkTempArea = document.getElementById("sparkTempArea");
  const sparkHumLine = document.getElementById("sparkHumLine");
  const sparkRange = document.getElementById("sparkRange");

  // Viewfinder HUD
  const vfRecDot = document.getElementById("vfRecDot");
  const vfRecText = document.getElementById("vfRecText");
  const vfSpec = document.getElementById("vfSpec");
  const vfHdrTag = document.getElementById("vfHdrTag");
  const vfGrid = document.getElementById("vfGrid");
  const vfReticle = document.getElementById("vfReticle");
  const evNeedle = document.getElementById("evNeedle");
  const shutterFlash = document.getElementById("shutterFlash");

  // Readout bar
  const readoutAf = document.getElementById("readoutAf");
  const readoutShutter = document.getElementById("readoutShutter");
  const readoutGain = document.getElementById("readoutGain");
  const readoutBitrate = document.getElementById("readoutBitrate");
  const readoutAwb = document.getElementById("readoutAwb");

  // Camera body controls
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

  // Settings panel
  const btnReset = document.getElementById("btnReset");
  const btnRefreshRec = document.getElementById("btnRefreshRec");
  const settingsForm = document.getElementById("settingsForm");
  const formActions = document.getElementById("formActions");
  const recordingsList = document.getElementById("recordingsList");
  const toastEl = document.getElementById("toast");

  let pc = null;
  let whepResourceUrl = null;
  let reconnectTimer = null;
  let cameraEnabled = true;
  let currentSettings = null;
  let formDirty = false;
  let toastTimer = null;
  let captureMode = "photo"; // "photo" | "video"
  let recStartedAt = null;
  let recTimerHandle = null;
  let lastSnapUrl = null;

  function toast(msg, isError = false) {
    toastEl.textContent = msg;
    toastEl.classList.toggle("error", isError);
    toastEl.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.add("hidden"), 2800);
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

    // Reflect brightness (-1..1) on the minimal viewfinder EV needle (10%..90%)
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
    if ([...resEl.options].some((o) => o.value === resKey)) {
      resEl.value = resKey;
    }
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
    btnShutter.title =
      mode === "photo"
        ? "Capture Snapshot"
        : isRec
        ? "Stop Recording"
        : "Start H.264 Recording";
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

      if (!formDirty) {
        populateForm(data.settings);
      }

      statusDot.className = "status-dot";
      if (!data.stream.online) {
        statusDot.classList.add("err");
      } else if (!data.cameraEnabled) {
        statusDot.classList.add("off");
      } else if (data.stream.ready) {
        statusDot.classList.add("live");
      }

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

  async function loadRecordings() {
    try {
      const res = await fetch("/api/recordings");
      const items = await res.json();
      if (!items.length) {
        recordingsList.innerHTML = `<p class="empty-note">No recordings yet. Switch to VIDEO mode and press the red shutter button to record.</p>`;
        return;
      }
      recordingsList.innerHTML = "";
      for (const item of items) {
        const row = document.createElement("div");
        row.className = "rec-item";
        const dateStr = new Date(item.modTime).toLocaleString();
        row.innerHTML = `
          <div class="rec-meta">
            <div class="rec-name" title="${item.name}">${item.name}</div>
            <div class="rec-info">${formatBytes(item.sizeBytes)} • ${dateStr}</div>
          </div>
          <div class="rec-btns">
            <a class="rec-action" href="/api/recordings/${encodeURIComponent(item.name)}" download>Save</a>
            <button type="button" class="rec-action del" data-del="${item.name}">Del</button>
          </div>
        `;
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

  function takeSnapshot() {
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

    const link = document.createElement("a");
    link.download = `rodentcam_${new Date().toISOString().replace(/[:.]/g, "-")}.jpg`;
    link.href = dataUrl;
    link.click();
    toast("Snapshot captured");
  }

  async function toggleRecord() {
    if (!currentSettings) return;
    const nextRec = !currentSettings.record;
    try {
      await pushSettings(
        { ...readFormSettings(), record: nextRec },
        nextRec ? "Recording started" : "Recording saved"
      );
      if (!nextRec) loadRecordings();
    } catch (err) {
      toast(`Record failed: ${err.message}`, true);
    }
  }

  // Tab navigation
  function selectTab(tabName) {
    document.querySelectorAll(".panel-tab").forEach((b) => {
      b.classList.toggle("active", b.dataset.tab === tabName);
    });
    document.querySelectorAll(".tab-panel").forEach((p) => {
      p.classList.toggle("active", p.id === `tab-${tabName}`);
    });
    formActions.classList.toggle("hidden", tabName === "recordings");
    if (tabName === "recordings") loadRecordings();
  }

  document.querySelectorAll(".panel-tab").forEach((btn) => {
    btn.addEventListener("click", () => selectTab(btn.dataset.tab));
  });

  // Quick rail buttons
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
      if (next) {
        setTimeout(() => startWebRTC(), 700);
      } else {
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
    const on = vfGrid.classList.toggle("hidden");
    btnGrid.classList.toggle("active", !on);
  });

  btnReticle.addEventListener("click", () => {
    const hidden = vfReticle.classList.toggle("hidden");
    btnReticle.classList.toggle("active", !hidden);
  });

  btnFullscreen.addEventListener("click", () => {
    const wrap = document.getElementById("videoWrap");
    if (!document.fullscreenElement) {
      wrap.requestFullscreen?.();
    } else {
      document.exitFullscreen?.();
    }
  });

  modePhoto.addEventListener("click", () => setCaptureMode("photo"));
  modeVideo.addEventListener("click", () => setCaptureMode("video"));

  btnShutter.addEventListener("click", () => {
    if (captureMode === "photo") {
      takeSnapshot();
    } else {
      toggleRecord();
    }
  });

  btnThumb.addEventListener("click", () => {
    if (lastSnapUrl && captureMode === "photo") {
      const w = window.open();
      if (w) {
        w.document.write(`<title>Snapshot</title><body style="margin:0;background:#0f172a;display:flex;align-items:center;justify-content:center;min-height:100vh"><img src="${lastSnapUrl}" style="max-width:100%;max-height:100vh"></body>`);
      }
    } else {
      selectTab("recordings");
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
  window.addEventListener("beforeunload", () => stopStream());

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
    const line = pts
      .map((p, i) => `${i === 0 ? "M" : "L"}${p[0].toFixed(1)},${p[1].toFixed(1)}`)
      .join(" ");
    const area =
      pts.length > 1
        ? `${line} L${pts[pts.length - 1][0].toFixed(1)},${height} L${pts[0][0].toFixed(1)},${height} Z`
        : "";
    return { line, area };
  }

  async function pollSensor() {
    try {
      const res = await fetch("/api/sensor");
      if (!res.ok) return;
      const s = await res.json();

      sensorChip.textContent = `SHT45 • ${s.address || "0x44"}`;

      if (s.connected && typeof s.temperatureC === "number" && typeof s.humidityPct === "number") {
        sensorDot.className = "sensor-dot ok";
        shtTemp.innerHTML = `${s.temperatureC.toFixed(2)}<small>°C</small>`;
        shtHum.innerHTML = `${s.humidityPct.toFixed(1)}<small>%</small>`;
        shtDew.innerHTML = `${(s.dewPointC ?? 0).toFixed(1)}<small>°C</small>`;
        metricEnv.textContent = `${s.temperatureC.toFixed(1)}°C • ${s.humidityPct.toFixed(0)}% RH`;
        metricEnv.classList.remove("hidden");
        const tStr = s.updatedAt ? new Date(s.updatedAt).toLocaleTimeString() : "live";
        sensorState.textContent = `Live • ${tStr}`;

        const hist = Array.isArray(s.history) ? s.history : [];
        if (hist.length >= 2) {
          const temps = hist.map((r) => r.temperatureC);
          const hums = hist.map((r) => r.humidityPct);
          const tMin = Math.min(...temps) - 0.5;
          const tMax = Math.max(...temps) + 0.5;
          const hMin = Math.max(0, Math.min(...hums) - 2);
          const hMax = Math.min(100, Math.max(...hums) + 2);

          const tp = buildSparkPath(temps, 360, 72, 8, tMin, tMax);
          const hp = buildSparkPath(hums, 360, 72, 8, hMin, hMax);
          sparkTempLine.setAttribute("d", tp.line);
          sparkTempArea.setAttribute("d", tp.area);
          sparkHumLine.setAttribute("d", hp.line);
          sparkRange.textContent = `${Math.min(...temps).toFixed(1)}–${Math.max(...temps).toFixed(1)}°C • ${hist.length} pts`;
        }
      } else {
        sensorDot.className = "sensor-dot warn";
        shtTemp.innerHTML = `--.-<small>°C</small>`;
        shtHum.innerHTML = `--.-<small>%</small>`;
        shtDew.innerHTML = `--.-<small>°C</small>`;
        metricEnv.classList.add("hidden");
        sensorState.textContent = s.error ? `Not detected (${s.error})` : "Waiting for SHT45 on I2C...";
        sparkTempLine.setAttribute("d", "");
        sparkTempArea.setAttribute("d", "");
        sparkHumLine.setAttribute("d", "");
      }
    } catch {
      sensorDot.className = "sensor-dot warn";
    }
  }

  // Boot
  pollStatus().then(() => {
    if (cameraEnabled) startWebRTC();
  });
  pollSensor();
  setInterval(pollStatus, 4000);
  setInterval(pollSensor, 2000);
})();
