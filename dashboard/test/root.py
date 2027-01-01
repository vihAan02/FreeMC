"""What root does in places where the game's user can put a link: server/setup.sh,
the start of the server and a restore. A mod that means harm runs as that user.
Then the firewall, as dashboard/deploy/install.sh finds it on different machines."""
import subprocess, lib
from lib import *
s, lib.COOKIE = login(); check("sign in", s == 200, s); running()
SRV = "/opt/minecraft/server"; JAR = "fabric-server-launch.jar"
def as_mc(c): return sh(c, "minecraft")
def setup(more=""):
    # Setup runs so often here that systemd would say no to another restart of the backup timer.
    r = sh(f"systemctl reset-failed; cd /root && {more} MC_VERSION=26.4.1 JAVA_VERSION=21 MEMORY_MB=1024 FABRIC_META=http://127.0.0.1:9000 bash setup.sh </dev/null 2>&1; echo exit $?")
    # What machine.sh did, once more.
    sh("printf '#!/bin/sh\\nexit 0\\n' > /usr/local/lib/minecraft/check-eula; sed -i 's/MEMORY_MB=.*/MEMORY_MB=\"128\"/; s/START_MB=.*/START_MB=\"128\"/' /etc/minecraft/server.conf")
    return r
fine = lambda r: r.endswith(("exit 0", "exit 3"))
# Something of root's that has to look the same after everything below.
sh("install -d -m 700 /root/private && echo secret > /root/private/keep && chmod 600 /root/private/keep")
def look(): return sh("stat -c '%U:%G %a %n' /root/private /root/private/*; ls -A /root/private; cat /root/private/keep; ls /etc/cron.d")
was = look()
def mend():
    sh("rm -rf /root/private /etc/cron.d/planted; install -d -m 700 /root/private && echo secret > /root/private/keep && chmod 600 /root/private/keep")
def untouched(what, r, ok=True):
    now = look(); check(what, now == was and ok, (now if now != was else r[-250:])); mend()

r = setup(); check("setup runs again on a machine that's in use", fine(r), r[-300:])
for name, to in (("mods", "/root/private"), (".minecraft-version", "/root/private/keep"), ("server.properties", "/etc/cron.d/planted"), ("eula.txt", "/etc/cron.d/planted")):
    as_mc(f"cd {SRV} && mv {name} {name}.kept; ln -s {to} {name}"); r = setup()
    untouched(f"a link at {name}: setup stops and says so", r, "is a link to another place" in r and r.endswith("exit 1"))
    as_mc(f"cd {SRV} && rm -f {name}"); sh(f"cd {SRV} && mv {name}.kept {name}")
as_mc(f"mv {SRV} {SRV}.kept; ln -s /root/private {SRV}")
r = setup(); untouched("a link at the server's folder: setup stops", r, r.endswith("exit 1"))
r = sh("/usr/local/lib/minecraft/fix-permissions; echo exit $?"); untouched("and so does the start of the server", r, not r.endswith("exit 0"))
r = sh("minecraft backup manual; echo exit $?"); untouched("and a backup, instead of saving a link", r, not r.endswith("exit 0"))
as_mc(f"rm -f {SRV}"); sh(f"mv {SRV}.kept {SRV}")
as_mc(f"cd {SRV} && ln -s /root/private .{JAR}.new"); sh(f"mv {SRV}/{JAR} {SRV}/{JAR}.kept"); r = setup()
untouched("a link where Fabric's jar arrives", r, fine(r) and sh(f"stat -c '%F %U' {SRV}/{JAR}") == "regular file minecraft" and sh(f"cmp {SRV}/{JAR} {SRV}/{JAR}.kept") == "")
sh(f"rm -f {SRV}/{JAR}.kept {SRV}/.{JAR}.new")

# the pack
sh("""python3 -I - <<'P'
import json, urllib.request as u
files = [json.load(u.urlopen(f"http://127.0.0.1:9000/v2/project/{p}/version"))[-1]["files"][0] for p in ("AAAAapi1", "BBBBlith", "DDDDtool")]
json.dump({"dependencies": {"minecraft": "26.4.1", "fabric-loader": "0.20.1"}, "files": [{"path": "mods/" + f["filename"], "fileSize": f["size"], "hashes": f["hashes"], "downloads": [f["url"]]} for f in files]}, open("/root/pack.json", "w"))
P""")
# The link goes in after setup has looked at the folder: as soon as the downloads begin.
subprocess.Popen(["docker", "exec", "-u", "minecraft", os.environ["BOX"], "bash", "-c", f"for i in $(seq 200000); do if compgen -G '/opt/minecraft.pack-*' >/dev/null; then mv {SRV}/mods {SRV}/mods.kept && ln -s /root/private {SRV}/mods; exit; fi; done"]); time.sleep(.5)
r = setup("PACK=/root/pack.json"); planted = sh(f"readlink {SRV}/mods")
check("the link went in between", planted == "/root/private", planted); untouched("a link at mods in the middle of the pack: nothing goes through it", r, not fine(r))
as_mc(f"rm -f {SRV}/mods"); sh(f"mv {SRV}/mods.kept {SRV}/mods; rm -f /etc/minecraft/pack-mods; echo mine > {SRV}/mods/lithium-0.9.0.jar")
r = setup("PACK=/root/pack.json"); mods = sh(f"cd {SRV}/mods && stat -c '%U %a %n' *.jar *.replaced")
check("without one, the pack's mods arrive, and yours is kept", fine(r) and all(f"minecraft 664 {m}" in mods for m in ("fabric-api-1.0.0.jar", "lithium-0.9.0.jar", "toolbelt-3.1.0.jar")) and sh(f"cat {SRV}/mods/lithium-0.9.0.jar.replaced") == "mine", (mods, r[-200:]))
sh("""python3 -I -c 'import json; p = json.load(open("/root/pack.json")); p["files"].pop(); json.dump(p, open("/root/pack.json", "w"))'""")
r = setup("PACK=/root/pack.json"); check("and one that left the pack goes", fine(r) and "Took out toolbelt" in r and "toolbelt" not in sh(f"ls {SRV}/mods"), r[-200:])

# what an upload by another login looks like
sh(f"mkdir -p {SRV}/fromroot/in && echo x > {SRV}/fromroot/in/a && chmod -R go= {SRV}/fromroot"); as_mc(f"ln -s /root/private {SRV}/fromroot/link 2>/dev/null || ln -s /root/private {SRV}/link")
r = sh("/usr/local/lib/minecraft/fix-permissions; echo exit $?"); got = sh(f"stat -c '%U %a' {SRV}/fromroot/in {SRV}/fromroot/in/a").split("\n")
untouched("the start hands uploads to the game, and a link in the folder leads nowhere", r, r == "exit 0" and got == ["minecraft 2770", "minecraft 660"])
sh(f"rm -rf {SRV}/fromroot {SRV}/link")

# restore
sh("rm -f /etc/cron.d/planted"); running()
sh(f"echo first > {SRV}/world/mark; echo keep > {SRV}/libraries.txt; minecraft backup manual"); name = sh("ls -t /opt/backups 2>/dev/null | grep ^manual | head -1") or sh("minecraft backups | grep manual | tail -1 | cut -d' ' -f1")
sh(f"echo second > {SRV}/world/mark"); post("/props", {"changes": {"level-name": "other", "white-list": "false"}}); check("two settings wait for a restart", state()["server"]["pending"])
r = sh(f"minecraft restore {name}; echo exit $?")
check("restore from the command line works", r.endswith("exit 0") and sh(f"cat {SRV}/world/mark") == "first" and sh(f"stat -c '%U %a' {SRV} {SRV}/world/mark") == "minecraft 2775\nminecraft 664" and sh(f"ls {SRV}/logs") != "" and "No such" in sh("ls -d /opt/minecraft/.restore-*"), r[-300:])
check("and the server is back", running()["phase"] == "running")
s, r = post("/power", {"action": "restart"}); time.sleep(1); st = running(); check("settings that waited before a restore don't come back after it", s == 200 and st["server"]["world"] == "world" and "white-list=true" in sh(f"cat {SRV}/server.properties"), (r, st["server"]["world"]))
# While the server stops, the game's user swaps the unpacked files for a folder of
# its own, with a link where the current files are about to go.
subprocess.Popen(["docker", "exec", "-u", "minecraft", os.environ["BOX"], "bash", "-c", "for i in $(seq 3000); do if [ $(systemctl show -p ActiveState --value minecraft) = deactivating ]; then for d in /opt/minecraft/.restore-*; do mv $d /opt/minecraft/moved && mkdir -p $d/server && ln -s /root/private $d/replaced && echo $d > /tmp/swapped; done; exit; fi; sleep .01; done"]); time.sleep(.5)
r = sh(f"minecraft restore {name}; echo exit $?"); check("the swap went in between", "/opt/minecraft/.restore-" in sh("cat /tmp/swapped"), r[-200:])
untouched("a link in the middle of a restore: nothing goes through it", r, not r.endswith("exit 0") and sh(f"cat {SRV}/world/mark") == "first")
sh("rm -rf /opt/minecraft/.restore-* /opt/minecraft/moved")

# the firewall. Stand-ins for its programs write down what they're told.
def wall(ufw, rules, saver, saved=False):
    tools = {"ufw": f'[ "$1" != status ] || echo "Status: {ufw}"', "iptables": f"case $1 in -S) echo '{rules}';; -C) exit 1;; esac", "iptables-save": "echo rules"}
    if saver: tools["netfilter-persistent"] = ":"
    sh("mkdir -p /wall && rm -rf /wall/* /etc/iptables && touch /wall/said" + (" && mkdir /etc/iptables && echo old > /etc/iptables/rules.v4" if saved else ""))
    for name, does in tools.items(): sh(f"cat > /wall/{name} <<'X'\n#!/bin/sh\necho \"{name} $*\" >> /wall/said\n{does}\nX\nchmod +x /wall/{name}")
    return sh("cd /root/deploy && PATH=/wall:$PATH ./install.sh </dev/null 2>&1; echo exit $?"), sh("cat /wall/said")
OPEN = "iptables -I INPUT -p tcp --dport 8443 -j ACCEPT"
r, said = wall("active", "-P INPUT DROP", True); check("Ubuntu's own firewall is told to let the dashboard in", r.endswith("exit 0") and "ufw allow 8443/tcp" in said and "-I INPUT" not in said, (r[-200:], said))
r, said = wall("inactive", "-P INPUT DROP", True); check("so is one that refuses everything by default, and it's saved", r.endswith("exit 0") and OPEN in said and "netfilter-persistent save" in said, (r[-200:], said))
r, said = wall("inactive", "-P INPUT ACCEPT\n-A INPUT -j REJECT --reject-with icmp-host-prohibited", False, True); check("and Oracle's, in its own file", OPEN in said and sh("cat /etc/iptables/rules.v4") == "rules", (r[-200:], said))
r, said = wall("inactive", "-P INPUT DROP", False); check("when it can't be saved, it says so", OPEN in said and "until the next restart" in r, (r[-300:], said))
r, said = wall("inactive", "-P INPUT ACCEPT", True); check("an open machine is left alone", r.endswith("exit 0") and "-I INPUT" not in said and "allow" not in said and "save" not in said, said)
finish()
