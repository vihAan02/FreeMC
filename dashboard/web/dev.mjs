// Runs the page and the relay on your own computer: MC_HELPER=... node dev.mjs
import http from "node:http";
import { readFile } from "node:fs/promises";
import { Readable } from "node:stream";
import path from "node:path";
import heads from "./api/heads.js";
import publish from "./api/publish.js";
import reach from "./api/reach.js";
import relay from "./api/relay.js";

const types = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2" };
const api = { "/api/relay": relay, "/api/publish": publish, "/api/reach": reach, "/api/heads": heads };
const root = path.join(import.meta.dirname, "dist");
http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://" + req.headers.host);
  if (api[url.pathname]) {
    const r = await api[url.pathname].fetch(new Request(url, { method: req.method, headers: req.headers, ...(req.method === "GET" ? {} : { body: Readable.toWeb(req), duplex: "half" }) }));
    const h = {};
    for (const [k, v] of r.headers) h[k] = k === "set-cookie" ? r.headers.getSetCookie() : v;
    res.writeHead(r.status, h);
    if (r.body) Readable.fromWeb(r.body).on("error", () => res.destroy()).pipe(res); else res.end();
    return;
  }
  const file = path.join(root, path.normalize(url.pathname === "/" ? "/index.html" : url.pathname));
  try { const b = await readFile(file); res.writeHead(200, { "content-type": types[path.extname(file)] || "application/octet-stream" }); res.end(b); } catch { res.writeHead(404); res.end("Not found"); }
}).listen(process.env.PORT || 3000, "127.0.0.1", () => console.log("http://localhost:" + (process.env.PORT || 3000)));
