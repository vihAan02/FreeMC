// Plays the installer behind its real window. What it says is word for word
// what internal/ui/ui.go and internal/install say.
const state = { name: about.name, subtitle: `Minecraft ${about.minecraft} with Fabric, ${about.mods} ${about.mods === 1 ? "mod" : "mods"}`, footer: "Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.", percent: -1, busy: false, failed: false, done: false };
const keep = "Your worlds, settings and any mods you added yourself stay.", launcher = "Open the Minecraft Launcher";
let next, run = 0;
const say = (headline, message, button, more) => render(Object.assign(state, { headline, message, button, percent: -1, busy: false, failed: false, done: false }, more));
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const quick = matchMedia("(prefers-reduced-motion: reduce)").matches ? 0.5 : 1;

async function install(breaks) {
  const mine = ++run, going = (message, percent) => say("Installing", message, "Installing", { busy: true, percent });
  going("Checking the Minecraft Launcher", -1); await wait(900 * quick);
  for (let p = 0; p <= 100; p += 2) {
    if (mine !== run) return;
    going(`Downloading mod ${Math.min(about.mods, 1 + Math.floor((p / 100) * about.mods))} of ${about.mods}`, p); await wait(60 * quick);
    if (breaks && p === 46) { next = () => install(); return say("Couldn't reach the mod downloads", "Check your internet connection, then press Try again.", "Try again", { failed: true }); }
  }
  going("Bringing over your mod settings", 100); await wait(500 * quick);
  going("Putting the mods in place", 100); await wait(600 * quick);
  going(`Adding ${about.name} to the launcher`, 100); await wait(700 * quick);
  if (mine !== run) return;
  next = () => parent.postMessage("launcher", "*");
  say("All set", `Press Play in the launcher to go straight into ${about.name}. The first start takes longer, because it downloads Minecraft ${about.minecraft}. Keep this installer: open it again whenever there's an update.`, launcher, { done: true, percent: 100 });
}
const ready = {
  first: () => { next = () => install(); say("Ready to install", `This adds ${about.name} to the Minecraft Launcher as a version of its own. Your worlds, mods and other versions stay as they are.`, "Install"); },
  update: () => { next = () => install(); say("An update is ready", `You have version 6 and version 7 is out. ${keep}`, "Update"); },
  repair: () => { next = () => install(); say("Something needs repairing", `Some of the pack's files are missing or changed. ${keep}`, "Repair"); },
  offline: () => { next = () => install(true); say("Ready to install", `This adds ${about.name} to the Minecraft Launcher as a version of its own. Your worlds, mods and other versions stay as they are.`, "Install"); },
};
async function open(which) {
  const mine = ++run;
  say("Checking for updates", "This takes a moment.", "One moment", { busy: true }); await wait(1100 * quick);
  if (mine === run) (ready[which] || ready.first)();
}
window.pressButton = () => { if (!state.busy) next?.(); };
addEventListener("message", (e) => { if (e.source === parent) open(e.data); });
open("first");
