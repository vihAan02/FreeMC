// The way from the page to the server. It passes a request from the page on to
// the helper beside the Minecraft server, and the answer back. It decides
// nothing: the helper checks the password and every session itself.
import https from "node:https";
import { Readable } from "node:stream";
import { BROKEN, fromPage, helper, json, unreachable, visitor } from "./_helper.js";

const PASS_BACK = ["content-type", "content-length", "content-range", "accept-ranges", "etag", "last-modified"];

async function handle(req) {
  const h = helper();
  if (!h) return json(503, { error: "No server is connected yet.", setup: true });
  if (h.broken) return json(502, { error: BROKEN, stale: true });
  const here = new URL(req.url);
  const to = here.searchParams.get("to") || "";
  // Only a plain path on the helper, never another address.
  if (!/^\/[a-z][a-z/-]*(\?[^#]*)?$/.test(to)) return json(400, { error: "That request can't be used." });
  if (req.method !== "GET" && !fromPage(req)) return json(403, { error: "That request came from another page." });
  const body = req.method === "GET" ? null : Buffer.from(await req.arrayBuffer());
  const headers = visitor(req);
  for (const k of ["content-type", "x-mcdash", "range", "if-range"]) if (req.headers.get(k)) headers[k] = req.headers.get(k);
  if (body) headers["content-length"] = body.length;

  const ask = (done, again) => {
    const out = https.request(new URL(to, h.url), { method: req.method, headers, agent: body || again ? h.act : h.look }, (res) => {
      const back = new Headers({ "cache-control": "no-store", "x-content-type-options": "nosniff" });
      for (const k of PASS_BACK) if (res.headers[k]) back.set(k, res.headers[k]);
      for (const c of res.headers["set-cookie"] || []) back.append("set-cookie", c);
      const name = /\/download\?/.test(to) && res.statusCode < 300 && here.searchParams.get("as");
      if (name) back.set("content-disposition", "attachment; filename*=UTF-8''" + encodeURIComponent(name).replace(/['()*]/g, (c) => "%" + c.charCodeAt(0).toString(16)));
      done(new Response(res.statusCode === 304 || res.statusCode === 204 ? null : Readable.toWeb(res), { status: res.statusCode, headers: back }));
    });
    out.setTimeout(to.startsWith("/poll") ? 12_000 : body || /\/download\?/.test(to) ? 280_000 : 35_000, () => out.destroy(new Error("slow")));
    // A machine that is off doesn't say no, so give up on it early.
    out.on("socket", (s) => {
      if (!s.connecting) return;
      const slow = setTimeout(() => out.destroy(new Error("slow")), 9000);
      for (const e of ["secureConnect", "close"]) s.once(e, () => clearTimeout(slow));
    });
    out.on("error", (e) => {
      if (out.reusedSocket && !body && !again && e.code === "ECONNRESET") return ask(done, true);
      done(json(502, unreachable(e)));
    });
    req.signal?.addEventListener("abort", () => out.destroy());
    out.end(body);
  };
  return new Promise((done) => ask(done));
}

export default { fetch: handle };
export const config = { maxDuration: 300 };
