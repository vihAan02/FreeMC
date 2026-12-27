// Knocks on the server from the internet, the way a friend's game would, to
// find out whether its firewall lets friends in. From the inside that can't be
// told.
import dns from "node:dns/promises";
import net from "node:net";
import { Refused, answer, read } from "./_helper.js";

const number = (n) => { const out = []; do { out.push((n & 127) | (n > 127 ? 128 : 0)); n >>>= 7; } while (n); return Buffer.from(out); };
const text = (s) => { const b = Buffer.from(s); return Buffer.concat([number(b.length), b]); };
const packet = (...parts) => { const b = Buffer.concat(parts); return Buffer.concat([number(b.length), b]); };

function take(buf, at) {
  let n = 0;
  for (let i = 0; i < 5; i++) {
    if (at + i >= buf.length) return null;
    n |= (buf[at + i] & 127) << (7 * i);
    if (!(buf[at + i] & 128)) return [n, at + i + 1];
  }
  throw new Error("not Minecraft");
}

// ping asks for the line that the multiplayer list shows.
export function ping(ip, host, port, wait = 8000) {
  return new Promise((done, fail) => {
    const began = Date.now(), s = net.connect({ host: ip, port });
    let got = Buffer.alloc(0), open = false;
    const stop = (e) => { s.destroy(); fail(Object.assign(e, { open })); };
    const clock = setTimeout(() => stop(new Error("slow")), wait);
    s.on("close", () => { clearTimeout(clock); fail(Object.assign(new Error("closed"), { open })); });
    s.on("error", stop);
    s.on("connect", () => {
      open = true;
      const p = Buffer.alloc(2); p.writeUInt16BE(port);
      s.write(Buffer.concat([packet(number(0), number(0), text(host), p, number(1)), packet(number(0))]));
    });
    s.on("data", (b) => {
      try {
        got = Buffer.concat([got, b]);
        if (got.length > 1e6) throw new Error("too much");
        const size = take(got, 0);
        if (!size || got.length < size[1] + size[0]) return;
        const id = take(got, size[1]), len = take(got, id[1]);
        if (id[0] !== 0) throw new Error("not Minecraft");
        const r = JSON.parse(got.subarray(len[1], len[1] + len[0]).toString("utf8"));
        done({ ms: Date.now() - began, version: String(r.version?.name || "").slice(0, 40) });
        s.destroy();
      } catch (e) { stop(e); }
    });
  });
}

// inside is true for addresses that only exist within a home or a data
// centre. Knocking on those from here would reach someone else's machine.
const own = new net.BlockList();
for (const [a, n] of [["0.0.0.0", 8], ["10.0.0.0", 8], ["100.64.0.0", 10], ["127.0.0.0", 8], ["169.254.0.0", 16], ["172.16.0.0", 12], ["192.0.0.0", 24], ["192.168.0.0", 16], ["198.18.0.0", 15], ["224.0.0.0", 3]]) own.addSubnet(a, n);
export const inside = (ip) => net.isIPv4(ip) && own.check(ip);

export async function reach(req) {
  const { server } = await read(req, "/pack/files");
  const m = /^([A-Za-z0-9][A-Za-z0-9.-]{0,252})(?::([1-9]\d{0,4}))?$/.exec(server?.address || "");
  if (!m) throw new Refused(422, { error: "The address friends join isn't set yet." });
  const host = m[1], port = +(m[2] || 25565);
  let ip = host;
  if (!net.isIPv4(host)) { try { ip = (await dns.lookup(host, { family: 4 })).address; } catch { return { ok: false, why: `Nothing on the internet is called ${host}. Check the address for typing mistakes.` }; } }
  if (inside(ip)) return { ok: false, why: `${ip} is an address inside a private network, so friends can't use it. They need the server's public address.` };
  try { return { ok: true, address: server.address, ...(await ping(ip, host, port)) }; } catch (e) {
    return { ok: false, address: server.address, why: e.open ? "Something answered at that address on port " + port + ", but it isn't a Minecraft server. Check the address." : e.code === "ECONNREFUSED" ? "The machine answered, but nothing is listening on port " + port + ". Is the server running?" : "No answer. Check that the address is right, that the machine is on, and that its firewall lets TCP port " + port + " in." };
  }
}

export default { fetch: answer(reach) };
export const config = { maxDuration: 30 };
