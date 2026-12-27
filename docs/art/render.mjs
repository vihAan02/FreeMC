// Makes the README's pictures from art.html and from the real demos, with the
// Chrome on this computer. Needs Node 22.2 or newer. Put the demos together
// first, as demo/build.mjs says, then:
// node docs/art/render.mjs
import { writeFileSync } from "node:fs";
import path from "node:path";
import { crc32 } from "node:zlib";
import { chrome, serve } from "./chrome.mjs";

const root = path.join(import.meta.dirname, "../.."), site = await serve(root), c = await chrome();
const save = (name, png) => { writeFileSync(path.join(root, "docs", name + ".png"), png); console.log(`${name}.png ${Math.round(png.length / 1024)} KB`); };

// The drawings, for wide screens and for phones.
await c.size(860, 900);
await c.open(site.url + "/docs/art/art.html");
for (const id of ["hero", "steps", "world", "mods", "how", "cost", "try-dashboard", "try-installer", "try-page"]) save(id, await c.picture("#" + id));
await c.size(400, 900, 2);
await c.wait(200);
for (const id of ["hero", "steps", "world", "mods", "how", "cost"]) save(id + "-phone", await c.picture("#" + id));

// The card that shows up where someone shares a link to FreeMC. It has the top
// of the real dashboard on it, as a phone shows it, and the real installer.
const part = async (js, height, scale) => { const { x, y, width } = await c.run(`(() => { const r = (${js}).getBoundingClientRect(); return { x: r.x + scrollX, y: r.y + scrollY, width: r.width }; })()`); return (await c.send("Page.captureScreenshot", { format: "png", clip: { x, y, width, height, scale } })).data; };
await c.size(352, 900, 1);
await c.open(site.url + "/demo/dist/dashboard/");
await c.run("document.querySelectorAll('.note, .tag').forEach((e) => (e.closest('main > .page') || e).remove())");
await c.wait(300);
await c.run("scrollTo(0, document.querySelector('.hero').getBoundingClientRect().y - 54)"); // the players, right under the bar
await c.wait(200);
const dash = await part("document.querySelector('header')", 205, 500 / 352);
await c.size(900, 800, 1);
await c.open(site.url + "/demo/dist/installer/");
await c.wait(1500);
await c.run(`(() => { const f = document.querySelector("iframe"); f.style.height = "234px"; f.contentDocument.head.insertAdjacentHTML("beforeend", "<style>main { height: 105px } .bar, footer { display: none }</style>"); })()`); // shorter than the real one, and without the small print
await c.wait(200);
const app = await part("document.querySelector('.app-window')", 264, 510 / 462);
await c.size(1280, 640, 1);
await c.open(site.url + "/docs/art/card.html");
await c.run(`Promise.all(Object.entries(${JSON.stringify({ dash, app })}).map(([id, png]) => { const i = document.getElementById(id); i.src = "data:image/png;base64," + png; return i.decode(); })).then(() => 1)`);
await c.wait(200);
save("card", await c.picture("body"));

// The real dashboard and friends' page, in a thin frame.
const shots = { dashboard: ["/demo/dist/dashboard/", 1280, 0, 860], page: ["/demo/dist/page/", 760, 616, 422] };
for (const [name, [url, w, h, wide]] of Object.entries(shots)) {
  await c.size(w, h || 900);
  await c.open(site.url + url);
  await c.run("document.querySelectorAll('.note, .tag').forEach((e) => e.remove())");
  await c.wait(200);
  if (!h) await c.size(w, await c.run("document.documentElement.scrollHeight"));
  await c.wait(200);
  const png = Buffer.from((await c.send("Page.captureScreenshot", { format: "png" })).data, "base64"); // only what fits the window
  await c.size(860, 900);
  await c.open(site.url + "/docs/art/art.html");
  await c.run(`(async () => { const i = document.querySelector("#shot img"); i.width = ${wide - 2}; i.src = "data:image/png;base64,${png.toString("base64")}"; await i.decode(); })()`);
  save(name, await c.picture("#shot .frame"));
}

// The real installer window from Install to Play, as a moving PNG. A viewer
// that can't move it shows the first frame.
await c.size(900, 800);
await c.open(site.url + "/demo/dist/installer/");
await c.wait(1500);
const frames = [], until = (words) => c.run(`document.querySelector("iframe").contentDocument.body.innerText.includes(${JSON.stringify(words)})`);
const box = await c.run(`(() => { const r = document.querySelector(".app-window").getBoundingClientRect(); return { x: r.x, y: r.y, width: r.width, height: r.height }; })()`);
await c.run(`document.querySelector(".desk").style.background = "none"; document.querySelector(".app-window").style.boxShadow = "none"; document.documentElement.style.background = document.body.style.background = document.querySelector(".stage").style.background = "transparent"`);
const shoot = async () => Buffer.from((await c.send("Page.captureScreenshot", { format: "png", clip: { ...box, scale: 0.75 } })).data, "base64");
const add = (png, ms) => { const last = frames.at(-1); if (last?.png.equals(png)) last.ms += ms; else frames.push({ png, ms }); };
add(await shoot(), 1800);
await c.run(`document.querySelector("iframe").contentWindow.pressButton()`);
for (let t = Date.now(), done = false; !done;) { done = await until("All set"); if (!done) { const png = await shoot(), now = Date.now(); add(png, now - t); t = now; await c.wait(140); } }
await c.wait(200);
add(await shoot(), 3500);
save("installer", moving(frames));
if (c.errors.length) { console.error(c.errors); process.exitCode = 1; }
await c.close(); site.close();

// moving puts PNG files of the same size into one that plays them in a loop.
function moving(frames) {
  const chunks = (png) => { const all = []; for (let at = 8; at < png.length;) { const n = png.readUInt32BE(at); all.push([png.toString("latin1", at + 4, at + 8), png.subarray(at + 8, at + 8 + n)]); at += 12 + n; } return all; };
  const chunk = (type, data) => { const b = Buffer.concat([Buffer.from(type, "latin1"), data]), n = Buffer.alloc(4), sum = Buffer.alloc(4); n.writeUInt32BE(data.length); sum.writeUInt32BE(crc32(b)); return Buffer.concat([n, b, sum]); };
  const words = (...n) => { const b = Buffer.alloc(4 * n.length); n.forEach((x, i) => b.writeUInt32BE(x, 4 * i)); return b; };
  const head = chunks(frames[0].png)[0][1], out = [frames[0].png.subarray(0, 8), chunk("IHDR", head), chunk("acTL", words(frames.length, 0))];
  let order = 0;
  frames.forEach(({ png, ms }, i) => {
    const parts = chunks(png);
    if (!parts[0][1].equals(head)) throw new Error("A frame has another size or kind.");
    const time = Buffer.alloc(6); time.writeUInt16BE(ms, 0); time.writeUInt16BE(1000, 2);
    out.push(chunk("fcTL", Buffer.concat([words(order++, head.readUInt32BE(0), head.readUInt32BE(4), 0, 0), time])));
    const data = Buffer.concat(parts.filter(([type]) => type === "IDAT").map(([, d]) => d));
    out.push(i ? chunk("fdAT", Buffer.concat([words(order++), data])) : chunk("IDAT", data));
  });
  return Buffer.concat([...out, chunk("IEND", Buffer.alloc(0))]);
}
