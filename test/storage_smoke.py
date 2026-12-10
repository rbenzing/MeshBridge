"""Run the compiled app, exercise actual SQLite-backed HTTP persistence, restart.
Usage: python test/storage_smoke.py /path/to/meshbridge (Linux or Windows).
"""
import json, os, signal, sqlite3, subprocess, sys, tempfile, time
from pathlib import Path
from contextlib import closing
from urllib.request import Request, build_opener, ProxyHandler
from urllib.parse import urlsplit

exe = str(Path(sys.argv[1]).resolve())
http = build_opener(ProxyHandler({}))

def start(tmp):
    kw = {'creationflags': subprocess.CREATE_NEW_PROCESS_GROUP} if os.name == 'nt' else {}
    p = subprocess.Popen([exe,'-no-browser','-profiles',str(tmp/'profiles.json')],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,**kw)
    version = p.stdout.readline()
    line = p.stdout.readline()
    if not line.startswith('Local session: '):
        p.kill();p.wait();raise RuntimeError(version+line)
    u = urlsplit(line.split('Local session: ',1)[1].strip())
    def api(route, data=None):
        headers={'Authorization':'Bearer '+u.fragment,'Content-Type':'application/json'}
        req=Request(f'{u.scheme}://{u.netloc}/api/{route}',data=None if data is None else json.dumps(data).encode(),headers=headers)
        with http.open(req, timeout=10) as r: return json.load(r)
    return p,api

def stop(p):
    try:
        p.send_signal(signal.CTRL_BREAK_EVENT if os.name=='nt' else signal.SIGINT)
        p.wait(timeout=10)
        assert p.returncode == 0, p.returncode
    finally:
        if p.poll() is None: p.kill();p.wait()

with tempfile.TemporaryDirectory() as d:
    tmp=Path(d)
    p,api=start(tmp)
    try:
        api('profiles/save',{'name':'demo','spec':{'kind':'simulator','protocol':'meshtastic'},'auto':False})
        api('connect',{'kind':'simulator','protocol':'meshtastic','auto':False})
        for _ in range(100):
            if api('history')['ready']: break
            time.sleep(.05)
        else: raise AssertionError('simulator never synchronized')
        api('chat',{'to':4294967295,'channel':0,'text':'SQLite smoke'})
        for _ in range(100):
            if any(r['text']=='Echo: SQLite smoke' for r in api('history')['records']):break
            time.sleep(.05)
        else:raise AssertionError('echo not archived')
    finally: stop(p)
    for name in ('profiles','messages'):
        with closing(sqlite3.connect(tmp/(name+'.json.sqlite3'))) as db:
            assert db.execute('PRAGMA integrity_check').fetchone()==('ok',)
            assert db.execute('PRAGMA foreign_key_check').fetchall()==[]
            assert db.execute('SELECT kind,version FROM meshbridge_meta').fetchone()==(('chat-aead-v3' if name=='messages' else 'profiles-aead-v1'),1)
            assert db.execute("SELECT count(*) FROM sqlite_master WHERE name='meshbridge_snapshot'").fetchone()==(0,)
            if name=='profiles':
                assert db.execute('SELECT count(*) FROM encrypted_profiles').fetchone()==(1,)
                assert (tmp/'profiles.json.sqlite3.key').is_file()
                assert db.execute("SELECT count(*) FROM sqlite_master WHERE name='device_profiles'").fetchone()==(0,)
            else:
                assert {r[1] for r in db.execute("PRAGMA table_info(messages)")}=={"id","ordinal","radio","target_id","conversation","payload"}
                assert db.execute("SELECT count(*) FROM messages").fetchone()[0]>=2
                assert (tmp/"messages.json.sqlite3.key").is_file()
                assert b"Echo: SQLite smoke" not in (tmp/"messages.json.sqlite3").read_bytes()
                assert db.execute('SELECT count(*) FROM radio_targets').fetchone()[0]>=1
    p,api=start(tmp)
    try:
        assert api('profiles')[0]['name']=='demo'
        assert any(r['text']=='Echo: SQLite smoke' for r in api('history')['records'])
    finally: stop(p)
print('SQLite process/API/restart smoke: PASS')
