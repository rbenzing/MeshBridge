"""Operator-approved Heltec hardware checks through MeshBridge's real API.

Approved actions only: (1) display carousel write + revert (no reboot);
(2) add a private test channel in a DISABLED slot with a random AES-256 key,
send one message on it, then restore the slot to DISABLED.
Every write is planned first and aborted if the plan needs a reboot.
Raw responses stay in this scratch folder; the summary omits identifiers.
"""
import base64, json, os, re, secrets, shutil, subprocess, sys, time, urllib.request, urllib.error

S, PORT = sys.argv[1], sys.argv[2]
DATA = os.path.join(S, "appdata-hw")
shutil.rmtree(DATA, ignore_errors=True); os.makedirs(DATA)
LOG = open(os.path.join(S, "hwtest-raw.jsonl"), "w")
env = dict(os.environ, APPDATA=DATA, LOCALAPPDATA=DATA)
p = subprocess.Popen([os.path.join(S, "meshbridge-console.exe"), "-no-browser"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, text=True)
url = tok = None
for _ in range(50):
    m = re.search(r"(http://[^/]+)/#([0-9a-f]+)", p.stdout.readline() or "")
    if m: url, tok = m.groups(); break

def call(method, route, body=None):
    req = urllib.request.Request(url + "/api/" + route, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=170) as r: code, out = r.status, json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e: code, out = e.code, json.loads(e.read() or b"null")
    LOG.write(json.dumps({"t": time.time(), "req": [method, route, {k: ("<secret>" if k == "changes" and body and "settings.psk" in json.dumps(v) else v) for k, v in (body or {}).items()}], "code": code, "resp": ("<secret read withheld>" if "secrets=1" in route else out)}) + "\n"); LOG.flush()
    return code, out

def field(sec, path):
    return next(f["value"] for f in sec["fields"] if f["path"] == path)

def edit(section, changes, expected, allow_secrets=False):
    c, cur = call("GET", "meshtastic/section?section=" + section)
    assert c == 200, (section, cur)
    body = {"local": cur["local"], "section": section, "revision": cur["revision"], "expected": expected,
            "changes": changes, "confirm": True, "confirmReboot": False, "allowSecrets": allow_secrets}
    c, plan = call("POST", "meshtastic/section/plan", body)
    assert c == 200, ("plan", section, plan)
    if plan.get("requiresConfirmReboot") or plan.get("reboot"):
        raise SystemExit(f"ABORT: plan for {section} needs a reboot; not approved")
    c, res = call("POST", "meshtastic/section/set", body)
    return c, plan, res

results = []
def step(name, ok, detail=""):
    results.append((name, ok, detail)); print(("PASS " if ok else "FAIL ") + name + (" - " + detail if detail else ""), flush=True)

try:
    c, _ = call("POST", "connect", {"kind": "serial", "address": PORT, "protocol": "meshtastic"})
    for _ in range(45):
        c, st = call("GET", "state")
        if st.get("ready"): break
        time.sleep(1)
    step("reconnect after unplug/replug: config received", bool(st.get("ready")), f"{st.get('configRecords')} config records")

    # 1. display carousel write + revert
    c, disp = call("GET", "meshtastic/section?section=config.display")
    orig = field(disp, "auto_screen_carousel_secs")
    new = 30 if orig != 30 else 45
    c, plan, res = edit("config.display", {"auto_screen_carousel_secs": new}, {"auto_screen_carousel_secs": orig})
    step("carousel write planned without reboot", True, f"plan strategy={plan.get('strategy') or plan.get('kind')}")
    step("carousel write verified by readback", c == 200 and res.get("status") == "verified" and field(res["after"], "auto_screen_carousel_secs") == new,
         f"{orig}s -> {new}s, status={res.get('status') if isinstance(res, dict) else res}")
    c, plan, res = edit("config.display", {"auto_screen_carousel_secs": orig}, {"auto_screen_carousel_secs": new})
    step("carousel revert verified by readback", c == 200 and res.get("status") == "verified" and field(res["after"], "auto_screen_carousel_secs") == orig,
         f"{new}s -> {orig}s")

    # 2. private test channel in the first DISABLED secondary slot
    slot = None
    for i in range(1, 8):
        c, ch = call("GET", f"meshtastic/section?section=channel.{i}")
        if field(ch, "role") == "DISABLED":
            slot, before = i, ch
            c, sec = call("GET", f"meshtastic/section?section=channel.{i}&secrets=1")
            before_psk = field(sec, "settings.psk") or ""
            break
    assert slot, "no disabled channel slot"
    key = base64.b64encode(secrets.token_bytes(32)).decode()
    c, plan, res = edit(f"channel.{slot}", {"role": "SECONDARY", "settings.name": "mbtest", "settings.psk": key},
                        {"role": "DISABLED", "settings.name": field(before, "settings.name")}, allow_secrets=True)
    step("test channel added (AES-256, secondary) and verified", c == 200 and res.get("status") == "verified", f"slot {slot}, status={res.get('status') if isinstance(res, dict) else res}")

    c, out = call("POST", "chat", {"to": 0xFFFFFFFF, "channel": slot, "text": "MeshBridge hardware test"})
    step("message submitted on test channel", c == 200, json.dumps(out)[:200] if c != 200 else "")
    status = None
    for _ in range(30):
        time.sleep(1)
        c, h = call("GET", "state")
        msgs = [m for m in (h.get("messages") or []) if m.get("text") == "MeshBridge hardware test"]
        if msgs:
            status = msgs[-1].get("status") or msgs[-1].get("state")
            if status and "queued" not in str(status).lower(): break
    step("message status reported by the radio path", status is not None, f"status={status}")

    # restore the slot exactly as it was (role, name and original key)
    c, plan, res = edit(f"channel.{slot}", {"role": "DISABLED", "settings.name": field(before, "settings.name"), "settings.psk": before_psk},
                        {"role": "SECONDARY", "settings.name": "mbtest"}, allow_secrets=True)
    step("test channel removed (slot restored: DISABLED, original name and key) and verified", c == 200 and res.get("status") == "verified", f"status={res.get('status') if isinstance(res, dict) else res}")
finally:
    call("POST", "disconnect", {})
    time.sleep(1)
    p.terminate()
    try: p.wait(10)
    except Exception: p.kill()
    print("SUMMARY", sum(1 for r in results if r[1]), "/", len(results), "passed")
