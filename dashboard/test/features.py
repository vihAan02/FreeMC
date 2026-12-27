import base64, io, json, threading, time, zipfile, gzip, lib
from lib import *
s, lib.COOKIE = login(); check("sign in", s == 200)
running()
# console
post("/command", {"line": "say hello; #{pane_id} $(id) `id` %d"}); 
until(lambda: any("[Server] hello; #{pane_id} $(id) `id` %d" in l["t"] for l in state()["log"]["lines"]), "command text arrives exactly as typed")
post("/command", {"line": "say ends with;"}); check("a trailing ; survives tmux", bool(until(lambda: any("[Server] ends with;" in l["t"] for l in state()["log"]["lines"]), "trailing ;")))
post("/command", {"line": "say é ✓ 日本"}); check("accents and other scripts survive", bool(until(lambda: any("é ✓ 日本" in l["t"] for l in state()["log"]["lines"]), "unicode")))
n = state()["log"]["lines"][-1]["n"]; b = state()["log"]["boot"]
check("poll only sends new lines", get(f"/poll?after={n}&boot={b}")["log"]["lines"] == [])
# players
check("whitelist add", "Added Alex to the whitelist" in post("/player", {"action": "allow", "name": "Alex"})[1]["message"])
check("a name that doesn't exist is reported", "does not exist" in post("/player", {"action": "allow", "name": "Nobody1"})[1]["message"])
check("op asks first", post("/player", {"action": "op", "name": "Alex"})[0] == 409)
check("op after yes", "Made Alex a server operator" in yes("/player", {"action": "op", "name": "Alex"})[1]["message"])
for p in ("Alex", "Sam"): post("/command", {"line": f"fake join {p}"})
st = until(lambda: (lambda s: s if [1 for p in s["server"]["players"]["online"] if "since" in p] == [1, 1] else None)(state()), "two players online")
check("online names and times", [(p["name"], "since" in p) for p in st["server"]["players"]["online"]] == [("Alex", True), ("Sam", True)], st["server"]["players"])
s, r = post("/power", {"action": "stop"}); check("stop with players on asks and names them", s == 409 and "Alex and Sam are online" in r["ask"]["body"], r)
old = r["ask"]["token"]
post("/command", {"line": "fake join Kim"}); time.sleep(2)
s, r = post("/power", {"action": "stop", "confirm": old}); check("an old yes doesn't count once someone else joined", s == 409 and "Kim" in r["ask"]["body"], r)
check("kick", "Kicked Kim" in yes("/player", {"action": "kick", "name": "Kim", "text": "bye"})[1]["message"])
check("ban with a reason", "Banned Sam: griefing the farm" in yes("/player", {"action": "ban", "name": "Sam", "text": "griefing the farm"})[1]["message"])
pp = get("/players"); check("lists show the ban and why", pp["banned"][0]["name"] == "Sam" and pp["banned"][0]["reason"] == "griefing the farm", pp)
check("unban", "Unbanned Sam" in post("/player", {"action": "pardon", "name": "Sam"})[1]["message"])
check("ban an address", "Banned IP 198.51.100.7" in yes("/player", {"action": "ban-ip", "name": "198.51.100.7"})[1]["message"])
check("message a player", "You whisper to Alex: hi there" in post("/player", {"action": "tell", "name": "Alex", "text": "hi there"})[1]["message"])
check("game mode", "game mode" in post("/player", {"action": "mode", "name": "Alex", "text": "creative"})[1]["message"])
s, r = post("/tick"); check("tick speed", s == 200 and r["ms"] == 7.4 and r["tps"] == 20, r)
post("/command", {"line": "fake lag"}); check("falling behind is counted", bool(until(lambda: state()["server"]["lagHour"] == 1, "lag count")))
# settings
pr = {p["key"]: p for p in get("/props")}; check("settings are read, accents too", pr["motd"]["value"] == "Sam’s server", pr["motd"])
check("a password in the settings is never sent", pr["rcon.password"]["secret"] and pr["rcon.password"]["value"] == "" and pr["rcon.password"]["set"])
s, r = post("/props", {"changes": {"max-players": "6", "motd": "Sam’s: world = fun"}}); check("save settings", s == 200, r)
check("page says a restart is due", state()["server"]["pending"])
post("/whitelist", {"enabled": False}); s, r = yes("/whitelist", {"enabled": False}); check("whitelist off asks first", s == 200)
check("the running server wrote its old settings back", "max-players=5" in sh("cat /opt/minecraft/server/server.properties"))
post("/whitelist", {"enabled": True})
s, r = yes("/power", {"action": "restart"}); check("restart", s == 200, r); time.sleep(1); st = running()
post("/props", {"changes": {"white-list": "false"}}); post("/command", {"line": "whitelist on"}); time.sleep(1)
check("switching the whitelist on takes back an off that was waiting", not state()["server"]["pending"])
post("/power", {"action": "restart"}); time.sleep(1); st = running(); check("so it's still on after a restart", "white-list=true" in sh("cat /opt/minecraft/server/server.properties"))
check("settings survive the restart anyway", st["server"]["players"]["max"] == 6 and st["server"]["name"] == "Sam’s: world = fun" and not st["server"]["pending"], st["server"]["name"])
# typed stop
s, r = post("/command", {"line": "/stop"}); check("typing stop asks instead of crashing out", s == 409 and "Stop the server" in r["ask"]["title"], r)
s, r = post("/command", {"line": "/stop", "confirm": r["ask"]["token"]}); until(lambda: state()["phase"] == "stopped", "stops"); time.sleep(4)
check("and it stays stopped", state()["phase"] == "stopped"); check("a clean stop saved the world", sh("ls /opt/minecraft/server/world/saved.txt") != "")
s, r = post("/player", {"action": "allow", "name": "Kim"}); check("player changes need it running", s == 422 and "running" in r["error"], r)
post("/power", {"action": "start"}); running()
# files
up = upload(b"a,b\n" * 700000); s, r = post("/files/put", {"upload": up, "path": "notes.csv"}); check("upload in pieces", s == 200 and sh("stat -c %s /opt/minecraft/server/notes.csv") == "2800000", r)
s, b, h = raw("GET", "/files/download?path=notes.csv", cookie=lib.COOKIE, extra="&as=notes.csv"); check("download", len(b) == 2800000 and "notes.csv" in h["Content-Disposition"], h)
post("/files/mkdir", {"path": "config"}); s, r = post("/files/text", {"path": "config/a.toml", "text": "x = 1\n", "was": ""}); check("new text file", s == 200, r)
t = get("/files/text?path=config/a.toml"); s, r = post("/files/text", {"path": "config/a.toml", "text": "x = 2\n", "was": t["was"]}); check("edit it", s == 200, r)
s, r = post("/files/text", {"path": "config/a.toml", "text": "x = 3\n", "was": t["was"]}); check("an edit over someone else's is refused", s == 422 and "changed since" in r["error"], r)
check("rename", post("/files/rename", {"path": "config/a.toml", "to": "config/b.toml"})[0] == 200 and [f["name"] for f in get("/files?path=config")] == ["b.toml"])
s, r = post("/files/delete", {"path": "world"}); check("the world in use can't be deleted", s == 422, r)
post("/props", {"changes": {"level-name": "next"}}); post("/command", {"line": "fake midnight"}); time.sleep(1.5); st = state()
check("at midnight the log starts over, and the server is still up", st["phase"] == "running" and st["server"]["opened"] == "world" and st["server"]["pending"], st)
r = [post(p, b) for p, b in (("/files/delete", {"path": "world"}), ("/files/rename", {"path": "world", "to": "moved"}), ("/files/rename", {"path": "libraries", "to": "moved"}), ("/worlds/delete", {"name": "world"}))]
check("nor deleted or renamed when another is set for the next start", all(s == 422 and "running server" in b["error"] for s, b in r) and sh("ls -d /opt/minecraft/server/world") != "", r)
post("/props", {"changes": {"level-name": "world"}})
up = upload(b"new"); s, r = post("/files/put", {"upload": up, "path": "notes.csv"}); s2, r2 = post("/files/put", {"upload": up, "path": "notes.csv", "replace": True}); check("replacing a file asks, then takes the same upload", s == 422 and "already" in r["error"] and s2 == 200 and sh("cat /opt/minecraft/server/notes.csv") == "new", (r, r2))
s, r = yes("/files/delete", {"path": "config"}); check("delete a folder after a yes", s == 200, r)
check("files the page saves belong to the game's user", sh("stat -c %U /opt/minecraft/server/notes.csv") == "minecraft")
# worlds
z = io.BytesIO()
with zipfile.ZipFile(z, "w") as f: f.writestr("My World/level.dat", "seed=1"); f.writestr("My World/region/r.0.0.mca", "r" * 5000)
up = upload(z.getvalue()); s, r = post("/worlds/import", {"upload": up, "name": "Old World (1)"}); check("a world's name has to be a plain one", s == 422 and "world names" in r["error"], r)
s, r = post("/worlds/import", {"upload": up, "name": "Old World"}); check("import a world", s == 200, r)
check("worlds are listed, the active one first", [(w["name"], w["active"]) for w in get("/worlds")] == [("world", True), ("Old World", False)], get("/worlds"))
s, r = post("/worlds/delete", {"name": "world"}); check("the active world can't be deleted", s == 422, r)
s, r = yes("/worlds/use", {"name": "Old World"}); check("switch worlds", s == 200, r); time.sleep(1); check("server came back on it", running()["server"]["world"] == "Old World")
s, r = yes("/worlds/use", {"name": "Fresh", "new": True, "seed": "12345"}); time.sleep(1); running(); check("create a world from a seed", sh("cat '/opt/minecraft/server/Fresh/level.dat'") == "seed=12345", r)
s, b, h = raw("GET", "/worlds/download?name=Old%20World", cookie=lib.COOKIE, extra="&as=w.zip"); check("download a world", {"Old World/level.dat", "Old World/region/r.0.0.mca"} <= set(zipfile.ZipFile(io.BytesIO(b)).namelist()))
s, r = yes("/worlds/delete", {"name": "Old World"}); check("delete a world", s == 200 and len(get("/worlds")) == 2, r)
yes("/worlds/use", {"name": "world"}); time.sleep(1); running()
# the same world made again. The old one always stays
SERVER = "/opt/minecraft/server"; OLD = "world before " + sh("date +%F"); NEED = "Chunky isn't on the server. Add it on the Mods page first."
seed = lambda w="world": sh(f"cat '{SERVER}/{w}/level.dat'")
said = lambda t: bool(until(lambda: any(t in l["t"] for l in state()["log"]["lines"]), t, 10))
def job(kind):
    steps = []
    def done():
        o = state()["op"]; steps.append(o["step"]); return o["kind"] == kind and o["done"] and o
    return until(done, kind + " ends", 60), list(dict.fromkeys(steps))
def renew(body): s, r = yes("/worlds/renew", body); assert s == 200, r; return job("renew")
def chunky(file):
    z = io.BytesIO()
    with zipfile.ZipFile(z, "w") as f: f.writestr("fabric.mod.json", '{"id":"chunky","name":"Chunky","version":"1","environment":"server"}')
    sh(f"mkdir -p {SERVER}/mods; echo {base64.b64encode(z.getvalue()).decode()} | base64 -d > {SERVER}/mods/{file}; chown -R minecraft: {SERVER}/mods")
was = sh(f"echo mine > {SERVER}/world/mark; cat {SERVER}/server.properties; ls {SERVER}; cat {SERVER}/world/level.dat"); since = state()["since"]
check("the page hears that there's a world", state()["server"]["noWorld"] is False)
for to, body in (("/worlds/use", {"name": "Ahead", "new": True}), ("/worlds/renew", {})):
    s, r = post(to, {**body, "ahead": 3000}); check(f"{to}: without Chunky, no map ahead", s == 422 and r["error"] == NEED, r)
    s, r = post(to, {**body, "seed": "a\nb"}); check(f"{to}: a seed is one line", s == 422 and "one line" in r["error"], r)
check("and nothing changed", was == sh(f"cat {SERVER}/server.properties; ls {SERVER}; cat {SERVER}/world/level.dat") and state()["since"] == since)
post("/props", {"changes": {"level-seed": "older"}}); post("/command", {"line": "fake join Alex"}); until(lambda: state()["server"]["players"]["count"] == 1, "Alex is on")
s, r = post("/worlds/renew", {"seed": "777"}); a = r["ask"]
check("making a world again asks, and says what happens", s == 409 and (a["title"], a["action"], a["danger"]) == ("Regenerate world?", "Regenerate", True) and all(t in a["body"] for t in ("Alex is online", "disconnected", "empty inventory", "777", OLD)), a)
s, r = post("/worlds/renew", {"seed": "778", "confirm": a["token"]}); check("a yes for one seed doesn't count for another", s == 409 and "778" in r["ask"]["body"], r)
got = []; two = [threading.Thread(target=lambda: got.append(post("/worlds/renew", {"seed": "777", "confirm": a["token"]})[0])) for _ in range(2)]
[t.start() for t in two]; [t.join() for t in two]; o, steps = job("renew"); st = running()
check("pressed twice, it happens once", sorted(got) in ([200, 409], [200, 422]) and sh(f"ls -d {SERVER}/world*/ | wc -l") == "2", (got, sh(f"ls {SERVER}")))
check("the new world has the seed, not one that waited for a restart", "error" not in o and seed() == "seed=777" and st["server"]["world"] == "world" and not st["server"]["pending"], (o, seed()))
check("the old one is all there, under its dated name", o["note"] == OLD and sh(f"cat '{SERVER}/{OLD}/mark'") == "mine" and [(w["name"], w["active"]) for w in get("/worlds")][0] == ("world", True) and OLD in [w["name"] for w in get("/worlds")], get("/worlds"))
chunky("chunky-1.jar"); o, steps = renew({"seed": "2", "ahead": 3000})
check("a second time on the same day gets a number", "error" not in o and o["note"] == OLD + " 2" and seed(OLD + " 2") == "seed=777" and seed() == "seed=2", o)
check("the page can follow it", steps[0] == "Saving the world and stopping" and "Making the new world" in steps and steps[-1] == "Asking Chunky to make the map", steps)
check("Chunky makes the map", said("Radius changed to 3000.") and said("Task started for minecraft:overworld with radius 3000.") and said("nothing to confirm"))
o, steps = renew({"ahead": 1000}); check("a task the old world left unfinished gives way", "error" not in o and said("There's an unfinished task") and said("Task started for minecraft:overworld with radius 1000.") and seed() == "seed=", o)
post("/command", {"line": "chunky progress"}); check("and it's at work", said("Task running for minecraft:overworld with radius 1000."))
sh(f"chown root: {SERVER}; chmod 755 {SERVER}"); o, steps = renew({"seed": "3"}); st = running()
check("when the old world can't be set aside, the server comes back on it", "nothing was changed" in o["error"] and st["server"]["world"] == "world" and seed() == "seed=" and "level-seed=3" not in sh(f"cat {SERVER}/server.properties") and not sh(f"ls {SERVER}").count(" 4"), o)
sh(f"mv {SERVER}/mods/chunky-1.jar {SERVER}/mods/broken-1.jar"); o, steps = renew({"seed": "4", "ahead": 5000}); running()
check("when Chunky can't be told, it says the world is ready and what to type", seed() == "seed=4" and all(t in o["error"] for t in ("world is ready", "chunky radius 5000", "chunky start", "chunky confirm")), o)
o, steps = renew({"seed": "crash", "ahead": 500}); check("a world that can't be made is reported, with the way back", all(t in o["error"] for t in ("went down", OLD + " 5")) and state()["server"]["noWorld"], o)
s, r = yes("/worlds/use", {"name": OLD + " 5"}); o, steps = job("world"); check("and the old one runs again", "error" not in o and running()["server"]["world"] == OLD + " 5" and seed(OLD + " 5") == "seed=4", o)
s, r = yes("/worlds/delete", {"name": OLD}); check("an old one can be deleted", s == 200 and OLD not in [w["name"] for w in get("/worlds")], r)
# the first start
sh(f"mv {SERVER}/mods/broken-1.jar {SERVER}/mods/chunky-1.jar"); post("/power", {"action": "stop"}); job("stop"); sh(f"rm -rf '{SERVER}/{OLD} 5'")
check("the page hears that there's no world yet", bool(until(lambda: state()["server"]["noWorld"] is True, "no world")))
s, r = post("/worlds/renew", {}); check("so there's none to make again", s == 422 and "no world" in r["error"], r)
s, r = post("/power", {"action": "start", "seed": "first", "ahead": 500}); o, steps = job("start"); st = running()
check("the first start takes a seed, and Chunky too", s == 200 and "error" not in o and seed(OLD + " 5") == "seed=first" and said("Task started for minecraft:overworld with radius 500.") and not st["server"]["noWorld"], (r, o))
# logs
fs = get("/logs"); check("logs are listed", any(f["name"] == "logs/latest.log" for f in fs) and any(f["name"].endswith(".gz") for f in fs))
r = next(r for r in (get(f"/logs/read?file={f['name']}&find=griefing") for f in fs if f["name"].endswith(".gz")) if r["total"]); check("search inside an old packed log", r["total"] >= 1 and all("griefing" in l["t"] for l in r["lines"]), r)
post("/command", {"line": "fake error"}); time.sleep(1); r = get("/logs/read?file=logs/latest.log&level=errors"); check("errors keep their stack trace", any("NullPointer" in l["t"] for l in r["lines"]) and not any("INFO" in l["t"] for l in r["lines"]), r)
# history
h = get("/history?range=1h"); check("history has 60 steps", len(h["points"]) == 60, h)
finish()
