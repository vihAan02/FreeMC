import concurrent.futures as cf, http.client, io, os, ssl, stat, subprocess, tempfile, time, zipfile, lib
from lib import *
BOX = os.environ["BOX"]; PORT = int("1" + BASE.split(":")[2].split("/")[0]); K = f"/tmp/{BOX}.key"
s, lib.COOKIE = login(); running(); pid = sh("pgrep -u minecraft java")
srv = "/opt/minecraft/server"; sm = lambda c: sh(c, "minecraft"); web = lambda c: sh("runuser -u mcdash -- bash -c '%s'" % c)

# --- the open port
def tls(cert=None, top=None):
    c = ssl.create_default_context(cafile=K + ".ca"); c.check_hostname = False
    if cert: c.load_cert_chain(*cert)
    if top: c.maximum_version = top
    h = http.client.HTTPSConnection("127.0.0.1", PORT, context=c, timeout=5); h.request("GET", "/poll"); return h.getresponse().status
def refused(f, *a, **k):
    try: f(*a, **k); return False
    except (ssl.SSLError, ConnectionError, http.client.HTTPException): return True
good = (K + ".cert", K + ".key"); check("the port answers only our certificate", tls(good) == 401)
check("no certificate: cut off", refused(tls))
d = tempfile.mkdtemp(); subprocess.run(f"openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout {d}/k -out {d}/c -subj /CN=mcdash-page -days 1", shell=True, capture_output=True)
check("a made-up certificate with the same name: cut off", refused(tls, (d + "/c", d + "/k")))
check("older TLS: cut off", refused(tls, good, ssl.TLSVersion.TLSv1_2))

# --- without signing in
routes = [("GET", p) for p in "/poll /players /props /worlds /files /files/text?path=eula.txt /files/download?path=eula.txt /logs /mods /pack /backups /history /worlds/download?name=world".split()] + [("POST", p) for p in "/power /command /player /whitelist /tick /props /worlds/use /worlds/renew /worlds/delete /files/delete /files/text /files/put /mods/remove /mods/add /mods/install /backup /restore /undo /upload?id=aaaaaaaa&offset=0 /installer/build /before-start /state /nothing".split()]
r = [(m, p, raw(m, p, {} if m == "POST" else None)[0]) for m, p in routes]; check(f"all {len(r)} doors are shut without a session", all(x[2] == 401 for x in r), [x for x in r if x[2] != 401])
check("a made-up session is refused", raw("GET", "/poll", cookie="__Host-mcdash=" + "A" * 43)[0] == 401)
check("the agent's inner doors aren't reachable", all(call("POST", p, {})[0] in (404, 405) for p in ("/before-start", "/restore/commit", "/state")))
check("a request from another website is refused", raw("POST", "/power", {"action": "stop"}, {"X-Mcdash": None}, lib.COOKIE)[0] == 403 and raw("POST", "/power", {"action": "stop"}, {"Origin": "https://evil.example"}, lib.COOKIE)[0] == 403)
check("the relay only goes to the helper", all(raw("GET", p, cookie=lib.COOKIE)[0] == 400 for p in ("//evil.example/x", "https://evil.example/", "/\\evil.example", "/@evil.example", "/poll#x", "/../x", "")))

# --- files: ways out of the server's folder
bad = ["../../../etc/passwd", "/etc/passwd", "mods/../../../../etc/passwd", "..", "../server/eula.txt", "mods/..", "a\\..\\..\\b", "x\x00y", "./eula.txt", "mods//x"]
r = [(p, call("GET", "/files/text?path=" + urllib.parse.quote(p))) for p in bad]; check("climbing paths are refused", all(s in (400, 422) for _, (s, b) in r), [x for x in r if x[1][0] == 200])
sm(f"cd {srv} && ln -sfn /etc etc-link && ln -sfn /etc/passwd pass-link && ln -sfn /opt/backups b-link && ln -sfn ../ up-link && mkfifo pipe; ln -sfn /var/lib/mcdash st-link")
q = lambda p: call("GET", "/files/text?path=" + p); r = [q(p) for p in ("etc-link/passwd", "pass-link", "st-link/password", "up-link/server/eula.txt")] + [call("GET", "/files?path=" + p) for p in ("etc-link", "b-link", "up-link")] + [call("GET", "/files/download?path=" + p) for p in ("pass-link", "etc-link/hostname")]
check("links planted by a mod lead nowhere", all(s == 422 for s, _ in r), r)
t0 = time.time(); s, b = q("pipe"); check("a pipe doesn't hang it", s == 422 and time.time() - t0 < 3, b)
w = [post("/files/text", {"path": "up-link/owned", "text": "x", "was": ""}), post("/files/mkdir", {"path": "up-link/owned"}), post("/files/rename", {"path": "eula.txt", "to": "up-link/owned"}), post("/files/rename", {"path": "eula.txt", "to": "../owned"}), post("/files/put", {"upload": upload(b"x"), "path": "up-link/owned"}), post("/files/put", {"upload": upload(b"x"), "path": "../owned"})]
check("nothing can be written through them", all(s == 422 for s, _ in w) and "owned" not in sh("ls -a /opt/minecraft"), w)
yes("/files/delete", {"path": "b-link"}); check("deleting a link leaves what it points to", sh("ls -d /opt/backups") == "/opt/backups")
s, b = post("/files/delete", {"path": "."}); check("the server's folder itself can't be deleted", s == 422, b)
check("log names can't climb", all(call("GET", "/logs/read?file=" + p)[0] == 422 for p in ("logs/../server.properties", "../logs/latest.log", "crash-reports/../../x.log", "server.properties", "logs/..%2f..%2fx.log")))
check("upload names can't climb", all(call("POST", f"/upload?id={i}&offset=0", b"x")[0] == 422 for i in ("..%2F..%2Fowned", "a/../../b", "AAAA")))
up = upload(b"x"); check("mod names can't climb", all(post("/mods/add", {"upload": up, "file": f})[0] == 422 for f in ("../server.jar", "a/b.jar", "/tmp/x.jar", "..jar", "x.jar\n")) and post("/mods/remove", {"file": "../server.jar"})[0] == 422)
check("backup names can't climb", all(call("GET", "/backups/download?name=" + n)[0] == 422 for n in ("../../etc/passwd", "..%2Fx.tar.gz", "x.tar.gz%00")))

# --- one line in, one command out
for t in ("say a\nop Evil", "say a\rop Evil", "say \x15op Evil", "say \x1b[A", "say a\u2028op Evil", "say a\x00b", "x" * 1001): 
    s, b = post("/command", {"line": t}); check(f"console refuses {t[:16]!r}", s == 422, b)
r = [post("/player", {"action": "allow", "name": n}) for n in ("Alex\nop Evil", "Alex op", "@a", "", "a" * 17, "Alex;")] + [post("/player", {"action": "ban", "name": "Alex", "text": "x\nop Evil"}), post("/player", {"action": "mode", "name": "Alex", "text": "creative @a"}), post("/player", {"action": "ban-ip", "name": "1.2.3.4 x"})]
check("player names and reasons can't carry a second command", all(s == 422 for s, _ in r), r); time.sleep(.5); check("nobody became an operator", get("/players")["ops"] == [])
s, b = post("/props", {"changes": {"motd": "x\nonline-mode=false"}}); check("a setting can't add another setting", "online-mode=false" not in sh(f"grep -v motd {srv}/server.properties"))
r = [post("/props", {"changes": {k: v}}) for k, v in (("a\nb", "x"), ("x=y", "1"), ("level-name", "../../etc"), ("level-name", "/etc"), ("motd", "\x07"), ("level-name", "mods"))]; check("bad settings are refused", all(s == 422 for s, _ in r), r)
def world(*files, link=False):
    b = io.BytesIO(); z = zipfile.ZipFile(b, "w"); z.writestr("w/level.dat", "x")
    for f in files:
        i = zipfile.ZipInfo(f)
        if link: i.external_attr = (stat.S_IFLNK | 0o777) << 16
        z.writestr(i, "/etc")
    z.close(); return b.getvalue()
r = [post("/worlds/import", {"upload": upload(world(*f, link=l)), "name": f"bad{i}"}) for i, (f, l) in enumerate([(["w/../../../owned"], 0), (["w//etc/x"], 0), (["w/link"], 1), (["w/a\\..\\b"], 0)])]
check("a hostile world zip is refused whole", all(s == 422 for s, _ in r) and "bad" not in sh(f"ls {srv}") and "owned" not in sh("ls /opt/minecraft"), r)
r = [post("/worlds/import", {"upload": upload(world()), "name": n})[0] for n in ("../x", "a/b", ".hidden", "mods", "x" * 80)]; check("world names can't climb", r == [422] * 5, r)

# --- a bad mod, running as the game's own user
check("can't read the password, keys or history", all("denied" in sm(f"cat /var/lib/mcdash/{f}") for f in ("password", "server.key", "history.bin")))
check("can't use the agent's private line", "denied" in sm("python3 -c \"import socket;s=socket.socket(socket.AF_UNIX);s.connect('/run/mcdash/agent.sock')\""))
check("can't change the program, settings or rights", all("denied" in sm(c) for c in ("echo > /usr/local/bin/mcdash", "echo x >> /etc/mcdash/mcdash.env", "echo > /etc/polkit-1/rules.d/50-mcdash.rules", "echo x > /etc/systemd/system/mcdash.service")))
check("can't stop the helper", not "" == sm("systemctl --no-ask-password stop mcdash; kill $(pgrep -u mcdash -x mcdash)") and sh("systemctl is-active mcdash") == "active")
check("can't delete backups", "denied" in sm("touch /opt/backups/x") and "denied" in sm("rm -rf /opt/backups/*; touch /opt/backups/y"))
sh("systemctl stop mcdash.service"); r = sm("python3 -c \"import socket;s=socket.socket();s.setsockopt(1,2,1);s.bind(('0.0.0.0',8443))\""); check("can't take the port while the helper is down", "in use" in r, r); sh("systemctl start mcdash"); time.sleep(1)
s, lib.COOKIE = login()

# --- the web process, if someone broke into it
check("may only start and stop its three services", all("denied" in web("systemctl --no-ask-password " + c).lower() or "authentication required" in web("systemctl --no-ask-password " + c).lower() for c in ("stop cron", "restart systemd-journald", "stop mcdash-agent", "enable minecraft", "stop mc-backup", "daemon-reload")))
check("can't make its own service", "denied" in web("systemd-run id").lower() or "authentication" in web("systemd-run id").lower())
check("can't open the server's files itself", "denied" in web(f"cat {srv}/server.properties"))
check("isn't in any other group and has no sudo", sh("id mcdash").count("(") == 3 and "password is required" in web("sudo -n id") or "not" in web("sudo -n id"))

# --- the game outlives the helper
sh("systemctl kill -s KILL mcdash mcdash-agent"); time.sleep(1); check("both halves killed: the game runs on", sh("pgrep -u minecraft java") == pid)
until(lambda: login()[0] == 200, "helper back", 15); sh("systemctl stop mcdash.socket mcdash mcdash-agent.socket mcdash-agent"); check("helper stopped for good: the game runs on", sh("pgrep -u minecraft java") == pid); sh("systemctl start mcdash.socket mcdash-agent.socket mcdash mcdash-agent"); time.sleep(1.5)

# --- passwords last, since these lock the door
s, c = login(); lib.COOKIE = c; post("/logout"); check("signing out ends the session", raw("GET", "/poll", cookie=c)[0] == 401)
s, c = login(); sh("mcdash passwd --generate"); check("a new password ends every session", raw("GET", "/poll", cookie=c)[0] == 401)
with cf.ThreadPoolExecutor(30) as ex: r = list(ex.map(lambda i: login("guess%d" % i)[0], range(60)))
check("60 guesses at once: only 5 are looked at", r.count(403) == 5 and r.count(429) == 55, (r.count(403), r.count(429)))
c = ssl.create_default_context(cafile=K + ".ca"); c.check_hostname = False; c.load_cert_chain(*good)
def guess(i):
    h = http.client.HTTPSConnection("127.0.0.1", PORT, context=c, timeout=20); h.request("POST", "/login", '{"password":"x"}', {"X-Mcdash": "1", "X-Visitor": f"203.0.113.{i}"}); return h.getresponse().status
with cf.ThreadPoolExecutor(20) as ex: r = list(ex.map(guess, range(80)))
check("80 addresses at once: about 25 are looked at", 20 <= r.count(403) <= 28, (r.count(403), r.count(429)))
finish()
