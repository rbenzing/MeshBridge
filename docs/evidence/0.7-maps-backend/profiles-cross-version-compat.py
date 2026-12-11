"""Profile database cross-version check for the profiles-aead-v1 vault refactor.

usage: python profiles-cross-version-compat.py OLD.exe NEW.exe

1. OLD writes four profiles (every transport kind and field shape); NEW must
   list them identically.
2. NEW writes a fifth profile; OLD must list all five identically (the format
   is unchanged in both directions, not merely readable by the new code).
Hosts run on a fresh temporary directory and are stopped with CTRL_BREAK.
"""
import json, signal, subprocess, sys, tempfile
from pathlib import Path
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener

http = build_opener(ProxyHandler({}))


def start(exe, tmp):
    p = subprocess.Popen([exe, '-no-browser', '-profiles', str(tmp / 'profiles.json')], stdout=subprocess.PIPE,
                         stderr=subprocess.STDOUT, text=True, creationflags=subprocess.CREATE_NEW_PROCESS_GROUP)
    p.stdout.readline()
    line = p.stdout.readline()
    assert line.startswith('Local session: '), line
    u = urlsplit(line.split('Local session: ', 1)[1].strip())

    def api(route, data=None):
        req = Request(f'{u.scheme}://{u.netloc}/api/{route}', data=None if data is None else json.dumps(data).encode(),
                      headers={'Authorization': 'Bearer ' + u.fragment, 'Content-Type': 'application/json'})
        with http.open(req, timeout=10) as r:
            return json.load(r)
    return p, api


def stop(p):
    p.send_signal(signal.CTRL_BREAK_EVENT)
    p.wait(timeout=10)
    assert p.returncode == 0, p.returncode


def canon(profiles):
    return json.dumps(sorted(profiles, key=lambda v: v['name']), sort_keys=True)


old, new = sys.argv[1], sys.argv[2]
written = [
    {'name': 'sim-mt', 'spec': {'kind': 'simulator', 'protocol': 'meshtastic'}, 'auto': False},
    {'name': 'usb_radio', 'spec': {'kind': 'serial', 'address': 'COM7', 'baud': 115200, 'protocol': 'meshcore'}, 'auto': True},
    {'name': 'tcp-node', 'spec': {'kind': 'tcp', 'address': '192.0.2.10:4403', 'protocol': 'meshtastic'}, 'auto': True},
    {'name': 'ble-native-1', 'spec': {'kind': 'ble-native', 'address': 'AA:BB:CC:DD:EE:FF', 'protocol': 'meshtastic'}, 'auto': False},
]
with tempfile.TemporaryDirectory() as d:
    tmp = Path(d)
    p, api = start(old, tmp)
    try:
        for v in written:
            api('profiles/save', v)
        by_old = canon(api('profiles'))
    finally:
        stop(p)
    p, api = start(new, tmp)
    try:
        by_new = canon(api('profiles'))
        assert by_new == by_old, f'new binary lists different profiles:\n{by_new}\n{by_old}'
        api('profiles/save', {'name': 'written-by-new', 'spec': {'kind': 'simulator', 'protocol': 'meshcore'}, 'auto': False})
        after_new = canon(api('profiles'))
    finally:
        stop(p)
    p, api = start(old, tmp)
    try:
        back_in_old = canon(api('profiles'))
        assert back_in_old == after_new, f'old binary reads the new write differently:\n{back_in_old}\n{after_new}'
    finally:
        stop(p)
    print(f'{len(written)} profiles written by OLD listed identically by NEW; NEW write listed identically by OLD '
          f'({len(json.loads(after_new))} profiles)')
print('profile cross-version compatibility: PASS')
