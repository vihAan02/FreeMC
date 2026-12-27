// Fetches players' skins straight from Mojang, so that the page can draw their
// heads. Mojang already knows these names: they are its accounts. No other
// website gets them, and the browser only ever asks this page.
import { Refused, answer, read } from "./_helper.js";

const LOOKUP = "https://api.minecraftservices.com/minecraft/profile/lookup/bulk/byname";
const PROFILE = "https://sessionserver.mojang.com/session/minecraft/profile/";
const HOUR = 36e5, MOST = 60;
// name in small letters: { skin, until }. A skin of null means that there's none.
const known = new Map();

async function ask(url, o) {
  const r = await fetch(url, { ...o, redirect: "error", signal: AbortSignal.timeout(8000) });
  if (r.status === 204 || r.status === 404) return null;
  if (!r.ok) throw new Error(`${new URL(url).host} answered ${r.status}`);
  return r;
}

// skinAt only follows an address on Mojang's own picture server.
export function skinAt(profile) {
  try {
    const { value } = profile.properties.find((p) => p.name === "textures");
    const url = new URL(JSON.parse(Buffer.from(value, "base64").toString("utf8")).textures.SKIN.url);
    return url.host === "textures.minecraft.net" && /^\/texture\/[0-9a-f]+$/.test(url.pathname) ? "https://textures.minecraft.net" + url.pathname : null;
  } catch { return null; }
}

async function skin(id) {
  const url = skinAt(await (await ask(PROFILE + id))?.json());
  const r = url && (await ask(url));
  if (!r) return null;
  const b = Buffer.from(await r.arrayBuffer());
  // A picture of 64 dots across, and nothing else.
  return b.length < 1e5 && b.subarray(0, 8).toString("hex") === "89504e470d0a1a0a" && b.readUInt32BE(16) === 64 ? b.toString("base64") : null;
}

export async function find(names) {
  const now = Date.now(), keep = (name, skin) => known.set(name, { skin, until: now + HOUR });
  if (known.size > 2000) known.clear();
  const missing = names.filter((n) => !(known.get(n)?.until > now)), jobs = [];
  // Mojang takes ten names at a time.
  for (let i = 0; i < missing.length; i += 10) jobs.push((async (some) => {
    const r = await ask(LOOKUP, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(some) });
    const ids = new Map((r ? await r.json() : []).map((p) => [String(p.name).toLowerCase(), p.id]));
    await Promise.all(some.map(async (n) => {
      const id = ids.get(n);
      if (!/^[0-9a-f]{32}$/.test(id || "")) return keep(n, null);
      try { keep(n, await skin(id)); } catch (e) { console.error("skin:", e.message); }
    }));
  })(missing.slice(i, i + 10)).catch((e) => console.error("names:", e.message)));
  await Promise.all(jobs);
  // A name that isn't in the answer couldn't be asked about. An older skin is
  // better than none.
  return Object.fromEntries(names.filter((n) => known.has(n)).map((n) => [n, known.get(n).skin]));
}

export default { fetch: answer(async (req) => {
  if (req.method !== "GET") throw new Refused(405, { error: "That request can't be used." });
  const names = [...new Set((new URL(req.url).searchParams.get("names") || "").toLowerCase().split(","))].filter((n) => /^[a-z0-9_]{1,16}$/.test(n));
  await read(req, "/players"); // only for someone who is signed in
  return { heads: await find(names.slice(0, MOST)) };
}) };
export const config = { maxDuration: 30 };
