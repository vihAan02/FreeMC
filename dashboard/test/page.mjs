// Clicks through every page against a test machine:
// JSDOM=/tmp/uitest/node_modules/jsdom/lib/api.js BASE=http://127.0.0.1:4001 node test/page.mjs
import { readFileSync } from "node:fs";
import path from "node:path";
const { JSDOM } = await import(process.env.JSDOM || "/tmp/uitest/node_modules/jsdom/lib/api.js");
const BASE = process.env.BASE, dist = path.join(import.meta.dirname, "../web/dist");
const dom = new JSDOM(readFileSync(dist + "/index.html", "utf8").replace(/<script.*?<\/script>/, ""), { url: BASE + "/", pretendToBeVisual: true });
const w = dom.window;
for (const k of ["document", "location", "FormData", "Event", "HTMLElement", "HTMLInputElement", "Element", "localStorage"]) globalThis[k] = w[k];
globalThis.matchMedia = () => ({ matches: false });
globalThis.addEventListener = w.addEventListener.bind(w); globalThis.scrollTo = () => {};
w.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
w.HTMLDialogElement.prototype.close = function () { this.open = false; this.onclose?.(); };
let cookie = "", calls = [];
const real = fetch;
globalThis.fetch = async (u, o = {}) => {
  const r = await real(BASE + u, { ...o, headers: { ...o.headers, cookie, origin: BASE } });
  const c = r.headers.getSetCookie()[0]; if (c) cookie = c.split(";")[0];
  calls.push([o.method || "GET", decodeURIComponent(u.split("to=")[1]), r.status]);
  return r;
};
export const $ = (s) => w.document.querySelector(s), all = (s) => [...w.document.querySelectorAll(s)];
export const wait = (ms) => new Promise((r) => setTimeout(r, ms));
export async function until(what, f, ms = 15000) { const end = Date.now() + ms; while (Date.now() < end) { const v = f(); if (v) { console.log("ok    " + what); return v; } await wait(50); } bad++; console.log("FAIL  " + what + "  | " + $("#toast").textContent + " | " + ($("main")?.textContent || $("#app").textContent).slice(0, 400)); }
export let bad = 0;
export const text = (s = "main") => $(s)?.textContent || "";
export const press = (label, root = w.document) => { const b = [...root.querySelectorAll("button, a.btn")].find((b) => b.textContent.trim() === label && !b.disabled); if (!b) { bad++; console.log("FAIL  no button " + label); return; } b.click(); };
export const type = (e, v) => { e.value = v; e.dispatchEvent(new w.Event("input", { bubbles: true })); };
export const submit = (f) => f.dispatchEvent(new w.Event("submit", { bubbles: true, cancelable: true }));
export const go = async (h) => { w.location.hash = "#/" + h; await wait(30); };
export const inRow = (name) => all(".rows > li").find((r) => r.textContent.includes(name));
export const file = (name, bytes) => new File([bytes], name);
export { calls, w };
process.on("unhandledRejection", (e) => { bad++; console.log("FAIL  unhandled", e.stack); });
w.addEventListener("error", (e) => { bad++; console.log("FAIL  error in page", e.error?.stack || e.message); });
await import(dist + "/app.js");
