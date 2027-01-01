#!/usr/bin/env node
// Puts your server's name and addresses everywhere they belong. Nothing to
// install, only Node.
//
// node setup.mjs --name "Our Server" --repo you/our-server --site https://our-server.vercel.app
// node setup.mjs --check
//
// Name only what changes. What you choose is kept in freemc.json, and --check
// changes nothing: it says whether every file still fits.
//
// name: what friends see, in the installer, on its page and in the launcher
// id: names the downloads and the game's folder. It's made from the name the
//     first time. Changing it later gives your friends a second copy.
// repo: your own copy of this repository, as owner/name
// site: where the friends' page is online
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { parseArgs } from "node:util";

const root = import.meta.dirname, at = (f) => path.join(root, f);
const text = (f) => readFileSync(at(f), "utf8"), read = (f) => JSON.parse(text(f)), pretty = (x) => JSON.stringify(x, null, 2) + "\n";
const stop = (why) => { console.error(why); process.exit(1); };
const START = "my-server", INDEX = "installer/pack/modrinth.index.json", SETTINGS = "installer/pack/installer.json";

let said;
try {
  const words = Object.fromEntries(["name", "id", "repo", "site"].map((k) => [k, { type: "string" }]));
  said = parseArgs({ options: { ...words, check: { type: "boolean" } } }).values;
} catch (e) { stop(e.message); }
const was = read("freemc.json"), now = { name: was.name, id: was.id, repo: was.repo || "", site: was.site || "" };
for (const k of ["name", "id", "repo", "site"]) if (said[k] !== undefined) now[k] = said[k].trim();
now.site = now.site.replace(/\/+$/, "");
now.repo = now.repo.replace(/^https:\/\/github\.com\//, "").replace(/(\.git)?\/?$/, "");
// Only while it's still the one this repository came with.
if (said.name && said.id === undefined && was.id === START) now.id = now.name.normalize("NFKD").toLowerCase().replace(/[^a-z0-9]+/g, "-").slice(0, 40).replace(/^-+|-+$/g, "");

// The same rules as the installer's and the dashboard's.
if (!now.name || [...now.name].length > 40 || !/^[\p{L}\p{M}\p{N}\p{P}\p{S} ]+$/u.test(now.name) || /[\ud800-\udfff/\\]/.test(now.name)) stop("The name can be up to 40 ordinary letters, without slashes or emoji.");
if (!/^[a-z0-9][a-z0-9-]{0,39}$/.test(now.id)) stop('The id may only use a-z, 0-9 and hyphens. Choose one with --id, such as --id our-server.');
if (now.repo && !/^[\w.-]+\/[\w.-]+$/.test(now.repo)) stop("The repo looks like owner/name.");
if (now.site && !/^https:\/\/[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(now.site)) stop("The site looks like https://our-server.vercel.app, with nothing after it.");
if (now.site && !now.repo) stop("Name the repo too, because the friends' page gets its downloads from there.");

const files = { "freemc.json": pretty(now) };

// The name of the pack, which the launcher shows.
const index = read(INDEX), settings = read(SETTINGS), old = index.name;
index.name = now.name;
files[INDEX] = pretty(index);

// Where installers look for updates. The address that Play joins is set in the
// dashboard, and so is a name of its own for the server list.
if (settings.server.name === old) settings.server.name = now.name;
const { updates, home, ...rest } = settings;
files[SETTINGS] = pretty({ ...rest, id: now.id, ...(now.site && { updates: `${now.site}/${now.id}.mrpack`, home: now.site }) });

// The friends' page.
const plain = (s) => s.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
files["installer/site/index.html"] = text("installer/page.html").replaceAll("{{name}}", () => plain(now.name)).replaceAll("{{id}}", now.id);
const latest = `https://github.com/${now.repo || "OWNER/REPO"}/releases/latest/download/`;
const lines = [["/windows", now.id + "-installer.exe"], ["/mac", now.id + "-installer.dmg"], [`/${now.id}.mrpack`, now.id + ".mrpack"], ["/latest.json", "latest.json"]].map(([from, file]) => `    { "source": "${from}", "destination": "${latest}${file}", "permanent": false }`);
files["installer/site/vercel.json"] = text("installer/site/vercel.json").replace(/("redirects": \[\n)[^]*?(\n {2}\])/, (_, a, b) => a + lines.join(",\n") + b);

const changed = Object.keys(files).filter((f) => files[f] !== text(f));
if (said.check) {
  if (changed.length) stop(`These don't fit freemc.json: ${changed.join(", ")}\nRun: node setup.mjs`);
  console.log(`${now.name} (${now.id}): every file fits.`);
} else {
  for (const f of changed) writeFileSync(at(f), files[f]);
  console.log(changed.length ? `Changed ${changed.join(", ")}` : "Nothing to change.");
}
if (!now.repo || !now.site) console.log(`Not set yet: ${[!now.repo && "repo", !now.site && "site"].filter(Boolean).join(" and ")}. No installer is published until both are.`);
