// What the functions in this folder share: the way to the helper beside the
// Minecraft server, and the checks on who is asking. Vercel doesn't serve
// files that start with an underscore.
import https from "node:https";
import tls from "node:tls";

const NAME = "mcdash-helper";
export const OLD = "The helper on your server is older than this page and can't do this yet. Update it once, as the dashboard's README says.";
export const BROKEN = "MC_HELPER in Vercel's settings isn't the whole line. Copy it again, from mcd1. to its end.";
let link;
export function helper() {
  if (link !== undefined) return link;
  // A long line copied out of a terminal can pick up line breaks.
  const raw = (process.env.MC_HELPER || "").replace(/\s+/g, "");
  if (!raw) return (link = null);
  try {
    if (!raw.startsWith("mcd1.")) throw 0;
    const k = JSON.parse(Buffer.from(raw.slice(5), "base64url").toString("utf8"));
    const url = new URL(k.url), ip = /^[\d.]+$|^\[/.test(url.hostname);
    // The certificate is the proof, whatever the address is.
    const safe = { ca: k.ca, cert: k.cert, key: k.key, servername: ip ? NAME : url.hostname, checkServerIdentity: (_, cert) => tls.checkServerIdentity(NAME, cert), minVersion: "TLSv1.3" };
    // Looking reuses connections. Anything that changes something gets its
    // own, because an old one may be dead without either side knowing, and
    // sending a command twice to be sure isn't safe.
    link = { url, look: new https.Agent({ ...safe, keepAlive: true, maxSockets: 16, timeout: 60_000 }), act: new https.Agent({ ...safe, maxSockets: 16 }) };
  } catch {
    link = { broken: true };
  }
  return link;
}

export const json = (status, body) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json", "cache-control": "no-store" } });

// fromPage turns away requests that another website made.
export function fromPage(req) {
  const from = req.headers.get("origin"), host = req.headers.get("x-forwarded-host") || req.headers.get("host");
  return req.headers.get("x-mcdash") === "1" && !(from && new URL(from).host !== host);
}

// Of all the cookies, only ours goes along. Vercel's own stays here.
export function visitor(req) {
  const headers = { host: "mcdash-helper", "x-visitor": (req.headers.get("x-real-ip") || "").trim() };
  const mine = (req.headers.get("cookie") || "").split(/;\s*/).find((c) => c.startsWith("__Host-mcdash="));
  if (mine) headers.cookie = mine;
  return headers;
}

export class Refused extends Error {
  constructor(status, body) { super(body.error); this.status = status; this.body = body; }
}
export const answer = (work) => async (req) => {
  try { return json(200, await work(req)); } catch (e) {
    if (e instanceof Refused) return json(e.status, e.body);
    console.error(e.name, e.message);
    return json(502, { error: "That didn't work. Try again in a moment." });
  }
};

// unreachable tells a machine that is off apart from a link that is out of
// date.
export const unreachable = (e) =>
  /CERT|SIGNATURE|^ERR_SSL_.*ALERT/.test(e.code || "") ? { error: "The link in Vercel's settings is an old one. Make a new one on the server and paste it in.", stale: true } : { error: "Your server can't be reached. The machine it runs on may be off, restarting or offline.", offline: true };

// read asks the helper for something small. The helper only answers someone
// who is signed in, so an answer is also the proof of that.
export function read(req, path) {
  const h = helper();
  if (!h) throw new Refused(503, { error: "No server is connected yet.", setup: true });
  if (h.broken) throw new Refused(502, { error: BROKEN, stale: true });
  return new Promise((done, fail) => {
    const out = https.request(new URL(path, h.url), { headers: visitor(req), agent: h.act }, async (res) => {
      if (res.statusCode === 404) { res.resume(); return fail(new Refused(502, { error: OLD, old: true })); }
      try {
        let text = "";
        for await (const part of res.setEncoding("utf8")) if ((text += part).length > 4e6) throw new Error("too much");
        const data = JSON.parse(text);
        if (res.statusCode === 200) done(data);
        else fail(new Refused(res.statusCode, { error: data.error || "Your server didn't answer that." }));
      } catch { fail(new Refused(502, { error: "Your server gave an answer that can't be read." })); }
    });
    out.setTimeout(20_000, () => out.destroy(new Error("slow")));
    out.on("error", (e) => fail(new Refused(502, unreachable(e))));
    out.end();
  });
}
