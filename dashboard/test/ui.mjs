// Uses the page the way a person would, against a test machine with Modrinth.
import { execFileSync } from "node:child_process";
import { $, all, until, text, go, type, submit, press, inRow, file, wait, w, calls, bad } from "./page.mjs";
const box = process.env.BOX, sh = (c) => execFileSync("docker", ["exec", box, "bash", "-c", c]).toString().trim();
const part = process.env.PART, toast = (t) => () => $("#toast").textContent.includes(t);
const docker = (...a) => execFileSync("docker", [...a, box]);
const server = "/opt/minecraft/server", seed = (world) => sh(`cat '${server}/${world}/level.dat'`), idle = () => $(".tip").hidden || /Making the new installer/.test($(".tip").textContent);
// Puts something on the server that says it's Chunky, as far as the dashboard can tell.
const chunky = () => sh(`cd /tmp && echo '{"schemaVersion":1,"id":"chunky","name":"Chunky","version":"1.0.0","environment":"server"}' > fabric.mod.json && python3 -m zipfile -c chunky-1.0.0.jar fabric.mod.json && install -d -o minecraft -g minecraft ${server}/mods && install -o minecraft -g minecraft -m 644 chunky-1.0.0.jar ${server}/mods/`);
const yes = async (label) => { await until("asks: " + label, () => $("#ask").open && $("#ask footer").textContent.includes(label)); submit($("#ask form")); };
await until("sign-in page", () => $("#pass"));
if (part === "1") { type($("#pass"), "wrong password here"); submit($(".login form")); await until("a wrong password is turned away", () => /isn't right|wrong|incorrect/i.test($(".login .err").textContent)); }
type($("#pass"), "correct horse battery"); submit($(".login form"));
await until("the dashboard opens", () => $(".side nav"));
await until("it shows the server running", () => $(".word").textContent === "Running", 30000);

if (part === "1") {
  await go("console"); type($(".cmd input"), "say hello from the page"); submit($("form.cmd")); await until("a command reaches the console", () => /hello from the page/.test(text(".log")));
  type($(".cmd input"), "fake join Alex"); submit($("form.cmd")); await until("joining shows in the console", () => /Alex joined the game/.test(text(".log")));
  await go("players"); await until("Alex is online", () => inRow("Alex")?.textContent.includes("Kick"));
  type($('[aria-label="Player name to add"]'), "Kim"); submit($('[aria-label="Player name to add"]').form); await until("whitelist gains Kim", () => all("section")[1].textContent.includes("Kim"));
  press("Make operator", inRow("Alex")); await yes("Make operator"); await until("Alex is an operator", () => all("section")[2].textContent.includes("Alex"));
  press("Kick", inRow("Alex")); await yes("Kick"); await until("Alex is gone", () => all("section")[0].textContent.includes("Nobody is online"));
  type($('[aria-label="Player name to ban"]'), "Sam"); submit($('[aria-label="Player name to ban"]').form); await until("ban asks for a reason", () => $("#ask input")); type($("#ask input"), "griefing"); submit($("#ask form")); await yes("Ban"); await until("Sam is banned with the reason", () => /Sam.*griefing/.test(all("section")[3].textContent));
  press("Unban", all("section")[3]); await until("Sam is unbanned", () => /Nobody is banned/.test(text()));
  await go("properties"); await until("properties load", () => $('[aria-label="max-players"]')); const mp = $('[aria-label="max-players"]'); type(mp, "8"); await until("save bar counts it", () => /1 unsaved change/.test(text(".save")) && !$(".save").hidden); press("Save", $(".save")); await until("saved to the file", () => sh("grep max-players /opt/minecraft/server/server.properties").endsWith("=8")); await until("it says a restart is needed", () => /Restart the server to use the new ones/.test(text()));
  $(".power").click(); await until("switched off", () => $(".word").textContent === "Stopped" && !$(".power").checked, 40000);
  $(".power").click(); await until("switched on again", () => $(".word").textContent === "Running" && $(".power").checked, 40000);
  await go("console"); await until("the console is ready", () => !$(".cmd input").disabled); type($(".cmd input"), "fake join Kim"); submit($("form.cmd")); await until("Kim is online", () => /Kim joined the game/.test(text(".log")));
  await wait(1500); $(".power").click(); await until("stopping with a player on names them", () => $("#ask").open && /Kim is online/.test(text("#ask"))); press("Cancel", $("#ask")); await wait(300); await until("Cancel leaves it running", () => $(".word").textContent === "Running" && $(".power").checked);
  await go("logs"); await until("logs open", () => /Starting minecraft server/.test(text(".log")));
} else if (part === "2") {
  await go("files"); await until("files load", () => inRow("server.properties"));
  press("New folder"); await until("asks for a name", () => $("#ask input")); type($("#ask input"), "ui test"); submit($("#ask form")); await until("folder is there", () => inRow("ui test"));
  await go("files/" + encodeURIComponent("ui test")); await until("folder is empty", () => /This folder is empty/.test(text()));
  const f = $("main input[type=file]"); Object.defineProperty(f, "files", { value: [file("notes.txt", "one\ntwo\n")] }); f.dispatchEvent(new w.Event("change")); await until("upload shows up", () => inRow("notes.txt"));
  await go("files/" + encodeURIComponent("ui test") + "/notes.txt"); await until("editor opens it", () => $("textarea")?.value === "one\ntwo\n"); type($("textarea"), "one\nthree\n"); press("Save"); await until("edit reaches the disk", () => sh("cat '/opt/minecraft/server/ui test/notes.txt'") === "one\nthree");
  // A draft stays while you look elsewhere, and can't overwrite what changed meanwhile.
  const notes = "files/" + encodeURIComponent("ui test") + "/notes.txt", onDisk = () => sh(`cat '${server}/ui test/notes.txt'`), button = (label) => [...all("main button")].find((b) => b.textContent === label);
  await until("nothing to discard yet", () => button("Discard")?.hidden); type($("textarea"), "my draft\n"); await until("a draft can be discarded", () => !button("Discard").hidden && !button("Save").disabled);
  await go("files"); sh(`echo theirs > '${server}/ui test/notes.txt'`); await go(notes); await until("the draft is still there, and it says the file changed", () => $("textarea")?.value === "my draft\n" && /changed on the server/.test(text()));
  press("Save"); await until("saving doesn't overwrite the newer file", toast("changed since")); if (onDisk() !== "theirs") throw new Error("overwrote it"); press("Discard"); await until("Discard shows the newer one", () => $("textarea")?.value === "theirs\n" && button("Discard").hidden && !/changed on the server/.test(text()));
  await go("files/" + encodeURIComponent("ui test")); await until("the file is listed", () => inRow("notes.txt")); const g = $("main input[type=file]"); Object.defineProperty(g, "files", { value: [file("notes.txt", "replaced\n")] }); g.dispatchEvent(new w.Event("change")); await yes("Replace"); await until("Replace replaces it", () => onDisk() === "replaced");
  await go("files"); await until("back in the folder", () => inRow("ui test")); press("Delete", inRow("ui test")); await yes("Delete"); await until("folder is deleted", () => !inRow("ui test"));
  await go("worlds"); await until("worlds load", () => inRow("In use"));
  sh("cd /tmp && mkdir -p up && echo seed=mine > up/level.dat && python3 -m zipfile -c up.zip up/"); const zip = new Uint8Array(execFileSync("docker", ["exec", box, "cat", "/tmp/up.zip"]));
  const i = $("main input[type=file]"); Object.defineProperty(i, "files", { value: [file("New World (1).zip", zip)] }); i.dispatchEvent(new w.Event("change")); await until("a name that works is suggested", () => $("#ask").open && $("#ask input")?.value === "New World 1");
  type($("#ask input"), "world"); submit($("#ask form")); await until("a name that's taken is asked for again", () => $("#ask").open && /already/.test(text("#ask")) && $("#ask input").value === "world"); type($("#ask input"), "Mine"); submit($("#ask form")); await until("the same upload gets the new name", () => inRow("Mine") && seed("Mine") === "seed=mine", 15000);
  press("Delete", inRow("Mine")); await yes("Delete world"); await until("it's gone again", () => !inRow("Mine"));
  press("New world"); await until("asks for a name and a seed", () => $('#ask [name="name"]') && $('#ask [name="seed"]')); await until("without Chunky it says to add it, and offers no map", () => /add Chunky first, on the Mods page/.test(text("#ask")) && !$("#ask select")); type($('#ask [name="name"]'), "second"); type($('#ask [name="seed"]'), "-42"); submit($("#ask form")); await yes("Create"); await until("the new world is in use", () => /second.*In use.*last played/.test(inRow("second")?.textContent || "") && idle(), 40000); await until("it has the seed", () => seed("second") === "seed=-42");
  press("Use this world", all(".rows > li").find((r) => !r.textContent.includes("second"))); await yes("Switch"); await until("switched back", () => /world.*In use/.test(all(".rows > li").find((r) => r.textContent.startsWith("world"))?.textContent || "") && idle(), 40000);
  press("Delete", inRow("second")); await yes("Delete world"); await until("the world is deleted", () => !inRow("second"));
  chunky();
  press("Regenerate", inRow("In use")); await until("Regenerate asks for a seed, and recommends a map of 3,000 blocks", () => $('#ask [name="seed"]') && $("#ask select")?.value === "3000" && /recommended/.test($("#ask select").selectedOptions[0].textContent)); press("Cancel", $("#ask")); await wait(300); await until("Cancel changes nothing", () => !inRow("world before") && idle());
  press("Regenerate", inRow("In use")); await until("it asks again", () => $("#ask").open && $('#ask [name="seed"]')); type($('#ask [name="seed"]'), "again"); submit($("#ask form")); await until("it says where the old world stays", () => /world before \d{4}-\d\d-\d\d/.test(text("#ask"))); await yes("Regenerate");
  await until("it's made again", toast("The new world is ready"), 60000); await until("the old one is in the list", () => /^world before \d{4}-\d\d-\d\d/.test(inRow("world before")?.querySelector("b").textContent || "") && /last played/.test(inRow("In use").textContent)); await until("the new one has the seed, and the old one is all there", () => seed("world") === "seed=again" && sh(`ls -d ${server}/world\\ before\\ */level.dat | wc -l`) === "1");
  await go("console"); await until("Chunky makes the map", () => /Radius changed to 3000/.test(text(".log")) && /Task started/.test(text(".log")));
  $(".power").click(); await until("switched off", () => $(".word").textContent === "Stopped" && idle(), 40000); sh(`rm -rf ${server}/world`); await go("worlds"); await until("a world that isn't there yet is listed as that", () => /Not made yet/.test(inRow("In use")?.textContent || ""));
  await wait(4500); $(".power").click(); await until("the first start asks for the seed, and has the one from the properties", () => $("#ask").open && /Start with a new world/.test(text("#ask")) && $('#ask [name="seed"]').value === "again"); press("Cancel", $("#ask")); await wait(300); await until("Cancel leaves it off", () => $(".word").textContent === "Stopped" && !$(".power").checked && !$(".power").disabled);
  $(".power").click(); await until("it asks again", () => $("#ask").open); type($('#ask [name="seed"]'), "first"); $("#ask select").value = "0"; submit($("#ask form")); await until("the server runs", () => $(".word").textContent === "Running" && idle(), 40000); await until("the first world has the seed", () => seed("world") === "seed=first"); await until("the list follows by itself", () => /last played/.test(inRow("In use")?.textContent || ""));
  await go("backups"); await wait(300); press("Back up now"); await until("the backup is listed", () => inRow("Restore"), 40000);
  sh("echo later > /opt/minecraft/server/world/later.txt"); press("Restore"); await until("asks what to restore", () => all("#ask .opt").length === 2); await yes("Restore"); await until("restored", () => sh("ls /opt/minecraft/server/world").includes("later") === false, 40000); await until("offers an undo", () => all(".note button").some((b) => b.textContent === "Undo restore"), 40000);
  press("Undo restore"); await yes("Undo restore"); await until("undone", () => sh("ls /opt/minecraft/server/world").includes("later"), 40000);
} else if (part === "4") {
  // On a machine from GOOGLE=1 test/fresh.sh, which then stops.
  docker("pause");
  await until("says where to look on Google Cloud", () => $(".word").textContent === "Can't be reached" && /last seen.*VM instances page.*needs a new link/.test(text()), 45000);
  docker("unpause");
  await until("it comes back by itself, still signed in", () => $(".word").textContent === "Running" && !/can't be reached/.test(text()), 40000);
} else {
  await go("mods"); await wait(500); type($('[aria-label="Search Modrinth"]'), "tool"); submit($('[aria-label="Search Modrinth"]').form); await until("search finds Toolbelt", () => inRow("Toolbelt")?.textContent.includes("Add"));
  press("Add", inRow("Toolbelt")); await until("it and what it needs are on the server", () => inRow("Fabric API") && all(".rows > li").filter((r) => r.textContent.includes("Toolbelt")).length === 2);
  inRow("Fabric API").querySelector(".switch").click(); await until("switched off", () => inRow("Fabric API")?.className === "off"); inRow("Fabric API").querySelector(".switch").click(); await until("switched on", () => inRow("Fabric API")?.className === "");
  sh("cd /tmp && python3 /src/modrinth.py jar BBBBlith lithium-0.9.0.jar /tmp/l.jar && install -o minecraft -g minecraft -m 644 /tmp/l.jar /opt/minecraft/server/mods/lithium-0.9.0.jar"); press("Check for updates"); await until("offers the update", () => /0\.9\.1 is out/.test(text())); press("Update", inRow("Lithium")); await until("updated", () => sh("ls /opt/minecraft/server/mods").includes("lithium-0.9.1.jar"));
  press("Remove", all(".rows > li").filter((r) => r.textContent.includes("Toolbelt")).at(-1)); await yes("Remove"); await until("removed", () => !sh("ls /opt/minecraft/server/mods").includes("toolbelt"));
  await until("Install offers to restart with the new mods", () => /needs a restart to use the new mods/.test(text()) && [...all("button")].some((b) => b.textContent === "Install" && !b.disabled), 60000);
  await until("without a key to GitHub it says how to make one", () => /needs a key to/.test(text()));
}
const odd = calls.filter((c) => c[2] >= 400 && ![401, 403, 409].includes(c[2])); if (odd.length) console.log("answers above 400:", odd);
console.log(bad ? bad + " failed" : "all passed"); process.exit(bad ? 1 : 0);
