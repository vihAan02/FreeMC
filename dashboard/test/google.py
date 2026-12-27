"""What is different on a Google Cloud machine: it finds its own address, keeps
the password and the link from anything that isn't a person at a window, and
can't be used to get at Google's keys. BOX is a machine from
GOOGLE=1 test/fresh.sh, and PORT its helper's port."""
import base64, json, subprocess, sys
import lib
from lib import *
BOX, HERE = os.environ["BOX"], os.path.dirname(os.path.abspath(__file__))
DEPLOY = "/root/FreeMC-main/dashboard/deploy"
def program(more=""): return sh(f"cd {DEPLOY} && MCDASH_PLACE=google ./install.sh {more} </dev/null; echo exit $?")
def person(more=""):
    r = subprocess.run([sys.executable, HERE + "/answer.py", BOX, os.environ["PORT"], f"/tmp/{BOX}.new", "google"], capture_output=True, text=True, env={**os.environ, "MORE": more})
    return r.returncode == 0, (r.stdout + r.stderr)[-600:]
address = lambda: sh("cat /var/lib/mcdash/address")
key = lambda: sh("sha256sum /var/lib/mcdash/server.key")

s, lib.COOKIE = login(); check("signs in", s == 200, s)
s = until(lambda: (x := state())["phase"] == "running" and x, "the server runs", 60)
check("the page is told it's on Google", s["place"] == "google", s["place"])
check("the link holds the address Google gave", address() == "203.0.113.7:8443", address())
check("the players' installer can be built here too", s["build"] != "missing", s["build"])
check("its build leaves one core to the game", sh("systemctl show mcdash-installer -p CPUQuotaPerSecUSec --value") == "1s")

# The line as it can come out of a terminal in the browser.
line = open(f"/tmp/{BOX}.key").read()
def page(value, port):
    p = subprocess.Popen(["node", HERE + "/../web/dev.mjs"], env={**os.environ, "MC_HELPER": value, "PORT": str(port)}, stdout=subprocess.DEVNULL)
    old, lib.BASE = lib.BASE, f"http://127.0.0.1:{port}/api/relay"
    try: time.sleep(1); return raw("GET", "/poll")[:2]
    finally: lib.BASE = old; p.kill()
s, b = page("  " + "\r\n".join(line[i:i + 80] for i in range(0, len(line), 80)) + "\n", 4991)
check("a line that was copied with breaks in it works", s == 401, (s, b))
s, b = page(line[:900], 4992)
check("half a line is called that", s == 502 and b"whole line" in b, (s, b))

# Google's keys: out of reach for both halves of the helper and the build.
ask = "curl -s --noproxy '*' -m 3 -H 'Metadata-Flavor: Google' http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"
check("the stand-in gives its token to anyone else", sh(ask) == "a-token", sh(ask))
for unit in ("mcdash", "mcdash-agent"):
    got = sh(f"echo $$ > /sys/fs/cgroup/$(systemctl show {unit} -p ControlGroup --value)/cgroup.procs && {ask}; echo ' exit' $?")
    check(f"{unit} can't get Google's keys", "a-token" not in got and "exit" in got, got)
check("nor can the build", sh("systemctl show mcdash-installer -p IPAddressDeny --value") == "169.254.169.254/32")

# Run by a program, with everything in place.
before = key(); out = program()
check("a program can update it", out.endswith("exit 0") and "helper is running" in out, out[-300:])
check("and the link stays", key() == before and address() == "203.0.113.7:8443")

# The machine comes back with another address.
sh("echo 203.0.113.99 > /run/external-ip"); out = program()
check("with a new address, a program is told whose turn it is", "owner alone" in out and "new address" in out and out.endswith("exit 0"), out[-400:])
check("and never sees a link", "mcd1." not in out and key() == before)
check("the old link still answers meanwhile", state()["place"] == "google")
sh("mcdash link mc.example.com >/dev/null 2>&1; systemctl restart mcdash"); out = program()
check("a name given by hand is kept", address() == "mc.example.com:8443" and "owner alone" not in out, address())
out = program("--relink")
check("a program can't ask for a new link either", "mcd1." not in out and "owner alone" in out, out[-300:])

# From nothing.
sh("echo 203.0.113.7 > /run/external-ip")
sh(f"cd {DEPLOY} && ./install.sh --remove"); left = sh("systemctl is-active mcdash mcdash.socket mcdash-agent; ss -Hltn 'sport = :8443'; ls /etc/systemd/system | grep mcdash").split()
check("taking it off stops all of it", left == ["inactive"] * 3, left)
sh("rm -rf /var/lib/mcdash /etc/mcdash"); out = program()
check("the first time, a program does all but the last two steps", "owner alone" in out and "mcd1." not in out and out.endswith("exit 0"), out[-400:])
check("and starts nothing without them", sh("systemctl is-active mcdash; test -e /var/lib/mcdash/server.key || echo none").split() == ["inactive", "none"])
ok, out = person()
check("then a person finishes it, with no address to type", ok, out)
d = json.loads(base64.urlsafe_b64decode(open(f"/tmp/{BOX}.new").read()[5:] + "=="))
check("and it runs", sh("systemctl is-active mcdash mcdash-agent").split() == ["active", "active"] and set(d) == {"url", "ca", "cert", "key"})
before = key(); ok, out = person("--relink")
check("a person can make a new link with nothing to type", ok and key() != before and address() == "203.0.113.7:8443", out)
finish()
