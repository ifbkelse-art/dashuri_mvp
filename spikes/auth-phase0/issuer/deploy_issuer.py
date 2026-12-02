#!/usr/bin/env python3
"""Publish the DEV realtime issuer (two public files) to Firebase Hosting
site dashuri-dev-auth in project dashuri-dev, via the Hosting REST API and
the caller's gcloud login. Uploads exactly FILES; refuses anything that
looks like private key material. Dev only: the project id is fixed.
"""
import gzip
import hashlib
import json
import subprocess
import sys
import urllib.error
import urllib.request

PROJECT = "dashuri-dev"
SITE = "dashuri-dev-auth"
FILES = {
    "/.well-known/openid-configuration": "issuer/public/.well-known/openid-configuration",
    "/jwks.json": "issuer/public/jwks.json",
}
API = "https://firebasehosting.googleapis.com/v1beta1"
TOKEN = subprocess.run(["gcloud", "auth", "print-access-token"], capture_output=True, text=True, check=True).stdout.strip()


def call(method, url, body=None, raw=None, ctype="application/json"):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    req = urllib.request.Request(url, data=data, method=method, headers={
        "Authorization": f"Bearer {TOKEN}", "X-Goog-User-Project": PROJECT, "Content-Type": ctype})
    try:
        with urllib.request.urlopen(req) as r:
            txt = r.read().decode()
            return json.loads(txt) if txt else {}
    except urllib.error.HTTPError as e:
        return {"_error": e.code, "_body": e.read().decode()[:400]}


# Safety: published files must be public JWK / discovery only.
blobs = {}
for path, src in FILES.items():
    content = open(src, "rb").read()
    doc = json.loads(content)
    for k in doc.get("keys", []):
        if set(k) - {"kty", "crv", "alg", "use", "kid", "x", "y"}:
            sys.exit(f"refusing: {src} has non-public JWK fields {set(k)}")
    if b'"d"' in content or b"PRIVATE" in content:
        sys.exit(f"refusing: {src} looks like private material")
    gz = gzip.compress(content, mtime=0)
    blobs[path] = (hashlib.sha256(gz).hexdigest(), gz)

site = call("GET", f"{API}/projects/{PROJECT}/sites/{SITE}")
if "_error" in site:
    site = call("POST", f"{API}/projects/{PROJECT}/sites?siteId={SITE}", {})
    print("create site:", site.get("defaultUrl") or site)
    if "_error" in site:
        sys.exit(1)
else:
    print("site exists:", site.get("defaultUrl"))

json_headers = {"Content-Type": "application/json", "Cache-Control": "public, max-age=300",
                "Access-Control-Allow-Origin": "*"}
version = call("POST", f"{API}/sites/{SITE}/versions", {"config": {"headers": [
    {"glob": "/.well-known/openid-configuration", "headers": json_headers},
    {"glob": "/jwks.json", "headers": json_headers},
]}})
vname = version["name"]
pop = call("POST", f"{API}/{vname}:populateFiles", {"files": {p: h for p, (h, _) in blobs.items()}})
for h in pop.get("uploadRequiredHashes", []):
    gz = next(g for (hh, g) in blobs.values() if hh == h)
    r = call("POST", f"{pop['uploadUrl']}/{h}", raw=gz, ctype="application/octet-stream")
    if "_error" in r:
        sys.exit(f"upload failed {r}")
fin = call("PATCH", f"{API}/{vname}?update_mask=status", {"status": "FINALIZED"})
rel = call("POST", f"{API}/sites/{SITE}/releases?versionName={vname}", {"message": "dev realtime issuer (public keys only)"})
print("finalized:", fin.get("status"), "released:", "_error" not in rel, rel.get("_body", ""))
