"""Shared map/topology/telemetry views (0.7 maps-topology UI) in both front ends, against CONTRACT FIXTURES.

The observation and map-package routes are answered by fixtures that follow the coordinator's contract until the
GIS backend lands (then this test must run against the real routes). Everything else (radios, chat, state) is the
real Go host. Every request that leaves the page's own origin fails the test, and so does any CSP violation:
the map must render fully offline. The test map is a synthetic raster grid generated here (no third-party data).

Usage: python test/observe_ui_smoke.py <meshbridge-console.exe> <desktop/frontend/dist>   (AXE_CORE optional)
"""
import functools, http.server, json, os, signal, struct, subprocess, sys, tempfile, threading, time, zlib
from pathlib import Path
from urllib.parse import urlsplit, urlencode, parse_qs
from urllib.request import Request, build_opener, ProxyHandler
from playwright.sync_api import sync_playwright, expect

AXE = os.environ.get('AXE_CORE', '')

def png_tile(z, x, y):
    """256x256 synthetic grid tile (generated, CC0): a different shade per tile, a 1-px border."""
    shade = 40 + (x * 37 + y * 17 + z * 5) % 80
    rows = []
    for j in range(256):
        row = bytearray([0])
        for i in range(256):
            edge = i == 0 or j == 0
            row += bytes((200, 200, 200) if edge else (shade, shade + 20, shade + 40))
        rows.append(bytes(row))
    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data) & 0xffffffff)
    return b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', 256, 256, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(b''.join(rows), 9)) + chunk(b'IEND', b'')

NOW = int(time.time())
PACKAGE = {'id': 'synthetic', 'name': 'Synthetic test grid', 'attribution': 'Synthetic test grid (generated, CC0)', 'format': 'raster', 'minzoom': 0, 'maxzoom': 6}
def style(prefix):
    return {'version': 8, 'sources': {'grid': {'type': 'raster', 'tiles': [prefix + '/maps/tile/synthetic/{z}/{x}/{y}'], 'tileSize': 256, 'maxzoom': 6}},
            'layers': [{'id': 'grid', 'type': 'raster', 'source': 'grid'}]}

class Fixtures:
    """Contract fixtures per radio. Radio 'default' (A) and any other radio (B) have disjoint nodes."""
    def __init__(self):
        self.packages = []
        self.calls = []
        self.retention = 30
    def nodes(self, radio):
        if radio != 'default':
            return [{'node': '!b0000001', 'name': 'Bravo only', 'lastHeard': NOW - 60, 'position': {'lat': 10.0, 'lon': 10.0, 't': NOW - 60, 'source': 'advert'}}]
        return [
            {'node': '!a0000000', 'name': 'Self', 'short': 'ME', 'hops': 0, 'lastHeard': NOW, 'position': {'lat': 0.0005, 'lon': 179.99, 't': NOW, 'source': 'self-report'}},
            {'node': '!a0000001', 'name': 'East of line', 'short': 'EAST', 'hops': 1, 'snr': 6.5, 'rssi': -71, 'lastHeard': NOW - 120, 'position': {'lat': 0.001, 'lon': 179.995, 't': NOW - 120, 'source': 'observer'}},
            {'node': '!a0000002', 'name': 'West of line', 'short': 'WEST', 'hops': 2, 'lastHeard': NOW - 30 * 86400, 'position': {'lat': 0.001, 'lon': -179.995, 't': NOW - 30 * 86400, 'source': 'advert'}},
            {'node': '!a0000003', 'name': 'No fix', 'hops': 1, 'lastHeard': NOW - 300, 'position': None},
            {'node': '!a0000004', 'name': 'Bad coordinate', 'hops': 3, 'lastHeard': NOW - 400, 'position': {'lat': 95.0, 'lon': 10.0, 't': NOW - 400, 'source': 'advert'}},
        ]
    def answer(self, route, radio, body):
        path, _, query = route.partition('?')
        q = {k: v[0] for k, v in parse_qs(query).items()}
        self.calls.append((path, radio, body))
        if path == 'maps/packages': return self.packages
        if path.startswith('maps/style/'): return style(self.style_prefix)
        if path == 'maps/delete':
            self.packages = []; return {'ok': True}
        if path == 'observe/nodes': return self.nodes(radio)
        if path == 'observe/links':
            return [] if radio != 'default' else [
                {'from': '!a0000000', 'to': '!a0000001', 'kind': 'neighbor', 'confirmed': True, 'snr': 6.5},
                {'from': '!a0000001', 'to': '!a0000002', 'kind': 'route-path', 'confirmed': False, 'hops': 2}]
        if path == 'observe/positions':
            n = 20000  # large history; crosses the antimeridian and contains invalid fixes
            pts = []
            for i in range(n):
                lon = 179.9 + (i % 400) * 0.0005
                if lon > 180: lon -= 360
                pts.append({'t': NOW - (n - i) * 30, 'lat': 0.001 * (i % 50), 'lon': lon, 'source': 'self-report'})
            pts[100] = {'t': pts[100]['t'], 'lat': 0, 'lon': 0, 'source': 'self-report'}
            pts[200] = {'t': pts[200]['t'], 'lat': 123.0, 'lon': 5, 'source': 'self-report'}
            return {'node': q.get('node'), 'points': pts}
        if path == 'observe/telemetry/metrics': return [{'metric': 'battery', 'unit': '%'}, {'metric': 'voltage', 'unit': 'V'}]
        if path == 'observe/telemetry':
            frm, to = int(q['from']), int(q['to'])
            pts = [{'t': frm + i * 600, 'v': 80 - i * 0.1} for i in range(40)] + [{'t': frm + 40 * 600, 'v': None}] + [{'t': frm + 40 * 600 + 20000 + i * 600, 'v': 70 - i * 0.1} for i in range(20)]
            return {'metric': q['metric'], 'unit': '%' if q['metric'] == 'battery' else 'V', 'points': pts}
        if path == 'observe/traceroute':
            return {'node': body['node'], 'route': ['!a0000000', '!a0000001', body['node']], 'snr': [None, 6.5, 3.25], 'back': [body['node'], '!a0000000'], 'snrBack': [4.0, None], 'hops': 2}
        if path == 'observe/export':
            loc = body['includeLocation']
            rows = 'node,name' + (',lat,lon' if loc else '') + '\n' + '\n'.join(f"{n['node']},{n.get('name','')}" + (f",{n['position']['lat']},{n['position']['lon']}" if loc and n.get('position') else (',,' if loc else '')) for n in self.nodes(radio))
            return {'filename': f'meshbridge-observations.{body["format"]}', 'mime': 'text/csv', 'content': rows}
        if path == 'observe/retention':
            if body is not None: self.retention = body['days']
            return {'days': self.retention, 'minDays': 1, 'maxDays': 365}
        if path == 'observe/delete': return {'ok': True}
        raise KeyError(path)

def install_network_guard(context, origins, external):
    """Fails on any request that leaves the allowed origins (the map must never go online)."""
    def guard(route):
        u = urlsplit(route.request.url)
        if u.scheme in ('data', 'blob') or f'{u.scheme}://{u.netloc}' in origins:
            return route.fallback()
        external.append(route.request.url)
        return route.abort()
    context.route('**/*', guard)

def run_axe(page, view):
    if not AXE:
        print(f'axe: skipped for {view} (AXE_CORE not set)'); return
    if not page.evaluate('() => !!window.axe'): page.evaluate(Path(AXE).read_text(encoding='utf-8'))
    found = page.evaluate('''() => axe.run(document).then(r => r.violations.filter(v => ['serious','critical'].includes(v.impact)).map(v => v.id + ': ' + v.nodes.map(n => n.target.join(' ')).join(', ')))''')
    assert not found, (view, found)
    print(f'axe: no serious/critical violations in {view}')

def check_views(page, fx, prompts, downloads_dir, label, export_seen):
    """Common assertions for one mounted set of views (radio 'default')."""
    root = page.locator('.obs-root')
    expect(root.get_by_role('tab', name='Map & nodes')).to_have_attribute('aria-selected', 'true')
    # Nodes: invalid or missing positions are listed separately, never placed.
    expect(root.locator('.obs-marker')).to_have_count(3, timeout=30000)  # self, east, west
    unplaced = root.get_by_role('region', name='Nodes without a reported position')
    expect(unplaced).to_contain_text('No fix'); expect(unplaced).to_contain_text('Bad coordinate')
    expect(unplaced).to_contain_text('reported position invalid; not drawn')
    expect(root).to_contain_text('SNR 6.5 dB (measured)'); expect(root).to_contain_text('source: observer')
    # Great-circle distance across the antimeridian (~1.1 km, not ~40 000 km).
    root.get_by_label('Select East of line').check(); root.get_by_label('Select West of line').check()
    expect(root).to_contain_text(f'East of line ↔ West of line: 1.11 km')
    # Large trail history with invalid fixes, rendered and timed.
    root.get_by_role('button', name='Trail for Self').click()
    status = root.locator('[data-render-ms]')
    expect(status).to_contain_text('20000 positions', timeout=60000)
    expect(status).to_contain_text('2 invalid not drawn')
    print(f'{label}: 20000-point trail rendered in {status.get_attribute("data-render-ms")} ms')
    run_axe(page, f'{label} map & nodes')
    # Topology: confirmed (solid, SNR) vs route path (dashed, not adjacency); traceroute with confirmation.
    root.get_by_role('tab', name='Topology').click()
    expect(root.locator('line.obs-link-confirmed')).to_have_count(1); expect(root.locator('line.obs-link-path')).to_have_count(1)
    expect(root.locator('.obs-topology')).to_contain_text('path, not adjacency'); expect(root.locator('.obs-topology')).to_contain_text('6.5 dB')
    expect(root).to_contain_text('Not complete mesh visibility')
    root.get_by_label('Destination').select_option('!a0000002'); root.get_by_role('button', name='Send traceroute').click()
    expect(root.get_by_role('region', name='Traceroute result')).to_contain_text('Towards: Self → East of line (6.5 dB) → West of line (3.25 dB)')
    assert any('traceroute' in p for p in prompts), prompts
    run_axe(page, f'{label} topology')
    # Telemetry with a gap: two runs, the gap visible in the table.
    root.get_by_role('tab', name='Telemetry').click()
    root.get_by_label('Node', exact=True).select_option('!a0000001')
    expect(root.locator('.obs-chart polyline.obs-series')).to_have_count(2)
    expect(root).to_contain_text('in 2 continuous run(s); gaps are shown as breaks')
    root.get_by_text('Show 61 samples as a table').click(); expect(root.get_by_role('table', name='battery (%)')).to_contain_text('— (no sample)')
    run_axe(page, f'{label} telemetry')
    # Export: location opt-in defaults off.
    root.get_by_role('tab', name='Export').click()
    loc = root.get_by_label('Include location (off by default)')
    expect(loc).not_to_be_checked()
    root.get_by_role('button', name='Export', exact=True).click()
    expect(root).to_contain_text('meshbridge-observations.geojson')
    assert [c for c in fx.calls if c[0] == 'observe/export'][-1][2]['includeLocation'] is False
    loc.check(); root.get_by_role('button', name='Export', exact=True).click()
    expect(root).to_contain_text('meshbridge-observations.geojson')
    assert [c for c in fx.calls if c[0] == 'observe/export'][-1][2]['includeLocation'] is True
    assert any('Include node locations' in p for p in prompts), prompts
    export_seen()
    # Retention and delete-history with confirmation.
    root.get_by_role('tab', name='Privacy & maps').click()
    root.get_by_label('Keep observations for (days)').fill('60'); root.get_by_role('button', name='Save retention').click()
    expect(root).to_contain_text('Retention set to 60 days'); assert fx.retention == 60
    root.get_by_role('button', name='Delete observation history').click(); expect(root).to_contain_text('Observation history deleted')
    run_axe(page, f'{label} privacy & maps')

def main():
    exe = str(Path(sys.argv[1]).resolve()); assets = Path(sys.argv[2]).resolve()
    opener = build_opener(ProxyHandler({}))
    with tempfile.TemporaryDirectory() as tmp:
        kw = {'creationflags': subprocess.CREATE_NEW_PROCESS_GROUP} if os.name == 'nt' else {}
        p = subprocess.Popen([exe, '-no-browser', '-profiles', str(Path(tmp) / 'profiles.json')], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, **kw)
        class Static(http.server.SimpleHTTPRequestHandler):
            # Module scripts and the module worker need a JavaScript MIME type (Windows registries vary).
            extensions_map = {**http.server.SimpleHTTPRequestHandler.extensions_map, '.js': 'text/javascript', '.css': 'text/css'}
        web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), functools.partial(Static, directory=str(assets)))
        threading.Thread(target=web.serve_forever, daemon=True).start()
        try:
            p.stdout.readline(); line = p.stdout.readline(); assert line.startswith('Local session: '), line
            u = urlsplit(line.split('Local session: ', 1)[1].strip())
            def real(route, radio, body):
                r = Request(f'http://{u.netloc}/api/{route}' + ('&' if '?' in route else '?') + urlencode({'radio': radio}), data=body.encode() if body else None,
                            headers={'Authorization': 'Bearer ' + u.fragment, 'Content-Type': 'application/json'})
                with opener.open(r, timeout=20) as resp: return resp.read().decode()
            with sync_playwright() as pw:
                browser = pw.chromium.launch()
                # ---- Browser host ----
                external, csp, errors, prompts = [], [], [], []
                fx = Fixtures(); fx.style_prefix = '/api'
                ctx = browser.new_context(bypass_csp=False, accept_downloads=True)
                install_network_guard(ctx, {f'http://{u.netloc}'}, external)
                def api_fixture(route):
                    req = route.request; su = urlsplit(req.url); path = su.path[len('/api/'):]
                    q = parse_qs(su.query); radio = q.get('radio', ['default'])[0]
                    if path.startswith('maps/tile/'):
                        assert req.headers.get('authorization') == 'Bearer ' + u.fragment, 'tile request without credentials'
                        z, x, y = (int(v) for v in path.split('/')[-3:]); return route.fulfill(status=200, body=png_tile(z, x, y), content_type='image/png')
                    if path == 'maps/import':
                        data = req.post_data_buffer or b''
                        if not data.startswith(b'PMTiles'): return route.fulfill(status=400, json={'error': 'not a PMTiles archive (bad magic); nothing was imported'})
                        fx.packages = [PACKAGE]; return route.fulfill(json={'name': PACKAGE['name']})
                    body = json.loads(req.post_data) if req.method == 'POST' and req.post_data else None
                    try: return route.fulfill(json=fx.answer(path + ('?' + su.query if su.query else ''), radio, body))
                    except KeyError: return route.fallback()
                ctx.route(f'http://{u.netloc}/api/observe/**', api_fixture); ctx.route(f'http://{u.netloc}/api/maps/**', api_fixture)
                page = ctx.new_page(); page.set_default_timeout(20000)
                page.on('pageerror', lambda e: errors.append(str(e)))
                page.on('console', lambda m: csp.append(m.text) if 'Content Security Policy' in m.text else None)
                page.on('dialog', lambda d: (prompts.append(d.message), d.accept()))
                page.goto(f'http://{u.netloc}/#{u.fragment}')
                page.get_by_role('button', name='Show map, topology and telemetry').click()
                root = page.locator('.obs-root')
                # Empty state, then a broken import refused, then a valid package: the map renders offline.
                expect(root).to_contain_text('No offline map package installed.')
                expect(root).to_contain_text('never loads an online map')
                root.get_by_role('tab', name='Privacy & maps').click()
                bad = Path(tmp) / 'broken.pmtiles'; bad.write_bytes(b'<script>alert(1)</script>' + os.urandom(64))
                with page.expect_file_chooser() as fc: root.get_by_role('button', name='Import map package').click()
                fc.value.set_files(str(bad)); expect(root).to_contain_text('not a PMTiles archive (bad magic)')
                good = Path(tmp) / 'grid.pmtiles'; good.write_bytes(b'PMTiles\x03' + b'\x00' * 120)
                with page.expect_file_chooser() as fc: root.get_by_role('button', name='Import map package').click()
                fc.value.set_files(str(good)); expect(root).to_contain_text('Imported Synthetic test grid')
                root.get_by_role('tab', name='Map & nodes').click()
                expect(root.locator('.obs-attribution')).to_have_text('Map data: Synthetic test grid (generated, CC0)')
                expect(root.locator('.obs-map-canvas canvas')).to_have_count(1, timeout=30000)
                downloads = []
                page.on('download', lambda d: downloads.append(d.suggested_filename))
                check_views(page, fx, prompts, tmp, 'browser host', lambda: None)
                assert 'meshbridge-observations.geojson' in downloads, downloads
                # Multi-radio: radio B shows only its own nodes; every observe request named the mounted radio.
                page.locator('#radioName').fill('bravo'); page.locator('#addRadio').click()
                root.get_by_role('tab', name='Map & nodes').click()
                expect(root).to_contain_text('Bravo only', timeout=15000); expect(root).not_to_contain_text('East of line')
                assert [c for c in fx.calls if c[0] == 'observe/nodes'][-1][1] == 'bravo', fx.calls[-3:]
                # Package delete with confirmation returns to the empty state.
                root.get_by_role('tab', name='Privacy & maps').click()
                root.get_by_role('button', name='Delete Synthetic test grid').click()
                expect(root).to_contain_text('No offline map package installed.')
                assert any('Delete the offline map package' in m for m in prompts), prompts
                assert not external, f'external requests: {external}'
                assert not csp, f'CSP violations: {csp}'
                assert not errors, errors
                ctx.close()
                # ---- React desktop UI (test binding shim; native dialogs replaced by recorders) ----
                external, csp, errors, prompts = [], [], [], []
                fx = Fixtures(); fx.style_prefix = ''; fx.packages = [PACKAGE]
                ctx = browser.new_context()
                install_network_guard(ctx, {f'http://127.0.0.1:{web.server_port}'}, external)
                ctx.route(f'http://127.0.0.1:{web.server_port}/maps/tile/**', lambda r: r.fulfill(status=200, content_type='image/png', body=png_tile(*(int(v) for v in urlsplit(r.request.url).path.split('/')[-3:]))))
                page = ctx.new_page(); page.set_default_timeout(20000)
                page.on('pageerror', lambda e: errors.append(str(e)))
                page.on('console', lambda m: csp.append(m.text) if 'Content Security Policy' in m.text else None)
                def bridge(route, radio, body):
                    if route.startswith('observe/') or route.startswith('maps/'):
                        return json.dumps(fx.answer(route, radio, json.loads(body) if body else None))
                    return real(route, radio, body)
                exported = []
                page.expose_function('testBridge', bridge)
                page.expose_function('testConfirm', lambda m: (prompts.append(m), True)[1])
                page.expose_function('testExport', lambda kind, contents: (exported.append((kind, contents)), True)[1])
                page.add_init_script("window.go={main:{Desktop:{Request:(...a)=>window.testBridge(...a),Export:(k,c)=>window.testExport(k,c),OpenBackup:()=>Promise.reject(Error('not tested')),Confirm:m=>window.testConfirm(m),SetUnreadTitle:()=>Promise.resolve()}}};")
                page.goto(f'http://127.0.0.1:{web.server_port}/')
                page.get_by_role('button', name='Map & topology').click()
                expect(page.locator('.obs-attribution')).to_have_text('Map data: Synthetic test grid (generated, CC0)')
                expect(page.locator('.obs-map-canvas canvas')).to_have_count(1, timeout=30000)
                check_views(page, fx, prompts, tmp, 'React desktop', lambda: None)
                assert exported and exported[0][0] == 'observe-geojson', exported
                assert not external, f'external requests: {external}'
                assert not csp, f'CSP violations: {csp}'
                assert not errors, errors
                browser.close()
            print('Observation views (map, nodes, topology, telemetry, export, privacy) in both front ends against contract fixtures: PASS (offline; no external requests)')
        finally:
            web.shutdown(); web.server_close()
            if p.poll() is None:
                try: p.send_signal(signal.CTRL_BREAK_EVENT if os.name == 'nt' else signal.SIGINT); p.wait(timeout=10)
                finally:
                    if p.poll() is None: p.kill(); p.wait()

if __name__ == '__main__':
    main()
