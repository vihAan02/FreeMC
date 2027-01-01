import time, lib
from lib import *
s, lib.COOKIE = login(); running()
sh("echo first > /opt/minecraft/server/world/mark; chown minecraft: /opt/minecraft/server/world/mark")
s, r = post("/backup"); check("back up now", s == 200, r)
s, r = post("/power", {"action": "stop"}); check("other jobs wait for it", s == 422, r)
since = state()["since"]; until(lambda: state()["op"]["done"], "backup finishes"); check("nobody was disconnected", state()["since"] == since); check("no error", "error" not in state()["op"], state()["op"]); running()
b = get("/backups"); check("the backup is listed", len(b) == 1 and b[0]["name"].startswith("manual-"), b); name = b[0]["name"]
sh("echo second > /opt/minecraft/server/world/mark; echo keep > /opt/minecraft/server/mods/later.txt; chown minecraft: /opt/minecraft/server/mods/later.txt")
s, r = post("/restore", {"name": name}); check("restore asks, with a choice", s == 409 and [o["value"] for o in r["ask"]["options"]] == ["world", "all"], r)
s, r = yes("/restore", {"name": name}, scope="world"); until(lambda: state()["op"]["done"], "restore"); o = state()["op"]; check("restore the world only", "error" not in o and sh("cat /opt/minecraft/server/world/mark") == "first" and sh("cat /opt/minecraft/server/mods/later.txt") == "keep", o)
st = running(); check("the server came back by itself", st["phase"] == "running")
s, r = yes("/undo", {}); until(lambda: state()["op"]["done"], "undo"); check("undo it", sh("cat /opt/minecraft/server/world/mark") == "second", state()["op"]); running()
# the restored world is set aside, and a new one has its name
yes("/restore", {"name": name}, scope="world"); until(lambda: state()["op"]["done"], "restore"); running()
s, r = yes("/worlds/renew", {"seed": "9"}); until(lambda: state()["op"]["done"], "renew"); old = state()["op"]["note"]; running()
s, r = post("/undo"); check("undo names the world it reaches", s == 409 and old in r["ask"]["body"] and "in use stays" in r["ask"]["body"], r)
yes("/undo", {}); until(lambda: state()["op"]["done"], "undo"); running()
check("it's undone in the old world, and the new one stays", sh(f"cat '/opt/minecraft/server/{old}/mark'") == "second" and sh("cat /opt/minecraft/server/world/level.dat") == "seed=9" and sh("cat /opt/minecraft/server/world/mark") != "second", state()["op"])
s, r = yes("/restore", {"name": name}, scope="all"); until(lambda: state()["op"]["done"], "restore"); check("restore everything", sh("cat /opt/minecraft/server/world/mark") == "first" and "No such" in sh("cat /opt/minecraft/server/mods/later.txt"), state()["op"]); running()
check("what backups leave out is still there", sh("ls /opt/minecraft/server/logs/latest.log") != "" and len(sh("ls /opt/minecraft/server/logs").split()) > 2, sh("ls /opt/minecraft/server/logs"))
sh("cd /tmp && mkdir -p v/server/world && echo 1.20.1 > v/server/.minecraft-version && touch v/server/server.properties v/server/world/level.dat && tar -C v -czf /opt/backups/manual-2020-01-01_000000.tar.gz server")
yes("/restore", {"name": "manual-2020-01-01_000000.tar.gz"}, scope="all"); until(lambda: state()["op"]["done"], "refuse"); check("a backup from another Minecraft version is refused", "1.20.1" in state()["op"].get("error", ""), state()["op"])
# damaged and hostile archives
sh("head -c $(( $(stat -c %%s /opt/backups/%s) / 2 )) /opt/backups/%s > /opt/backups/cut.tar.gz; echo hi > /opt/backups/junk.tar.gz" % (name, name))
for f in ("cut.tar.gz", "junk.tar.gz"):
    up = state()["since"]; yes("/restore", {"name": f}, scope="all"); until(lambda: state()["op"]["done"], "refuse"); st = state(); check(f"{f}: refused, and the server never stopped", "damaged" in st["op"].get("error", "") and st["since"] == up, st["op"])
sh("""cd /tmp && python3 - <<'P'
import tarfile, io
def f(t, n, d=b'x'):
    i = tarfile.TarInfo(n); i.size = len(d); t.addfile(i, io.BytesIO(d))
t = tarfile.open('/opt/backups/climb.tar.gz', 'w:gz'); f(t, 'server/server.properties'); f(t, '../../../opt/minecraft/escaped'); t.close()
t = tarfile.open('/opt/backups/link.tar.gz', 'w:gz'); f(t, 'server/server.properties', b'level-name=world\\n'); i = tarfile.TarInfo('server/out'); i.type = tarfile.SYMTYPE; i.linkname = '/opt/minecraft'; t.addfile(i); f(t, 'server/out/escaped2'); t.close()
P""")
for f in ("climb.tar.gz", "link.tar.gz"):
    yes("/restore", {"name": f}, scope="all"); until(lambda: state()["op"]["done"], "handled"); running()
check("an archive can't write outside the folder", sh("ls /opt/minecraft") == "pack\nserver", sh("ls /opt/minecraft"))
if "world" not in sh("ls /opt/minecraft/server"): yes("/undo", {}); until(lambda: state()["op"]["done"], "undo")
running()
# the helper dies in the middle of a restore
yes("/restore", {"name": name}, scope="all")
until(lambda: state()["phase"] in ("stopping", "stopped"), "restore under way"); sh("systemctl kill -s KILL mcdash"); time.sleep(6)
s, lib.COOKIE = login(); st = running(); check("killed half-way through a restore, the server still comes back", st["phase"] == "running" and sh("ls /opt/minecraft/server/server.jar") != "", st["op"])
sh("rm -f /opt/backups/{cut,junk,climb,link,manual-2020-01-01_000000}.tar.gz")
finish()
