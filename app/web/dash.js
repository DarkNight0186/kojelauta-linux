"use strict";
const $ = id => document.getElementById(id);
const NS = "http://www.w3.org/2000/svg";
const START = -135, SWEEP = 270;

/* One round gauge. `labels` are the numbers on the face, `minor` the small ticks between them. */
class Dial {
  constructor(id, o) { this.el = $(id); this.o = o; this.shown = 0; this.target = null; this.build(o.max); }
  build(max) {
    const o = this.o; this.max = max;
    const at = (v, r) => { const a = (START + SWEEP * (v - o.min) / (max - o.min) - 90) * Math.PI / 180; return [100 + r * Math.cos(a), 100 + r * Math.sin(a)]; };
    let s = `<circle class="rim" cx="100" cy="100" r="98"/>`;
    const step = o.step(max), n = Math.round((max - o.min) / step), minor = o.minor;
    for (let i = 0; i <= n * minor; i++) {
      const v = o.min + i * step / minor, big = i % minor === 0;
      const [x1, y1] = at(v, 92), [x2, y2] = at(v, big ? 78 : 85);
      const red = o.red && o.red(v, max) ? " red" : "";
      s += `<line class="tick${red}" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke-width="${big ? 3 : 1.3}"/>`;
      if (big) { const [x, y] = at(v, 63); s += `<text x="${x}" y="${y}" font-size="${o.size}">${o.label(v, max)}</text>`; }
    }
    s += `<text class="unit" x="100" y="${o.unitY || 132}" font-size="${o.unitSize || 12}">${o.unit}</text>
      <text class="val" x="100" y="${o.valY || 164}" font-size="${o.valSize || 26}" font-weight="600"></text>
      <g><path class="needle" d="M97 112 98.8 20h2.4L103 112z"/></g><circle class="hub" cx="100" cy="100" r="10"/>`;
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 200 200"); svg.setAttribute("role", "img"); svg.setAttribute("aria-label", o.name);
    svg.innerHTML = s; this.el.replaceChildren(svg);
    this.needle = svg.querySelector("g"); this.val = svg.querySelector(".val"); this.draw();
  }
  set(v) { this.target = v; this.el.classList.toggle("off", v == null); const t = v == null ? "–" : this.o.show(v); if (this.val.textContent !== t) this.val.textContent = t; }
  step(k) {
    const goal = this.target == null ? this.o.min : Math.min(this.max, Math.max(this.o.min, this.target));
    const d = goal - this.shown; if (Math.abs(d) < 1e-4 * this.max) return;
    this.shown += d * k; this.draw();
  }
  draw() { this.needle.setAttribute("transform", `rotate(${START + SWEEP * (this.shown - this.o.min) / (this.max - this.o.min)} 100 100)`); }
}
const speed = new Dial("speed", {name: "Speed", min: 0, max: 200, step: () => 20, minor: 4, size: 15, label: v => v, unit: "km/h", show: v => Math.round(v)});
const rpm = new Dial("rpm", {name: "Engine speed", min: 0, max: 8000, step: () => 1000, minor: 4, size: 18, label: v => v / 1000, unit: "rpm × 1000", show: v => Math.round(v / 50) * 50, red: (v, m) => v >= (rpmLimit || m) - 500});
var rpmLimit = 7500;
const quarter = {step: m => m / 2, minor: 4, size: 30, unitSize: 22, unitY: 131, valSize: 32, valY: 163};
const fuel = new Dial("fuel", {...quarter, name: "Fuel", min: 0, max: 1, label: () => "", unit: "fuel", show: v => Math.round(v * 100) + "%", red: v => v < .2});
const temp = new Dial("temp", {...quarter, name: "Engine temperature", min: 0, max: 120, label: () => "", unit: "engine", show: v => Math.round(v) + "°C", red: v => v >= 105});
rpm.build(8000);

let last = performance.now();
(function frame(t) {
  const k = 1 - Math.exp(-(t - last) / 70); last = t;
  for (const d of [speed, rpm, fuel, temp]) d.step(Math.max(0, k));
  requestAnimationFrame(frame);
})(last);

function row(name, pct, value, low) {
  const r = document.createElement("div"); r.className = "row" + (pct == null ? " plain" : "") + (low ? " low" : "");
  const a = document.createElement("span"); a.textContent = name; r.append(a);
  if (pct != null) { const b = document.createElement("div"); b.className = "bar"; const i = document.createElement("i"); i.style.width = Math.min(100, Math.max(0, pct)) + "%"; b.append(i); r.append(b); }
  const c = document.createElement("span"); c.textContent = value; r.append(c); return r;
}
const note = t => { const p = document.createElement("p"); p.textContent = t; return p; };

// The program sorts and names everything; the worst part comes first.
function showParts({car, wear, others}) {
  const out = [];
  if (!car) out.push(note("Sit in a car to read its condition."));
  else if (!wear) out.push(note(`The game does not tell the wear of the ${car}.`));
  else out.push(note(`${car}, most worn part first`), ...wear.map(([name, v]) => row(name, v, v + "%", v < 25)));
  if (others) {
    const h = document.createElement("h2"); h.textContent = "Fluids and filters"; h.style.marginTop = "22px";
    out.push(h, ...others.map(([name, text]) => row(name, null, text)));
  }
  $("parts").replaceChildren(...out);
}
let driver = {};
function showDriver(d) {
  driver = d;
  const out = [...(d.needs || []).map(([name, v]) => row(name, v, v + "%", v >= 80)), ...(d.facts || []).map(([name, text]) => row(name, null, text))];
  $("needs").replaceChildren(...(out.length ? out : [note("Load a save to see how you are doing.")]));
  $("clock").textContent = d.clock;
}
function wait(title, text) { $("wait").hidden = !title; if (title) { $("waitTitle").textContent = title; $("waitText").textContent = text; } }

let game = null, carName = null, tab = "drive", state = null;
function overlay() {
  if (!state) return;
  if (!state.live) wait("Waiting for the game", "Start My Summer Car or My Winter Car and load your save.");
  else if (tab === "drive" && !state.car) wait("Not in a car", "Get in the driver's seat and the gauges wake up.");
  else wait();
}
let version = null;
function update(s) {
  if (version && s.v !== version) return location.reload(); // the program was updated
  version = s.v; state = s;
  if (s.game && s.game !== game) { game = s.game; document.documentElement.dataset.game = game; document.querySelector("meta[name=theme-color]").content = getComputedStyle(document.body).backgroundColor; }
  const c = s.car || {};
  if (c.name !== carName) { carName = c.name; $("car").textContent = c.name || ""; if (speed.max !== 200) speed.build(200); }
  if (c.speed > 200 && speed.max < 280) speed.build(280);
  if (c.max > 500) { const m = Math.ceil((c.max + 1) / 1000) * 1000; if (c.max !== rpmLimit || m !== rpm.max) { rpmLimit = c.max; rpm.build(m); } }
  speed.set(c.speed ?? null); rpm.set(c.rpm ?? null); temp.set(c.temp ?? null);
  fuel.set(c.fuel ?? null);
  $("gear").textContent = c.gear ?? "–";
  if (s.driver) showDriver(s.driver);
  if (s.parts) showParts(s.parts);
  $("belt").hidden = !(c.name && driver.belt === false);
  overlay();
}
document.querySelector("nav").addEventListener("click", e => {
  const b = e.target.closest("button"); if (!b) return; tab = b.dataset.v;
  for (const x of document.querySelectorAll("nav button")) { x.setAttribute("aria-selected", x === b); $(x.dataset.v).hidden = x !== b; }
  overlay();
});
function connect() {
  const es = new EventSource("/live");
  es.onmessage = e => update(JSON.parse(e.data));
  es.onerror = () => { state = null; wait("Lost the PC", "Check that Kojelauta is running and your phone is on the same Wi-Fi. If this stays, scan the QR code again."); if (es.readyState === 2) setTimeout(connect, 3000); };
}
if (location.search) history.replaceState(null, "", "/");
connect();
