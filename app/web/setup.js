"use strict";
const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
async function post(path, body) {
  $("msg").textContent = "";
  try {
    const r = await fetch("/api/" + path, {method: "POST", headers: {"Content-Type": "application/json", "X-Kojelauta": "1"}, body: JSON.stringify(body || {})});
    const j = await r.json(); if (!r.ok) throw Error(j.error); return j;
  } catch (e) { $("msg").textContent = e.message; return null; }
}
let drawn = "";
function draw(s) {
  $("port").textContent = s.port; $("live").className = s.on ? "on" : ""; $("title").textContent = s.title; $("detail").textContent = s.detail;
  $("stop").hidden = !s.demo; $("search").disabled = s.search.running; $("search").textContent = s.search.running ? "Searching…" : "Search for games";
  const key = JSON.stringify(s.games); if (key === drawn) return; drawn = key;
  $("games").replaceChildren(...s.games.map(g => {
    const row = el("div", "game"), d = el("div"), [text, folder] = g.detail.split("\n"); d.append(el("b", "", g.title), el("p", "muted", text));
    if (folder) d.append(el("small", "muted", folder));
    row.append(d);
    if (g.button) {
      const b = el("button", g.main ? "btn" : "btn quiet", g.button);
      b.onclick = async () => { b.disabled = true; b.textContent = "Working…"; const r = await post(g.command, {game: g.root}); b.disabled = false; b.textContent = g.button; if (r) draw(r); };
      row.append(b);
    }
    return row;
  }));
}
let stopped = false;
async function poll() {
  if (stopped) return;
  try { draw(await (await fetch("/api/status")).json()); } catch { $("live").className = ""; $("title").textContent = "Kojelauta is not running."; $("detail").textContent = ""; }
  setTimeout(poll, 2000);
}
for (const b of document.querySelectorAll("[data-demo]")) b.onclick = async () => { const r = await post("demo", {game: b.dataset.demo}); if (r) draw(r); };
$("search").onclick = async () => { const r = await post("search"); if (r) draw(r); };
$("add").onsubmit = async e => { e.preventDefault(); const r = await post("addgame", {path: $("path").value}); if (r) { $("path").value = ""; draw(r); } };
$("here").onclick = () => open("/", "_blank");
$("copy").onclick = async e => { await navigator.clipboard.writeText($("opt").textContent); e.target.textContent = "Copied"; setTimeout(() => e.target.textContent = "Copy", 1500); };
$("report").onclick = async e => {
  e.target.disabled = true; const r = await post("report"); e.target.disabled = false; if (!r) return;
  const a = el("a"); a.href = URL.createObjectURL(new Blob([r.text], {type: "text/plain"})); a.download = "kojelauta-car-report.txt"; a.click();
};
$("quit").onclick = async () => { if (await post("quit")) { stopped = true; $("live").className = ""; $("title").textContent = "Kojelauta is stopped."; $("detail").textContent = "You can close this page."; } };
poll();
