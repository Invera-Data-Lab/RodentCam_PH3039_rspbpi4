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
    if (activeSub === "dashboard") { loadSystem(); loadMetrics(); }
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
      renderUpdates(d.update || {});

      const host = d.tailscaleIp || location.hostname;
      text($("sysSsh"), d.tailscaleIp ? `ssh sentinel@${d.tailscaleIp}` : "Tailscale not connected");
      text($("sysConsoleUrl"), `${location.origin}/diagnosis`);
      const pipeUrl = `http://${host}:8080`;
      text($("sysPipeUrl"), pipeUrl);
      $("sysPipeLink").href = pipeUrl;
    } catch { /* offline: keep last values */ }
  }

  function renderUpdates(u) {
    const st = u.status || {};
    const short = (v) => (v && v !== "none" ? v.slice(0, 12) : "—");
    text($("upInstalled"), short(u.installed));
    text($("upLatest"), short(st.latest));
    const results = {
      "up-to-date": ["ok", "UP TO DATE"], installed: ["ok", "UPDATED"], installing: ["warn", "INSTALLING"],
      failed: ["err-chip", "FAILED"], offline: ["warn", "OFFLINE"],
    };
    let [cls, label] = results[st.result] || ["", u.configured ? "WAITING FOR FIRST CHECK" : "NOT SET UP"];
    if (st.result === "up-to-date" && st.latest && u.installed && st.latest !== u.installed) [cls, label] = ["warn", "UPDATE PENDING"];
    const chip = $("upChip"); chip.textContent = label; chip.className = `chip ${cls}`;
    $("upDot").className = `sensor-dot ${cls === "ok" ? "ok" : cls === "err-chip" ? "err" : cls ? "warn" : ""}`;
    text($("upResult"), st.message || "—");
    text($("upLast"), st.checkedAt ? new Date(st.checkedAt).toLocaleString() : (u.lastCheck || "—"));
    text($("upNext"), u.timerActive ? (u.nextCheck || "scheduled") : "timer off");
    text($("upCritical"), st.critical ? "yes — installed on next check" : "no");
  }

  async function switchMode(mode) {
    if (mode === lastMode) return toast(`Already in ${mode} mode`);
    let confirmMonitoring = false;
    if (mode === "monitoring") {
      confirmMonitoring = confirm(
        "Run BOTH systems?\n\nRodent-client will start recording and uploading captures to the project server.\n" +
        "Only continue if Hammad has confirmed this unit's folder on the server.\n\n" +
        "This console keeps working: live view becomes about 1 frame per second, and GPS / SMS use the modem between uploads.");
      if (!confirmMonitoring) return;
    } else if (!confirm("Smooth video only?\n\nRodent-client recording and uploading stop; this console gets the camera and modem for full-speed live video.")) {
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

  // ---- Raspberry Pi health ---------------------------------------------------
  const fmtGB = (b) => (b / 1024 ** 3).toFixed(b >= 10 * 1024 ** 3 ? 0 : 1);
  const fmtUptime = (sec) => {
    const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
    return d ? `${d} d ${h} h` : h ? `${h} h ${m} min` : `${m} min`;
  };
  // Status with a word, never colour alone.
  const level = (v, warn, crit) => (v >= crit ? "err" : v >= warn ? "warn" : "ok");
  function setSub(el, cls, msg) { el.className = `kpi-sub ${cls || ""}`; el.textContent = msg; }
  function setVal(el, num, unit) {
    el.replaceChildren(document.createTextNode(num));
    const sm = document.createElement("small"); sm.textContent = unit; el.appendChild(sm);
  }

  function renderHealth(cur) {
    const cpu = cur.cpuPercent, temp = cur.cpuTempC;
    setVal($("hlCpu"), cpu == null ? "--" : cpu.toFixed(0), "%");
    if (cpu != null) setSub($("hlCpuSub"), level(cpu, 70, 90), `${cur.cores} cores · ${cpu >= 90 ? "very busy" : cpu >= 70 ? "busy" : "normal"}`);

    setVal($("hlTemp"), temp == null ? "--" : temp.toFixed(1), "°C");
    if (temp != null) {
      const lv = level(temp, 70, 80);
      setSub($("hlTempSub"), lv, lv === "err" ? "hot: Pi slows down at 80 °C" : lv === "warn" ? "warm: check airflow" : "normal");
    }

    setVal($("hlFreq"), cur.cpuFreqMHz == null ? "--" : cur.cpuFreqMHz.toFixed(0), "MHz");
    if (cur.cpuMaxMHz) setSub($("hlFreqSub"), "", `max ${cur.cpuMaxMHz.toFixed(0)} MHz · scales with load`);

    const memPct = cur.memTotalBytes ? (cur.memUsedBytes / cur.memTotalBytes) * 100 : null;
    setVal($("hlMem"), memPct == null ? "--" : memPct.toFixed(0), "%");
    if (memPct != null) setSub($("hlMemSub"), level(memPct, 80, 92), `${fmtGB(cur.memUsedBytes)} of ${fmtGB(cur.memTotalBytes)} GB used`);

    text($("hlLoad"), `${cur.load1.toFixed(2)} / ${cur.load5.toFixed(2)} / ${cur.load15.toFixed(2)}`);
    setSub($("hlLoadSub"), level(cur.load1 / Math.max(cur.cores, 1), 1, 2), `${cur.cores} cores = full at ${cur.cores.toFixed(1)}`);

    text($("hlUptime"), fmtUptime(cur.uptimeSec));
    setSub($("hlSwap"), "", cur.swapTotalBytes ? `swap ${fmtGB(cur.swapUsedBytes)} of ${fmtGB(cur.swapTotalBytes)} GB` : "no swap");

    // Power / throttling (firmware flags)
    const t = cur.throttled, chip = $("hlPower"), dot = $("hlDot");
    if (!t) { chip.textContent = "POWER: UNKNOWN"; chip.className = "chip"; dot.className = "sensor-dot"; }
    else if (t.underVoltageNow || t.throttledNow) {
      chip.textContent = t.underVoltageNow ? "UNDER-VOLTAGE NOW" : "THROTTLED NOW"; chip.className = "chip err-chip"; dot.className = "sensor-dot err";
    } else if (t.underVoltageOccurred || t.throttledOccurred || t.softTempLimitOccurred) {
      chip.textContent = "POWER OK · ISSUE SINCE BOOT"; chip.className = "chip warn"; dot.className = "sensor-dot warn";
    } else { chip.textContent = `POWER OK (${t.raw})`; chip.className = "chip ok"; dot.className = "sensor-dot ok"; }
    chip.title = t ? `get_throttled=${t.raw}` : "";

    text($("hlUpdated"), `updated ${new Date(cur.time).toLocaleTimeString()}`);

    // Storage bars
    const box = $("hlDisks");
    box.replaceChildren();
    for (const d of cur.disks || []) {
      const pct = d.totalBytes ? (d.usedBytes / d.totalBytes) * 100 : 0;
      const lv = level(pct, 80, 90);
      const row = document.createElement("div"); row.className = "hl-disk-row";
      const name = document.createElement("div"); name.textContent = d.label;
      const small = document.createElement("small"); small.textContent = d.path; name.appendChild(small);
      const bar = document.createElement("div"); bar.className = `hl-bar ${lv === "ok" ? "" : lv}`;
      bar.setAttribute("role", "meter"); bar.setAttribute("aria-valuenow", pct.toFixed(0));
      bar.setAttribute("aria-valuemin", "0"); bar.setAttribute("aria-valuemax", "100"); bar.setAttribute("aria-label", `${d.label} used`);
      const fill = document.createElement("span"); fill.style.width = `${Math.min(100, pct).toFixed(1)}%`; bar.appendChild(fill);
      const val = document.createElement("div"); val.className = "hl-disk-val";
      val.textContent = `${pct.toFixed(0)}% · ${fmtGB(d.freeBytes)} GB free `;
      const of = document.createElement("small"); of.textContent = `of ${fmtGB(d.totalBytes)} GB${lv === "err" ? " · almost full" : lv === "warn" ? " · getting full" : ""}`;
      val.appendChild(of);
      row.append(name, bar, val);
      box.appendChild(row);
    }
  }

  // One small single-series trend line per metric, fixed y-range so the
  // shape is comparable over time; crosshair + tooltip on hover.
  const NS = "http://www.w3.org/2000/svg";
  let healthHistory = [];
  function drawTrend(fig, points, key) {
    const svg = fig.querySelector("svg");
    const W = 300, H = 64, lo = +fig.dataset.min, hi = +fig.dataset.max, unit = fig.dataset.unit;
    svg.replaceChildren();
    for (const g of [0, 0.5, 1]) {
      const l = document.createElementNS(NS, "line");
      l.setAttribute("class", "hl-grid"); l.setAttribute("x1", 0); l.setAttribute("x2", W);
      l.setAttribute("y1", (H * g).toFixed(1)); l.setAttribute("y2", (H * g).toFixed(1));
      svg.appendChild(l);
    }
    const pts = points.filter((p) => typeof p[key] === "number");
    if (pts.length < 2) return;
    const t0 = pts[0].t, t1 = pts[pts.length - 1].t, span = Math.max(t1 - t0, 1);
    const x = (p) => ((p.t - t0) / span) * W;
    const y = (v) => H - ((Math.min(Math.max(v, lo), hi) - lo) / (hi - lo)) * H;
    const d = pts.map((p, i) => `${i ? "L" : "M"}${x(p).toFixed(1)},${y(p[key]).toFixed(1)}`).join("");
    const area = document.createElementNS(NS, "path");
    area.setAttribute("class", "hl-area"); area.setAttribute("d", `${d}L${W},${H}L0,${H}Z`);
    const line = document.createElementNS(NS, "path");
    line.setAttribute("class", "hl-line"); line.setAttribute("d", d);
    const cross = document.createElementNS(NS, "line");
    cross.setAttribute("class", "hl-cross"); cross.setAttribute("y1", 0); cross.setAttribute("y2", H); cross.style.display = "none";
    svg.append(area, line, cross);

    const tip = fig.querySelector(".hl-tip");
    svg.onmousemove = (e) => {
      const r = svg.getBoundingClientRect();
      const fx = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1);
      const target = t0 + fx * span;
      let best = pts[0];
      for (const p of pts) if (Math.abs(p.t - target) < Math.abs(best.t - target)) best = p;
      const bx = x(best);
      cross.setAttribute("x1", bx); cross.setAttribute("x2", bx); cross.style.display = "";
      tip.textContent = `${best[key].toFixed(1)} ${unit} · ${new Date(best.t).toLocaleTimeString()}`;
      tip.style.left = `${12 + (bx / W) * r.width}px`;
      tip.classList.remove("hidden");
    };
    svg.onmouseleave = () => { cross.style.display = "none"; tip.classList.add("hidden"); };
  }

  async function loadMetrics() {
    try {
      const res = await fetch("/api/metrics");
      if (!res.ok) return;
      const d = await res.json();
      renderHealth(d.current);
      healthHistory = d.history || [];
      const last = healthHistory[healthHistory.length - 1] || {};
      text($("hlCpuNow"), typeof last.cpu === "number" ? `${last.cpu.toFixed(0)} %` : "—");
      text($("hlTempNow"), typeof last.temp === "number" ? `${last.temp.toFixed(1)} °C` : "—");
      text($("hlMemNow"), typeof last.mem === "number" ? `${last.mem.toFixed(0)} %` : "—");
      view.querySelectorAll(".hl-chart").forEach((fig) => drawTrend(fig, healthHistory, fig.dataset.metric));
    } catch { /* offline */ }
  }

  // ---- polling --------------------------------------------------------------
  setInterval(() => {
    if (!isVisible()) return;
    if (activeSub === "dashboard") { loadSystem(); loadMetrics(); }
    else if (activeSub === "logs" && $("logAuto").checked) loadLogs();
  }, 5000);
  loadSystem();
  loadMetrics();
})();
