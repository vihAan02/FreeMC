// Takes pictures of web pages with the Chrome on this computer. No packages.
import { spawn } from "node:child_process";
import { createReadStream, existsSync, mkdtempSync, rmSync, statSync } from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";

const types = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2" };
export const serve = (dir, port = 0) => new Promise((ok) => {
  const server = http.createServer((req, res) => {
    let file = path.join(dir, path.normalize(decodeURIComponent(new URL(req.url, "http://x").pathname)));
    if (existsSync(file) && statSync(file).isDirectory()) file = path.join(file, "index.html");
    if (!existsSync(file)) return res.writeHead(404).end();
    res.writeHead(200, { "content-type": types[path.extname(file)] || "application/octet-stream" });
    createReadStream(file).pipe(res);
  }).listen(port, "127.0.0.1", () => ok({ url: `http://127.0.0.1:${server.address().port}`, close: () => { server.closeAllConnections(); server.close(); } }));
});

const CHROME = process.env.CHROME || ["/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium"].find(existsSync);
export async function chrome() {
  const dir = mkdtempSync(path.join(os.tmpdir(), "art-"));
  const p = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + dir, "--no-first-run", "--hide-scrollbars", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
  const at = await new Promise((ok, no) => { let s = ""; p.stderr.on("data", (d) => { const m = /listening on (ws:\S+)/.exec((s += d)); if (m) ok(m[1]); }); p.on("exit", () => no(new Error("Chrome didn't start"))); });
  const ws = new WebSocket(at); await new Promise((ok) => (ws.onopen = ok));
  let n = 0; const waiting = new Map(), errors = [];
  ws.onmessage = ({ data }) => {
    const m = JSON.parse(data);
    if (m.id) { const [ok, no] = waiting.get(m.id); waiting.delete(m.id); m.error ? no(new Error(m.error.message)) : ok(m.result); }
    if (m.method === "Runtime.exceptionThrown") errors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
    if (m.method === "Runtime.consoleAPICalled" && m.params.type === "error") errors.push(m.params.args.map((a) => a.value || a.description).join(" "));
    if (m.method === "Log.entryAdded" && m.params.entry.level === "error") errors.push(m.params.entry.text + " " + (m.params.entry.url || ""));
  };
  const raw = (method, params = {}, sessionId) => new Promise((ok, no) => { waiting.set(++n, [ok, no]); ws.send(JSON.stringify({ id: n, method, params, sessionId })); });
  const { targetId } = await raw("Target.createTarget", { url: "about:blank" }), { sessionId } = await raw("Target.attachToTarget", { targetId, flatten: true });
  const send = (method, params) => raw(method, params, sessionId);
  for (const d of ["Page", "Runtime", "Log"]) await send(d + ".enable");
  await send("Emulation.setDefaultBackgroundColorOverride", { color: { r: 0, g: 0, b: 0, a: 0 } });
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const run = async (expression) => { const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description); return r.result.value; };
  return {
    errors, run, wait, send,
    size: (width, height, scale = 2, mobile = false) => send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: scale, mobile }),
    open: async (url) => { await send("Page.navigate", { url: "about:blank" }); await send("Page.navigate", { url }); for (let i = 0; i < 100; i++) { await wait(50); if (await run("document.readyState === 'complete' && location.href !== 'about:blank'").catch(() => false)) break; } await run("document.fonts.ready.then(() => 1)"); await wait(150); },
    // picture gives a PNG of the whole page, or of one element.
    picture: async (pick) => {
      const box = pick ? await run(`(() => { const r = document.querySelector(${JSON.stringify(pick)}).getBoundingClientRect(); return { x: r.x + scrollX, y: r.y + scrollY, width: r.width, height: r.height }; })()`) : null;
      const { data } = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true, ...(box && { clip: { ...box, scale: 1 } }) });
      return Buffer.from(data, "base64");
    },
    close: async () => { ws.close(); p.kill(); await new Promise((r) => p.on("exit", r)); rmSync(dir, { recursive: true, force: true, maxRetries: 5 }); },
  };
}
