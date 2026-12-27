"""Stands in for the address that tells a Google Cloud machine about itself.
It gives out the external IP in /run/external-ip, and a token nobody on the
machine should be able to get through the dashboard."""
import http.server
ROOT = "/computeMetadata/v1/instance/"
class One(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        ok = self.headers.get("Metadata-Flavor") == "Google"
        b = {ROOT + "network-interfaces/0/access-configs/0/external-ip": lambda: open("/run/external-ip", "rb").read().strip(), ROOT + "service-accounts/default/token": lambda: b"a-token"}.get(self.path)
        self.send_response(403 if not ok else 200 if b else 404); self.end_headers()
        if ok and b: self.wfile.write(b())
    def log_message(self, *a): pass
http.server.ThreadingHTTPServer(("169.254.169.254", 80), One).serve_forever()
