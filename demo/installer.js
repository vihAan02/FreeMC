const frame = document.querySelector("iframe"), app = document.querySelector(".app-window"), after = document.querySelector(".launched"), desk = document.querySelector(".desk");
let which = "first";
const start = () => { after.hidden = true; app.hidden = false; frame.contentWindow.postMessage(which, "*"); };
for (const r of document.querySelectorAll("input[name=state]")) r.addEventListener("change", () => { which = r.value; start(); });
document.querySelector("#again").addEventListener("click", start);
// The real installer opens the launcher here, and closes.
addEventListener("message", (e) => { if (e.source === frame.contentWindow && e.data === "launcher") { app.hidden = true; after.hidden = false; } });
// The real window never changes its shape, so on a phone it's drawn smaller.
new ResizeObserver(() => { app.style.zoom = Math.min(1, (desk.clientWidth - 24) / 462); }).observe(desk);
