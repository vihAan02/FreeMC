// Made-up answers, shown until a server is connected. Nothing here is real,
// and nothing leaves the page.
const now = Date.now(), H = 36e5, D = 24 * H, iso = (ms) => new Date(now - ms).toISOString();
let phase = "running", since = iso(3.2 * D), n = 0, white = true;
let people = [["Sample_Fox", 2.1 * H], ["Sample_Owl", 0.7 * H], ["Sample_Elk", 0.3 * H]];
const lines = [], say = (t, level = "INFO", who = "Server thread", ms = now - Date.now()) => lines.push({ n: ++n, t: `[${new Date(now - ms).toTimeString().slice(0, 8)}] [${who}/${level}]: ${t}` });
say("Starting minecraft server version 26.4.1", "INFO", "Server thread", 9 * H); say("Preparing level \"world\"", "INFO", "Server thread", 9 * H); say('Done (11.482s)! For help, type "help"', "INFO", "Server thread", 9 * H);
say("Sample_Fox joined the game", "INFO", "Server thread", 2.1 * H); say("<Sample_Fox> anyone up for the nether tonight?", "INFO", "Server thread", 2 * H); say("Sample_Owl joined the game", "INFO", "Server thread", 0.7 * H); say("<Sample_Owl> yes! give me five minutes", "INFO", "Server thread", 0.68 * H);
say("Can't keep up! Is the server overloaded? Running 2140ms or 42 ticks behind", "WARN", "Server thread", 0.5 * H); say("Sample_Elk joined the game", "INFO", "Server thread", 0.3 * H); say("Sample_Elk has made the advancement [We Need to Go Deeper]", "INFO", "Server thread", 0.2 * H); say("Saved the game", "INFO", "Server thread", 0.1 * H);

const ranges = { "1h": [60, 60], "24h": [96, 900], "7d": [84, 7200], "30d": [30, 86400], "90d": [90, 86400] };
function history(name) {
  const [count, step] = ranges[name], end = Math.floor(now / 1000 / step) * step;
  const points = Array.from({ length: count }, (_, i) => {
    const t = end - (count - 1 - i) * step, h = new Date(t * 1000).getHours(), busy = step > 9e3 ? 0.7 : Math.max(0, Math.sin(((h - 9) / 15) * Math.PI)), r = Math.abs(Math.sin(t / 977) * Math.cos(t / 3571));
    const old = name === "90d" && i < 21, up = old ? null : (name === "30d" && i === 11) || (name === "90d" && i === 71) ? 0.93 : name === "24h" && i === 22 ? 0.4 : 1;
    return { t, up, cpu: old ? null : 6 + busy * 30 + r * 14, mem: old ? null : 41 + busy * 9 + r * 4, players: old ? null : Math.min(5, Math.round(busy * 4 * (0.5 + r))) };
  });
  Object.assign(points.at(-1), { cpu: 27, mem: 49, players: 3 });
  const known = points.filter((p) => p.up != null);
  return { step, points, uptime: known.reduce((a, p) => a + p.up, 0) / known.length, since: 1, peak: Math.max(...known.map((p) => p.players)) };
}
const mod = (file, name, version, bytes, description, more) => ({ file, id: file.replace("-sample.jar", ""), name, version, size: bytes, description, enabled: true, side: "both", ...more });
const mods = [mod("fabric-api-sample.jar", "Fabric API", "sample", 2.3e6, "What most Fabric mods build on."), mod("lithium-sample.jar", "Lithium", "sample", 7.8e5, "Makes the server lighter without changing the game."), mod("ferritecore-sample.jar", "FerriteCore", "sample", 1.2e5, "Uses less memory."), mod("clumps-sample.jar", "Clumps", "sample", 3.1e4, "Groups experience orbs, which cause lag in heaps."), mod("chunky-sample.jar", "Chunky", "sample", 3.4e5, "Makes the map ahead of time.")];
const extras = [["Sodium", 1.1e6], ["Sodium Extra", 3.6e5], ["ImmediatelyFast", 1.4e5], ["Entity Culling", 1.6e5], ["Dynamic FPS", 2.9e5], ["Mod Menu", 9.4e5], ["Text Placeholder API", 1.2e5]].map(([name, size]) => ({ file: name.toLowerCase().replaceAll(" ", "-") + "-sample.jar", size, name }));
const listed = (file, client, server) => ({ path: "mods/" + file, env: { client, server } });
const props = { motd: "Sample server", difficulty: "normal", gamemode: "survival", "max-players": "5", "view-distance": "10", "simulation-distance": "8", pvp: "true", hardcore: "false", "white-list": "true", "enforce-whitelist": "true", "online-mode": "true", "spawn-protection": "16", "allow-flight": "true", "level-name": "world", "level-seed": "", "server-port": "25565", "player-idle-timeout": "0" };
// The worlds, and what the server is busy with. Both live only as long as the
// page is open.
let op, level = "world";
const worlds = [{ name: "world", size: 1.42e9, played: iso(6e4) }, { name: "creative-test", size: 9.6e7, played: iso(12 * D) }];
const here = () => worlds.find((w) => w.name === level);
const file = (name, bytes, ms, dir) => ({ name, dir: !!dir, link: false, size: bytes, time: iso(ms) });
const answers = {
  "/history": (q) => history(q.get("range")), "/mods": () => mods, "/mods/updates": () => [{ file: "lithium-sample.jar", name: "Lithium", from: "sample", to: "A newer version" }],
  "/players": () => ({ whitelist: ["Sample_Elk", "Sample_Fox", "Sample_Hare", "Sample_Owl"].map((name) => ({ name })), ops: [{ name: "Sample_Fox" }], banned: [{ name: "Sample_Crow", reason: "Broke the spawn house", since: iso(9 * D) }], bannedIps: [] }),
  "/worlds": () => [here() || { name: level, size: 0, played: "0001-01-01T00:00:00Z" }, ...worlds.filter((w) => w.name !== level).sort((a, b) => b.played.localeCompare(a.played))].map((w) => ({ ...w, active: w.name === level })),
  "/props": () => Object.entries({ ...props, "level-name": level }).map(([key, value]) => ({ key, value })),
  "/files": (q) => (q.get("path") ? [file("example.json", 412, 5 * D), file("notes.txt", 96, 8 * D)] : [file("config", 0, 2 * D, true), file("logs", 0, H, true), file("mods", 0, 2 * D, true), ...worlds.map((w) => file(w.name, 0, now - new Date(w.played), true)), file("banned-players.json", 211, 9 * D), file("ops.json", 118, 20 * D), file("server.properties", 1320, 3 * D), file("whitelist.json", 402, 6 * D)]),
  "/files/text": () => ({ text: "# Sample file\nmotd=Sample server\n", was: "" }),
  "/logs": () => [{ name: "logs/latest.log", kind: "log", size: 48210, time: iso(6e4) }, { name: "logs/yesterday.log.gz", kind: "log", size: 9120, time: iso(1.1 * D) }, { name: "logs/earlier.log.gz", kind: "log", size: 12040, time: iso(3.2 * D) }],
  "/logs/read": (q) => { const l = lines.filter(({ t }) => t.toLowerCase().includes((q.get("find") || "").toLowerCase()) && (!q.get("level") || /\/(WARN|ERROR)\]/.test(t))); return { lines: l, total: l.length, cut: false }; },
  "/pack": () => ({ extras, missing: [], minecraft: "26.4.1", loader: "0.20.1", count: 11, files: [], error: "", latest: { version: "7", builtAt: iso(2 * D) } }),
  "/pack/files": () => ({ index: { files: [...mods.map((m) => listed(m.file, m.name === "Chunky" ? "unsupported" : "required", "required")), ...extras.map((x) => listed(x.file, "required", "unsupported"))] }, server: {}, had: [] }),
  "/publish": () => ({ ready: true, repo: "sample/modpack", server: { name: "Sample server", address: "play.example.com" }, token: "sample", changes: [{ kind: "updated", name: "Lithium", from: "lithium-old.jar", to: "lithium-sample.jar", players: true }, { kind: "added", name: "Chunky", to: "chunky-sample.jar", players: false }], now: { version: "7", at: iso(2 * D), changed: iso(2 * D), building: false, mods: 11 } }),
  "/reach": () => ({ ok: true, address: "play.example.com", version: "26.4.1", ms: 42 }),
  "/backups": () => [0.6, 1.6, 2.6, 3.6, 4.6].map((d, i) => ({ name: `sample-backup-${5 - i}.tar.zst`, size: 1.31e9 - i * 2.4e7, time: iso(d * D) })),
};
const and = (all) => all.join(", ").replace(/, ([^,]*)$/, " and $1");
const online = () => (phase === "running" && people.length ? `${and(people.map(([name]) => name))} ${people.length > 1 ? "are" : "is"} online and will be disconnected` : "");
const agree = (body, title, action, words, danger = true) => { if (!body.confirm) throw Object.assign(new Error(), { ask: { title, action, body: words, danger, token: "sample" } }); };
// What the helper says before it changes the world, word for word.
const first = (body, makes) => (online() ? online() + " while the server restarts. " : phase !== "stopped" ? "The server restarts. " : !makes ? "" : body.ahead ? "The server starts, to make the new world. " : "The server makes the new world the next time it starts. ");
const wants = ({ seed, ahead }) => (seed ? `The seed is “${seed}”.` : "The seed is random.") + (ahead ? ` Then Chunky makes the map ahead, ${ahead.toLocaleString("en")} blocks each way.` : "");
// job plays the steps of a longer change, about as the helper goes through them.
async function job(kind, steps) {
  const mine = (op = { id: Date.now(), kind, step: "", done: false });
  for (const [step, f] of steps.filter(Boolean)) { mine.step = step; f(); await new Promise((r) => setTimeout(r, 1800)); }
  mine.done = true;
}
const state = (to) => { phase = to; since = new Date().toISOString(); };
const stop = ["Saving the world and stopping", () => { state("stopping"); people = []; say("Stopping server"); say("Saving worlds"); }];
const begin = () => { state("starting"); say("Starting minecraft server version 26.4.1"); say(`Preparing level "${level}"`); };
const ready = () => { state("running"); say('Done (11.482s)! For help, type "help"'); };
// making is a start that finds no world, and Chunky's part after it.
const making = ({ ahead }) => [
  ["Making the new world", () => { begin(); say("Selecting global world spawn..."); }],
  ["Making the new world", () => { worlds.push({ name: level, size: 1.8e7, played: new Date().toISOString() }); ready(); }],
  ahead && ["Asking Chunky to make the map", () => { say(`[Chunky] Radius changed to ${ahead}.`); say(`[Chunky] Task started in minecraft:overworld for the square region centered at 0, 0 with radius ${ahead}.`); say("[Chunky] Nothing to confirm!"); }],
];
export async function sample(path, body) {
  const [name, query] = path.split("?"), q = new URLSearchParams(query);
  if (name === "/poll") {
    const on = phase === "running", from = +q.get("after") || 0;
    return { phase, since, op: op && { ...op }, server: { name: "Sample server", installed: true, eula: true, minecraft: "26.4.1", loader: "0.20.1", world: level, noWorld: !here(), worldBytes: here()?.size || 0, diskTotal: 1.96e11, diskFree: 1.61e11, players: { count: on ? people.length : 0, max: 5, enforced: white, online: on ? people.map(([name, ms]) => ({ name, since: iso(ms) })) : [] }, lagHour: 1 }, host: { cpu: 21, memUsed: 5.1e9, memTotal: 1.2e10 }, log: { boot: "sample", lines: lines.filter((l) => l.n > from) } };
  }
  if (body === undefined) return answers[name] ? answers[name](q) : Promise.reject(new Error("There's no sample for this."));
  if (op && !op.done) throw new Error("Something else is still running. Try again when it's done.");
  if (name === "/power") {
    if (body.action !== "start" && online()) agree(body, body.action === "stop" ? "Stop the server?" : "Restart the server?", body.action === "stop" ? "Stop server" : "Restart", online() + ".");
    if (body.action !== "start") people = [];
    if (body.action !== "stop" && !here()) { props["level-seed"] = body.seed ?? props["level-seed"]; job("start", making(body)); } else state(body.action === "stop" ? "stopped" : "running");
    return {};
  }
  if (name === "/worlds/use") {
    if (body.new && worlds.some((w) => w.name.toLowerCase() === body.name.toLowerCase())) throw new Error("There's already a world with that name.");
    const on = phase !== "stopped";
    agree(body, `${body.new ? "Create" : "Switch to"} ${body.name}?`, body.new ? "Create" : "Switch", `${first(body, body.new)}${body.new ? wants(body) + " " : ""}The world you have now stays where it is, and you can switch back.`, !!online());
    job("world", [on && stop, ["Switching worlds", () => { level = body.name; props["level-seed"] = body.new ? body.seed : props["level-seed"]; }], ...(body.new ? (on || body.ahead ? making(body) : []) : on ? [["Starting", begin], ["Starting", ready]] : [])]);
    return {};
  }
  if (name === "/worlds/renew") {
    const on = phase !== "stopped", date = `${level} before ${new Date().toLocaleDateString("sv")}`;
    let to = date;
    for (let i = 2; worlds.some((w) => w.name === to); i++) to = `${date} ${i}`;
    agree(body, `Regenerate ${level}?`, "Regenerate", `${first(body, true)}Everyone starts over in a new world, with an empty inventory. ${wants(body)} The old world stays, as “${to}”, and you can switch back to it.`);
    job("renew", [on && stop, ["Setting the old world aside", () => { state("stopped"); here().name = to; props["level-seed"] = body.seed; }], ...(on || body.ahead ? making(body) : [])]);
    return {};
  }
  if (name === "/worlds/delete") {
    agree(body, `Delete ${body.name}?`, "Delete world", "Everything built in it is gone for good, except in backups made while it was there.");
    worlds.splice(worlds.findIndex((w) => w.name === body.name), 1);
    return {};
  }
  if (name === "/tick") return { ms: 11.8, tps: 20 };
  if (name === "/whitelist") { white = body.enabled; return {}; }
  throw new Error("This is sample data, so nothing was changed.");
}
