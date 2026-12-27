"""Runs the real installer in a test machine, answers its questions, and saves the link key."""
import base64, json, os, pty, re, select, sys, time
box, port, key = sys.argv[1:4]
google = sys.argv[4:] == ["google"]
answers = [(b"at least 12", b"correct horse battery\r"), (b"Type it again", b"correct horse battery\r"), (b"public IP address", b"127.0.0.1\r")]
pid, fd = pty.fork()
if pid == 0: os.execvp("docker", ["docker", "exec", "-it", "-w", "/root/FreeMC-main/dashboard/deploy" if google else "/root/deploy",
    *(["-e", "MCDASH_PLACE=google"] if google else []),
    box, "./install.sh", "--installer", "../../installer" if google else "/repo/installer", *os.environ.get("MORE", "").split()])
out, seen, end = b"", 0, time.time() + 50
while time.time() < end:
    if select.select([fd], [], [], 1)[0]:
        try: d = os.read(fd, 4096)
        except OSError: break
        if not d: break
        out += d
    if answers and answers[0][0] in out[seen:]:
        seen = len(out); time.sleep(.2); os.write(fd, answers.pop(0)[1])
code = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
m = re.search(r"mcd1\.([\w-]+)", out.decode(errors="replace"))
if code or not m: sys.exit(out.decode(errors="replace"))
d = json.loads(base64.urlsafe_b64decode(m[1] + "=" * (-len(m[1]) % 4))); want = "https://203.0.113.7:8443" if google else "https://127.0.0.1:8443"
if google and b"public IP address" in out: sys.exit("it asked for the address, though Google had given it")
if d["url"] != want: sys.exit(f"the link leads to {d['url']}, not {want}")
d["url"] = "https://127.0.0.1:" + port if google else want[:-4] + port
open(key, "w").write("mcd1." + base64.urlsafe_b64encode(json.dumps(d).encode()).decode().rstrip("="))
for n in ("ca", "cert", "key"): open(f"{key}.{n}", "w").write(d[n])
