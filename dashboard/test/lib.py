import json, os, subprocess, time, urllib.error, urllib.parse, urllib.request
BASE = os.environ.get("BASE", "http://127.0.0.1:3111/api/relay")
PASSWORD = "correct horse battery"
fails = []; count = 0

def raw(method, to, body=None, headers=None, cookie=None, timeout=60, extra=""):
    h = {"X-Mcdash": "1"} if method != "GET" else {}
    if cookie: h["Cookie"] = cookie
    if isinstance(body, (dict, list)): body = json.dumps(body).encode(); h["Content-Type"] = "application/json"
    h.update(headers or {})
    r = urllib.request.Request(BASE + "?to=" + urllib.parse.quote(to, safe="") + extra, data=body, method=method, headers={k: v for k, v in h.items() if v is not None})
    try:
        with urllib.request.urlopen(r, timeout=timeout) as x: return x.status, x.read(), x.headers
    except urllib.error.HTTPError as e: return e.code, e.read(), e.headers

def login(pw=PASSWORD):
    s, b, h = raw("POST", "/login", {"password": pw})
    return s, (h.get("Set-Cookie") or "").split(";")[0]
COOKIE = None
def call(method, to, body=None, **k):
    s, b, h = raw(method, to, body, cookie=COOKIE, **k)
    try: return s, json.loads(b)
    except ValueError: return s, b
def get(to): return call("GET", to)[1]
def post(to, body=None): return call("POST", to, body if body is not None else {})
def yes(to, body, **more):
    s, b = post(to, body)
    assert s == 409, (to, s, b)
    return post(to, {**body, "confirm": b["ask"]["token"], **more})
def state(): return get("/poll")
def until(f, what, limit=30):
    end = time.time() + limit
    while time.time() < end:
        try:
            v = f()
            if v: return v
        except (KeyError, TypeError, IndexError): pass
        time.sleep(.3)
    check(what + " (timed out)", False); return None
def check(what, ok, info=""):
    global count; count += 1
    print(("ok    " if ok else "FAIL  ") + what + ("" if ok else "   " + str(info)[:300]))
    if not ok: fails.append(what)
def sh(cmd, user=None): 
    r = subprocess.run(["docker", "exec"] + (["-u", user] if user else []) + [os.environ.get("BOX", "mc"), "bash", "-c", cmd], capture_output=True, text=True); return (r.stdout + r.stderr).strip()
def upload(data, size=1 << 20):
    uid = os.urandom(8).hex(); off = 0
    while True:
        s, b = call("POST", f"/upload?id={uid}&offset={off}", data[off:off + size], headers={"Content-Type": "application/octet-stream"})
        assert s == 200, (s, b)
        off += size
        if off >= len(data): return uid
def running(): return until(lambda: (lambda s: s if s["phase"] == "running" and (not s["op"] or s["op"]["done"]) else None)(state()), "server is running")
def finish():
    print(f"\n{count - len(fails)} of {count} passed"); [print("  failed:", f) for f in fails]; raise SystemExit(bool(fails))
