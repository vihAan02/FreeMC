// Checks the functions on Vercel that publish the mod list, knock on the
// server and fetch heads, with a stand-in for the helper, GitHub, Modrinth and
// Mojang:
// node --test test/publish.mjs
import { after, before, test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import https from "node:https";
import net from "node:net";
import os from "node:os";
import path from "node:path";

const dir = mkdtempSync(path.join(os.tmpdir(), "publish-")), at = (f) => path.join(dir, f), pem = (f) => readFileSync(at(f), "utf8");
const ssl = (...a) => execFileSync("openssl", a, { stdio: "pipe" });
let titles = "", mine, calls = [], repo, wrongKey = false, moved = false, publish, reach, relay, heads, skinAt, down = false, checked, changes, links, settings, inside, ping, server;

const PNG = Buffer.from("89504e470d0a1a0a0000000d49484452000000400000004008060000", "hex");
const sha = (s) => createHash("sha512").update(s).digest("hex");
const mod = (id, name, v, env = {}) => ({ id, name, file: `${name}-${v}.jar`, hash: sha(name + v), env: { client: "required", server: "required", ...env } });
const known = {};
const entry = (m) => {
  const url = `https://cdn.modrinth.com/data/${m.id}/versions/x/${m.file}`;
  known[m.hash] = { project_id: m.id, title: m.name, files: [{ filename: m.file, url, size: 1000, hashes: { sha1: "1".repeat(40), sha512: m.hash } }] };
  return { path: "mods/" + m.file, hashes: { sha1: "1".repeat(40), sha512: m.hash }, env: m.env, downloads: [url], fileSize: 1000 };
};
const list = (...mods) => ({ formatVersion: 1, game: "minecraft", versionId: "auto", name: "my-server", dependencies: { minecraft: "26.4.1", "fabric-loader": "0.20.1" }, files: mods.map(entry) });
const A = mod("AAAAAAAA", "sodium", "1"), A2 = mod("AAAAAAAA", "sodium", "2"), B = mod("BBBBBBBB", "jade", "1"), C = mod("CCCCCCCC", "spark", "1", { client: "unsupported" }), P = mod("PPPPPPPP", "zoomify", "1", { server: "unsupported" }), Q = mod("QQQQQQQQ", "iris", "1", { server: "unsupported" });

function answers(url, o) {
  const u = new URL(url), body = o.body && JSON.parse(o.body), reply = (x, status = 200) => new Response(typeof x === "string" ? x : JSON.stringify(x), { status });
  calls.push([o.method || "GET", u.pathname, body, o.headers]);
  if (u.host === "api.modrinth.com") {
    assert.equal(o.headers.authorization, undefined, "the key must never reach Modrinth");
    if (u.pathname === "/v2/version_files") return reply(Object.fromEntries(body.hashes.filter((h) => known[h]).map((h) => [h, known[h]])));
    return reply(JSON.parse(u.searchParams.get("ids")).map((id) => ({ id, title: Object.values(known).find((k) => k.project_id === id).title.toUpperCase() })).map((x) => (titles ? { ...x, title: titles } : x)));
  }
  if (/mojang|minecraft/.test(u.host)) {
    assert.equal(o.headers?.authorization, undefined, "the key must never reach Mojang");
    if (down) return reply({}, 429);
    if (u.host === "api.minecraftservices.com") return reply(body.filter((n) => n !== "nobody").map((n) => ({ id: (n === "bare" ? "b" : "a").repeat(32), name: n.toUpperCase() })));
    if (u.host === "textures.minecraft.net") return new Response(PNG);
    return reply(u.pathname.endsWith("b") ? { properties: [] } : { properties: [{ name: "textures", value: Buffer.from(JSON.stringify({ textures: { SKIN: { url: "http://textures.minecraft.net/texture/abc123" } } })).toString("base64") }] });
  }
  assert.equal(u.host, "api.github.com");
  if (wrongKey) return reply({}, 401);
  const p = u.pathname.replace("/repos/someone/some-server", "");
  if (p.startsWith("/contents/")) return reply(repo[p.slice(10)]);
  if (p === "/git/ref/heads/main") return reply({ object: { sha: "head" } });
  if (p === "/git/commits/head") return reply({ tree: { sha: "tree" } });
  if (p === "/git/trees") return reply({ sha: "newtree" });
  if (p === "/git/commits") return reply({ sha: "newcommit" });
  if (p === "/git/refs/heads/main") return moved ? reply({}, 422) : reply({});
  if (p === "/releases/latest") return reply({ tag_name: "v7", published_at: "2026-12-25T00:00:00Z" });
  if (p === "/commits") return reply([{ commit: { message: "Remove SPARK\n\n[skip ci]", committer: { date: "2026-12-26T00:00:00Z" } } }, { commit: { message: "Add JADE", committer: { date: "2026-12-25T00:00:00Z" } } }]);
  if (p.startsWith("/actions/")) return reply({}, 403);
  throw new Error("unexpected " + url);
}

before(async () => {
  ssl("req", "-x509", "-sha256", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-pkeyopt", "ec_param_enc:named_curve", "-nodes", "-keyout", at("ca.key"), "-out", at("ca.pem"), "-subj", "/CN=test", "-days", "2");
  for (const [n, ext] of [["server", "subjectAltName=DNS:mcdash-helper"], ["client", "extendedKeyUsage=clientAuth"]]) {
    writeFileSync(at(n + ".ext"), ext);
    ssl("req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-pkeyopt", "ec_param_enc:named_curve", "-nodes", "-keyout", at(n + ".key"), "-out", at(n + ".csr"), "-subj", "/CN=" + n);
    ssl("x509", "-req", "-sha256", "-in", at(n + ".csr"), "-CA", at("ca.pem"), "-CAkey", at("ca.key"), "-CAcreateserial", "-out", at(n + ".pem"), "-days", "2", "-extfile", at(n + ".ext"));
  }
  server = https.createServer({ key: pem("server.key"), cert: pem("server.pem"), ca: pem("ca.pem"), requestCert: true, rejectUnauthorized: true }, (req, res) => {
    const ok = req.headers.cookie === "__Host-mcdash=good" && ["/pack/files", "/players"].includes(req.url);
    if (ok && !mine) { res.writeHead(404, { "content-type": "text/plain" }); return res.end("404 page not found\n"); }
    res.writeHead(ok ? 200 : 401); res.end(JSON.stringify(ok ? mine : { error: "Sign in first." }));
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  process.env.MC_HELPER = "mcd1." + Buffer.from(JSON.stringify({ url: `https://127.0.0.1:${server.address().port}`, ca: pem("ca.pem"), cert: pem("client.pem"), key: pem("client.key") })).toString("base64url");
  process.env.GITHUB_PACK_TOKEN = "throwaway-test-value";
  process.env.VERCEL_GIT_REPO_OWNER = "someone"; process.env.VERCEL_GIT_REPO_SLUG = "some-server"; delete process.env.PACK_REPO;
  globalThis.fetch = async (u, o = {}) => answers(u, o);
  ({ default: publish, checked, changes, links, settings } = await import("../web/api/publish.js"));
  ({ default: reach, inside, ping } = await import("../web/api/reach.js"));
  ({ default: heads, skinAt } = await import("../web/api/heads.js"));
  ({ default: relay } = await import("../web/api/relay.js"));
});
after(() => { server.close(); server.closeAllConnections(); rmSync(dir, { recursive: true, force: true }); });

const about = { id: "my-server", memoryMB: 0, updates: "https://github.com/x", server: { name: "my-server", address: "" } };
function start(on, now, to = { name: "my-server", address: "" }) {
  calls = []; wrongKey = moved = false; mine = { index: now, server: to };
  repo = { "installer/pack/modrinth.index.json": JSON.stringify(on), "installer/pack/installer.json": JSON.stringify(about) };
}
const ask = async (fn, { cookie = "good", ...o } = {}) => {
  const r = await fn.fetch(new Request("https://page.example/api/publish", { ...o, headers: { cookie: "other=1; __Host-mcdash=" + cookie, host: "page.example", ...o.headers } }));
  return [r.status, await r.json()];
};
const push = (token, headers = { "x-mcdash": "1" }) => ask(publish, { method: "POST", headers, body: JSON.stringify({ token }) });
const wrote = () => calls.filter(([m, p]) => m !== "GET" && !p.startsWith("/v2/"));

test("shows what changes, then publishes exactly that", async () => {
  start(list(A, B), list(A2, C), { name: "my-server", address: "203.0.113.5" });
  const [status, r] = await ask(publish);
  assert.equal(status, 200);
  assert.deepEqual(r.changes.map((c) => [c.kind, c.name, c.players]), [["removed", "JADE", true], ["updated", "SODIUM", true], ["added", "SPARK", false], ["updated", "The server that Play joins", true]]);
  assert.deepEqual([r.now.version, r.now.mods], ["7", 2]);
  assert.equal(wrote().length, 0, "looking changes nothing");
  assert.equal(JSON.stringify(r).includes("throwaway"), false, "the key stays on the server");

  const [done, sent] = await push(r.token);
  assert.deepEqual([done, sent], [200, { commit: "newcommit", players: true }]);
  const tree = calls.find(([, p]) => p.endsWith("/git/trees"))[2];
  assert.equal(tree.base_tree, "tree");
  const files = Object.fromEntries(tree.tree.map((t) => [t.path, JSON.parse(t.content)]));
  assert.deepEqual(Object.keys(files), ["installer/pack/modrinth.index.json", "installer/pack/installer.json"]);
  assert.deepEqual(files["installer/pack/modrinth.index.json"].files.map((f) => f.path), ["mods/sodium-2.jar", "mods/spark-1.jar"]);
  assert.deepEqual(files["installer/pack/installer.json"], { ...about, server: { name: "my-server", address: "203.0.113.5" } });
  const commit = calls.find(([m, p]) => m === "POST" && p.endsWith("/git/commits"))[2];
  assert.deepEqual(commit.parents, ["head"]);
  assert.match(commit.message, /^Update the pack: 4 changes\n\n- Remove JADE\n- Update SODIUM from sodium-1\.jar to sodium-2\.jar/);
  assert.equal(calls.find(([m]) => m === "PATCH")[2].force, false);
});

test("nothing goes out without a session, the page's own request and a fresh look", async () => {
  start(list(A), list(A2));
  assert.equal((await ask(publish, { cookie: "bad" }))[0], 401);
  assert.equal((await ask(publish, { method: "POST", cookie: "bad", headers: { "x-mcdash": "1" }, body: "{}" }))[0], 401);
  const [, { token }] = await ask(publish);
  assert.equal((await push(token, {}))[0], 403);
  assert.equal((await push(token, { "x-mcdash": "1", origin: "https://evil.example" }))[0], 403);
  assert.equal((await push("old"))[0], 409);
  mine = { index: list(A2, B), server: {} }; // the list changed after the look
  assert.equal((await push(token))[0], 409);
  assert.equal(wrote().length, 0);
  start(list(A), list(A));
  assert.deepEqual(await push("any"), [200, { same: true }]);
  assert.equal(wrote().length, 0);
});

test("players-only mods stay when the server doesn't know them", async () => {
  // The server was set up from its folder, and never got the players-only mods.
  for (const had of [undefined, [], "yes"]) {
    start(list(A, B, P, Q), list(A2)); mine.had = had;
    const [status, r] = await ask(publish);
    assert.equal(status, 200);
    assert.match(r.hold, /doesn't know your 2 players-only mods yet.*Give the server your mod list/);
    assert.deepEqual(r.changes.map((c) => [c.kind, c.name]), [["removed", "JADE"], ["updated", "SODIUM"]], "only what the server can know");
    assert.deepEqual([r.now.version, r.server.name], ["7", "my-server"], "the rest of the page still works");
    const [no, why] = await push(r.token);
    assert.equal(no, 409); assert.equal(why.error, r.hold);
    assert.equal(wrote().length, 0);
  }
  // Nothing else changed, but it's still not the same list.
  start(list(A, P), list(A));
  let [, r] = await ask(publish);
  assert.match(r.hold, /your players-only mod yet/); assert.deepEqual(r.changes, []);
  assert.equal((await push(r.token))[0], 409);
  // One that the server does know is no reason to wait.
  start(list(A, P), list(A2, P));
  [, r] = await ask(publish);
  assert.equal(r.hold, ""); assert.equal((await push(r.token))[0], 200);
  // Really removed by the owner.
  start(list(A, P, Q), list(A)); mine.had = [Q.id];
  [, r] = await ask(publish);
  assert.match(r.hold, /your players-only mod yet/, "knowing one doesn't mean knowing all"); assert.deepEqual(r.changes.map((c) => c.id), [Q.id]);
  assert.equal((await push(r.token))[0], 409);
  start(list(A, P, Q), list(A, Q)); mine.had = [P.id, Q.id];
  [, r] = await ask(publish);
  assert.equal(r.hold, ""); assert.deepEqual(r.changes.map((c) => [c.kind, c.name, c.players]), [["removed", "ZOOMIFY", true]]);
  assert.equal((await push(r.token))[0], 200);
  assert.equal(calls.find(([, p]) => p.endsWith("/git/trees"))[2].tree[0].content.includes("zoomify"), false);
});

test("a change that only the server notices makes no installer", async () => {
  const own = (m) => ({ ...m, env: { client: "unsupported", server: "required" } });
  start(list(A, own(C)), list(A));
  let [, r] = await ask(publish);
  assert.equal(r.now.changed, "2026-12-25T00:00:00Z", "a quiet commit isn't a change that friends wait for");
  assert.deepEqual((await push(r.token))[1], { commit: "newcommit", players: false });
  const said = () => calls.find(([m, p]) => m === "POST" && p.endsWith("/git/commits"))[2].message;
  assert.match(said(), /\[skip ci\]/);
  // Nobody else's words may keep an update from friends.
  start(list(A), list(A2)); titles = "Sodium [skip ci]";
  [, r] = await ask(publish); await push(r.token); titles = "";
  assert.match(said(), /^Update Sodium skip ci/); assert.doesNotMatch(said(), /\[/);
});

test("new versions of Minecraft and Fabric go out with the list", async () => {
  start(list(A, P), { ...list(A2, P), dependencies: { minecraft: "27.1", "fabric-loader": "0.21.0" } });
  const [, r] = await ask(publish);
  assert.deepEqual(r.changes.map((c) => [c.name, c.to]), [["Fabric", "0.21.0"], ["Minecraft", "27.1"], ["SODIUM", "sodium-2.jar"]]);
  assert.equal((await push(r.token))[0], 200);
  assert.deepEqual(JSON.parse(calls.find(([, p]) => p.endsWith("/git/trees"))[2].tree[0].content).dependencies, { minecraft: "27.1", "fabric-loader": "0.21.0" });
});

test("the downloads for friends come from GitHub alone", async () => {
  const at = "https://github.com/x/releases/latest", evil = "https://evil.example";
  assert.deepEqual(links({ id: "my-server", home: at }), { page: at, windows: at + "/download/my-server-installer.exe", mac: at + "/download/my-server-installer.dmg" });
  assert.deepEqual(links({ id: "my-server", home: "https://friends.example.com/" }), { page: "https://friends.example.com", windows: "https://friends.example.com/windows", mac: "https://friends.example.com/mac" });
  for (const home of [undefined, "", "javascript:alert(1)", "http://x.example", "https://a:b@x.example", 5]) assert.equal(links({ home }).page, "https://github.com/someone/some-server/releases/latest");
  start(list(A), list(A)); Object.assign(mine, { links: { page: evil }, server: { ...mine.server, home: evil }, home: evil });
  assert.equal(JSON.stringify((await ask(publish))[1]).includes("evil"), false);
});

test("a helper from before this page gets a clear answer", async () => {
  start(list(A), list(A)); mine = null;
  for (const fn of [publish, reach]) {
    const [status, r] = await ask(fn);
    assert.equal(status, 502); assert.equal(r.old, true); assert.match(r.error, /older than this page.*Update it once/);
  }
  assert.equal((await push("any"))[0], 502);
  assert.equal(wrote().length, 0);
});

test("says what's wrong in plain words", async () => {
  start(list(A), list(A2)); wrongKey = true;
  let [status, r] = await ask(publish);
  assert.equal(status, 502); assert.match(r.error, /doesn't accept the key/);
  start(list(A), list(A2));
  const [, { token }] = await ask(publish);
  moved = true; [status, r] = await push(token);
  assert.equal(status, 409); assert.match(r.error, /same moment/);
  const kept = process.env.GITHUB_PACK_TOKEN; delete process.env.GITHUB_PACK_TOKEN;
  assert.equal((await ask(publish))[1].ready, false);
  assert.equal((await ask(publish, { cookie: "bad" }))[0], 401);
  assert.equal((await push(token))[0], 503);
  process.env.GITHUB_PACK_TOKEN = kept;
});

test("a list from a bad mod gets nowhere", async () => {
  const good = list(A, B), change = (f) => { const l = structuredClone(good); f(l); return l; };
  const refused = (l, why) => assert.rejects(checked(l, "my-server"), (e) => { assert.match(e.message, why); return true; });
  await refused(change((l) => { l.files[0].hashes.sha512 = sha("evil"); }), /Modrinth doesn't know/);
  await refused(change((l) => { l.files[0].hashes.sha512 = "x"; }), /can't be read/);
  await refused(change((l) => { l.files = []; }), /empty/);
  await refused(change((l) => { l.dependencies.minecraft = "1; rm"; }), /versions/);
  await refused(list(A, A2), /Two versions/);
  // Whatever else it claims is replaced with what Modrinth says.
  const l = await checked(change((l) => { Object.assign(l, { name: "evil", overrides: 1 }); Object.assign(l.files[0], { path: "../../x", downloads: ["https://evil.example/x.jar"], fileSize: 1, env: { client: "odd" }, extra: 1 }); }), "my-server");
  assert.equal(JSON.stringify(l).includes("evil"), false);
  assert.deepEqual(l.files.map((f) => [f.path, f.fileSize, f.env.client]), [["mods/jade-1.jar", 1000, "required"], ["mods/sodium-1.jar", 1000, "required"]]);
  known[A.hash].files[0].filename = "../x.jar"; await refused(good, /can't be used/); known[A.hash].files[0].filename = A.file;
});

test("who needs a mod counts as a change", () => {
  const own = (m) => ({ ...m, env: { client: "unsupported", server: "required" } });
  assert.deepEqual(changes(list(A), list(own(A))).map((c) => c.kind), ["kept"]);
  assert.deepEqual(changes(list(own(A)), list(A)).map((c) => c.kind), ["shared"]);
  assert.deepEqual(changes(list(A), { ...list(A), dependencies: { minecraft: "27.1", "fabric-loader": "0.20.1" } }).map((c) => [c.name, c.from, c.to]), [["Minecraft", "26.4.1", "27.1"]]);
});

test("addresses", async () => {
  for (const a of ["play.example.com", "203.0.113.5:25565", "a:1"]) assert.equal(settings(about, { name: "x", address: a }).server.address, a);
  assert.equal(settings(about, {}), about);
  for (const a of ["a b", "a:0", "a:70000", "-x", "https://x", "a:1:2", "$(x)"]) assert.throws(() => settings(about, { name: "x", address: a }), a);
  for (const n of ["", "a\nb", "\ud83c\udf84", "x".repeat(61), "\u4e16".repeat(40), "a\u00a0b", "a\u200bb"]) assert.throws(() => settings(about, { name: n, address: "a" }));
  for (const ip of ["10.0.0.1", "192.168.1.4", "172.20.0.1", "127.0.0.1", "169.254.169.254", "100.100.1.1", "0.0.0.0"]) assert.equal(inside(ip), true, ip);
  for (const ip of ["203.0.113.5", "8.8.8.8", "172.32.0.1", "100.63.0.1"]) assert.equal(inside(ip), false, ip);
  start(list(A), list(A), { name: "x", address: "127.0.0.1" });
  assert.match((await ask(reach))[1].why, /inside a private network/);
  assert.equal((await ask(reach, { cookie: "bad" }))[0], 401);
  mine.server = {}; assert.equal((await ask(reach))[0], 422);
});

test("knocks like a game would", async () => {
  const open = (talk) => new Promise((r) => { const s = net.createServer((c) => { c.on("error", () => {}); talk(c); }); s.listen(0, "127.0.0.1", () => r(s)); });
  const words = Buffer.from(JSON.stringify({ version: { name: "26.4.1" }, description: "x".repeat(300) })), vi = (n) => Buffer.from([(n & 127) | 128, n >> 7]);
  const body = Buffer.concat([Buffer.from([0]), vi(words.length), words]), reply = Buffer.concat([vi(body.length), body]);
  let asked;
  const game = await open((c) => c.once("data", (d) => { asked = d; c.write(reply.subarray(0, 5)); setTimeout(() => c.write(reply.subarray(5)), 30); }));
  const r = await ping("127.0.0.1", "play.example.com", game.address().port);
  assert.equal(r.version, "26.4.1");
  assert.ok(asked.includes("play.example.com") && asked.subarray(-2).equals(Buffer.from([1, 0])));
  game.close();
  const web = await open((c) => c.once("data", () => c.end("HTTP/1.1 400 Bad Request\r\n\r\n")));
  await assert.rejects(ping("127.0.0.1", "x", web.address().port), (e) => e.open === true);
  const port = web.address().port; await new Promise((r) => web.close(r));
  await assert.rejects(ping("127.0.0.1", "x", port), (e) => e.code === "ECONNREFUSED" && !e.open);
  const mute = await open(() => {});
  await assert.rejects(ping("127.0.0.1", "x", mute.address().port, 200), (e) => e.open === true);
  mute.close();
});

test("the relay still works, and knows a damaged link", async () => {
  start(list(A), list(A));
  const go = (to, o = {}) => relay.fetch(new Request("https://page.example/api/relay?to=" + encodeURIComponent(to), { headers: { cookie: "__Host-mcdash=good", ...o.headers }, method: o.method }));
  assert.equal((await go("/pack/files")).status, 200);
  assert.equal((await go("//evil.example/x")).status, 400);
  assert.equal((await go("/pack/files", { method: "POST" })).status, 403);
});

test("fetches heads from Mojang, for someone who is signed in", async () => {
  start(list(A), list(A));
  const get = async (names, cookie = "good") => { const r = await heads.fetch(new Request("https://page.example/api/heads?names=" + encodeURIComponent(names), { headers: { cookie: "__Host-mcdash=" + cookie } })); return [r.status, await r.json()]; };
  const out = () => calls.filter(([, p]) => !p.startsWith("/repos")).length;
  assert.equal((await get("Some_One", "bad"))[0], 401);
  assert.equal(out(), 0, "no name leaves without a session");
  const skin = PNG.toString("base64");
  assert.deepEqual(await get("Some_One,some_one,nobody,bare,../x,a b"), [200, { heads: { some_one: skin, nobody: null, bare: null } }]);
  assert.deepEqual(calls[0][2], ["some_one", "nobody", "bare"], "only real names, each once");
  calls = [];
  await get("some_one,nobody"); assert.equal(out(), 0, "known ones aren't asked for again");
  await get(Array.from({ length: 25 }, (_, i) => "p" + i).join(",")); assert.deepEqual(calls.filter(([m]) => m === "POST").map((c) => c[2].length), [10, 10, 5]);
  down = true; assert.deepEqual(await get("some_one,later"), [200, { heads: { some_one: skin } }]);
  down = false; assert.deepEqual(await get("later"), [200, { heads: { later: skin } }]);
});

test("only follows a skin to Mojang's picture server", () => {
  const p = (url) => ({ properties: [{ name: "textures", value: Buffer.from(JSON.stringify({ textures: { SKIN: { url } } })).toString("base64") }] });
  assert.equal(skinAt(p("http://textures.minecraft.net/texture/ab12")), "https://textures.minecraft.net/texture/ab12");
  for (const bad of ["http://169.254.169.254/texture/ab", "https://textures.minecraft.net.evil.example/texture/ab", "http://textures.minecraft.net/other", "file:///etc/passwd", ""]) assert.equal(skinAt(p(bad)), null);
  for (const bad of [null, {}, { properties: [] }]) assert.equal(skinAt(bad), null);
});
