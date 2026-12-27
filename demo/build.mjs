// Puts the demos in demo/dist, ready for GitHub Pages. They are the real
// dashboard, the real installer window and the real friends' page, with
// made-up data behind them. Build the dashboard first:
// (cd dashboard/web && npm ci && npm run build) && node demo/build.mjs
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

const root = path.join(import.meta.dirname, ".."), at = (...f) => path.join(root, ...f), out = (...f) => at("demo/dist", ...f);
const text = (f) => readFileSync(at(f), "utf8"), base64 = (f) => readFileSync(at(f)).toString("base64");
// Fails loudly when the real file no longer looks the way this expects.
const swap = (s, ...pairs) => pairs.reduce((s, [from, to]) => { if (!s.includes(from)) throw new Error("not found: " + from); return s.replaceAll(from, () => to); }, s);

rmSync(out(), { recursive: true, force: true });
for (const d of ["installer", "page"]) mkdirSync(out(d), { recursive: true });
const { name, id } = JSON.parse(text("freemc.json")), index = JSON.parse(text("installer/pack/modrinth.index.json"));

// The way in, and what it shares with the installer's demo.
const css = swap(text("installer/site/site.css"), ["url(/geist.woff2)", "url(geist.woff2)"]);
writeFileSync(out("demo.css"), css + text("demo/demo.css"));
for (const f of ["geist.woff2", "OFL-Geist.txt", "icon.svg"]) cpSync(at("installer/site", f), out(f));
const prompt = /```text\n([^]*?)\n```/.exec(text("HANDOFF.md"))[1].replace(/(?<!\n)\n(?!\n)/g, " "), plain = (s) => s.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
writeFileSync(out("index.html"), swap(text("demo/index.html"), ["{{prompt}}", plain(prompt)]));
cpSync(at("demo/copy.js"), out("copy.js")); cpSync(at("docs/card.png"), out("card.png"));

// The dashboard, told that it's a demo.
cpSync(at("dashboard/web/dist"), out("dashboard"), { recursive: true });
writeFileSync(out("dashboard/index.html"), swap(text("dashboard/web/dist/index.html"), ['<html lang="en">', '<html lang="en" data-demo>'], ["<title>Minecraft server</title>", "<title>Dashboard demo</title>"]));

// The friends' page. Its buttons lead to the installer's demo.
writeFileSync(out("page/site.css"), css + text("demo/tag.css"));
cpSync(at("installer/site/geist.woff2"), out("page/geist.woff2")); cpSync(at("installer/site/icon.svg"), out("page/icon.svg"));
writeFileSync(out("page/index.html"), swap(text("installer/site/index.html"), ['href="/windows"', 'href="../installer/"'], ['href="/mac"', 'href="../installer/"'], ['href="/', 'href="'], ['src="/', 'src="'], [`<b>${plain(name)}</b></div>\n<main>`, `<b>${plain(name)}</b><a class="tag" href="../">Demo<span>, about FreeMC</span></a></div>\n<main>`]));

// The installer's window, exactly as the Mac app loads it.
const mods = index.files.filter((f) => f.env?.client !== "unsupported").length;
const about = { name, id, minecraft: index.dependencies.minecraft, mods };
const icon = `<script>$("icon").src = "data:image/png;base64,${base64("installer/pack/icon.png")}"; const about = ${JSON.stringify(about)};\n${text("demo/window.js")}</script>`;
writeFileSync(out("installer/window.html"), swap(text("installer/cmd/installer/window.html"), ["GEIST", base64("installer/cmd/installer/fonts/geist.woff2")]) + icon);
writeFileSync(out("installer/index.html"), swap(text("demo/installer.html"), ["{{name}}", plain(name)]));
cpSync(at("demo/installer.js"), out("installer/installer.js"));
console.log("Built demo/dist");
