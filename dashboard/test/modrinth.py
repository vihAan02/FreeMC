"""Small copies of the parts of Modrinth and Fabric the tests need, with made-up mods."""
import hashlib, io, json, sys, zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse, unquote

BASE = "https://cdn.modrinth.com"

def jar(mid, name, ver, side="*"):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w") as z:
        z.writestr(zipfile.ZipInfo("fabric.mod.json"), json.dumps({"schemaVersion": 1, "id": mid, "name": name, "version": ver, "environment": side, "description": name + " for tests"}))
    return b.getvalue()

FILES, VERSIONS = {}, []
def add(pid, mid, name, ver, env, deps=(), side="*", vtype="release"):
    data = jar(mid, name, ver, side)
    fn = f"{mid}-{ver}.jar"
    FILES[f"/data/{pid}/{fn}"] = data
    VERSIONS.insert(0, {"id": (pid[:4] + ver.replace(".", "") + "0000")[:8], "project_id": pid, "name": name + " " + ver, "version_number": ver, "version_type": vtype,
        "game_versions": ["26.4.1"], "loaders": ["fabric"], "environment": env,
        "files": [{"hashes": {"sha1": hashlib.sha1(data).hexdigest(), "sha512": hashlib.sha512(data).hexdigest()}, "url": f"{BASE}/data/{pid}/{fn}", "filename": fn, "primary": True, "size": len(data)}],
        "dependencies": [{"project_id": d, "version_id": None, "file_name": None, "dependency_type": "required"} for d in deps]})

add("AAAAapi1", "fabric-api", "Fabric API", "1.0.0", "client_and_server")
add("BBBBlith", "lithium", "Lithium", "0.9.0", "client_or_server")
add("BBBBlith", "lithium", "Lithium", "0.9.1", "client_or_server")
add("BBBBlith", "lithium", "Lithium", "1.0.0", "client_or_server", vtype="beta")
add("CCCCmaps", "minimap", "Minimap", "2.0.0", "client_only", deps=["AAAAapi1"], side="client")
add("DDDDtool", "toolbelt", "Toolbelt", "3.1.0", "client_and_server", deps=["AAAAapi1"])
add("EEEEevil", "badhash", "Bad Hash", "1.0.0", "client_and_server")
FILES["/data/EEEEevil/badhash-1.0.0.jar"] += b"x"
if len(sys.argv) > 1 and sys.argv[1] == "jar":
    open(sys.argv[4], "wb").write(FILES[f"/data/{sys.argv[2]}/{sys.argv[3]}"]); sys.exit()

class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send(self, v, raw=False):
        b = v if raw else json.dumps(v).encode()
        self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def by(self, h): return next((v for v in VERSIONS if v["files"][0]["hashes"]["sha512"] == h), None)
    def do_POST(self):
        q = json.loads(self.rfile.read(int(self.headers["Content-Length"]))); out = {}
        for h in q["hashes"]:
            v = self.by(h)
            if v and self.path == "/v2/version_files/update": v = next(x for x in VERSIONS if x["project_id"] == v["project_id"] and x["version_type"] == "release")
            if v: out[h] = v
        self.send(out)
    def do_GET(self):
        u = urlparse(self.path); p = u.path
        if p in FILES: return self.send(FILES[p], True)
        if p == "/v2/versions/loader/26.4.1": return self.send([{"loader": {"version": "0.20.1", "stable": True}}])
        if p == "/v2/versions/installer": return self.send([{"version": "1.1.0", "stable": True}])
        if p == "/v2/versions/loader/26.4.1/0.20.1/1.1.0/server/jar": return self.send(open(sys.argv[2], "rb").read(), True)
        if p == "/v2/versions/loader/26.4.1/0.20.1/profile/json": return self.send(open("/repo/installer/pack/fabric-profile.json", "rb").read(), True)
        if p == "/v2/search":
            q = parse_qs(u.query).get("query", [""])[0].lower(); seen = {}
            for v in VERSIONS:
                if q in v["name"].lower(): seen.setdefault(v["project_id"], v)
            return self.send({"hits": [{"project_id": k, "title": v["name"].rsplit(" ", 1)[0], "description": "A test mod", "author": "tester", "downloads": 1200, "environment": v["environment"]} for k, v in seen.items()]})
        if p.startswith("/v2/project/"): return self.send([v for v in VERSIONS if v["project_id"] == p.split("/")[3]])
        self.send_error(404)
import ssl, threading
tls = ThreadingHTTPServer(("127.0.0.1", 443), H)
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain("/usr/local/share/ca-certificates/fake.crt", "/root/fake.key")
tls.socket = c.wrap_socket(tls.socket, server_side=True)
threading.Thread(target=tls.serve_forever, daemon=True).start()
ThreadingHTTPServer(("127.0.0.1", 9000), H).serve_forever()
