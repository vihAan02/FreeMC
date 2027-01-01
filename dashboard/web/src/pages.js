import { act, ago, api, ask, askWorld, bars, busy, button, card, chart, chip, clock, day, download, el, empty, face, icon, live, load, many, oldHelper, outside, pause, pct, pickFile, power, put, refresh, row, rows, seg, size, span, toast, toggle, upload, when } from "./lib.js";

export const pages = {};
const link = (label, to, i) => el("a", { class: "btn", href: "#/" + to }, i, label);
const up = (s) => ["running", "silent"].includes(s?.phase);
// again re-reads a page's lists after a change went through.
const doing = (f, again) => async (e) => { const b = e.currentTarget; b.disabled = true; try { if (await f()) again?.(); } finally { b.disabled = false; } };
const send = async (file, box, rest) => { try { const id = await upload(file, (p) => (box.textContent = `${file.name}: ${Math.round(p * 100)}%`)); box.textContent = ""; return await rest(id); } catch (e) { box.textContent = ""; toast(e.message, true); } };

// ---- Overview ----
let range = "24h", table = false;
pages[""] = (page) => {
  const seats = el("div", { class: "seats" }), count = el("h3"), facts = el("dl"), last = el("a", { class: "last", href: "#/console" }), restart = button([icon("rotate-cw"), "Restart"], doing(() => power("restart")));
  const grid = el("div", { class: "three" }), disk = el("div", { class: "body" });
  put(page,
    card("Server", [link("Console", "console"), link("Logs", "logs"), restart],
      el("div", { class: "hero" }, el("div", { class: "grow page" }, count, seats), facts),
      el("footer", {}, icon("chevron-right"), last)),
    el("div", { class: "state" }, el("h2", { class: "grow" }, "Monitoring"), button("Table", (e) => { table = !table; e.currentTarget.setAttribute("aria-pressed", table); draw(); }, { "aria-pressed": String(table) }),
      seg([["1h", "1h"], ["24h", "24h"], ["7d", "7d"], ["30d", "30d"], ["90d", "90d"]], range, (v) => { range = v; draw(); })),
    grid);
  const metric = (title, num, small, graph, h, cls = "") => el("section", { class: "card metric " + cls }, el("div", { class: "body" }, el("h2", { class: "soft" }, title), el("p", { class: "num" }, num, el("small", {}, small)), graph, h && el("p", { class: "ends" }, el("span", {}, h.step < 900 ? clock(h.points[0].t * 1000) : when(h.points[0].t * 1000)), el("span", {}, "Now"))));
  const draw = () => load(grid, "/history?range=" + range, (h) => {
    const now = (k) => h.points.findLast((p) => p[k] != null)?.[k], peak = (k) => Math.max(0, ...h.points.map((p) => p[k] ?? 0)), show = (k) => (now(k) == null ? "No record" : Math.round(now(k)) + "%");
    const seatsMax = live.s?.server?.players.max || 5, most = Math.max(seatsMax, h.peak);
    if (table) {
      const cell = (v, u = "") => (v == null ? "" : Math.round(v) + u);
      return el("section", { class: "card", id: "table" }, el("div", { class: "tall" }, el("table", {}, el("thead", {}, el("tr", {}, ["Time", "Up", "CPU", "Memory", "Players"].map((t) => el("th", {}, t)))),
        el("tbody", {}, h.points.toReversed().map((p) => el("tr", {}, [when(p.t * 1000), p.up == null ? "" : pct(p.up), cell(p.cpu, "%"), cell(p.mem, "%"), cell(p.players)].map((t) => el("td", {}, t))))))));
    }
    return [
      metric("Uptime", pct(h.uptime), h.off ? `machine off for ${span(h.off * 1000)}` : "", bars(h), h, "wide"),
      metric("CPU", show("cpu"), "peak " + Math.round(peak("cpu")) + "%", chart(h.points, "cpu", { top: 100, step: h.step, show: (v) => Math.round(v) + "%" }), h),
      metric("Memory", show("mem"), "peak " + Math.round(peak("mem")) + "%", chart(h.points, "mem", { top: 100, step: h.step, show: (v) => Math.round(v) + "%" }), h),
      metric("Players", String(now("players") ?? 0), "peak " + h.peak, chart(h.points, "players", { top: most, step: h.step, show: (v) => many(v, "player") }), h),
      el("section", { class: "card metric" }, disk),
      backupCard, packCard,
    ];
  });
  const backupBox = el("div", { class: "body" }), backupCard = el("section", { class: "card metric" }, backupBox), packBox = el("div", { class: "body" }), packCard = el("section", { class: "card metric" }, packBox);
  const pack = () => load(packBox, "/pack", ({ latest: l, count }) => [el("h2", { class: "soft" }, "Installer for your friends"), el("p", { class: "num" }, l.version ? "Version " + l.version : "None yet", l.version && el("small", {}, ago(l.builtAt))), el("div", { class: "seats" }, link(many(count, "mod"), "mods"))]);
  const backups = () => load(backupBox, "/backups", (list) => [el("h2", { class: "soft" }, "Last backup"), el("p", { class: "num" }, list[0] ? ago(list[0].time) : "None yet", list[0] && el("small", {}, size(list[0].size))), el("div", { class: "seats" }, button("Back up now", doing(() => act("/backup", {}, "The backup has started."))), link("All backups", "backups"))]);
  draw(); backups(); pack();
  const redraw = setInterval(() => (page.isConnected ? document.hidden || table || grid.matches(":hover") || draw() : clearInterval(redraw)), 60_000);
  let seen = "", was = false, made = false;
  return (s) => {
    const v = s?.server, p = v?.players;
    restart.disabled = !up(s) || busy(s);
    if (was && !s.backingUp) backups();
    was = !!s?.backingUp;
    if (made && !s.building) pack();
    made = !!s?.building;
    const l = live.lines.at(-1); last.textContent = l ? l.t : "The console is empty";
    const key = JSON.stringify([p, s?.phase, v?.world, v?.minecraft, v?.pingMs && 1, Math.round((s?.host?.memUsed || 0) / 1e8), v?.worldBytes, s?.since && span(Date.now() - new Date(s.since))]);
    if (!s) count.textContent = "Waiting for the server";
    if (!s || key === seen) return;
    seen = key;
    count.textContent = !v ? "No answer" : !up(s) ? "Nobody can join right now" : p.count ? many(p.count, "player") + " online" : "Nobody online";
    put(seats, (up(s) && p?.online ? p.online : []).map((o) => { const f = face(o.name); f.append(document.createElementNS("http://www.w3.org/2000/svg", "title")); f.lastChild.textContent = o.name; return el("a", { href: "#/players", "aria-label": o.name }, f); }), Array.from({ length: Math.min(24, Math.max(0, (p?.max || 0) - (up(s) ? p?.count || 0 : 0))) }, () => el("span", { class: "seat" })));
    const fact = (t, ...d) => el("div", {}, el("dt", {}, t), el("dd", {}, ...d));
    put(facts, fact(up(s) ? "Up for" : "Since", s.since ? (up(s) ? span(Date.now() - new Date(s.since)) : when(s.since)) : "Unknown"), v && fact("Version", v.minecraft ? `Minecraft ${v.minecraft}` : "Unknown"), v?.loader && fact("Fabric", v.loader), v && fact("World", el("a", { href: "#/worlds" }, v.world)));
    const room = v?.diskTotal ? [el("p", { class: "num" }, size(v.diskFree) + " free", el("small", {}, "of " + size(v.diskTotal))), meter(1 - v.diskFree / v.diskTotal)] : el("p", { class: "num" }, "Not known");
    if (v) put(disk, el("h2", { class: "soft" }, "Disk"), room, el("p", { class: "soft" }, `The world takes ${size(v.worldBytes)}.`));
  };
};
const getInstaller = (label, href) => outside([icon("download"), label], href);
const meter = (f) => { const i = el("i"); i.style.width = Math.round(f * 100) + "%"; return el("div", { class: "track" }, i); };

// ---- Console and logs ----
const shape = /^\[(\d\d:\d\d:\d\d)\] \[([^\]]+)\/([A-Z]+)\](?: \([^)]*\))?: (.*)$/s;
function line(text, before) {
  const m = shape.exec(text);
  const level = m ? m[3] : before?.level || "INFO", said = m ? m[4] : text;
  const cls = level !== "INFO" ? level : /^(\[Not Secure\] )?<[^>]+> /.test(said) ? "chat" : /^\S+ (joined|left) the game$/.test(said) ? "people" : "INFO";
  return { level, kind: cls === "chat" ? "chat" : ["WARN", "ERROR", "FATAL"].includes(level) ? "problems" : "other", el: el("p", { class: cls }, m && el("time", {}, m[1]), said) };
}
const past = [];
pages.console = (page) => {
  let only = "all", at = 0, before, boot = live.boot, follow = true, back = past.length;
  const out = el("div", { class: "log", tabindex: 0, role: "log", "aria-label": "Console", onscroll: () => { follow = out.scrollHeight - out.scrollTop - out.clientHeight < 40; jump.hidden = follow; } });
  const jump = button("Jump to latest", () => { out.scrollTop = out.scrollHeight; }, { hidden: true });
  const cmd = el("input", { placeholder: "Type a command, like say Hello", "aria-label": "Command", autocomplete: "off", autocapitalize: "off", spellcheck: "false", maxlength: 1000, onkeydown: (e) => {
    const d = { ArrowUp: -1, ArrowDown: 1 }[e.key]; if (!d || !past.length) return;
    e.preventDefault(); back = Math.max(0, Math.min(past.length, back + d)); cmd.value = past[back] || "";
  } });
  const run = el("button", { class: "main" }, "Send");
  const lag = button("Check lag", doing(async () => { try { const t = await api("/tick", {}); toast(`Each tick takes ${t.ms.toFixed(1)} ms, at ${t.tps.toFixed(1)} of 20 ticks a second. ${t.tps > 19 ? "No lag." : "The server is behind."}`); } catch (e) { toast(e.message, true); } }));
  const reset = () => { out.replaceChildren(); at = 0; before = null; add(); };
  const add = () => {
    const fresh = live.lines.filter((l) => l.n > at);
    if (!fresh.length) return;
    const made = [];
    for (const l of fresh) { const x = line(l.t, before); before = x; if (only === "all" || x.kind === only) made.push(x.el); }
    at = fresh.at(-1).n;
    out.append(...made);
    while (out.childElementCount > 2000) out.firstChild.remove();
    if (follow) out.scrollTop = out.scrollHeight;
  };
  put(page, card("Live console", [jump, lag, seg([["all", "Everything"], ["chat", "Chat"], ["problems", "Problems"]], only, (v) => { only = v; follow = true; reset(); })], out,
    el("form", { class: "cmd", onsubmit: async (e) => {
      e.preventDefault(); const text = cmd.value.trim(); if (!text) return;
      run.disabled = true; follow = true;
      if (await act("/command", { line: text })) { if (past.at(-1) !== text) past.push(text); back = past.length; cmd.value = ""; }
      run.disabled = !up(live.s); cmd.focus();
    } }, cmd, run)));
  add();
  return (s) => { if (boot !== live.boot) { boot = live.boot; reset(); } add(); run.disabled = cmd.disabled = !up(s) && s?.phase !== "starting"; lag.disabled = s?.phase !== "running"; };
};
pages.logs = (page, open) => {
  const list = el("ul"), out = el("div", { class: "log", tabindex: 0 }), info = el("p"), find = el("input", { type: "search", placeholder: "Search this log", "aria-label": "Search this log" });
  let file = open, level = "", wait;
  const read = () => file && load(out, `/logs/read?file=${encodeURIComponent(file)}&find=${encodeURIComponent(find.value)}&level=${level}&n=2000`, (d) => {
    info.textContent = `${many(d.lines.length, "line")}${d.cut ? " shown, the newest of " + d.total.toLocaleString() : ""}`;
    let b; setTimeout(() => (out.scrollTop = out.scrollHeight));
    return d.lines.length ? d.lines.map((l) => (b = line(l.t, b)).el) : empty("Nothing here matches.");
  });
  find.addEventListener("input", () => { clearTimeout(wait); wait = setTimeout(read, 300); });
  put(page, card("Logs", [button("Refresh", read), button("Download", () => file && download("/files/download?path=" + encodeURIComponent(file), file.split("/").at(-1))), seg([["", "Everything"], ["problems", "Problems"], ["errors", "Errors"]], level, (v) => { level = v; read(); })],
    el("div", { class: "split" }, list, el("div", {}, el("div", { class: "cmd" }, find), out)), el("footer", {}, info)));
  load(list, "/logs", (all) => {
    file ||= all[0]?.name; read();
    const kinds = { latest: "Now", crash: "Crash report" };
    return all.length ? all.map((f) => el("li", {}, el("button", { type: "button", "aria-current": f.name === file, onclick: (e) => { file = f.name; for (const b of list.querySelectorAll("button")) b.removeAttribute("aria-current"); e.currentTarget.setAttribute("aria-current", "true"); out.replaceChildren(); read(); } }, f.name.endsWith("latest.log") ? "Current log" : (kinds[f.kind] || "Log") + ", " + when(f.time), el("small", {}, `${f.name.split("/").at(-1)} · ${size(f.size)}`)))) : empty("No logs yet.");
  });
};

// ---- Players ----
pages.players = (page) => {
  const online = el("div"), white = el("div"), ops = el("div"), banned = el("div"), onlyWhite = toggle("Only let the whitelist in", false, async (on, box) => { await act("/whitelist", { enabled: on }); box.checked = !!live.s?.server?.players.enforced; });
  let lists = { whitelist: [], ops: [], banned: [], bannedIps: [] };
  const go = (action, name, more) => act("/player", { action, name, ...more });
  const again = () => setTimeout(read, 700);
  const add = (label, action) => { const i = el("input", { placeholder: "Player name", "aria-label": `Player name to ${label.toLowerCase()}`, maxlength: 16, autocomplete: "off", autocapitalize: "off", required: true }); return el("form", { class: "line", onsubmit: async (e) => { e.preventDefault(); if (action === "ban" ? await ban(i.value.trim()) : await go(action, i.value.trim())) { i.value = ""; again(); } } }, i, el("button", {}, label)); };
  const ban = async (name) => { const f = await ask({ title: `Ban ${name}?`, body: "You can give a reason. They see it when they try to join.", fields: [{ name: "text", label: "Reason", optional: true, max: 100 }], action: "Continue" }); return f && go("ban", name, f); };
  const b = (label, f, cls) => button(label, doing(f, again), { class: cls });
  const draw = () => {
    put(white, rows(lists.whitelist.map((p) => row(face(p.name, true), p.name, "", b("Remove", () => go("disallow", p.name)))), "Nobody is on the whitelist yet."));
    put(ops, rows(lists.ops.map((p) => row(face(p.name, true), p.name, "", b("Remove", () => go("deop", p.name)))), "No operators yet."));
    const why = (p) => [p.reason && p.reason !== "Banned by an operator." ? p.reason : "", p.since && "since " + day(p.since)].filter(Boolean).join(" · ");
    put(banned, rows([...lists.banned.map((p) => row(face(p.name, true), p.name, why(p), b("Unban", () => go("pardon", p.name)))), ...lists.bannedIps.map((p) => row(icon("ban"), p.name, why(p), b("Unban", () => go("pardon-ip", p.name))))], "Nobody is banned."));
    seen = ""; live.s && tick(live.s);
  };
  const read = () => api("/players").then((d) => { if (page.isConnected) { lists = d; draw(); } }, (e) => toast(e.message, true));
  let seen = "x";
  const tick = (s) => {
    const p = s?.server?.players; if (!p) return;
    if (!onlyWhite.matches(":focus") || !onlyWhite.disabled) onlyWhite.checked = p.enforced;
    for (const f of page.querySelectorAll("form.line input, form.line button, .rows button, .rows select")) f.disabled = !up(s);
    const key = JSON.stringify([p.online, up(s)]); if (key === seen) return; seen = key;
    put(online, rows((up(s) ? p.online : []).map((o) => {
      const op = lists.ops.some((x) => x.name === o.name);
      return row(face(o.name, true), o.name, o.since && `Joined ${clock(o.since)}`, [
        b("Message", async () => { const f = await ask({ title: `Message ${o.name}`, fields: [{ name: "text", label: "Only they see it", max: 200 }], action: "Send" }); return f && go("tell", o.name, f); }),
        el("select", { "aria-label": `Game mode for ${o.name}`, onchange: async (e) => { const t = e.target; if (t.value) await go("mode", o.name, { text: t.value }); t.value = ""; } }, el("option", { value: "" }, "Game mode"), ["survival", "creative", "adventure", "spectator"].map((m) => el("option", { value: m }, m[0].toUpperCase() + m.slice(1)))),
        !op && b("Make operator", () => go("op", o.name)), b("Kick", () => go("kick", o.name)), b("Ban", () => ban(o.name))]);
    }), up(s) ? "Nobody is online." : "The server isn't running, so lists can't be changed."));
  };
  put(page, card("Online now", null, online),
    card("Whitelist", [el("label", { class: "state soft" }, "Only let these players in", onlyWhite), add("Add", "allow")], white),
    card("Operators", add("Make operator", "op"), ops), card("Banned", add("Ban", "ban"), banned));
  put(white, empty("Loading")); read();
  return tick;
};

// ---- Mods and the installer ----
// What Install is doing. It lives here, so it goes on while other pages are open.
const job = { step: "", draw: () => {} };
const step = (t) => { job.step = t; job.draw(); };

// tried restarts the server with the new mods and waits until it has loaded.
// Friends only get mods that the server is known to start with.
async function tried() {
  if (!(await power("restart", ""))) return false;
  step("Starting the server with the new mods. This can take a few minutes.");
  for (const end = Date.now() + 10 * 6e4; Date.now() < end; ) {
    await pause(2500);
    let s; try { s = await api(`/poll?after=${live.last}&boot=${encodeURIComponent(live.boot)}`); } catch { continue; }
    if (busy(s)) continue;
    if (s.phase === "running" && !s.server?.modsChanged) return true;
    if (s.op?.error || ["crashed", "stopped", "missing"].includes(s.phase)) break;
  }
  toast("The server didn't start with the new mods, so nothing was sent to your friends. The Logs page says why.", true);
  return false;
}
async function install(look, changes) {
  const s = live.s, restart = up(s) && s.server?.modsChanged, n = changes.length, all = changes.some((c) => c.players);
  const body = [restart && "The server restarts with the new mods first.", n > 0 && (all ? "Then a new version of the installer is made, and your friends get it with Update." : "Then the installer's list is brought up to date. Your friends don't have to do anything."), !n && (!look?.ready || look.hold) && "Your friends' installer stays as it is for now.", n > 0 && !up(s) && "The server is off, so nobody knows yet whether it starts with these mods."].filter(Boolean).join(" ").replace(/^Then a/, "A").replace(/^Then the/, "The");
  if (!(await ask({ title: "Install the changes?", body, action: "Install" }))) return;
  try {
    if (restart && !(await tried())) return;
    if (n) {
      step("Sending the list for the installer.");
      const r = await act("/publish", { token: look.token }, "");
      if (!r) return;
      toast(r.players ? "Sent. The new installer is ready in a few minutes." : "Sent.");
    } else toast("The server is running with the new mods.");
  } finally { step(""); job.again?.(); }
}
const kinds = { added: ["New", "green"], updated: ["Update", "blue"], removed: ["Removed", "red"], shared: ["Friends get it now", "green"], kept: ["Server only now", ""] };
const plain = (f) => (f || "").replace(/\.jar$/, "");
const spots = { players: ["went to the players-only mods", "players only, so the server skips it"], server: ["went to the server", "server only"], both: ["went to the server and to players", "server and players"] };
// went says where a new mod ended up. A helper from before the sorting doesn't
// tell, and then only that it's there is known.
const went = ({ name, place, also, lost }) => `${name} ${lost ? "went to the server, but your friends can't get it, because Modrinth doesn't have it" : spots[place]?.[0] || "is added"}.` + (also?.length ? ` It needs ${also.map(plain).join(", ")}, so ${also.length > 1 ? "those were" : "that was"} added too.` : "");

pages.mods = (page) => {
  const list = el("div"), found = el("div", { hidden: true }), pack = el("div", { class: "page" }), join = el("div"), info = el("p", { class: "soft" }), q = el("input", { type: "search", placeholder: "Search Modrinth", "aria-label": "Search Modrinth" });
  const said = el("div", { class: "body", role: "status", hidden: true });
  let look = null, about = null, trouble = null, mods = null, env = null, noPack = "", updates = [], landed = [], bad = [], wait;

  const drawPack = () => {
    const held = trouble || look?.hold, changes = held ? [] : look?.changes || [], n = changes.length;
    const now = look?.now, l = look?.links, s = live.s, changed = s?.server?.modsChanged && up(s);
    const late = now && !now.failed && !now.building && now.changed && new Date(now.changed) > new Date(now.at || 0);
    const making = now && (now.building || (late && Date.now() - new Date(now.changed) < 20 * 6e4));
    // Trying new mods on the server works without GitHub too.
    const go = button("Install", () => install(look, changes), { class: "main", disabled: !!job.step || !(look || trouble) || !(n || changed) });
    put(pack, card("Modpack", [now?.version && l && [getInstaller("Windows", l.windows), getInstaller("Mac", l.mac)], go],
      el("div", { class: "body" },
        job.step ? el("p", { role: "status" }, job.step) : held ? [el("p", { class: "note " + (trouble && !trouble.old ? "red" : "amber") }, trouble?.message || look.hold), changed && el("p", {}, "The server needs a restart to use the new mods. Install does that.")] : !look ? el("p", { class: "soft" }, "Checking what changed") : el("p", {}, n ? `${many(n, "change")} since the last Install.` : changed ? "The server needs a restart to use the new mods. Install does that." : look.ready ? "Your friends' installer is up to date with the mods below." : "Add, update or remove mods below, then press Install."),
        now && !job.step && el("p", { class: "soft" }, making ? "GitHub is making the new installer. That takes a few minutes, and then your friends can press Update." : now.version ? `Friends get version ${now.version}, made ${ago(now.at)}, with ${many(now.mods, "mod")}.` : "No installer has been made yet."),
        now?.failed && el("div", { class: "note red" }, el("p", {}, "GitHub couldn't make the last installer, so friends still get the one before it."), outside("See why", now.page)),
        late && !making && el("div", { class: "note amber" }, el("p", {}, "GitHub hasn't made an installer for the last change. Actions may be switched off for the repository."), outside("Open GitHub", `https://github.com/${look.repo}/actions`)),
        look && !look.ready && !look.repo && el("p", { class: "note amber" }, "To send mods to your friends, the page needs to know your repository. Add PACK_REPO to Vercel's settings, with its owner and name, such as you/our-server. Then redeploy."),
        look && !look.ready && look.repo && el("div", { class: "note amber" }, el("p", {}, `To send mods to your friends, the page needs a key to ${look.repo} once. Make one on GitHub for only that repository, with Contents set to Read and write. Paste it into Vercel's settings as GITHUB_PACK_TOKEN, then redeploy.`), outside("Make a key", "https://github.com/settings/personal-access-tokens/new")),
        about?.missing.length > 0 && el("p", { class: "note amber" }, `Your friends can't get ${about.missing.join(", ")}, because Modrinth doesn't have ${about.missing.length > 1 ? "them" : "it"}. If the game needs ${about.missing.length > 1 ? "them" : "it"} to join, send ${about.missing.length > 1 ? "them" : "it"} yourself.`)),
      n > 0 && rows(changes.map((c) => row(icon("package"), [c.name, chip(...kinds[c.kind])], [c.kind === "updated" ? `${plain(c.from)} to ${plain(c.to)}` : plain(c.to || c.from), !c.players && "server only"].filter(Boolean).join(" · "))), "")));
    drawJoin();
  };
  const drawJoin = () => {
    // Until the friends' page is online, this is a page on GitHub.
    const at = look?.server, friends = /^https:\/\/(?!github\.com\/)/.test(look?.links?.page || "") && look.links.page;
    put(join, card("How friends join", [button(at?.address ? "Change" : "Set the address", doing(change), { disabled: !at }), at?.address && button("Check from outside", doing(knock))],
      el("div", { class: "body" }, el("p", {}, at?.address ? ["Play in the installed version goes straight to ", el("b", {}, at.address), "."] : at ? "No address is set yet, so friends have to add the server by hand." : trouble ? "The address can't be read right now." : "Loading"), at?.address && el("p", { class: "soft" }, "It's part of the installer, so a change reaches your friends with the next Install."),
        look?.now?.version && friends && el("p", {}, "New friends get the installer from ", el("a", { class: "wrap", href: friends, target: "_blank", rel: "noreferrer" }, el("u", {}, friends)), ". That's the page to send them."))));
  };
  const change = async () => {
    const f = await ask({ title: "How friends join", body: "Use the server's public address, or a name that points to it. Everyone with the installer can see it.", fields: [{ name: "address", label: "Address", value: look.server.address, placeholder: "203.0.113.5", max: 253 }, { name: "name", label: "Name in the server list", value: look.server.name || "My Server", max: 60 }], action: "Save" });
    if (f && (await act("/pack/server", { address: f.address.trim(), name: f.name.trim() }, "Saved. Press Install to send it to your friends."))) again();
  };
  const knock = async () => {
    try { const r = await api("/reach"); toast(r.ok ? `Friends can get in. The server answered from the internet with Minecraft ${r.version}.` : r.why, !r.ok); } catch (e) { toast(e.message, true); }
  };
  const readPack = async () => {
    clearTimeout(wait);
    try { look = await api("/publish"); trouble = null; } catch (e) { if (e.status === 401 || e.here || e.reload) return; trouble = e; }
    if (!page.isConnected) return;
    drawPack();
    const now = look?.now;
    if (now && (now.building || new Date(now.changed) > new Date(now.at || 0))) wait = setTimeout(() => page.isConnected && !document.hidden && readPack(), 20_000);
  };
  const show = () => { if (page.isConnected) { drawPack(); if (mods) put(list, groups()); } };
  const readAbout = () => api("/pack").then((r) => { about = r; show(); }, (e) => { noPack = e.message; show(); });
  // The second one makes the helper look at its mods again, which can take a
  // while. Only then does the first know which ones Modrinth doesn't have.
  const readLists = () => Promise.all([readAbout(), api("/pack/files").then((r) => { env = new Map(r.index.files.map((f) => [f.path.replace(/^mods\//, ""), f.env])); return readAbout(); }, () => {})]);
  // The list for the installer knows best who needs a mod, because the owner's
  // choices are in there. A mod that is switched off isn't in it.
  const spot = (file) => about?.extras.some((x) => x.file === file) ? "players" : env?.has(file) ? (env.get(file)?.client === "unsupported" ? "server" : "both") : "";
  const label = (m) => m.problem ? "" : m.side === "client" ? spots.players[1] : about?.missing.includes(m.file) ? "on the server, but friends can't get it" : spots[m.place || spot(m.file) || (m.side === "server" ? "server" : "")]?.[1];
  const group = (title, hint, all, none) => el("section", { class: "group", "aria-label": title }, el("div", {}, el("h3", {}, title), el("p", { class: "soft" }, hint)), rows(all, none));
  const fresh = (file) => updates.find((u) => u.file === file);
  const groups = () => [
    group("On the server", "These run on the server. The ones that players need too are also in your friends' installer.", mods.map((m) => {
      const newer = fresh(m.file);
      return row(icon("package"), [m.name || m.file, newer && chip(newer.to + " is out", "blue")], [m.problem ? el("span", { class: "chip red" }, m.problem) : "", [label(m), m.version, size(m.size), m.description].filter(Boolean).join(" · ")],
        [el("label", {}, m.enabled ? "On" : "Off", toggle(m.name + " on", m.enabled, async (on) => { await act("/mods/enable", { file: m.file, enabled: on }); again(); })), newer && button("Update", doing(() => act("/mods/update", { files: [m.file] }, m.name + " is updated."), again), { class: "main" }), button("Remove", doing(() => act("/mods/remove", { file: m.file }, m.name + " is removed."), again))], m.enabled ? "" : "off");
    }), "No mods yet. Search for one above, or upload .jar files."),
    group("Players only", "Your friends' installer downloads these. The server only keeps their names.", (about?.extras || []).map((x) => {
      const newer = fresh(x.file), name = x.name || plain(x.file);
      return row(icon("monitor"), [name, newer && chip(newer.to + " is out", "blue")], ["not kept on the server", x.name && plain(x.file), size(x.size)].filter(Boolean).join(" · "),
        [newer && button("Update", doing(() => act("/mods/update", { files: [x.file] }, name + " is updated."), again), { class: "main" }), button("Remove", doing(() => act("/mods/drop", { file: x.file }, name + " is removed."), again))]);
    }), about ? "None yet. A mod that only players need lands here by itself." : noPack || "Loading"),
  ];
  const read = () => load(list, "/mods", (all) => { mods = all; return groups(); });
  const again = () => { readPack(); return Promise.all([read(), readLists()]); };
  const check = async () => { try { updates = await api("/mods/updates"); all.hidden = !updates.length; read(); return true; } catch (e) { toast(e.message, true); } };
  const all = button("Update all", doing(() => act("/mods/update", { files: updates.map((u) => u.file) }, "The mods are updated. Press Install to use them."), async () => { await check(); again(); }), { hidden: true, class: "main" });
  // tell keeps what happened to the last mods on the page, to be read in peace.
  const tell = (good, bad = []) => { put(said, good.length > 0 && el("p", { class: "note" }, good.join(" ")), bad.map((t) => el("p", { class: "note red" }, t))); said.hidden = false; };
  const search = async (e) => {
    e.preventDefault(); found.hidden = !q.value.trim(); if (found.hidden) return;
    await load(found, "/mods/search?q=" + encodeURIComponent(q.value.trim()), (hits) => rows(hits.map((h) => row(icon("package"), h.title, `${h.description} · by ${h.author} · ${many(h.downloads, "download")}`, button("Add", doing(() => bring(h)), { class: "main" }))), "Nothing on Modrinth fits this Minecraft version."));
  };
  const bring = async (h) => {
    const r = await act("/mods/install", { project: h.id }, "");
    if (!r) return;
    await again();
    // The answer is a list of files, the mod itself first.
    const [file, ...also] = Array.isArray(r) ? r : [r.file, ...(r.also || [])];
    tell([went({ name: h.title, place: r.place || spot(file), also }), "Press Install to use it."]);
  };
  // sorted asks the helper to put an upload where it belongs, and passes its
  // questions on. The upload stays there meanwhile. No answer means no.
  const sorted = async (id, file) => {
    for (let more = { replace: "" }; ; ) {
      const r = await api("/mods/add", { upload: id, file, ...more }), { have, new: now, wrong } = r;
      if (have) {
        if (!(await ask({ title: `Replace ${have.name || have.file} ${have.version || ""}`.trim() + "?", body: `${file} is ${now?.version ? "version " + now.version : "another version"} of the same mod. Only one can be there.`, action: "Replace" }))) return null;
        more = { ...more, replace: have.file };
      } else if (wrong) {
        const wants = wrong.wants || [];
        if (!(await ask({ title: `Add ${wrong.name || file} anyway?`, body: `The server runs Minecraft ${wrong.server}. Modrinth says this file is ${wants.length ? "for " + (wants.length > 4 ? "versions such as " : "") + wants.slice(-4).join(", ") : "for another version"}. The game may not start with it.`, action: "Add it anyway" }))) return null;
        more = { ...more, anyway: true };
      } else return r;
    }
  };
  // Files go one after the other. One that fails doesn't stop the rest.
  const add = async (f, n, of) => {
    if (n === 1) { landed = []; bad = []; said.hidden = true; }
    const say = (t) => (info.textContent = `${of > 1 ? `${n} of ${of}: ` : ""}${f.name}, ${t}`);
    try {
      const id = await upload(f, (p) => say(Math.round(p * 100) + "%"));
      say("finding its place");
      const r = await sorted(id, f.name);
      landed.push(r ? { ...r, name: r.name || plain(f.name) } : `${f.name} was left out.`);
    } catch (e) { bad.push(`${f.name}: ${e.message}`); }
    if (n < of) return;
    refresh.now(); if (page.isConnected) await again();
    const count = landed.filter((r) => r.name).length, good = landed.map((r) => (r.name ? went({ ...r, lost: about?.missing.includes(r.file) }) : r));
    if (count) good.push(`Press Install to use ${count > 1 ? "them" : "it"}.`);
    info.textContent = "";
    if (page.isConnected) tell(good, bad); else toast([...bad, ...good].join(" "), bad.length > 0);
  };
  put(page, pack, join, card("Mods", [info, el("form", { class: "line", onsubmit: search }, q, el("button", {}, "Search")), pickFile("Upload", ".jar", add, true), button("Check for updates", doing(async () => { if ((await check()) && !updates.length) toast("Every mod is up to date."); })), all], said, found, list));
  job.draw = () => page.isConnected && drawPack();
  job.again = () => page.isConnected && again();
  drawPack(); again();
  let was = "";
  return (s) => { const k = `${s?.phase}${s?.server?.modsChanged}`; if (k !== was) { was = k; drawPack(); } };
};

// ---- Worlds ----
pages.worlds = (page) => {
  const list = el("div"), info = el("p", { class: "soft" });
  // The world in use can be one that the server hasn't made yet.
  const made = (w) => Date.parse(w.played) > 0;
  const read = () => load(list, "/worlds", (all) => rows(all.map((w) => row(icon("globe"), [w.name, w.active && chip("In use", "green")], made(w) ? `${size(w.size)} · last played ${ago(w.played)}` : "Not made yet. The server makes it when it starts.",
    made(w) && [w.active ? button("Regenerate", doing(() => renew(w))) : button("Use this world", doing(() => act("/worlds/use", { name: w.name }))), button("Download", () => download("/worlds/download?name=" + encodeURIComponent(w.name), w.name + ".zip")), !w.active && button("Delete", doing(() => act("/worlds/delete", { name: w.name }, w.name + " is deleted."), read))])), "The first world is made when the server starts."));
  const make = async () => { const f = await askWorld({ title: "New world", fields: [{ name: "name", label: "Name", max: 60 }], action: "Continue" }); return f && act("/worlds/use", { ...f, new: true }); };
  // An older helper only says that it can't, so there's nothing to fill in.
  const renew = async (w) => { const f = oldHelper() ? {} : await askWorld({ title: "Regenerate " + w.name, body: "The server makes this world again from the start. The old one stays on this page, so you can switch back to it.", action: "Continue" }); return f && act("/worlds/renew", f); };
  // The helper only takes plain names. When it refuses one, or it's taken, the
  // upload is still there, so only the name is asked for again.
  const named = (file) => file.replace(/\.zip$/i, "").replace(/[^A-Za-z0-9 _.-]+/g, " ").replace(/\s+/g, " ").replace(/^[ _.-]+/, "").slice(0, 60).replace(/[ .]+$/, "") || "world";
  const bring = (f) => send(f, info, async (id) => {
    let value = named(f.name), body = "It's added beside your other worlds. Nothing is replaced.";
    for (;;) {
      const n = await ask({ title: "Import a world", body, fields: [{ name: "name", label: "Name", value, max: 60 }], action: "Import" });
      if (!n) return;
      value = n.name.trim();
      try { await api("/worlds/import", { upload: id, name: value }); } catch (e) {
        if (!/world names|already/.test(e.message)) throw e;
        body = e.message[0].toUpperCase() + e.message.slice(1) + ". Pick another name.";
        continue;
      }
      toast(value + " is imported."); refresh.now(); return read();
    }
  });
  put(page, card("Worlds", [info, pickFile("Import a .zip", ".zip", bring), button("New world", doing(make), { class: "main" })], list));
  read();
  // A start can make the world well after the change that asked for it.
  let was;
  return Object.assign((s) => { const v = s?.server, k = v && v.world + v.noWorld; if (was && k && k !== was) read(); was = k || was; }, { again: read });
};

// ---- Properties ----
const about = {
  "motd": "The line under the server's name in the server list.", "difficulty": "How hard monsters and hunger are.", "gamemode": "What new players start in.", "max-players": "How many can be online at once.", "view-distance": "How far players see, in chunks. Lower is lighter on the server.", "simulation-distance": "How far away things move and grow, in chunks. Lower is lighter on the server.",
  "pvp": "Players can hurt each other.", "hardcore": "Players who die can only watch.", "white-list": "Only players on the whitelist can join.", "enforce-whitelist": "Removing someone from the whitelist also disconnects them.", "online-mode": "Checks every player's account with Mojang. Keep this on: without it anyone can join under any name.", "spawn-protection": "How many blocks around the spawn only operators can change.",
  "allow-flight": "Doesn't kick players who seem to fly. Some mods need it.", "level-name": "The world in use. The Worlds page changes it for you.", "level-seed": "Only used when a new world is made. The dashboard asks for it then.", "server-port": "The port players connect to. The firewall has to allow it too.", "enable-command-block": "Command blocks work.", "player-idle-timeout": "Minutes until an idle player is disconnected. 0 is never.", "op-permission-level": "What operators may do, from 1 to 4.", "resource-pack": "The address of a resource pack players are offered.", "force-gamemode": "Puts players back in the default game mode each time they join.",
};
const picks = { difficulty: ["peaceful", "easy", "normal", "hard"], gamemode: ["survival", "creative", "adventure", "spectator"], "op-permission-level": ["1", "2", "3", "4"] };
const draft = {};
pages.properties = (page) => {
  const list = el("div"), word = el("p"), find = el("input", { type: "search", placeholder: "Find a property", "aria-label": "Find a property", oninput: () => { for (const f of list.querySelectorAll(".field")) f.hidden = !f.textContent.toLowerCase().includes(find.value.trim().toLowerCase()); } });
  const save = el("div", { class: "save", hidden: true }, word, button("Discard", () => { for (const k in draft) delete draft[k]; read(); }), button("Save", doing(() => act("/props", { changes: { ...draft } }, up(live.s) ? "Saved. Restart the server to use the changes." : "Saved."), () => { for (const k in draft) delete draft[k]; read(); }), { class: "main" }));
  const count = () => { const n = Object.keys(draft).length; save.hidden = !n; word.textContent = many(n, "unsaved change"); };
  const read = () => load(list, "/props", (all) => { count(); return all.map((p) => {
    const set = (v) => { if (v === p.value && !p.secret) delete draft[p.key]; else draft[p.key] = v; f.classList.toggle("changed", p.key in draft); count(); };
    const v = draft[p.key] ?? p.value, on = { "aria-label": p.key };
    const input = p.value === "true" || p.value === "false" ? toggle(p.key, v === "true", (x) => set(String(x)))
      : picks[p.key]?.includes(p.value) ? el("select", { ...on, value: v, onchange: (e) => set(e.target.value) }, picks[p.key].map((o) => el("option", { value: o }, o)))
      : el("input", { ...on, value: v, type: p.secret ? "password" : "text", autocomplete: p.secret ? "new-password" : "off", placeholder: p.secret && p.set ? "Set, but not shown" : "", inputmode: /^\d+$/.test(p.value) ? "numeric" : null, oninput: (e) => (p.secret && !e.target.value ? (delete draft[p.key], count()) : set(e.target.value)) });
    const f = el("div", { class: "field" + (p.key in draft ? " changed" : "") }, el("div", {}, el("b", { class: "mono wrap" }, p.key), about[p.key] && el("small", {}, about[p.key])), input);
    return f;
  }); });
  put(page, card("server.properties", el("form", { class: "line", onsubmit: (e) => e.preventDefault() }, find), list), save);
  read();
};

// ---- Files ----
// A draft keeps the stamp of the file it was made from, so that saving it later
// can't overwrite a newer version without a word.
const edits = {};
pages.files = (page, path) => {
  const at = (n) => (path ? path + "/" : "") + n, enc = encodeURIComponent, hash = (p) => "#/files/" + p.split("/").map(enc).join("/");
  const parts = path ? path.split("/") : [], info = el("p", { class: "soft" }), list = el("div");
  const crumbs = el("div", { class: "path" }, el("a", { class: "btn bare", href: "#/files" }, "Server folder"), parts.map((p, i) => ["/", el("a", { class: "btn bare", href: hash(parts.slice(0, i + 1).join("/")) }, p)]));
  const head = (...k) => el("header", {}, crumbs, info, k);
  const folder = (all) => rows(all.map((f) => { const [open, lead] = f.dir ? [hash(at(f.name)), "folder"] : [/\.(txt|json|json5|properties|toml|ya?ml|cfg|conf|ini|log|md|mcmeta|mcfunction|snbt|csv|sh)$/i.test(f.name) && f.size < 1e6 ? hash(at(f.name)) : null, "file"];
    return el("li", {}, lead === "folder" ? icon("folder") : icon("file"), el(open ? "a" : "div", { class: "what", href: open }, el("b", { class: "wrap" }, f.name), el("small", {}, f.link ? "A link, so it can't be opened here" : f.dir ? ago(f.time) : `${size(f.size)} · ${ago(f.time)}`)), el("div", { class: "do" },
      !f.dir && !f.link && button("Download", () => download("/files/download?path=" + enc(at(f.name)), f.name)),
      button("Rename", doing(async () => { const n = await ask({ title: `Rename ${f.name}`, fields: [{ name: "to", label: "New name", value: f.name }], action: "Rename" }); return n && act("/files/rename", { path: at(f.name), to: at(n.to) }); }, read)),
      button("Delete", doing(() => act("/files/delete", { path: at(f.name) }, f.name + " is deleted."), read)))); }), "This folder is empty.");
  const read = () => load(list, "/files?path=" + enc(path), folder);
  const editor = async () => {
    const d = await api("/files/text?path=" + enc(path));
    const mine = edits[path], was = mine?.was ?? d.was;
    const t = el("textarea", { class: "code", spellcheck: "false", "aria-label": path, value: mine?.text ?? d.text, oninput: () => { edits[path] = { text: t.value, was }; s.disabled = drop.hidden = false; } });
    const s = button("Save", doing(() => act("/files/text", { path, text: t.value, was }, "Saved."), () => { delete edits[path]; open(); }), { class: "main", disabled: !mine });
    const drop = button("Discard", () => { delete edits[path]; open(); }, { hidden: !mine });
    info.textContent = was === d.was ? "" : "This file changed on the server after you started. Copy what you need, then press Discard to see the newer version.";
    put(page, el("section", { class: "card" }, head(drop, button("Download", () => download("/files/download?path=" + enc(path), parts.at(-1))), s), t));
  };
  const add = (f) => send(f, info, async (id) => { const p = { upload: id, path: at(f.name) }; let r; try { r = await api("/files/put", p); } catch (e) { if (!/already/.test(e.message)) throw e; if (!(await ask({ title: `Replace ${f.name}?`, body: "There's already a file with that name here.", action: "Replace", danger: true }))) return; r = await api("/files/put", { ...p, replace: true }); } toast(f.name + " is uploaded."); read(); });
  const open = () => {
    put(page, el("section", { class: "card" }, head(button("New folder", doing(async () => { const n = await ask({ title: "New folder", fields: [{ name: "name", label: "Name" }], action: "Create" }); return n && act("/files/mkdir", { path: at(n.name) }); }, read)), pickFile("Upload", null, add, true)), list));
    if (path && /\.[a-z0-9]{2,10}$/i.test(path)) editor().catch(read); else read();
  };
  open();
};

// ---- Backups ----
pages.backups = (page) => {
  const list = el("div"), now = button("Back up now", doing(() => act("/backup", {}, "The backup has started. Players can stay on.")), { class: "main" });
  const read = () => load(list, "/backups", (all) => rows(all.map((b) => row(icon("archive"), when(b.time), `${b.name} · ${size(b.size)}`, [button("Download", () => download("/backups/download?name=" + encodeURIComponent(b.name), b.name), { disabled: b.size > 5e8, title: b.size > 5e8 ? "Too big for this page. Copy it from the server itself." : null }), button("Restore", doing(() => act("/restore", { name: b.name })))])), "No backups yet."));
  let was = false;
  put(page, card("Backups", now, list, el("footer", {}, "One is made every night by itself. Before a restore, a copy of how things are is kept. Backups over 500 MB can only be copied on the server itself.")));
  read();
  return Object.assign((s) => { now.disabled = !!s?.backingUp || busy(s); if (was && !s?.backingUp) read(); was = !!s?.backingUp; }, { again: read });
};
