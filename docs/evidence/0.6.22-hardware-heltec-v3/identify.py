import json, os, re, subprocess, sys, time, urllib.request
S = sys.argv[1]; port = sys.argv[2]
env = dict(os.environ, APPDATA=S + "/appdata", LOCALAPPDATA=S + "/appdata")
p = subprocess.Popen([S + "/meshbridge-console.exe", "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, text=True)
url = None
for _ in range(50):
    line = p.stdout.readline()
    m = re.search(r"(http://[^/]+)/#([0-9a-f]+)", line or "")
    if m: url, tok = m.group(1), m.group(2); break
if not url: print("no url"); p.kill(); sys.exit(1)
def call(method, route, body=None):
    req = urllib.request.Request(url + "/api/" + route, method=method, data=json.dumps(body).encode() if body is not None else None,
        headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=40) as r: return r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e: return e.code, json.loads(e.read() or b"null")
try:
    print("connect", call("POST", "connect", {"kind": "serial", "address": port, "protocol": "meshtastic"}))
    st = None
    for i in range(45):
        c, st = call("GET", "state")
        if isinstance(st, dict) and st.get("ready"): break
        time.sleep(1)
    json.dump(st, open(S + "/state.json", "w"), indent=1)
    c, rep = call("GET", "settings/report"); json.dump(rep, open(S + "/report.json", "w"), indent=1)
    print("ready:", isinstance(st, dict) and st.get("ready"), "after", i, "s; state keys:", sorted(st.keys()) if isinstance(st, dict) else st)
    print("report status", c)
finally:
    print("disconnect", call("POST", "disconnect", {})[0])
    p.terminate()
    try: p.wait(10)
    except Exception: p.kill()
    subprocess.run(["taskkill", "/PID", str(p.pid), "/T", "/F"], capture_output=True)
