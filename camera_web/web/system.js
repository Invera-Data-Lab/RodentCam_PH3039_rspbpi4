// System tab: Dashboard (both systems), Logs, Config, and the demo/monitoring
// mode switch. Uses only /api/system, /api/logs, /api/mode and
// /api/console-config; never touches the camera or modem directly.
(() => {
  const $ = (id) => document.getElementById(id);
  const view = $("view-system");
  if (!view) return;

  const isVisible = () => view.classList.contains("active");
  let activeSub = "dashboard";

  function toast(msg, isError = false) {
    const el = $("toast");
    if (!el) return alert(msg);
    el.textContent = msg;
    el.className = `toast${isError ? " error" : ""}`;
    clearTimeout(toast.t);
    toast.t = setTimeout(() => el.classList.add("hidden"), 4000);
  }

  const text = (el, v) => { if (el) el.textContent = v; };
  const fmtBytes = (n) => {
    if (!n && n !== 0) return "—";
    const u = ["B", "KB", "MB", "GB"]; let i = 0;
    while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
    return `${n.toFixed(i ? 1 : 0)} ${u[i]}`;
  };

  // ---- sub-tabs ---------------------------------------------------------
  view.querySelectorAll(".sys-tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      activeSub = btn.dataset.sys;
      view.querySelectorAll(".sys-tab").forEach((b) => b.classList.toggle("active", b === btn));
      view.querySelectorAll(".sys-panel").forEach((p) => p.classList.toggle("active", p.id === `sys-${activeSub}`));
      refreshActive();
    });
  });

  // Refresh when the System tab itself is opened.
  document.querySelectorAll('.nav-pill[data-view="system"]').forEach((b) =>
    b.addEventListener("click", () => setTimeout(refreshActive, 0)));

  function refreshActive() {
    if (activeSub === "dashboard") loadSystem();
    else if (activeSub === "logs") loadLogs();
    else if (activeSub === "config") loadConfig();
  }

  // ---- Dashboard ----------------------------------------------------------
  let lastMode = "";

  function renderServices(units) {
    const box = $("sysServices");
    box.replaceChildren();
    for (const u of units) {
      const row = document.createElement("div");
      row.className = "sys-svc";
      const name = document.createElement("div");
      name.textContent = u.label;
      const small = document.createElement("small");
      small.textContent = `${u.unit} · ${u.enabled === "enabled" ? "starts on boot" : u.enabled}`;
      name.appendChild(small);
      const badge = document.createElement("span");
      badge.className = `sys-badge ${u.active === "active" ? "ok" : u.active === "failed" ? "err" : ""}`;
      badge.textContent = u.active;
      row.append(name, badge);
      box.appendChild(row);
    }
  }

  function renderCaptures(caps) {
    const box = $("sysCaptures");
    text($("sysCapCount"), String(caps.length));
    if (!caps.length) return; // keep the empty note
    box.replaceChildren();
    for (const c of caps) {
      const a = document.createElement("a");
      a.className = "sys-cap";
      a.href = `/api/pipeline/captures/${encodeURIComponent(c.queue)}/${encodeURIComponent(c.name)}`;
      a.target = "_blank";
      a.rel = "noopener";
      const img = document.createElement("img");
      img.loading = "lazy";
      img.alt = c.name;
      img.src = a.href;
      const meta = document.createElement("div");
      meta.textContent = new Date(c.modTime).toLocaleString();
      const small = document.createElement("small");
      let score = "";
      try {
        const sc = JSON.parse(JSON.stringify(c.sidecar || {}));
        if (typeof sc.motion_score === "number") score = ` · motion ${sc.motion_score.toFixed(3)}`;
      } catch { /* sidecar optional */ }
      small.textContent = ` ${c.queue}${score}`;
      meta.appendChild(document.createElement("br"));
      meta.appendChild(small);
      a.append(img, meta);
      box.appendChild(a);
    }
  }

  async function loadSystem() {
    try {
      const res = await fetch("/api/system");
      if (!res.ok) return;
      const d = await res.json();

      lastMode = d.mode;
      const chip = $("sysModeChip");
      chip.textContent = d.mode.toUpperCase();
      chip.className = `chip ${d.mode === "monitoring" ? "ok" : d.mode === "demo" ? "warn" : ""}`;
      $("sysModeDot").className = `sensor-dot ${d.mode === "unknown" ? "err" : "ok"}`;
      $("btnModeDemo").classList.toggle("current", d.mode === "demo");
      $("btnModeMonitoring").classList.toggle("current", d.mode === "monitoring");
      const nav = $("navDotSystem");
      if (nav) nav.className = `nav-dot ${d.units.some((u) => u.active === "failed") ? "warn" : "ok"}`;

      renderServices(d.units || []);

      const p = d.pipeline || {};
      const pipeChip = $("sysPipeChip");
      if (!p.installed) {
        pipeChip.textContent = "NOT INSTALLED"; pipeChip.className = "chip";
      } else {
        const running = p.recorderActive && p.uploaderActive;
        pipeChip.textContent = running ? "RECORDING" : (p.recorderActive || p.uploaderActive) ? "PARTLY RUNNING" : "STOPPED";
        pipeChip.className = `chip ${running ? "ok" : "warn"}`;
      }
      const errBox = $("sysPipeError");
      if (p.webuiError) { errBox.textContent = p.webuiError; errBox.classList.remove("hidden"); }
      else errBox.classList.add("hidden");

      const w = p.webui || {};
      const q = (k) => w[k] || {};
      text($("sysOutbox"), q("outbox").count ?? "--");
      text($("sysOutboxSize"), q("outbox").size ? `${q("outbox").size} waiting` : "waiting to upload");
      text($("sysUploaded"), q("uploaded").count ?? "--");
      text($("sysUploadedSize"), q("uploaded").size ? `${q("uploaded").size} sent` : "sent to server");
      text($("sysFailed"), q("failed").count ?? "--");
      text($("sysFailedSize"), q("failed").size ? `${q("failed").size}` : "need attention");
      const gsm = w.gsm || {};
      text($("sysSignal"), typeof gsm.signal === "number" ? `${gsm.signal}/31${gsm.signal >= 10 ? "" : " (weak)"}` : "N/A (uploader not run yet)");
      text($("sysModem"), d.modem?.inUseByPipeline ? `${gsm.device || "/dev/ttyUSB0"} · used by uploader` : `${gsm.device || "/dev/ttyUSB0"} · free`);
      text($("sysSim"), gsm.number || "—");

      renderCaptures(d.captures || []);

      const host = d.tailscaleIp || location.hostname;
      text($("sysSsh"), d.tailscaleIp ? `ssh sentinel@${d.tailscaleIp}` : "Tailscale not connected");
      text($("sysConsoleUrl"), `${location.origin}/diagnosis`);
      const pipeUrl = `http://${host}:8080`;
      text($("sysPipeUrl"), pipeUrl);
      $("sysPipeLink").href = pipeUrl;
    } catch { /* offline: keep last values */ }
  }

  async function switchMode(mode) {
    if (mode === lastMode) return toast(`Already in ${mode} mode`);
    let confirmMonitoring = false;
    if (mode === "monitoring") {
      confirmMonitoring = confirm(
        "Switch to MONITORING mode?\n\nRodent-client will start recording and uploading captures to the project server.\n" +
        "Only continue if Hammad has confirmed this unit's folder on the server.\n\n" +
        "The live camera, GPS and SMS test here stop until you switch back.");
      if (!confirmMonitoring) return;
    } else if (!confirm("Switch to DEMO mode?\n\nRodent-client recording and uploading stop; this console gets the camera and modem.")) {
      return;
    }
    const btns = [$("btnModeDemo"), $("btnModeMonitoring")];
    btns.forEach((b) => (b.disabled = true));
    toast(`Switching to ${mode} mode…`);
    try {
      const res = await fetch("/api/mode", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ mode, confirm: confirmMonitoring }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      toast(`Now in ${data.mode} mode`);
    } catch (err) {
      toast(`Switch failed: ${err.message}`, true);
    } finally {
      btns.forEach((b) => (b.disabled = false));
      loadSystem();
    }
  }
  $("btnModeDemo").addEventListener("click", () => switchMode("demo"));
  $("btnModeMonitoring").addEventListener("click", () => switchMode("monitoring"));

  // ---- Logs -----------------------------------------------------------------
  const LOG_SOURCES = [
    ["rodentcam-web", "Diagnosis console"],
    ["mediamtx", "Camera stream (MediaMTX)"],
    ["caddy", "HTTPS proxy (Caddy)"],
    ["pipeline-log", "Rodent-client log file"],
    ["monitoring-pipeline-recorder", "Rodent-client recorder"],
    ["monitoring-pipeline-uploader", "Rodent-client uploader"],
    ["monitoring-pipeline-webui", "Rodent-client dashboard"],
    ["tailscaled", "Tailscale"],
  ];
  const srcSel = $("logSource");
  for (const [v, label] of LOG_SOURCES) {
    const o = document.createElement("option");
    o.value = v; o.textContent = label;
    srcSel.appendChild(o);
  }

  async function loadLogs() {
    const out = $("logOut");
    const nearBottom = out.scrollHeight - out.scrollTop - out.clientHeight < 40;
    try {
      const res = await fetch(`/api/logs?source=${encodeURIComponent(srcSel.value)}&n=${encodeURIComponent($("logLines").value)}`);
      const d = await res.json().catch(() => ({}));
      out.textContent = res.ok ? (d.lines || []).join("\n") || "(no log lines)" : `Error: ${d.error || res.status}`;
      if (nearBottom) out.scrollTop = out.scrollHeight;
    } catch {
      out.textContent = "Cannot reach the Pi.";
    }
  }
  srcSel.addEventListener("change", loadLogs);
  $("logLines").addEventListener("change", loadLogs);
  $("btnLogRefresh").addEventListener("click", loadLogs);

  // ---- Config ---------------------------------------------------------------
  const form = $("cfgForm");
  const FIELDS = ["simNumber", "gsmDevice", "i2cBus", "sht45Addr", "pipelineDir", "pipelineUrl"];

  function cfgMsg(msg, isError) {
    const el = $("cfgMsg");
    el.textContent = msg;
    el.classList.toggle("hidden", !msg);
    el.style.color = isError ? "" : "var(--green)";
  }

  async function loadConfig() {
    cfgMsg("");
    try {
      const res = await fetch("/api/console-config");
      const d = await res.json();
      if (!res.ok) throw new Error(d.error || res.status);
      text($("cfgFile"), d.file || "console.json");
      for (const f of FIELDS) {
        form.elements[f].value = d.config[f] || "";
        form.elements[f].placeholder = d.effective?.[f] ?? "";
      }
      form.elements.cameraAutoOn.checked =
        d.config.cameraAutoOn ?? d.effective?.cameraAutoOn ?? true;
    } catch (err) {
      cfgMsg(`Could not load config: ${err.message}`, true);
    }
  }

  async function waitForRestart() {
    for (let i = 0; i < 30; i++) {
      await new Promise((r) => setTimeout(r, 1000));
      try {
        const res = await fetch("/api/console-config", { cache: "no-store" });
        if (res.ok) return true;
      } catch { /* still restarting */ }
    }
    return false;
  }

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const body = {};
    for (const f of FIELDS) {
      const v = form.elements[f].value.trim();
      if (v) body[f] = v;
    }
    body.cameraAutoOn = form.elements.cameraAutoOn.checked;
    const btn = $("btnCfgSave");
    btn.disabled = true;
    cfgMsg("");
    try {
      const res = await fetch("/api/console-config", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || `HTTP ${res.status}`);
      cfgMsg("Saved. Restarting the console…", false);
      const back = await waitForRestart();
      cfgMsg(back ? "Saved and applied." : "Saved. The console is still restarting; reload the page in a moment.", !back);
      if (back) loadConfig();
    } catch (err) {
      cfgMsg(err.message, true);
    } finally {
      btn.disabled = false;
    }
  });
  $("btnCfgReload").addEventListener("click", loadConfig);

  // ---- polling --------------------------------------------------------------
  setInterval(() => {
    if (!isVisible()) return;
    if (activeSub === "dashboard") loadSystem();
    else if (activeSub === "logs" && $("logAuto").checked) loadLogs();
  }, 5000);
  loadSystem();
})();
