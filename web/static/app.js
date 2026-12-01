// FastMDM client: chat over SSE (fetch + ReadableStream), canvas, uploads, small helpers.
(() => {
  "use strict";
  const $ = (s, el = document) => el.querySelector(s);
  const LS = window.localStorage;

  // ---------- generic helpers (all pages) ----------
  document.addEventListener("click", (ev) => {
    const c = ev.target.closest("[data-confirm]");
    if (c && !window.confirm(c.getAttribute("data-confirm"))) ev.preventDefault();
    const cp = ev.target.closest("[data-copy]");
    if (cp) {
      const code = cp.parentElement.querySelector("code");
      if (code && navigator.clipboard) {
        navigator.clipboard.writeText(code.textContent).then(() => {
          cp.textContent = "Copied";
          setTimeout(() => (cp.textContent = "Copy"), 1200);
        });
      }
    }
    if (ev.target.closest("[data-toggle-side]")) document.body.classList.toggle("side-open");
  });

  // ---------- markdown (escape first, then a small safe subset) ----------
  const esc = (s) => s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  function inline(s) {
    s = s.replace(/`([^`]+)`/g, "<code>$1</code>");
    s = s.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
    s = s.replace(/(^|[^*])\*([^*\s][^*]*)\*/g, "$1<em>$2</em>");
    s = s.replace(/\[([^\]]+)\]\((\/[^)\s]*)\)/g, (m, t, h) => h.startsWith("//") ? t : `<a href="${h}">${t}</a>`);
    return s;
  }
  function md(src) {
    const lines = esc(src || "").split("\n");
    let out = "", list = null, inCode = false, code = [], table = [];
    const flushList = () => { if (list) { out += `</${list}>`; list = null; } };
    const flushTable = () => {
      if (!table.length) return;
      const rows = table.filter((r) => !/^\|?\s*:?-{2,}/.test(r));
      out += "<table>" + rows.map((r, i) => {
        const cells = r.replace(/^\||\|$/g, "").split("|").map((c) => inline(c.trim()));
        const tag = i === 0 ? "th" : "td";
        return "<tr>" + cells.map((c) => `<${tag}>${c}</${tag}>`).join("") + "</tr>";
      }).join("") + "</table>";
      table = [];
    };
    for (const raw of lines) {
      const l = raw.replace(/\s+$/, "");
      if (/^```/.test(l)) {
        if (inCode) { out += `<pre><code>${code.join("\n")}</code></pre>`; code = []; inCode = false; }
        else { flushList(); flushTable(); inCode = true; }
        continue;
      }
      if (inCode) { code.push(raw); continue; }
      if (/^\s*\|.*\|\s*$/.test(l)) { flushList(); table.push(l.trim()); continue; }
      flushTable();
      let m;
      if ((m = l.match(/^\s*[-*•]\s+(.*)/))) { if (list !== "ul") { flushList(); out += "<ul>"; list = "ul"; } out += `<li>${inline(m[1])}</li>`; continue; }
      if ((m = l.match(/^\s*\d+[.)]\s+(.*)/))) { if (list !== "ol") { flushList(); out += "<ol>"; list = "ol"; } out += `<li>${inline(m[1])}</li>`; continue; }
      flushList();
      if ((m = l.match(/^#{1,4}\s+(.*)/))) { out += `<h4>${inline(m[1])}</h4>`; continue; }
      if (l.trim() === "") continue;
      out += `<p>${inline(l)}</p>`;
    }
    if (inCode) out += `<pre><code>${code.join("\n")}</code></pre>`;
    flushList(); flushTable();
    return out;
  }
  document.querySelectorAll(".msg.bot .md").forEach((el) => (el.innerHTML = md(el.textContent)));

  const chat = $("#chat");
  if (!chat) return;

  // ---------- canvas ----------
  const body = document.body;
  const canvas = $("#canvas"), cbody = $("#canvas-body"), hist = $("#canvas-history");
  const dlCSV = $("#dl-csv"), dlXLSX = $("#dl-xlsx");
  const setClosed = (closed) => { body.classList.toggle("canvas-closed", closed); LS.setItem("fastmdm.canvas.closed", closed ? "1" : "0"); };
  const setWide = (wide) => { canvas.classList.toggle("wide", wide); LS.setItem("fastmdm.canvas.wide", wide ? "1" : "0"); };
  const pref = LS.getItem("fastmdm.canvas.closed");
  setClosed(!cbody.dataset.first ? pref !== "0" : pref === "1" || window.innerWidth < 1100);
  setWide(LS.getItem("fastmdm.canvas.wide") === "1");
  document.addEventListener("click", (ev) => {
    if (ev.target.closest("[data-canvas-toggle]")) setClosed(!body.classList.contains("canvas-closed"));
    if (ev.target.closest("[data-canvas-close]")) setClosed(true);
    if (ev.target.closest("[data-canvas-open]")) setClosed(false);
    if (ev.target.closest("[data-canvas-wide]")) setWide(!canvas.classList.contains("wide"));
    const oa = ev.target.closest("[data-open-artifact]");
    if (oa) openArtifact(oa.dataset.openArtifact, oa.dataset.title, true);
  });

  async function openArtifact(id, title, reveal) {
    if (!id) return;
    const r = await fetch(`/canvas/${encodeURIComponent(id)}`, { credentials: "same-origin" });
    if (r.status === 401) return (location.href = "/login");
    if (!r.ok) return;
    cbody.innerHTML = await r.text();
    const art = $(".art", cbody);
    const tab = art && art.dataset.tabular === "true";
    dlCSV.hidden = dlXLSX.hidden = !tab;
    if (tab) { dlCSV.href = `/artifacts/${id}.csv`; dlXLSX.href = `/artifacts/${id}.xlsx`; }
    let opt = hist.querySelector(`option[value="${CSS.escape(id)}"]`);
    if (!opt) {
      const empty = hist.querySelector('option[value=""]');
      if (empty) empty.remove();
      opt = document.createElement("option");
      opt.value = id; opt.textContent = title || (art && art.dataset.title) || "Result";
      hist.prepend(opt);
    }
    hist.value = id;
    if (reveal) setClosed(false);
  }
  hist.addEventListener("change", () => openArtifact(hist.value, "", true));
  if (cbody.dataset.first) openArtifact(cbody.dataset.first, "", false);

  // ---------- chat ----------
  const thread = $("#thread"), form = $("#chat-form"), input = $("#chat-input");
  const send = $("#chat-send"), stop = $("#chat-stop"), chips = $("#chips");
  const fileIn = $("#chat-file"), plus = $("#chat-plus");
  let ctrl = null;
  const scroll = () => (thread.scrollTop = thread.scrollHeight);
  if (!$("#welcome")) scroll();

  const grow = () => { input.style.height = "auto"; input.style.height = Math.min(input.scrollHeight, 200) + "px"; };
  input.addEventListener("input", grow);
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); form.requestSubmit(); }
  });
  document.addEventListener("click", (ev) => {
    const p = ev.target.closest("[data-prompt]");
    if (p && !ctrl) ask(p.dataset.prompt);
  });
  form.addEventListener("submit", (e) => { e.preventDefault(); const t = input.value.trim(); if (t && !ctrl) ask(t); });
  stop.addEventListener("click", () => ctrl && ctrl.abort());

  function el(tag, cls, html) { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; }
  function userMsg(text) {
    const w = el("div", "msg user"); const b = el("div", "bubble"); b.textContent = text; w.append(b); thread.append(w);
  }
  function botMsg() {
    const w = el("div", "msg bot"); w.append(el("div", "avatar", "M"));
    const b = el("div", "bubble"); const tools = el("div", "toolrow"); const m = el("div", "md streaming");
    b.append(tools, m); w.append(b); thread.append(w);
    return { wrap: w, bubble: b, tools, md: m };
  }
  function setBusy(busy) {
    send.hidden = busy; stop.hidden = !busy; input.disabled = busy; plus.disabled = busy;
    chips.querySelectorAll("button").forEach((b) => (b.disabled = busy));
  }
  function setChips(list) {
    chips.innerHTML = "";
    (list || []).forEach((s) => { const b = el("button", "chip"); b.type = "button"; b.dataset.prompt = s; b.textContent = s; chips.append(b); });
  }
  async function refreshStatus() {
    try {
      const r = await fetch("/chat/status", { credentials: "same-origin" });
      if (!r.ok) return;
      const s = await r.json();
      const st = $("#ws-status");
      if (st && s.has_data) st.textContent = `${s.rows.toLocaleString()} source records · ${s.goldens.toLocaleString()} golden · ${s.open.toLocaleString()} to review`;
      const q = document.querySelector('a.nav[href="/queue"]');
      if (q) {
        let b = q.querySelector(".badge");
        if (s.open > 0) { if (!b) { b = el("span", "badge"); q.append(b); } b.textContent = s.open; } else if (b) b.remove();
      }
    } catch (_) {}
  }

  async function ask(text) {
    const w = $("#welcome"); if (w) w.remove();
    userMsg(text); input.value = ""; grow();
    const bot = botMsg(); scroll();
    let acc = "", raf = 0;
    const paint = () => { raf = 0; bot.md.innerHTML = md(acc); scroll(); };
    const chipsByTool = {};
    ctrl = new AbortController(); setBusy(true);
    const fd = new URLSearchParams(); fd.set("message", text);
    try {
      const r = await fetch("/chat/stream", { method: "POST", body: fd, signal: ctrl.signal, credentials: "same-origin", headers: { Accept: "text/event-stream" } });
      if (r.status === 401) { location.href = "/login?next=/"; return; }
      if (!r.ok || !r.body) throw new Error(`HTTP ${r.status}`);
      const reader = r.body.getReader(); const dec = new TextDecoder(); let buf = "";
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let i;
        while ((i = buf.indexOf("\n\n")) >= 0) {
          const block = buf.slice(0, i); buf = buf.slice(i + 2);
          let data = "";
          for (const line of block.split("\n")) if (line.startsWith("data:")) data += line.slice(5).trimStart();
          if (!data) continue;
          let ev; try { ev = JSON.parse(data); } catch (_) { continue; }
          switch (ev.type) {
            case "delta": acc += ev.text || ""; if (!raf) raf = requestAnimationFrame(paint); break;
            case "tool": {
              const c = el("span", "toolchip run"); c.textContent = ev.label || ev.tool; bot.tools.append(c);
              (chipsByTool[ev.tool] = chipsByTool[ev.tool] || []).push(c); scroll(); break;
            }
            case "tool_done": {
              const c = (chipsByTool[ev.tool] || []).find((x) => x.classList.contains("run"));
              if (c) { c.classList.remove("run"); c.classList.add("ok"); }
              break;
            }
            case "canvas": {
              const b = el("button", "toolchip ok"); b.type = "button"; b.dataset.openArtifact = ev.artifact_id; b.dataset.title = ev.title;
              b.textContent = "Canvas: " + ev.title; bot.tools.append(b);
              openArtifact(ev.artifact_id, ev.title, true); break;
            }
            case "notice": bot.bubble.insertBefore(el("div", "notice-inline", esc(ev.text || "")), bot.md); break;
            case "error": acc += (acc ? "\n\n" : "") + "**" + (ev.text || "Error") + "**"; bot.wrap.classList.add("err"); paint(); break;
            case "suggest": setChips(ev.suggestions); break;
            case "done": if (ev.changed) refreshStatus(); bot.wrap.dataset.mode = ev.mode || ""; break;
          }
        }
      }
    } catch (e) {
      if (e.name !== "AbortError") { acc += (acc ? "\n\n" : "") + "**The connection dropped. Try again.**"; bot.wrap.classList.add("err"); }
      else acc += (acc ? "\n\n" : "") + "_Stopped._";
    } finally {
      if (raf) cancelAnimationFrame(raf);
      paint(); bot.md.classList.remove("streaming");
      bot.tools.querySelectorAll(".toolchip.run").forEach((c) => c.classList.replace("run", "ok"));
      if (!bot.tools.children.length) bot.tools.remove();
      ctrl = null; setBusy(false); input.focus();
    }
  }

  // ---------- upload into chat ----------
  plus.addEventListener("click", () => fileIn.click());
  fileIn.addEventListener("change", async () => {
    const f = fileIn.files && fileIn.files[0];
    if (!f) return;
    const w = $("#welcome"); if (w) w.remove();
    const m = el("div", "msg user"); const a = el("div", "attach"); a.textContent = `${f.name} · uploading…`; m.append(a); thread.append(m); scroll();
    const fd = new FormData(); fd.append("file", f);
    setBusy(true);
    let res = null;
    try {
      const r = await fetch("/chat/upload", { method: "POST", body: fd, credentials: "same-origin" });
      if (r.status === 401) { location.href = "/login?next=/"; return; }
      res = await r.json();
    } catch (_) { res = { ok: false, error: "Upload failed. Try again." }; }
    setBusy(false); fileIn.value = "";
    if (!res.ok) {
      a.textContent = `${f.name} · not ingested`;
      const b = botMsg(); b.md.classList.remove("streaming"); b.tools.remove(); b.md.innerHTML = md("**" + (res.error || "Upload failed.") + "**"); b.wrap.classList.add("err"); scroll();
      return;
    }
    a.textContent = `${res.file} · ${res.rows} rows ingested`;
    if (res.artifact_id) openArtifact(res.artifact_id, res.artifact_title, true);
    refreshStatus();
    ask(res.message);
  });
})();
