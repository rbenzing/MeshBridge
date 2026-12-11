"""Read-only native BLE check of the paired Heltec through MeshBridge's API:
scan, connect (ble-native), wait for config, read config.lora, disconnect.
Identifiers (address, name) stay in the scratch raw log only."""
import json, os, re, shutil, subprocess, sys, time, urllib.request, urllib.error

S = sys.argv[1]
DATA = os.path.join(S, "appdata-ble"); shutil.rmtree(DATA, ignore_errors=True); os.makedirs(DATA)
LOG = open(os.path.join(S, "bletest-raw.jsonl"), "w")
p = subprocess.Popen([os.path.join(S, "meshbridge-console.exe"), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                     env=dict(os.environ, APPDATA=DATA, LOCALAPPDATA=DATA), text=True)
for _ in range(50):
    m = re.search(r"(http://[^/]+)/#([0-9a-f]+)", p.stdout.readline() or "")
    if m: url, tok = m.groups(); break

def call(method, route, body=None):
    req = urllib.request.Request(url + "/api/" + route, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=150) as r: code, out = r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e: code, out = e.code, json.loads(e.read() or b"null")
    LOG.write(json.dumps({"t": time.time(), "req": [method, route, body], "code": code, "resp": out}) + "\n"); LOG.flush()
    return code, out

res = []
def step(name, ok, detail=""):
    res.append(ok); print(("PASS " if ok else "FAIL ") + name + (" - " + detail if detail else ""), flush=True)

try:
    c, st = call("POST", "ble/scan/start", {"seconds": 10})
    step("scan started", c == 200, "" if c == 200 else json.dumps(st)[:200])
    for _ in range(15):
        time.sleep(1); c, st = call("GET", "ble/scan")
        if not st.get("running", st.get("scanning", False)): break
    devs = st.get("results") or []
    mt = [d for d in devs if (d.get("firmware") or d.get("protocol")) == "meshtastic"]
    step("Meshtastic radio found by native scan", len(mt) >= 1, f"{len(devs)} MeshBridge-compatible device(s), {len(mt)} Meshtastic; scan keys={sorted(st.keys())}")
    if not mt: raise SystemExit
    suffix = f'{json.load(open(os.path.join(S, "state.json")))["local"]:08x}'[-4:].lower()
    mine = [x for x in mt if (x.get("name") or "").lower().endswith(suffix)]
    step("our radio identified by its node-id suffix (others ignored)", len(mine) == 1, f"{len(mine)} match(es)")
    if len(mine) != 1: raise SystemExit
    d = mine[0]
    t0 = time.time()
    c, out = call("POST", "connect", {"kind": "ble-native", "address": d["address"], "protocol": "meshtastic"})
    step("ble-native connect accepted", c == 200, "" if c == 200 else json.dumps(out)[:300])
    ready = False
    for _ in range(60):
        time.sleep(1); c, s = call("GET", "state")
        if s.get("ready"): ready = True; break
    step("config received over Bluetooth", ready, f"{s.get('configRecords')} config records in {time.time()-t0:.1f}s")
    c, lora = call("GET", "meshtastic/section?section=config.lora")
    if c == 200:
        v = {f["path"]: f["value"] for f in lora["fields"]}
        step("typed section read over Bluetooth", True, f"firmware={lora.get('firmware')}, region={v.get('region')}, preset={v.get('modem_preset')}")
    else:
        step("typed section read over Bluetooth", False, json.dumps(lora)[:300])
    time.sleep(3)
    c, lora2 = call("GET", "meshtastic/section?section=config.lora")
    step("second typed read over Bluetooth", c == 200, "" if c == 200 else json.dumps(lora2)[:200])
    time.sleep(10)
    c, s2 = call("GET", "state")
    step("link still up after 20 s idle", bool(s2.get("connected", s2.get("ready"))), f"connected={s2.get('connected')}")
finally:
    t1 = time.time()
    try:
        c, out = call("POST", "disconnect", {})
        print(f"DISCONNECT code={c} took {time.time()-t1:.1f}s resp={json.dumps(out)[:200]}", flush=True)
    except Exception as e:
        print(f"DISCONNECT failed after {time.time()-t1:.1f}s: {type(e).__name__}: {e}", flush=True)
    try:
        t2 = time.time(); c, s3 = call("GET", "state"); print(f"server alive after disconnect: code={c} connected={s3.get('connected')} ({time.time()-t2:.1f}s)", flush=True)
    except Exception as e:
        print(f"server not answering after disconnect: {type(e).__name__}", flush=True)
    time.sleep(2)
    p.terminate()
    try: p.wait(10)
    except Exception: p.kill()
    print("SUMMARY", sum(res), "/", len(res))
