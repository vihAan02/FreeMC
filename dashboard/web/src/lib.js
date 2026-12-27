import icons from "./icons.js";

export const $ = (s) => document.querySelector(s);

// Builds an element. Text always goes in as text, so nothing a player, a mod
// or a file says can become part of the page.
export function el(tag, props, ...kids) {
  const e = document.createElement(tag);
  const { value, ...rest } = props || {};
  for (const [k, v] of Object.entries(rest)) {
    if (v == null || v === false) continue;
    if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k === "class") e.className = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  e.append(...kids.flat(9).filter((k) => k != null && k !== false));
  if (value != null) e.value = value;
  return e;
}
export function svg(tag, attrs, ...kids) {
  const e = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}
export const icon = (n) => svg("svg", { class: "i", viewBox: "0 0 24 24", "aria-hidden": "true" }, ...(icons[n] || []).map(([t, a]) => svg(t, a)));
export const button = (label, onclick, props = {}) => el("button", { type: "button", onclick, ...props }, label);
export const put = (box, ...kids) => { box.replaceChildren(...kids.flat(9).filter(Boolean)); return box; };

// ---- words for numbers ----
export const size = (n) => { const u = ["B", "KB", "MB", "GB", "TB"]; let i = 0; while (n >= 1000 && i < 4) { n /= 1000; i++; } return (n < 10 && i ? n.toFixed(1) : Math.round(n)) + " " + u[i]; };
export const many = (n, one, more = one + "s") => `${n.toLocaleString()} ${n === 1 ? one : more}`;
export const clock = (t) => new Date(t).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
export const day = (t) => new Date(t).toLocaleDateString([], { month: "short", day: "numeric", ...(new Date(t).getFullYear() !== new Date().getFullYear() && { year: "numeric" }) });
export const when = (t) => `${day(t)}, ${clock(t)}`;
export function span(ms) { const m = Math.floor(ms / 6e4); return m < 1 ? "under a minute" : m < 60 ? many(m, "minute") : m < 2880 ? many(Math.floor(m / 60), "hour") : many(Math.floor(m / 1440), "day"); }
export const ago = (t) => { const ms = Date.now() - new Date(t); return ms < 6e4 ? "just now" : ms < 6048e5 ? span(ms) + " ago" : day(t); };

// What the server last said about itself, and the console so far.
export const live = { s: null, lines: [], boot: "", last: 0 };
export const busy = (s) => !!s?.op && !s.op.done;

// ---- talking to the server ----
export const mode = { sample: null, out: () => {} };
export async function api(path, body, method = body === undefined ? "GET" : "POST") {
  if (mode.sample) return mode.sample(path, body);
  const raw = body instanceof Blob;
  let r, data;
  try {
    // These three are answered on Vercel itself. The rest goes to the server.
    r = await fetch(["/publish", "/reach", "/heads"].includes(path.split("?")[0]) ? "/api" + path : "/api/relay?to=" + encodeURIComponent(path), { method, headers: method === "GET" ? {} : { "X-Mcdash": "1", "Content-Type": raw ? "application/octet-stream" : "application/json" }, body: method === "GET" ? undefined : raw ? body : JSON.stringify(body), redirect: "manual" });
  } catch {
    throw Object.assign(new Error("This device seems to be offline."), { here: true });
  }
  // Vercel asks for its own sign-in again now and then, on a page of its own.
  if (r.type === "opaqueredirect") throw Object.assign(new Error("Reload the page to sign in again."), { reload: true });
  try { data = await r.json(); } catch {
    // The helper doesn't know that path, so it's from before this page.
    if (r.status === 404) throw Object.assign(new Error("The helper on your server is older than this page and can't do this yet. Update it once, as the dashboard's README says."), { status: 404, old: true });
    throw Object.assign(new Error("Reload the page to sign in again."), { status: r.status, reload: r.status === 401 || r.status === 403 });
  }
  if (r.ok) return data;
  if (r.status === 401 && path !== "/login") mode.out();
  throw Object.assign(new Error(data.error || "That didn't work."), { status: r.status, ask: data.ask, offline: data.offline, stale: data.stale, setup: data.setup, key: data.key, old: data.old });
}
export const refresh = { now: () => {} };

// act sends a change. When the server wants a yes first, it answers with the
// question, and the same change goes again with what was agreed to.
export async function act(path, body = {}, said) {
  let send = body;
  for (;;) {
    try {
      const r = await api(path, send);
      if (r?.message || said) toast(r?.message || said);
      refresh.now();
      return r || {};
    } catch (e) {
      if (!e.ask) { toast(e.message, true); return null; }
      const yes = await ask(e.ask);
      if (!yes) return null;
      send = { ...body, ...yes, confirm: e.ask.token };
    }
  }
}
export const outside = (label, href, props = {}) => el("a", { class: "btn", href, target: "_blank", rel: "noreferrer", ...props }, label);
export function download(path, name) {
  if (mode.sample) return toast("This is sample data, so there's nothing to download.");
  el("a", { href: `/api/relay?to=${encodeURIComponent(path)}&as=${encodeURIComponent(name)}`, download: name }).click();
}
// A file goes up in pieces small enough for Vercel to pass on.
export async function upload(file, say) {
  if (mode.sample) throw new Error("This is sample data, so nothing was uploaded.");
  const id = [...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, "0")).join("");
  for (let at = 0; at < file.size || at === 0; at += 4e6) {
    say?.(file.size ? at / file.size : 0);
    await api(`/upload?id=${id}&offset=${at}`, file.slice(at, at + 4e6));
  }
  return id;
}

// ---- dialogs and messages ----
let hush;
export function toast(text, bad) {
  const t = $("#toast");
  t.textContent = text; t.className = bad ? "red" : ""; t.hidden = false;
  // A long one stays longer. It may say what to type into the console.
  clearTimeout(hush); hush = setTimeout(() => (t.hidden = true), Math.max(bad ? 8000 : 4500, text.length * 90));
}
// There is one box for questions, so they wait for each other. An upload can
// have one while something else is being filled in.
let asked = Promise.resolve();
export const ask = (q) => (asked = asked.then(() => question(q)));
// A field can have a hint under it, and the box a note under everything. An
// option is a value, or a value and the words to show for it.
function question({ title, body, action, danger, options, fields, note }) {
  const d = $("#ask");
  return new Promise((done) => {
    let said = null;
    const inputs = (fields || []).map((f) => {
      const on = { name: f.name, "aria-describedby": f.hint ? "hint-" + f.name : null };
      return [f, f.options ? el("select", { ...on, value: f.value }, f.options.map((o) => [o].flat()).map(([v, words = v]) => el("option", { value: v }, words))) : el("input", { ...on, value: f.value || "", placeholder: f.placeholder, required: !f.optional, maxlength: f.max || 200, autocomplete: "off" })];
    });
    const picks = (options || []).map((o, i) => el("label", { class: "opt" }, el("input", { type: "radio", name: "scope", value: o.value, checked: !i }), el("span", {}, el("b", {}, o.label), el("small", {}, o.hint))));
    const cancel = button("Cancel", () => d.close());
    const f = el("form", { onsubmit: (e) => { e.preventDefault(); said = Object.fromEntries(new FormData(f)); d.close(); } },
      el("div", { class: "body" }, el("h2", { id: "asks" }, title), body && el("p", { class: "soft" }, body), inputs.map(([x, i]) => el("div", {}, el("label", {}, x.label, i), x.hint && el("small", { id: "hint-" + x.name }, x.hint))), picks, note && el("p", { class: "soft" }, note)),
      el("footer", {}, cancel, el("button", { class: danger ? "danger" : "main" }, action)));
    d.onclose = () => done(said);
    put(d, f); d.showModal();
    (inputs[0]?.[1] || cancel).focus();
  });
}

// ---- a new world ----
// A helper from before all this doesn't say whether there's a world, and it
// can't make one again or tell Chunky anything.
export const oldHelper = () => !!live.s?.server && live.s.server.noWorld === undefined;
// Wherever a world is about to be made, the same is asked: a seed, and whether
// Chunky makes the map ahead of time.
export async function askWorld({ fields = [], seed, ...q }) {
  fields = [...fields, { name: "seed", label: "Seed", value: seed, hint: "Leave it empty for a random one.", optional: true, max: 100 }];
  if (oldHelper()) return ask({ ...q, fields });
  let chunky;
  try { chunky = (await api("/mods")).filter((m) => m.id === "chunky"); } catch (e) { toast(e.message, true); return null; }
  if (chunky.some((m) => m.enabled)) {
    const f = await ask({ ...q, fields: [...fields, { name: "ahead", label: "Make the map ahead with Chunky", value: "3000", options: [["0", "No"], ["1000", "1,000 blocks each way"], ["3000", "3,000 blocks each way (recommended)"], ["5000", "5,000 blocks each way"]], hint: "Less lag when people explore. The server works hard until it's done." }] });
    return f && { ...f, ahead: +f.ahead };
  }
  const mods = el("a", { href: "#/mods", onclick: () => $("#ask").close() }, el("u", {}, "Mods page"));
  return ask({ ...q, fields, note: ["It's best to ", chunky.length ? "switch Chunky on" : "add Chunky", " first, on the ", mods, ". It makes the map ahead of time, so there's less lag when people explore."] });
}
// Every switch and button that starts, stops or restarts the server comes
// through here. A start makes the world that's set, if it isn't there yet.
export async function power(action, said) {
  const v = live.s?.server;
  if (action === "stop" || !v?.noWorld || !v.eula) return act("/power", { action }, said);
  let seed;
  try { seed = (await api("/props")).find((p) => p.key === "level-seed")?.value; } catch (e) { toast(e.message, true); return null; }
  const f = await askWorld({ title: "Start with a new world", body: "There's no world to open yet, so the server makes one when it starts.", action: action === "start" ? "Start server" : "Restart", seed });
  if (!f) return null;
  // Only a start takes the seed along, so a restart is a stop first.
  if (action === "restart") {
    if (!(await act("/power", { action: "stop" }, said))) return null;
    if ((await settled()) !== "stopped") { toast("The server didn't stop, so there's no new world yet.", true); return null; }
  }
  return act("/power", { action: "start", ...f }, said);
}
export const pause = (ms) => new Promise((r) => setTimeout(r, ms));
// settled waits for the running job and gives what the server does after it.
async function settled() {
  for (const end = Date.now() + 5 * 6e4; Date.now() < end; ) {
    await pause(1000);
    try { const s = await api(`/poll?after=${live.last}&boot=${encodeURIComponent(live.boot)}`); if (!busy(s)) return s.phase; } catch { /* it can answer again in a moment */ }
  }
}

// ---- pieces the pages share ----
export const card = (title, actions, ...kids) => el("section", { class: "card" }, title && el("header", {}, el("h2", {}, title), actions), ...kids);
export const empty = (t) => el("p", { class: "empty" }, t);
export const chip = (t, tone = "") => el("span", { class: "chip " + tone }, t);
export const rows = (list, none) => (list.length ? el("ul", { class: "rows" }, list) : empty(none));
export const row = (lead, title, small, actions, cls) => el("li", { class: cls }, lead, el("div", { class: "what" }, el("b", { class: "wrap" }, title), small && el("small", {}, small)), el("div", { class: "do" }, actions));
export function seg(options, value, pick) {
  const box = el("div", { class: "seg", role: "group" }, options.map(([v, label]) => button(label, (e) => { for (const b of box.children) b.setAttribute("aria-pressed", b === e.currentTarget); pick(v); }, { "aria-pressed": String(v === value) })));
  return box;
}
export const toggle = (label, on, change, cls = "") => el("input", { type: "checkbox", role: "switch", class: "switch " + cls, "aria-label": label, checked: on, onchange: (e) => change(e.target.checked, e.target) });
export const pickFile = (label, accept, got, multiple) => el("label", { class: "btn" }, icon("upload"), label, el("input", { type: "file", accept, multiple, "aria-label": label, onchange: async (e) => { const i = e.target, all = [...i.files]; i.value = ""; i.disabled = true; try { for (const [n, f] of all.entries()) await got(f, n + 1, all.length); } finally { i.disabled = false; } } }));
// load fills a box from the server, unless the person has moved on by then.
export async function load(box, path, draw) {
  if (!box.childElementCount) put(box, empty("Loading"));
  try { const d = await api(path); if (box.isConnected) put(box, draw(d)); } catch (e) { if (box.isConnected && e.status !== 401) { const why = empty(e.message); if (e.offline || e.here) why.dataset.retry = ""; put(box, why); } }
}

// The heads of players, by name. Several faces are drawn at once, so their
// names go out together. One that couldn't be fetched is tried again later.
const heads = new Map(), HEAD = { x: 0, y: 0, width: 7, height: 7 };
let asking;
function head(s, name) {
  const n = name.toLowerCase();
  if (mode.sample || !/^[a-z0-9_]{1,16}$/.test(n)) return;
  const h = heads.get(n) || { until: 0, wait: new Set() };
  heads.set(n, h);
  if (h.pic) wear(s, h.pic);
  if (h.until > Date.now()) return;
  h.wait.add(s);
  asking ||= setTimeout(fetchHeads, 30);
}
const wear = (s, pic) => { s.querySelectorAll("path, image").forEach((e) => e.remove()); s.prepend(svg("image", { ...HEAD, href: pic })); };
async function fetchHeads() {
  const some = [...heads].filter(([, h]) => h.wait.size).slice(0, 60);
  let got = {};
  try { got = (await api("/heads?names=" + some.map(([n]) => n).join(","))).heads || {}; } catch {}
  await Promise.all(some.map(async ([n, h]) => {
    h.until = Date.now() + (n in got ? 36e5 : 3e5);
    if (got[n]) try { h.pic = await cutHead("data:image/png;base64," + got[n]); } catch {}
    if (h.pic) for (const s of h.wait) wear(s, h.pic);
    h.wait.clear();
  }));
  asking = [...heads.values()].some((h) => h.wait.size) ? setTimeout(fetchHeads, 30) : 0;
}
// cutHead takes the face out of a skin and puts the hat over it. In an old
// skin the hat can be one solid colour, which the game doesn't show either.
async function cutHead(skin) {
  const i = new Image(); i.src = skin; await i.decode();
  const c = el("canvas", { width: 8, height: 8 }), g = c.getContext("2d", { willReadFrequently: true });
  g.drawImage(i, 40, 8, 8, 8, 0, 0, 8, 8);
  const hat = g.getImageData(0, 0, 8, 8).data.some((v, at) => at % 4 === 3 && v < 128);
  g.clearRect(0, 0, 8, 8); g.drawImage(i, 8, 8, 8, 8, 0, 0, 8, 8);
  if (hat || i.height === 64) g.drawImage(i, 40, 8, 8, 8, 0, 0, 8, 8);
  return c.toDataURL();
}

// A player's head. Until it's here, or when there's none, it's a small
// mirrored pattern made from the name.
export function face(name, small) {
  let h = 2166136261;
  for (const c of name) h = Math.imul(h ^ c.codePointAt(0), 16777619) >>> 0;
  const hue = h % 360, s = svg("svg", { class: "face" + (small ? " s" : ""), viewBox: "0 0 7 7", "shape-rendering": "crispEdges", "aria-hidden": "true" }, svg("path", { d: "M0 0h7v7H0z", fill: `hsl(${hue} 35% 22%)` }));
  for (let y = 0; y < 5; y++) for (let x = 0; x < 3; x++) { h = Math.imul(h ^ (h >>> 13), 1540483477) >>> 0; if (h & 64) for (const c of new Set([x, 4 - x])) s.append(svg("path", { d: `M${c + 1} ${y + 1}h1v1h-1z`, fill: `hsl(${hue} 65% 65%)` })); }
  head(s, name);
  return s;
}

// ---- graphs ----
export function chart(points, key, { top, show, step }) {
  const W = 600, H = 120, n = points.length, y = (v) => H - 2 - (v / top) * (H - 8), x = (i) => (i / Math.max(1, n - 1)) * W;
  const runs = []; let run = null;
  points.forEach((p, i) => { if (p[key] == null) run = null; else { if (!run) runs.push((run = [])); run.push([x(i), y(p[key])]); } });
  const flat = { "vector-effect": "non-scaling-stroke" }, line = (r) => r.map(([a, b], i) => (i ? "L" : "M") + a.toFixed(1) + " " + b.toFixed(1)).join("") + (r.length === 1 ? "h1" : "");
  const pic = svg("svg", { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: "none", "aria-hidden": "true" },
    ...[0, 0.5, 1].map((f) => svg("line", { x1: 0, x2: W, y1: y(top * f), y2: y(top * f), ...flat })),
    ...runs.map((r) => svg("path", { d: line(r) + `V${H - 2}H${r[0][0].toFixed(1)}z`, fill: "#3987e5", "fill-opacity": ".14" })),
    ...runs.map((r) => svg("path", { d: line(r), fill: "none", stroke: "#3987e5", "stroke-width": 2, "stroke-linejoin": "round", "stroke-linecap": "round", ...flat })));
  const at = svg("line", { y1: 0, y2: H, class: "at", ...flat }), hint = el("div", { class: "hint", hidden: true });
  const known = points.filter((p) => p[key] != null), stamp = (p) => (step < 86400 ? when(p.t * 1000) : day(p.t * 1000));
  const box = el("div", { class: "chart", tabindex: 0, role: "img", "aria-label": known.length ? `From ${stamp(known[0])} to ${stamp(known.at(-1))}. Highest ${show(Math.max(...known.map((p) => p[key])))}, latest ${show(known.at(-1)[key])}.` : "No record yet." }, pic, hint);
  let i = n - 1;
  const point = () => {
    const p = points[i], b = box.clientWidth;
    at.setAttribute("x1", x(i)); at.setAttribute("x2", x(i)); pic.append(at);
    put(hint, el("b", {}, p[key] == null ? "No record" : show(p[key])), " ", el("span", { class: "soft" }, stamp(p)));
    hint.hidden = false; hint.style.left = Math.max(0, Math.min(b - hint.offsetWidth, (x(i) / W) * b - hint.offsetWidth / 2)) + "px";
  };
  const away = () => { hint.hidden = true; at.remove(); };
  box.addEventListener("pointermove", (e) => { const r = box.getBoundingClientRect(); i = Math.max(0, Math.min(n - 1, Math.round(((e.clientX - r.left) / r.width) * (n - 1)))); point(); });
  box.addEventListener("keydown", (e) => { const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key]; if (d) { e.preventDefault(); i = Math.max(0, Math.min(n - 1, i + d)); point(); } });
  box.addEventListener("pointerleave", away); box.addEventListener("blur", away);
  return box;
}
export const pct = (u) => (u == null ? "No record" : u === 1 ? "100%" : (Math.floor(u * 1e4) / 100).toFixed(2) + "%");
export function bars({ points, step }) {
  // A phone has room for half as many.
  if (points.length > 60 && matchMedia("(max-width: 800px)").matches) points = points.filter((_, i) => i % 2 === 0).map((p, i) => { const q = points[i * 2 + 1]; return { t: p.t, off: (p.off || 0) + (q?.off || 0), up: q?.up == null ? p.up : p.up == null ? q.up : (p.up + q.up) / 2 }; });
  const hint = el("div", { class: "hint", hidden: true }), row = el("div", { class: "bars" }, points.map((p) => el("i", { class: p.up == null ? "" : p.up >= 0.995 ? "up" : p.up > 0.02 ? "part" : "down" })));
  const box = el("div", { class: "chart low" }, row, hint);
  box.addEventListener("pointermove", (e) => {
    const r = box.getBoundingClientRect(), p = points[Math.max(0, Math.min(points.length - 1, Math.floor(((e.clientX - r.left) / r.width) * points.length)))];
    put(hint, el("b", {}, p.up == null ? "No record" : "Up " + pct(p.up)), p.off ? ` The machine was off for ${span(p.off * 1000)}` : "", " ", el("span", { class: "soft" }, step < 86400 ? when(p.t * 1000) : day(p.t * 1000)));
    hint.hidden = false; hint.style.left = Math.max(0, Math.min(r.width - hint.offsetWidth, e.clientX - r.left - hint.offsetWidth / 2)) + "px";
  });
  box.addEventListener("pointerleave", () => (hint.hidden = true));
  return box;
}
