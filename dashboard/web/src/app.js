import { $, act, ago, api, busy, button, el, icon, live, mode, power, put, refresh, size, toast, toggle } from "./lib.js";
import { pages } from "./pages.js";
import { sample } from "./sample.js";

const nav = [
  ["", "Overview", "layout-dashboard", "uptime graphs cpu memory status"], ["console", "Console", "square-terminal", "command chat live lag"], ["logs", "Logs", "scroll-text", "errors problems crash reports"],
  null,
  ["players", "Players", "users", "whitelist ban op operator kick"], ["mods", "Mods", "package", "modrinth installer exe dmg fabric update"], ["worlds", "Worlds", "globe", "seed import regenerate map chunky"], ["properties", "Properties", "sliders-horizontal", "settings difficulty motd max players view distance pvp"],
  null,
  ["files", "Files", "folder", "upload edit config"], ["backups", "Backups", "archive-restore", "restore undo"],
];
const words = {
  running: ["Running", "green"], starting: ["Starting", "amber"], stopping: ["Stopping", "amber"], stopped: ["Stopped", ""], crashed: ["Crashed", "red"],
  silent: ["Not answering", "red"], missing: ["Not installed", "red"], unknown: ["Checking", ""], away: ["Can't be reached", "red"],
};
// Who made this. It stands at the bottom of every page.
const by = () => el("footer", { class: "by" }, "Built by ", el("a", { href: "https://github.com/vihAan02", target: "_blank", rel: "noreferrer" }, "Vihaan"));
// The demo on GitHub Pages is this same page, and never asks for a server.
const demo = "demo" in document.documentElement.dataset;
let shell, tick, route = "", timer, fails = 0, opSeen = 0, why = null;

// When this browser last heard from the server, kept so that a page opened
// while the machine is off can still say so.
const seen = { at: 0, place: "" };
try { Object.assign(seen, JSON.parse(localStorage.getItem("seen"))); } catch { /* it's only a hint */ }
function heard(s) {
  if (Date.now() - seen.at < 15_000 && seen.place === s.place) return;
  seen.at = Date.now(); seen.place = s.place;
  try { localStorage.setItem("seen", JSON.stringify(seen)); } catch { /* full or switched off */ }
}
function missing() {
  if (why.here) return "This device is offline, so the page can't check on your server.";
  if (why.reload) return "Vercel wants you to sign in again.";
  if (!why.offline) return why.message;
  const last = seen.at ? ` It was last seen ${ago(seen.at)}.` : "";
  if (seen.place === "google") return `Your server can't be reached.${last} Look at it on Google Cloud's VM instances page. If it's stopped, start it, and this page catches up by itself. If its external IP has changed, the page needs a new link.`;
  return seen.at ? `Your server can't be reached. It may be off, restarting or offline.${last}` : "Your server can't be reached yet. Check that the machine is on, and that its firewall lets TCP port 8443 in.";
}

// ---- sign in ----
function signIn() {
  clearTimeout(timer); shell = tick = null; live.s = null;
  const pass = el("input", { type: "password", id: "pass", name: "password", autocomplete: "current-password", required: true }), err = el("p", { class: "err", role: "alert" }), go = el("button", { class: "main" }, "Open the dashboard");
  document.title = "Minecraft server";
  put($("#app"), el("div", { class: "login" }, el("form", { onsubmit: async (e) => {
    e.preventDefault(); go.disabled = true; err.textContent = "";
    try { await api("/login", { password: pass.value }); begin(); } catch (x) { err.textContent = x.message; pass.select(); }
    go.disabled = false;
  } }, el("img", { src: "logo.svg", width: 56, height: 56, alt: "" }), el("h1", {}, "Your Minecraft server"), el("label", { for: "pass", class: "soft" }, "Dashboard password"), pass, go, err), by()));
  pass.focus();
}
mode.out = signIn;

// ---- the frame ----
function frame() {
  const find = el("input", { placeholder: "Find", "aria-label": "Find a page", oninput: () => { const q = find.value.trim().toLowerCase(); for (const a of links) a.hidden = !!q && !(a.textContent + " " + a.dataset.words).toLowerCase().includes(q); }, onkeydown: (e) => {
    const first = links.find((a) => !a.hidden);
    if (e.key === "Enter" && first) { location.hash = first.hash; find.blur(); }
    if (e.key === "Enter" || e.key === "Escape") { find.value = ""; for (const a of links) a.hidden = false; }
  } });
  const links = nav.filter(Boolean).map(([k, label, i, more]) => { const a = el("a", { href: "#/" + k, "data-words": more }, icon(i), label); a.dataset.key = k; return a; });
  const list = [...links];
  shell = {
    links, find, h1: el("h1"), dot: el("span", { class: "dot" }), word: el("span", { class: "word" }), names: [el("span"), el("span")], tip: el("div", { class: "tip", hidden: true }), bar: el("div", { hidden: true }), main: el("main", { tabindex: -1 }),
    power: toggle("Server power", false, async (on, box) => { box.checked = !on; box.disabled = true; await power(on ? "start" : "stop"); paint(); }, "power"),
  };
  const menu = button(icon("menu"), () => $(".shell").classList.toggle("open"), { class: "menu", "aria-label": "Menu" });
  put($("#app"), el("div", { class: "shell", onclick: (e) => { if (e.target === e.currentTarget) e.currentTarget.classList.remove("open"); } },
    el("div", { class: "side" },
      el("a", { class: "who", href: "#/" }, el("img", { src: "logo.svg", width: 24, height: 24, alt: "" }), shell.names[0]),
      el("div", { class: "find" }, icon("search"), find, el("kbd", { "aria-hidden": "true" }, "F")),
      el("nav", { "aria-label": "Pages" }, nav.map((n) => (n ? list.shift() : el("hr")))),
      shell.tip,
      el("div", { class: "me" }, el("span", { class: "grow soft" }, demo ? "Demo" : mode.sample ? "Not connected" : "Signed in"), !mode.sample && button("Sign out", async () => { await api("/logout", {}).catch(() => {}); signIn(); }, { class: "bare" }))),
    el("div", {},
      el("header", { class: "top" }, menu, el("div", { class: "crumb" }, el("img", { src: "logo.svg", width: 20, height: 20, alt: "" }), shell.names[1]), shell.h1, el("div", { class: "ctl" }, shell.dot, shell.word, shell.power)),
      shell.main, by())));
}

function open() {
  if (!shell) return;
  const [key, ...rest] = decodeURIComponent(location.hash.replace(/^#\/?/, "")).split("/");
  const n = nav.find((x) => x && x[0] === key) || nav[0];
  route = n[0];
  $(".shell").classList.remove("open");
  shell.h1.textContent = n[1];
  for (const a of shell.links) a.dataset.key === route ? a.setAttribute("aria-current", "page") : a.removeAttribute("aria-current");
  const box = el("div", { class: "page" });
  put(shell.main, shell.bar, box);
  shell.main.className = ["console", "logs"].includes(route) ? "fill" : "";
  tick = pages[route](box, rest.join("/"));
  scrollTo(0, 0);
  paint(); refresh.now();
}

function paint() {
  if (!shell) return;
  const s = live.s, v = s?.server, phase = fails > 1 ? "away" : s?.phase || "unknown", [word, tone] = words[phase];
  const name = v?.name || "Minecraft server";
  for (const n of shell.names) n.textContent = name;
  document.title = `${shell.h1.textContent} · ${name}`;
  shell.dot.className = "dot " + tone; shell.word.textContent = word;
  shell.power.checked = ["running", "starting", "silent"].includes(phase);
  shell.power.disabled = !s || ["stopping", "missing", "unknown", "away"].includes(phase) || busy(s);

  const notes = [], note = (tone, text, ...extra) => notes.push(el("div", { class: "note " + tone }, el("p", {}, text), extra));
  if (mode.sample) note("blue", demo ? "This is a demo. Look around and press anything: the players, numbers and files are made up, and nothing is changed." : "Sample data. Your server isn't connected yet, so the players, numbers and files here are made up.", demo && el("a", { class: "btn", href: "../" }, "About FreeMC"));
  if (fails > 1) note("red", missing(), why.reload ? button("Reload", () => location.reload()) : button("Try now", poll));
  else if (s && !v) note("red", "The part of the helper that handles files isn't answering. Starting and stopping still work.");
  else if (s) {
    if (phase === "crashed") note("red", v.lastError ? "The server crashed. Its last error was: " + v.lastError : "The server crashed.", el("a", { class: "btn", href: "#/logs" }, "Open logs"));
    if (!v.eula && v.installed) note("amber", "Minecraft's EULA hasn't been accepted on the server yet, so it can't start.");
    if ((v.modsChanged || v.pending) && phase === "running") note("amber", v.modsChanged ? "The mods changed. Press Install on the Mods page to use them, and to send them to your friends." : "The properties changed. Restart the server to use the new ones.", v.modsChanged ? route !== "mods" && el("a", { class: "btn", href: "#/mods" }, "Open Mods") : button("Restart", () => power("restart")));
    if (v.lagHour > 3 && route === "") note("amber", `The server fell behind ${v.lagHour} times in the last hour. A lower view distance or fewer mods can help.`);
    if (v.diskTotal && v.diskFree < v.diskTotal * 0.08) note("red", `Only ${size(v.diskFree)} of disk space is left. Backups may start to fail.`);
    if (v.restore && !v.restore.undone) note("", `${v.restore.scope === "all" ? "Everything" : "The world"} was restored from ${v.restore.name}.`, button("Undo restore", () => act("/undo")));
  }
  const key = notes.map((n) => n.textContent).join("|");
  if (shell.bar.dataset.key !== key) { shell.bar.dataset.key = key; put(shell.bar, notes); shell.bar.className = "page"; shell.bar.hidden = !notes.length; }

  const op = s?.op, job = op && !op.done ? op.step : s?.backingUp ? "Backing up the world" : s?.building ? "Making the new installer" : "";
  shell.tip.hidden = !job;
  if (job) put(shell.tip, el("b", {}, "Working on it"), el("p", { role: "status" }, job));
  if (op?.done && op.id > opSeen) {
    if (opSeen) toast(op.error || { restore: "The backup is restored.", undo: "The restore is undone.", world: "The world is switched.", renew: v?.noWorld ? "The old world is set aside. The server makes the new one when it starts." : "The new world is ready. The old one is on the Worlds page.", backup: "The backup is done." }[op.kind] || "Done.", !!op.error);
    // Something that went wrong halfway can have changed the lists too.
    opSeen = op.id; tick?.again?.();
  }
  tick?.(s);
}

// ---- keeping it live ----
async function poll() {
  clearTimeout(timer);
  if (!shell || document.hidden) return;
  const mine = shell;
  try {
    const s = await api(`/poll?after=${live.last}&boot=${encodeURIComponent(live.boot)}`);
    if (mine !== shell) return;
    if (s.log && s.log.boot !== live.boot) { live.boot = s.log.boot; live.lines = []; live.last = 0; live.fresh = true; }
    // Two looks can overlap, and then both bring the same lines.
    for (const l of s.log?.lines || []) if (l.n > live.last) { live.lines.push(l); live.last = l.n; }
    if (live.lines.length > 3000) live.lines.splice(0, 1000);
    opSeen ||= s.op?.done ? s.op.id : opSeen || 1;
    live.s = s; heard(s);
    const back = fails > 1; fails = 0;
    // Fill in whatever couldn't be loaded while the server was away.
    if (back && [...shell.main.querySelectorAll(".empty")].some((x) => "retry" in x.dataset || x.textContent === "Loading")) return open();
  } catch (e) {
    if (mine !== shell) return;
    fails++; why = e;
  }
  paint();
  timer = setTimeout(poll, fails > 6 ? 20_000 : fails ? 5000 : route === "console" || busy(live.s) || ["starting", "stopping"].includes(live.s?.phase) ? 1000 : 4000);
}
refresh.now = poll;
addEventListener("visibilitychange", poll);
addEventListener("hashchange", open);
addEventListener("keydown", (e) => { if (e.key === "f" && shell && !e.ctrlKey && !e.metaKey && !e.altKey && !e.target.closest?.("input, textarea, select, dialog")) { e.preventDefault(); $(".shell").classList.add("open"); shell.find.focus(); } });

async function begin() {
  if (demo) mode.sample = sample;
  else try { await api("/poll?after=0"); } catch (e) {
    if (e.setup) mode.sample = sample;
    else if (e.status === 401) return signIn();
    else if (e.offline || e.here || e.stale || e.reload) { fails = 2; why = e; }
  }
  live.boot = ""; live.last = 0; live.lines = []; opSeen = 0;
  frame(); open();
}
begin();
