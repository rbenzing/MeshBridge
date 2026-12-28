"""The built desktop UI (desktop/frontend/dist) in Chromium, in front of a real host.

A shim stands in for the Wails binding: Request goes to the HTTP API of the host, and the same-origin /maps/ route of
the asset server to its map handler. Native dialogs are replaced by recorders. The native WebView2 smoke
(desktop/native_smoke.js) covers the real binding, dialogs and asset handler.
"""
import functools
import gzip
import http.server
import json
import re
import subprocess
import threading
import time
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlencode, urlsplit
from urllib.request import ProxyHandler, Request, build_opener

from .harness import REPO, redact

OPENER = build_opener(ProxyHandler({}))
SET_UP = '{"version":1,"onboarding":{"state":"dismissed","reason":"","at":"2026-12-11T10:00:00Z"}}'
SHIM = """window.go={main:{Desktop:{
 Request:async(r,ra,b)=>{const x=JSON.parse(await window.testBridge(r,ra,b));if('error' in x)throw x.error;return x.body},
 Export:(k,c)=>window.testExport(k,c),OpenBackup:()=>Promise.reject('not tested'),SetUnreadTitle:()=>Promise.resolve(),
 ImportMapPackage:async()=>{const x=JSON.parse(await window.testImport());if('error' in x)throw x.error;return x.name},
 GetPreferences:()=>Promise.resolve(window.testPrefs),SetPreferences:p=>{window.testPrefs=p;return Promise.resolve()},
 SetCloseGuard:m=>{window.testCloseGuard=m;return Promise.resolve()}}}};window.testPrefs=%s;"""


def call(host, method, route, radio='default', body=None, raw=None, content_type='application/json', headers=None):
    """One real API call. Returns (status, bytes); with a headers dict, the response headers are copied into it."""
    u = urlsplit(host.url)
    url = f'http://{u.netloc}/api/{route}' + ('&' if '?' in route else '?') + urlencode({'radio': radio})
    data = raw if raw is not None else (body.encode() if body else None)
    req = Request(url, data=data, method=method, headers={'Authorization': 'Bearer ' + u.fragment, 'Content-Type': content_type})
    try:
        with OPENER.open(req, timeout=90) as r:
            if headers is not None: headers.update(r.headers.items())
            return r.status, r.read()
    except HTTPError as e:
        return e.code, e.read()


def api(host, route, radio='default'):
    status, data = call(host, 'GET', route, radio)
    assert status == 200, (route, status, data)
    return json.loads(data or b'null')


def wait_for(name, fn, timeout=30, page=None):
    """Polls `fn`. Pass `page` when the page must call back into this script meanwhile: Playwright only delivers
    such calls while it is waiting itself."""
    end = time.time() + timeout
    while time.time() < end:
        v = fn()
        if v:
            return v
        if page: page.wait_for_timeout(250)
        else: time.sleep(0.25)
    raise AssertionError('timed out waiting for ' + name)


def install_network_guard(context, origins, external):
    """Records and stops every request that leaves the allowed origins (the map must never go online)."""
    def guard(route):
        u = urlsplit(route.request.url)
        if u.scheme in ('data', 'blob') or f'{u.scheme}://{u.netloc}' in origins:
            return route.fallback()
        external.append(route.request.url)
        return route.abort()
    context.route('**/*', guard)


def watch_page(page, errors, csp):
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.on('console', lambda m: csp.append(m.text) if 'Content Security Policy' in m.text else None)


def build_remotesim(folder):
    """The MeshCore simulator with remote nodes (desktop/cmd/remotesim, test-only build tag)."""
    exe = Path(folder) / 'remotesim.exe'
    subprocess.run(['go', 'build', '-tags', 'meshbridge_native_smoke', '-o', str(exe), './cmd/remotesim'], cwd=REPO / 'desktop', check=True)
    return exe


def start_remotesim(exe, host):
    """Adds the radio "remote" to the running host; it stays until stop_remotesim."""
    p = subprocess.Popen([str(exe), '-url', host.url, '-radio', 'remote'], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    line = p.stdout.readline().strip()
    if line != 'ready':
        p.kill(); raise RuntimeError('remotesim: ' + redact(line + p.stdout.read()))
    threading.Thread(target=lambda: [None for _ in p.stdout], daemon=True).start()
    wait_for('remote route paths', lambda: any(l['kind'] == 'route-path' for l in api(host, 'observe/links', 'remote')), 30)
    return p


def stop_remotesim(p):
    if p and p.poll() is None:
        p.stdin.close()
        try: p.wait(timeout=15)
        finally:
            if p.poll() is None: p.kill(); p.wait()


class _Assets(http.server.SimpleHTTPRequestHandler):
    # Module scripts and the module worker need a JavaScript MIME type (Windows registries vary).
    extensions_map = {**http.server.SimpleHTTPRequestHandler.extensions_map, '.js': 'text/javascript', '.css': 'text/css'}

    def log_message(self, *a): pass


class DesktopApp:
    """Serves the UI and records what it does: `requests` (map and observation routes with their radio), `tiles`,
    `exported` files, and what must stay empty, checked by `assert_clean`."""

    def __init__(self, host, assets):
        self.host = host
        self.requests, self.tiles, self.exported = [], [], []
        self.external, self.csp, self.errors = [], [], []
        self.map_file = b''  # what the open dialog for maps returns
        self._web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), functools.partial(_Assets, directory=str(assets)))
        threading.Thread(target=self._web.serve_forever, daemon=True).start()
        self.origin = f'http://127.0.0.1:{self._web.server_port}'

    def close(self):
        self._web.shutdown()
        self._web.server_close()

    def open(self, browser, preferences=SET_UP, **context):
        ctx = browser.new_context(**context)
        install_network_guard(ctx, {self.origin}, self.external)
        ctx.route(self.origin + '/maps/**', self._map)
        page = ctx.new_page()
        page.set_default_timeout(20000)
        watch_page(page, self.errors, self.csp)
        page.expose_function('testBridge', self._request)
        page.expose_function('testExport', lambda kind, contents: (self.exported.append((kind, contents)), True)[1])
        page.expose_function('testImport', self._import)
        page.add_init_script(SHIM % json.dumps(preferences))
        page.goto(self.origin + '/')
        return page

    def assert_clean(self):
        assert not self.external, f'external requests: {self.external}'
        assert not self.csp, f'CSP violations: {self.csp}'
        assert not self.errors, self.errors

    def _request(self, route, radio, body):
        path = route.partition('?')[0]
        if path.startswith(('observe/', 'maps/')):
            self.requests.append((path, radio))
        if route.startswith('observe/retention/set'):  # as in internal/application/bridge.go
            route = 'observe/retention' + route[len('observe/retention/set'):]
        status, data = call(self.host, 'POST' if body else 'GET', route, radio, body)
        if status != 200:
            return json.dumps({'error': json.loads(data).get('error', str(status))})
        return json.dumps({'body': data.decode()})

    def _import(self):
        status, data = call(self.host, 'POST', 'maps/import', raw=self.map_file, content_type='application/octet-stream')
        d = json.loads(data)
        return json.dumps({'error': d['error']} if status != 200 else {'name': d['name']})

    def _map(self, route):
        """The desktop asset server's same-origin /maps/ route, served by the real map handler (/api/maps/)."""
        path = urlsplit(route.request.url).path
        got = {}
        status, data = call(self.host, 'GET', 'maps/' + path[len('/maps/'):], headers=got)
        keep = {k: v for k, v in got.items() if k.lower() in ('content-type', 'content-encoding')}
        if path.startswith('/maps/tile/'):
            self.tiles.append((route.request.url, True))
            # Decompressed, as the desktop's own route sends them (WebView2 ignores Content-Encoding there).
            if keep.pop(next((k for k in keep if k.lower() == 'content-encoding'), ''), '') == 'gzip': data = gzip.decompress(data)
            return route.fulfill(status=status, body=data, headers=keep)
        # The handler names the request host in tile URLs (http://<host>/api/maps/... or //<host>/api/maps/...):
        # as on the desktop, they point back at the page's own /maps/ route.
        netloc = urlsplit(self.host.url).netloc
        text = re.sub(r'(?:https?:)?//' + re.escape(netloc) + '/api/maps/', self.origin + '/maps/', data.decode())
        return route.fulfill(status=status, body=text, headers=keep)
