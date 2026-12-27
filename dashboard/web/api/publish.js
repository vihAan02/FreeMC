// Puts the mod list on GitHub, where it becomes the next version of the
// installer. Friends then get it with the Update button.
//
// The key to GitHub lives here, in Vercel's settings, and not on the server:
// the mods run there, and a bad one must not be able to reach it. For
// the same reason the list that arrives from there isn't trusted. Every mod
// in it is looked up on Modrinth, and what goes to GitHub is Modrinth's own
// answer. The owner sees what changes before anything is sent.
import { createHash } from "node:crypto";
import { Refused, answer, fromPage, read } from "./_helper.js";

// The repository that this page was deployed from. PACK_REPO, as "owner/name",
// comes first, for a list that lives somewhere else. Its whole address works too.
const { PACK_REPO, VERCEL_GIT_REPO_OWNER: OWNER, VERCEL_GIT_REPO_SLUG: SLUG } = process.env;
const named = (PACK_REPO || (OWNER && SLUG ? `${OWNER}/${SLUG}` : "")).trim().replace(/^https:\/\/github\.com\//, "").replace(/(\.git)?\/?$/, "");
const REPO = /^[\w.-]+\/[\w.-]+$/.test(named) ? named : "";
const FOLDER = "installer/pack", BRANCH = "main", LIST = FOLDER + "/modrinth.index.json", SETTINGS = FOLDER + "/installer.json";
const key = () => (process.env.GITHUB_PACK_TOKEN || "").trim();
const GITHUB = "https://api.github.com", MODRINTH = "https://api.modrinth.com/v2";

async function github(path, { method = "GET", body, raw, missing } = {}) {
  let r;
  try {
    r = await fetch(`${GITHUB}/repos/${REPO}${path}`, { method, body: body && JSON.stringify(body), signal: AbortSignal.timeout(20_000), headers: { authorization: "Bearer " + key(), accept: raw ? "application/vnd.github.raw+json" : "application/vnd.github+json", "x-github-api-version": "2022-11-28", "user-agent": "freemc-dashboard", ...(body && { "content-type": "application/json" }) } });
  } catch { throw new Refused(502, { error: "GitHub can't be reached right now. Nothing was changed." }); }
  if (r.ok) return raw ? r.text() : r.json();
  if (r.status === 404 && missing !== undefined) return missing;
  if (r.status === 401) throw new Refused(502, { error: "GitHub doesn't accept the key any more. It may have expired. Make a new one and paste it into Vercel as GITHUB_PACK_TOKEN.", key: true });
  if (r.status === 403 || r.status === 404) throw new Refused(502, { error: `The key in Vercel can't change ${REPO}. It needs that one repository, with Contents set to Read and write.`, key: true });
  if (r.status === 409 || r.status === 422) throw new Refused(409, { error: "The list on GitHub changed at the same moment. Look at the changes again, then press Install." });
  throw new Refused(502, { error: `GitHub answered with an error (${r.status}). Nothing was changed.` });
}

async function modrinth(path, body) {
  let r;
  try {
    r = await fetch(MODRINTH + path, { method: body ? "POST" : "GET", body: body && JSON.stringify(body), signal: AbortSignal.timeout(20_000), headers: { "user-agent": "freemc-dashboard", ...(body && { "content-type": "application/json" }) } });
    if (r.ok) return await r.json();
  } catch { /* said below */ }
  throw new Refused(502, { error: "Modrinth can't be reached right now, so the mods can't be checked. Nothing was changed." });
}

const VERSION = /^[A-Za-z0-9][A-Za-z0-9.+_-]{0,40}$/, JAR = /^[^/\\:*?"<>|\x00-\x1f]{1,150}\.jar$/, HASH = /^[0-9a-f]{128}$/;
const SIDES = ["required", "optional", "unsupported"];
const wrong = (text) => new Refused(422, { error: text });
const pretty = (x) => JSON.stringify(x, null, 2) + "\n";
const onlyPlayers = (f) => f.env?.client !== "unsupported" && f.env?.server === "unsupported";
const project = (f) => /^https:\/\/cdn\.modrinth\.com\/data\/([A-Za-z0-9]{8})\//.exec(f?.downloads?.[0] || "")?.[1];
const same = (f) => project(f) || f.path;

// checked rebuilds the list from Modrinth's answers. From the server come only
// the choice of files, by checksum, and who needs each of them.
export async function checked(list, name) {
  const files = Array.isArray(list?.files) ? list.files : [];
  if (!files.length || files.length > 400) throw wrong("The server's mod list is empty or can't be read.");
  const { minecraft, "fabric-loader": loader } = list.dependencies || {};
  if (!VERSION.test(minecraft || "") || !VERSION.test(loader || "")) throw wrong("The server's Minecraft and Fabric versions aren't known yet. Start it once first.");
  const hashes = files.map((f) => f?.hashes?.sha512);
  if (!hashes.every((h) => HASH.test(h || ""))) throw wrong("The server's mod list can't be read.");
  const known = await modrinth("/version_files", { hashes, algorithm: "sha512" });
  const out = files.map((f) => {
    const version = known[f.hashes.sha512], found = version?.files?.find((x) => x.hashes?.sha512 === f.hashes.sha512);
    if (!found) throw wrong(`Modrinth doesn't know ${String(f.path).replace(/^mods\//, "").slice(0, 100)}, so friends' installers couldn't fetch it.`);
    if (!JAR.test(found.filename) || !project({ downloads: [found.url] }) || !(found.size > 0)) throw wrong("Modrinth's answer for one of the mods can't be used.");
    const side = (s) => (SIDES.includes(f.env?.[s]) ? f.env[s] : "required");
    return { path: "mods/" + found.filename, hashes: { sha1: found.hashes.sha1, sha512: found.hashes.sha512 }, env: { client: side("client"), server: side("server") }, downloads: [found.url], fileSize: found.size };
  });
  const seen = new Set();
  for (const f of out) {
    for (const k of [f.path.toLowerCase(), project(f)]) if (seen.has(k)) throw wrong(`Two versions of ${f.path.slice(5)} are in the list. Remove one of them first.`); else seen.add(k);
  }
  out.sort((a, b) => (a.path < b.path ? -1 : 1));
  return { formatVersion: 1, game: "minecraft", versionId: "auto", name, dependencies: { minecraft, "fabric-loader": loader }, files: out };
}

const ADDRESS = /^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(:([1-9]\d{0,4}))?$/;
export function settings(now, server) {
  const address = String(server?.address || "").trim(), name = String(server?.name || "").trim();
  if (!address) return now; // not set on the server, so whatever is there stays
  const port = +(ADDRESS.exec(address)?.[3] ?? 1);
  if (!ADDRESS.test(address) || port > 65535 || !name || name.length > 60 || Buffer.byteLength(name) > 100 || !/^[\p{L}\p{M}\p{N}\p{P}\p{S} ]+$/u.test(name) || /[\ud800-\udfff]/.test(name)) throw wrong("The address friends join can't be used. Set it again on the Mods page.");
  return { ...now, server: { ...now.server, name, address } };
}

// changes compares two lists the way a person would: by mod, not by file.
export function changes(was, next) {
  const by = (l) => new Map((l.files || []).map((f) => [same(f), f])), a = by(was), b = by(next);
  const short = (f) => f.path.replace(/^mods\//, ""), forPlayers = (f) => f.env?.client !== "unsupported";
  const out = [];
  for (const [id, f] of b) {
    const old = a.get(id);
    if (!old) out.push({ id, kind: "added", to: short(f), players: forPlayers(f) });
    else if (old.hashes.sha512 !== f.hashes.sha512) out.push({ id, kind: "updated", from: short(old), to: short(f), players: forPlayers(f) || forPlayers(old) });
    else if (forPlayers(old) !== forPlayers(f)) out.push({ id, kind: forPlayers(f) ? "shared" : "kept", to: short(f), players: true });
  }
  for (const [id, f] of a) if (!b.has(id)) out.push({ id, kind: "removed", from: short(f), players: forPlayers(f) });
  for (const [k, label] of [["minecraft", "Minecraft"], ["fabric-loader", "Fabric"]]) if (was.dependencies?.[k] !== next.dependencies[k]) out.push({ kind: "updated", name: label, from: was.dependencies?.[k], to: next.dependencies[k], players: true });
  return out;
}

// links are the downloads for friends. They come from GitHub and never from
// the server, where a bad mod could swap them for its own.
export function links(about) {
  const id = /^[a-z0-9][a-z0-9-]{0,39}$/.test(about.id || "") ? about.id : "my-server";
  let page = `https://github.com/${REPO}/releases/latest`;
  try { const u = new URL(about.home); if (u.protocol === "https:" && !u.username && !u.password && !u.search && !u.hash) page = u.href.replace(/\/+$/, ""); } catch { /* none is set */ }
  if (page.startsWith("https://github.com/")) return { page, windows: `${page}/download/${id}-installer.exe`, mac: `${page}/download/${id}-installer.dmg` };
  return { page, windows: page + "/windows", mac: page + "/mac" };
}

async function plan(req) {
  const [mine, listText, settingsText] = await Promise.all([read(req, "/pack/files"), github(`/contents/${LIST}?ref=${BRANCH}`, { raw: true }), github(`/contents/${SETTINGS}?ref=${BRANCH}`, { raw: true })]);
  const was = JSON.parse(listText), about = JSON.parse(settingsText);
  const next = await checked(mine.index, was.name), nextAbout = settings(about, mine.server);
  // Players-only mods live in the server's list alone. The server names every
  // one it ever had. Any other that's missing wasn't removed by the owner, so
  // it isn't taken from friends either.
  const there = new Set(next.files.map(same)), had = Array.isArray(mine.had) ? mine.had : [], lost = was.files.filter((f) => onlyPlayers(f) && !there.has(same(f)) && !had.includes(same(f))).map(same);
  const hold = lost.length ? `The server doesn't know your ${lost.length === 1 ? "players-only mod" : lost.length + " players-only mods"} yet, so sending its list now would take ${lost.length === 1 ? "it" : "them"} away from your friends. Give the server your mod list, as \"The mod list\" in the dashboard's README says, then come back.` : "";
  const diff = changes(was, next).filter((c) => !lost.includes(c.id));
  if (nextAbout.server?.address !== about.server?.address || nextAbout.server?.name !== about.server?.name) diff.push({ kind: "updated", name: "The server that Play joins", from: about.server?.address || "none", to: nextAbout.server.address, players: true });
  const ids = [...new Set(diff.map((c) => c.id).filter((id) => /^[A-Za-z0-9]{8}$/.test(id || "")))];
  if (ids.length) {
    const names = new Map((await modrinth("/projects?ids=" + encodeURIComponent(JSON.stringify(ids)))).map((p) => [p.id, String(p.title).slice(0, 80)]));
    for (const c of diff) c.name ||= names.get(c.id);
  }
  for (const c of diff) c.name ||= (c.to || c.from).replace(/\.jar$/, "");
  diff.sort((a, b) => a.name.localeCompare(b.name));
  const files = { [LIST]: pretty(next), [SETTINGS]: pretty(nextAbout) };
  // What was looked at is what goes out: this names the exact result.
  return { diff, hold, files, links: links(about), mods: was.files.filter((f) => f.env?.client !== "unsupported").length, server: { name: String(mine.server?.name || ""), address: String(mine.server?.address || "") }, token: createHash("sha256").update(listText + "\0" + settingsText + "\0" + JSON.stringify(files)).digest("base64url") };
}

// A change that friends don't notice needs no new installer. GitHub starts
// nothing for a commit with these words in it.
const QUIET = "[skip ci]";

// published says which version friends can get now, and whether a newer one is
// on its way.
async function published() {
  const [release, commits, runs] = await Promise.all([
    github("/releases/latest", { missing: null }), github(`/commits?sha=${BRANCH}&path=${FOLDER}&per_page=30`),
    // Only the reason for a failure comes from here, so do without if the key can't see it.
    github(`/actions/workflows/release.yml/runs?branch=${BRANCH}&per_page=1`).catch(() => null),
  ]);
  const run = runs?.workflow_runs?.[0], last = commits.find((c) => !c.commit?.message?.includes(QUIET));
  const out = { version: release?.tag_name?.replace(/^v/, "") || "", at: release?.published_at || null, changed: last?.commit?.committer?.date || null };
  out.building = !!run && run.status !== "completed";
  if (run?.status === "completed" && run.conclusion !== "success") Object.assign(out, { failed: true, page: run.html_url });
  return out;
}

export async function look(req) {
  if (!key() || !REPO) { const { server } = await read(req, "/pack/files"); return { ready: false, repo: REPO, server, changes: [] }; }
  const [p, now] = await Promise.all([plan(req), published()]);
  return { ready: true, repo: REPO, server: p.server, changes: p.diff, hold: p.hold, links: p.links, token: p.token, now: { ...now, mods: p.mods } };
}

export async function send(req) {
  if (!fromPage(req)) throw new Refused(403, { error: "That request came from another page." });
  if (!key() || !REPO) throw new Refused(503, { error: "GitHub isn't connected yet." });
  const said = await req.json().catch(() => ({}));
  // The commit it builds on is read first, so a change in between is noticed.
  const [p, head] = await Promise.all([plan(req), github(`/git/ref/heads/${BRANCH}`)]);
  if (p.hold) throw new Refused(409, { error: p.hold });
  if (!p.diff.length) return { same: true };
  if (said.token !== p.token) throw new Refused(409, { error: "The mods changed since you looked. Check the changes again, then press Install." });
  const parent = head.object.sha, base = await github(`/git/commits/${parent}`);
  const tree = await github("/git/trees", { method: "POST", body: { base_tree: base.tree.sha, tree: Object.entries(p.files).map(([path, content]) => ({ path, mode: "100644", type: "blob", content })) } });
  const verbs = { added: "Add", updated: "Update", removed: "Remove", shared: "Share", kept: "Server only:" };
  const players = p.diff.some((c) => c.players);
  const lines = p.diff.map((c) => `${verbs[c.kind]} ${c.name.replace(/[[\]\s]+/g, " ").trim()}`);
  const commit = await github("/git/commits", { method: "POST", body: { message: `${lines.length === 1 ? lines[0] : `Update the pack: ${lines.length} changes`}\n\n${p.diff.map((c, i) => `- ${lines[i]}${c.kind === "updated" ? ` from ${c.from} to ${c.to}` : ""}`).join("\n")}\n${players ? "" : `\nOnly the server changes, so friends need no update. ${QUIET}\n`}`, tree: tree.sha, parents: [parent] } });
  await github(`/git/refs/heads/${BRANCH}`, { method: "PATCH", body: { sha: commit.sha, force: false } });
  return { commit: commit.sha, players };
}

export default { fetch: answer((req) => (req.method === "POST" ? send(req) : look(req))) };
export const config = { maxDuration: 60 };
