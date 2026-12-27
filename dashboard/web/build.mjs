// Copies the page into dist/, with the Geist fonts and just the icons in use.
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";

rmSync("dist", { recursive: true, force: true });
cpSync("src", "dist", { recursive: true });
for (const d of ["dist/fonts", "dist/licenses"]) mkdirSync(d);
cpSync("node_modules/geist/LICENSE.txt", "dist/licenses/geist.txt");
cpSync("node_modules/lucide-static/LICENSE", "dist/licenses/lucide.txt");
for (const [from, to] of [["geist-sans/Geist-Variable", "geist"], ["geist-mono/GeistMono-Variable", "geist-mono"]])
  cpSync(`node_modules/geist/dist/fonts/${from}.woff2`, `dist/fonts/${to}.woff2`);

const app = ["app.js", "pages.js", "lib.js"].map((f) => readFileSync("src/" + f, "utf8")).join("");
const names = new Set([...app.matchAll(/icon\("([a-z0-9-]+)"/g), ...app.matchAll(/\["[a-z]*", "[A-Z][a-z]+", "([a-z0-9-]+)"/g)].map((m) => m[1]));
const icons = {};
for (const n of names) icons[n] = [...readFileSync(`node_modules/lucide-static/icons/${n}.svg`, "utf8").matchAll(/<(path|circle|rect|line|polyline|ellipse|polygon) ([^>]*?)\/>/g)].map(([, tag, attrs]) => [tag, Object.fromEntries([...attrs.matchAll(/([\w-]+)="([^"]*)"/g)].map((m) => [m[1], m[2]]))]);
writeFileSync("dist/icons.js", "// Icons from Lucide, https://lucide.dev, ISC licence. See licenses/lucide.txt.\n" + "export default " + JSON.stringify(icons) + ";\n");
