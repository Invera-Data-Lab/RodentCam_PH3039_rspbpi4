(() => {
  const video = document.getElementById("video");
  const videoOverlay = document.getElementById("videoOverlay");
  const overlayTitle = document.getElementById("overlayTitle");
  const overlaySub = document.getElementById("overlaySub");
  const btnReconnect = document.getElementById("btnReconnect");
  const statusDot = document.getElementById("statusDot");
  const hostLabel = document.getElementById("hostLabel");
  const metricTemp = document.getElementById("metricTemp");
  const metricDisk = document.getElementById("metricDisk");
  const metricViewers = document.getElementById("metricViewers");
  const streamState = document.getElementById("streamState");
  const streamMeta = document.getElementById("streamMeta");

  const btnPower = document.getElementById("btnPower");
  const btnRecord = document.getElementById("btnRecord");
  const btnSnapshot = document.getElementById("btnSnapshot");
  const btnFullscreen = document.getElementById("btnFullscreen");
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

  function toast(msg, isError = false) {
    toastEl.textContent = msg;
    toastEl.classList.toggle("error", isError);
    toastEl.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.add("hidden"), 3200);
  }

  function formatBytes(b) {
    if (!b || b <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    const i = Math.min(units.length - 1, Math.floor(Math.log(b) / Math.log(1024)));
    return `${(b / Math.pow(1024, i)).toFixed(i >= 2 ? 1 : 0)} ${units[i]}`;
  }

  function formatLens(dpt) {
    const v = Number(dpt);
    if (v <= 0.05) return "0.00 dpt (∞)";
    const cm = Math.round(100 / v);
    return `${v.toFixed(1)} dpt (~${cm} cm)`;
  }

  function setOverlay(visible, title = "", sub = "", showReconnect = false) {
    videoOverlay.classList.toggle("hidden", !visible);
    if (title) overlayTitle.textContent = title;
    if (sub) overlaySub.textContent = sub;
    btnReconnect.classList.toggle("hidden", !showReconnect);
  }

  function updateSliderLabels() {
    document.getElementById("lensPositionVal").textContent = formatLens(document.getElementById("lensPosition").value);
    document.getElementById("brightnessVal").textContent = Number(document.getElementById("brightness").value).toFixed(2);
    document.getElementById("contrastVal").textContent = Number(document.getElementById("contrast").value).toFixed(2);
    document.getElementById("saturationVal").textContent = Number(document.getElementById("saturation").value).toFixed(2);
    document.getElementById("sharpnessVal").textContent = Number(document.getElementById("sharpness").value).toFixed(1);
    document.getElementById("fpsVal").textContent = `${document.getElementById("fps").value} fps`;
    document.getElementById("bitrateVal").textContent = `${Number(document.getElementById("bitrateMbps").value).toFixed(1)} Mbps`;

    const manual = document.getElementById("afMode").value === "manual";
    document.getElementById("lensField").style.opacity = manual ? "1" : "0.55";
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

    streamMeta.textContent = `${s.width}×${s.height} @ ${s.fps} fps • ${(s.bitrate / 1_000_000).toFixed(1)} Mbps`;
    updateSliderLabels();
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

  function updatePowerUI(enabled, recording) {
    cameraEnabled = enabled;
    btnPower.textContent = enabled ? "Turn Camera OFF" : "Turn Camera ON";
    btnPower.className = enabled ? "btn btn-danger" : "btn btn-primary";

    btnRecord.disabled = !enabled;
    btnRecord.textContent = recording ? "■ Stop Rec" : "● Record";
    btnRecord.className = recording ? "btn btn-danger" : "btn btn-outline";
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
      setOverlay(true, "Camera is OFF", "Click 'Turn Camera ON' to start streaming.");
      streamState.textContent = "Stream: off";
      return;
    }

    setOverlay(true, "Connecting WebRTC stream...", "Negotiating WHEP with MediaMTX");
    streamState.textContent = "Stream: connecting...";

    try {
      pc = new RTCPeerConnection({ iceServers: [] });
      pc.addTransceiver("video", { direction: "recvonly" });

      pc.ontrack = (ev) => {
        if (ev.streams && ev.streams[0]) {
          video.srcObject = ev.streams[0];
          video.play().catch(() => {});
          setOverlay(false);
          streamState.textContent = "Stream: WebRTC LIVE";
        }
      };

      pc.onconnectionstatechange = () => {
        if (!pc) return;
        const st = pc.connectionState;
        if (st === "connected") {
          setOverlay(false);
          streamState.textContent = "Stream: WebRTC LIVE";
        } else if (st === "disconnected" || st === "failed" || st === "closed") {
          if (cameraEnabled) {
            setOverlay(true, "Stream interrupted", "Reconnecting automatically...", true);
            streamState.textContent = `Stream: ${st}`;
            scheduleReconnect(2000);
          }
        }
      };

      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);

      // Wait briefly for ICE gathering to finish so candidates are bundled in the offer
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

      if (!res.ok) {
        throw new Error(`Stream not ready yet (HTTP ${res.status})`);
      }

      const loc = res.headers.get("Location");
      if (loc) whepResourceUrl = loc;

      const answerSdp = await res.text();
      await pc.setRemoteDescription({ type: "answer", sdp: answerSdp });
    } catch (err) {
      setOverlay(true, "Waiting for camera stream...", err.message, true);
      streamState.textContent = "Stream: retrying";
      scheduleReconnect(2500);
    }
  }

  async function pollStatus() {
    try {
      const res = await fetch("/api/status");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();

      hostLabel.textContent = `${data.system.hostname || location.hostname} • http://${location.host}/camera`;
      if (typeof data.system.cpuTempC === "number") {
        metricTemp.textContent = `CPU: ${data.system.cpuTempC.toFixed(1)}°C`;
      }
      if (data.system.diskFreeBytes) {
        metricDisk.textContent = `SD Free: ${formatBytes(data.system.diskFreeBytes)}`;
      }
      metricViewers.textContent = `Viewers: ${data.stream.readerCount || 0}`;

      const wasEnabled = cameraEnabled;
      currentSettings = data.settings;
      updatePowerUI(data.cameraEnabled, data.settings.record);

      if (!formDirty) {
        populateForm(data.settings);
      }

      statusDot.className = "dot";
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
        setOverlay(true, "Camera is OFF", "Click 'Turn Camera ON' to resume streaming.");
        streamState.textContent = "Stream: off";
      }
    } catch {
      statusDot.className = "dot err";
    }
  }

  async function loadRecordings() {
    try {
      const res = await fetch("/api/recordings");
      const items = await res.json();
      if (!items.length) {
        recordingsList.innerHTML = `<p class="hint">No recordings yet. Click "● Record" in the top bar to start capturing.</p>`;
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
            <a class="btn btn-sm btn-outline" href="/api/recordings/${encodeURIComponent(item.name)}" download>Save</a>
            <button type="button" class="btn btn-sm btn-danger" data-del="${item.name}">Del</button>
          </div>
        `;
        row.querySelector("[data-del]").addEventListener("click", async () => {
          if (!confirm(`Delete recording "${item.name}"?`)) return;
          const del = await fetch(`/api/recordings/${encodeURIComponent(item.name)}`, { method: "DELETE" });
          if (del.ok) {
            toast(`Deleted ${item.name}`);
            loadRecordings();
          } else {
            toast("Failed to delete recording", true);
          }
        });
        recordingsList.appendChild(row);
      }
    } catch {
      recordingsList.innerHTML = `<p class="hint">Could not load recordings.</p>`;
    }
  }

  // Event bindings
  document.querySelectorAll(".tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll(".tab").forEach((b) => b.classList.remove("active"));
      document.querySelectorAll(".tab-panel").forEach((p) => p.classList.remove("active"));
      btn.classList.add("active");
      document.getElementById(`tab-${btn.dataset.tab}`).classList.add("active");
      const isRec = btn.dataset.tab === "recordings";
      formActions.classList.toggle("hidden", isRec);
      if (isRec) loadRecordings();
    });
  });

  settingsForm.addEventListener("input", () => {
    formDirty = true;
    updateSliderLabels();
  });

  settingsForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const payload = readFormSettings();
    try {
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
      toast("Camera settings applied!");
      if (cameraEnabled) {
        setTimeout(() => startWebRTC(), 600);
      }
    } catch (err) {
      toast(`Failed: ${err.message}`, true);
    }
  });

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
      toast(next ? "Camera turned ON" : "Camera turned OFF");
      if (next) {
        setTimeout(() => startWebRTC(), 700);
      } else {
        await stopStream();
        setOverlay(true, "Camera is OFF", "Click 'Turn Camera ON' to start streaming.");
        streamState.textContent = "Stream: off";
      }
    } catch (err) {
      toast(`Power toggle failed: ${err.message}`, true);
    } finally {
      btnPower.disabled = false;
    }
  });

  btnRecord.addEventListener("click", async () => {
    if (!currentSettings) return;
    const payload = { ...readFormSettings(), record: !currentSettings.record };
    try {
      const res = await fetch("/api/settings", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      currentSettings = data.settings;
      updatePowerUI(data.cameraEnabled, data.settings.record);
      toast(data.settings.record ? "Recording started (fMP4 H.264)" : "Recording stopped & saved");
      if (!data.settings.record) loadRecordings();
    } catch (err) {
      toast(`Recording toggle failed: ${err.message}`, true);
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
      toast("Reset to default camera settings");
      if (cameraEnabled) setTimeout(() => startWebRTC(), 600);
    } catch (err) {
      toast(`Reset failed: ${err.message}`, true);
    }
  });

  btnSnapshot.addEventListener("click", () => {
    if (!video.videoWidth || !video.videoHeight) {
      toast("No active video frame to capture yet", true);
      return;
    }
    const canvas = document.createElement("canvas");
    canvas.width = video.videoWidth;
    canvas.height = video.videoHeight;
    canvas.getContext("2d").drawImage(video, 0, 0);
    const link = document.createElement("a");
    link.download = `rodentcam_${new Date().toISOString().replace(/[:.]/g, "-")}.jpg`;
    link.href = canvas.toDataURL("image/jpeg", 0.92);
    link.click();
    toast("Snapshot saved!");
  });

  btnFullscreen.addEventListener("click", () => {
    const wrap = document.getElementById("videoWrap");
    if (!document.fullscreenElement) {
      wrap.requestFullscreen?.();
    } else {
      document.exitFullscreen?.();
    }
  });

  btnReconnect.addEventListener("click", () => startWebRTC());
  btnRefreshRec.addEventListener("click", () => loadRecordings());
  window.addEventListener("beforeunload", () => stopStream());

  // Boot
  pollStatus().then(() => {
    if (cameraEnabled) startWebRTC();
  });
  setInterval(pollStatus, 4000);
})();
