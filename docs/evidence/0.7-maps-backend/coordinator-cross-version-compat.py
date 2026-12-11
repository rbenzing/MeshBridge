import json, os, signal, subprocess, sys, tempfile, time
from pathlib import Path
from urllib.request import Request, build_opener, ProxyHandler
from urllib.parse import urlsplit
http = build_opener(ProxyHandler({}))
def start(exe, tmp):
    p = subprocess.Popen([exe,'-no-browser','-profiles',str(tmp/'profiles.json')],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,creationflags=subprocess.CREATE_NEW_PROCESS_GROUP)
    p.stdout.readline(); line = p.stdout.readline()
    assert line.startswith('Local session: '), line
    u = urlsplit(line.split('Local session: ',1)[1].strip())
    def api(route, data=None):
        req=Request(f'{u.scheme}://{u.netloc}/api/{route}',data=None if data is None else json.dumps(data).encode(),headers={'Authorization':'Bearer '+u.fragment,'Content-Type':'application/json'})
        with http.open(req, timeout=10) as r: return json.load(r)
    return p, api
def stop(p):
    p.send_signal(signal.CTRL_BREAK_EVENT); p.wait(timeout=10); assert p.returncode == 0, p.returncode
old, new = sys.argv[1], sys.argv[2]
with tempfile.TemporaryDirectory() as d:
    tmp = Path(d)
    p, api = start(old, tmp)
    try:
        api('profiles/save',{'name':'compat','spec':{'kind':'simulator','protocol':'meshtastic'},'auto':False})
        api('connect',{'kind':'simulator','protocol':'meshtastic','auto':False})
        for _ in range(200):
            if api('history')['ready']: break
            time.sleep(.05)
        api('chat',{'to':4294967295,'channel':0,'text':'written by old binary'})
        for _ in range(200):
            if any(r['text']=='Echo: written by old binary' for r in api('history')['records']): break
            time.sleep(.05)
        else: raise AssertionError('old binary did not archive')
        old_records = sorted((r['text'], r['status']) for r in api('history')['records'])
    finally: stop(p)
    p, api = start(new, tmp)
    try:
        assert api('profiles')[0]['name'] == 'compat', 'profile lost'
        new_records = sorted((r['text'], r['status']) for r in api('history')['records'])
        missing = [r for r in old_records if r not in new_records]
        assert not missing, f'records not readable by new binary: {missing}'
        print(f'old-binary records ({len(old_records)}) all readable and identical in new binary; profile intact')
    finally: stop(p)
print('cross-version compatibility: PASS')
