"""Shared map/topology/telemetry views (0.7 maps-topology UI) in both front ends, against the REAL backend.

Everything is real: the compiled browser host (cmd/meshbridge) with its encrypted observation store and map
package store, fed by the Meshtastic and MeshCore simulators (docs/MAPS-TOPOLOGY.md, "Simulator traffic") and by
the remote-node MeshCore simulator (desktop/cmd/remotesim, test-only) for stored contact paths. No observation or
map route is answered by a fixture. The map package is the BSD-3 PMTiles test fixture
internal/maps/testdata/test_fixture_1.pmtiles (see its PROVENANCE); no OSM-derived tiles are used.

Part 1 drives the browser host UI. Part 2 drives the React desktop UI, served from desktop/frontend/dist, with a
test binding shim in place of Wails: Request goes to the real host's HTTP API, and the asset server's same-origin
/maps/ route is proxied to the real map handler (/api/maps/); the native dialogs are replaced by recorders. The
native WebView2 smoke (desktop/native_smoke.js) covers the real Wails binding, dialogs and asset handler.

Any request that leaves the page's own origin fails the test, as do CSP violations and page errors: the map must
render fully offline.

Usage: python test/observe_ui_smoke.py <meshbridge-console.exe> <desktop/frontend/dist> [--evidence <dir>]
       (axe-core 4.14.1 from test/vendor runs on every view, AXE_CORE overrides the file; serious/critical
       violations fail the test)
"""
import argparse, functools, http.server, json, math, os, re, subprocess, sys, tempfile, threading, time
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlsplit, parse_qs, urlencode
from urllib.request import Request, build_opener, ProxyHandler

sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e.harness import REPO, Host, add_radio, axe_source, connect, disconnect, redact, select_radio  # noqa: E402
from playwright.sync_api import sync_playwright, expect  # noqa: E402

AXE = axe_source()
FIXTURE = REPO / 'internal' / 'maps' / 'testdata' / 'test_fixture_1.pmtiles'
BROKEN = b'<script>alert(1)</script>' + bytes(range(200))
DEMO, CHATTY, DISTANT, LOCAL = '!87654321', '!13572468', '!0d15ea5e', '!12345678'
MC_PEER = '22' * 32  # MeshCore simulator "Demo peer" contact key (a chat contact, not traceable)
OPENER = build_opener(ProxyHandler({}))
LOG = []
TIMINGS = []


def log(line):
    LOG.append(line)
    print(line, flush=True)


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


def wait_for(name, fn, timeout=30):
    end = time.time() + timeout
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.25)
    raise AssertionError('timed out waiting for ' + name)


def battery_samples(host, radio='default'):
    m = [x for x in api(host, f'observe/telemetry/metrics?node={DEMO}', radio) if x['metric'] == 'device.battery_level']
    return m[0]['count'] if m else 0


def make_gaps(host, connect_ui, disconnect_ui):
    """Real telemetry gaps: Demo peer sends one battery sample per connection (device time = connect - 20 s).
    Connections 2 s, 2 s and then 21 s apart give runs split at the long step (seriesRuns: > 3x the median step)."""
    for pause in (2, 2, 21):
        disconnect_ui()
        time.sleep(pause)
        before = battery_samples(host)
        connect_ui()
        wait_for('battery sample', lambda: battery_samples(host) > before)
    log(f'telemetry: {battery_samples(host)} battery samples from 4 connections with an intentional gap')


def haversine_text(a, b):
    R, rad = 6371008.8, math.pi / 180
    dlat = (b['lat'] - a['lat']) * rad
    dlon = (b['lon'] - a['lon']) * rad
    dlon = math.atan2(math.sin(dlon), math.cos(dlon))
    h = math.sin(dlat / 2) ** 2 + math.cos(a['lat'] * rad) * math.cos(b['lat'] * rad) * math.sin(dlon / 2) ** 2
    m = 2 * R * math.asin(min(1, math.sqrt(h)))
    return f'{round(m)} m' if m < 1000 else f'{m / 1000:.{2 if m < 10000 else 1}f} km'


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
    if not page.evaluate('() => !!window.axe'):
        page.evaluate(AXE)
    found = page.evaluate('''() => axe.run(document.querySelector('.obs-root')).then(r => r.violations.filter(v => ['serious','critical'].includes(v.impact)).map(v => v.id + ': ' + v.nodes.map(n => n.target.join(' ')).join(', ')))''')
    assert not found, (view, found)
    log(f'axe: no serious/critical violations in {view}')


def timing(label, view, status):
    expect(status).to_have_attribute('data-render-ms', re.compile(r'^\d'))
    ms = float(status.get_attribute('data-render-ms'))
    TIMINGS.append((label, view, ms, status.text_content()))
    log(f'{label}: {view} rendered in {ms:.1f} ms ({status.text_content()})')


class UI:
    """What differs between the two front ends."""
    label = ''
    def switch(self, radio): raise NotImplementedError
    def import_file(self, data, name): raise NotImplementedError
    def export(self, root): raise NotImplementedError  # click Export, return the file content


def plant_stray(data_dir):
    """A package file the store's index does not list: reported by GET maps/problems when the host opens."""
    (data_dir / 'maps').mkdir(parents=True)
    (data_dir / 'maps' / 'stray.pmtiles').write_bytes(b'not indexed')


def check_maps(page, ui, host, tile_requests):
    root = page.locator('.obs-root')
    root.get_by_role('tab', name='Privacy & maps').click()
    problems = api(host, 'maps/problems'); assert any('stray.pmtiles' in p for p in problems), problems
    expect(root.get_by_role('region', name='Map package problems')).to_contain_text('stray.pmtiles')
    root.get_by_role('tab', name='Map & nodes').click()
    expect(root).to_contain_text('No offline map package installed.', timeout=20000)
    expect(root).to_contain_text('never loads an online map')
    root.get_by_role('tab', name='Privacy & maps').click()
    ui.import_file(BROKEN, 'broken.pmtiles')
    expect(root.get_by_role('alert').filter(has_text='invalid PMTiles archive')).to_have_count(1)
    assert api(host, 'maps/packages') == [], 'a rejected import was stored'
    ui.import_file(FIXTURE.read_bytes(), FIXTURE.name)
    expect(root).to_contain_text('Imported test_fixture_1')
    pkgs = api(host, 'maps/packages'); assert len(pkgs) == 1, pkgs
    expect(root.get_by_role('region', name='Installed map packages')).to_contain_text('Attribution: attribution not provided by package')
    root.get_by_role('tab', name='Map & nodes').click()
    expect(root.locator('.obs-attribution')).to_have_text('Map data: attribution not provided by package')
    expect(root.locator('.obs-map-canvas[data-tiles=rendered]')).to_have_count(1, timeout=30000)
    wanted = f"/maps/tile/{pkgs[0]['id']}/0/0/0"
    wait_for('tile request', lambda: any(u.endswith(wanted) for u, _ in tile_requests), 10)
    log(f'{ui.label}: offline map rendered from the imported package (tile requests: {len(tile_requests)})')
    return pkgs[0]


def check_views(page, ui, host, prompts):
    """All views on the Meshtastic radio 'default', then radio separation, then retention and deletion."""
    root = page.locator('.obs-root')
    nodes = api(host, 'observe/nodes')
    placed = {n['node']: n for n in nodes if n.get('position')}
    assert set(placed) == {DEMO, DISTANT}, sorted(placed)
    # Node list and map: no estimated positions; reduced precision drawn as uncertainty.
    expect(root.locator('.obs-marker')).to_have_count(2, timeout=30000)
    expect(root.locator('.obs-marker.obs-imprecise')).to_have_count(1)
    expect(root.locator('.obs-marker.obs-imprecise')).to_have_attribute('aria-label', re.compile('reduced precision'))
    unplaced = root.get_by_role('region', name='Nodes without a reported position')
    expect(unplaced).to_contain_text('Chatty peer')
    expect(root.get_by_role('region', name='Nodes heard by this radio')).to_contain_text('(13-bit precision)')
    timing(ui.label, 'node list + markers', root.locator('p[role=status][data-render-ms]', has_text='known to this radio'))
    # Dateline track: the real Distant-node positions either side of the antimeridian form one segment.
    track = api(host, f'observe/positions?node={DISTANT}&limit=10000')
    assert len(track) >= 2 and {p['lon'] > 0 for p in track} == {True, False}, track
    root.get_by_role('button', name='Trail for Distant node').click()
    trail = root.locator('p[role=status]', has_text='Trail for Distant node')
    expect(trail).to_contain_text(f'{len(track)} position(s) in 1 segment(s)', timeout=30000)
    timing(ui.label, f'dateline trail ({len(track)} points)', trail)
    root.get_by_label('Select Demo peer').check(); root.get_by_label('Select Distant node').check()
    expect(root).to_contain_text(f"Demo peer ↔ Distant node: {haversine_text(placed[DEMO]['position'], placed[DISTANT]['position'])} (at least one position has reduced precision)")
    run_axe(page, f'{ui.label} map & nodes')

    # Topology: confirmed NeighborInfo links, then a real traceroute adds an unconfirmed hop.
    root.get_by_role('tab', name='Topology').click()
    expect(root.locator('line.obs-link-confirmed')).to_have_count(2)
    expect(root.locator('line.obs-link-path')).to_have_count(0)
    expect(root.locator('.obs-topology')).to_contain_text('6.5 dB')
    expect(root).to_contain_text('Not complete mesh visibility')
    timing(ui.label, 'topology', root.locator('p[role=status][data-render-ms]', has_text='link(s) between'))
    panel = root.locator('#panel-topology')
    expect(panel.get_by_label('Destination').locator(f'option[value="{LOCAL}"]')).to_have_count(0)
    panel.get_by_label('Destination').select_option(DISTANT)
    expect(panel).to_contain_text('Earlier traceroutes to Distant node (0)')
    panel.get_by_role('button', name='Send traceroute').click()
    result = root.get_by_role('region', name='Traceroute result')
    expect(result).to_contain_text('Towards: This radio → Demo peer (6.5 dB) → Chatty peer (2.25 dB) → Distant node', timeout=70000)
    expect(result).to_contain_text('Back: Distant node → Chatty peer (-5 dB) → Demo peer (2 dB) → This radio (6 dB)')
    assert any('Send a traceroute to Distant node' in p for p in prompts), prompts
    expect(panel).to_contain_text('Earlier traceroutes to Distant node (1)')
    expect(root.locator('.obs-topology')).to_contain_text('unconfirmed hop')
    expect(root.get_by_role('region', name='Links')).to_contain_text('unconfirmed hop (SNR not reported)')
    assert len(api(host, f'observe/routes?node={DISTANT}')) == 1
    run_axe(page, f'{ui.label} topology')

    # Telemetry with real gaps (several connections).
    root.get_by_role('tab', name='Telemetry').click()
    tel = root.locator('#panel-telemetry')
    tel.get_by_label('Node').select_option(DEMO)
    expect(tel.get_by_label('Metric').locator('option[value="device.battery_level"]')).to_have_count(1)
    tel.get_by_label('Metric').select_option('device.battery_level')
    status = tel.locator('p[role=status]', has_text='continuous run(s)')
    expect(status).to_contain_text('gaps are shown as breaks')
    expect(status).to_contain_text(f'{battery_samples(host)} sample(s)')
    runs = int(re.search(r'in (\d+) continuous run', status.text_content()).group(1)); assert runs >= 2, runs
    assert tel.locator('.obs-chart polyline.obs-series, .obs-chart circle.obs-point').count() == runs
    tel.locator('summary').click()
    expect(tel.get_by_role('table', name='device.battery_level (%)')).to_contain_text('gap: no samples')
    timing(ui.label, 'telemetry chart + table', status)
    run_axe(page, f'{ui.label} telemetry')

    # Export: location opt-in off by default; the API's refusals are mirrored before sending.
    root.get_by_role('tab', name='Export').click()
    ex = root.locator('#panel-export')
    loc = ex.get_by_label('Include location (off by default)')
    expect(loc).not_to_be_checked()
    ex.get_by_label('Data').select_option('positions')
    expect(ex).to_contain_text('A positions export contains locations')
    expect(ex.get_by_role('button', name='Export', exact=True)).to_be_disabled()
    ex.get_by_label('Data').select_option('nodes'); ex.get_by_label('Format').select_option('kml'); ex.get_by_label('Data').select_option('telemetry')
    expect(ex).to_contain_text('KML export supports nodes, positions and links')
    expect(ex.get_by_role('button', name='Export', exact=True)).to_be_disabled()
    ex.get_by_label('Data').select_option('nodes'); ex.get_by_label('Format').select_option('geojson')
    plain = json.loads(ui.export(ex))
    assert plain['features'] and all(f['geometry'] is None for f in plain['features']), plain
    assert 'network' not in json.dumps(plain) or all('network' not in f['properties'] for f in plain['features'])
    loc.check()
    located = json.loads(ui.export(ex))
    coords = [f['geometry']['coordinates'] for f in located['features'] if f['geometry']]
    assert len(coords) == 2 and any(abs(c[0] + 81.862) < 1e-6 and abs(c[1] - 26.562) < 1e-6 for c in coords), coords
    assert any('Include locations in the export?' in p for p in prompts), prompts
    log(f'{ui.label}: export without location has {len(plain["features"])} features with null geometry; with location {len(coords)} placed')
    run_axe(page, f'{ui.label} export')

    # Privacy: ingestion statistics include the simulator's rejected positions (latitude 95 and 0/0).
    root.get_by_role('tab', name='Privacy & maps').click()
    priv = root.locator('#panel-privacy')
    stats = priv.locator('p[role=status]', has_text='Ingestion:')
    expect(stats).to_contain_text('observation(s) rejected by validation')
    rejected = int(re.search(r'(\d+) observation\(s\) rejected', stats.text_content()).group(1)); assert rejected >= 2, rejected
    run_axe(page, f'{ui.label} privacy & maps')


def check_radios(page, ui, host, requests, prompts):
    """Separation: each radio shows only its own observations; MeshCore has no traceroute; route paths are dashed."""
    root = page.locator('.obs-root')
    ui.switch('core')
    root.get_by_role('tab', name='Map & nodes').click()
    expect(root).to_contain_text('Observations for radio "core" only', timeout=20000)
    expect(root.get_by_role('region', name='Nodes heard by this radio')).to_contain_text('Demo peer', timeout=20000)
    expect(root).not_to_contain_text('Distant node')
    expect(root).not_to_contain_text('Chatty peer')
    mark = len(requests)
    root.get_by_role('button', name='Refresh observations').click()
    expect(root.locator('p[role=status]', has_text='known to this radio')).to_be_visible()
    wait_for('refresh requests', lambda: any(r[0] == 'observe/nodes' for r in requests[mark:]), 10)
    wrong = [r for r in requests[mark:] if r[1] != 'core']
    assert not wrong, f'{ui.label}: requests for another radio while "core" was mounted: {wrong}'
    root.get_by_role('tab', name='Topology').click()
    panel = root.locator('#panel-topology')
    # MeshCore trace: the plain simulator has no repeater with a stored path, so the radio refuses (without
    # transmitting) and the server's reason is shown.
    expect(panel.get_by_role('note').filter(has_text='Only saved repeaters with a stored path can be traced')).to_have_count(1)
    expect(panel.get_by_label('Destination')).to_contain_text('not expected to be traceable')
    panel.get_by_label('Destination').select_option(MC_PEER)
    panel.get_by_role('button', name='Send traceroute').click()
    expect(panel.get_by_role('alert').filter(has_text='only repeaters forward trace packets')).to_have_count(1, timeout=20000)
    assert any('Send a traceroute to Demo peer' in p for p in prompts), prompts
    ui.switch('remote')
    expect(root).to_contain_text('Observations for radio "remote" only', timeout=20000)
    root.get_by_role('tab', name='Topology').click()
    paths = [l for l in api(host, 'observe/links', 'remote') if l['kind'] == 'route-path']
    assert paths and not any(l['confirmed'] for l in paths), paths
    expect(root.locator('line.obs-link-path')).to_have_count(len(paths), timeout=20000)
    expect(root.locator('line.obs-link-confirmed')).to_have_count(0)
    expect(root.locator('.obs-topology')).to_contain_text('path, not adjacency')
    expect(root.get_by_role('region', name='Links')).to_contain_text('path, not adjacency')
    # MeshCore trace out and back along the stored path to a saved repeater; intermediate hops are hashes.
    rep = next(n['node'] for n in api(host, 'observe/nodes', 'remote') if n['name'] == 'Sim repeater')
    dest = panel.get_by_label('Destination')
    expect(dest.locator(f'option[value="{rep}"]')).to_contain_text('repeater with stored path')
    dest.select_option(rep)
    panel.get_by_role('button', name='Send traceroute').click()
    result = panel.get_by_role('region', name='Traceroute result')
    expect(result).to_contain_text('Towards: This radio → hash:ab (repeater hash) (6 dB) → Sim repeater (4.5 dB)', timeout=30000)
    expect(result).to_contain_text('identified only by a hash prefix, which can match more than one repeater')
    expect(panel.get_by_role('region', name='Earlier traceroutes')).to_contain_text('Earlier traceroutes to Sim repeater (1)')
    timing(ui.label, f'topology route paths ({len(paths)} links)', root.locator('p[role=status][data-render-ms]', has_text='link(s) between'))
    run_axe(page, f'{ui.label} topology (route paths)')
    log(f'{ui.label}: radio separation and MeshCore route paths ({len(paths)}) verified')
    ui.switch('default')
    expect(root).to_contain_text('Observations for radio "default" only', timeout=20000)


def check_retention_delete(page, ui, host, prompts):
    root = page.locator('.obs-root')
    root.get_by_role('tab', name='Privacy & maps').click()
    priv = root.locator('#panel-privacy')
    want = {'positionDays': 45, 'telemetryDays': 46, 'linkDays': 47, 'maxRowsPerRadio': 150000}
    for label, key in (('Positions (days)', 'positionDays'), ('Telemetry (days)', 'telemetryDays'), ('Links (days)', 'linkDays'), ('Max rows per table', 'maxRowsPerRadio')):
        expect(priv.get_by_label(label)).not_to_have_value('')
        priv.get_by_label(label).fill(str(want[key]))
    priv.get_by_role('button', name='Save retention').click()
    expect(priv).to_contain_text('Retention applied: positions 45 d, telemetry 46 d, links 47 d, at most 150000 rows per table')
    assert api(host, 'observe/retention') == want, api(host, 'observe/retention')
    assert any('Apply these retention settings now?' in p for p in prompts), prompts
    priv.get_by_label('Node').select_option(DISTANT)
    priv.get_by_role('button', name='Delete this node’s history').click()
    expect(priv.locator('p[role=status]', has_text='Deleted')).to_contain_text(re.compile(r'Deleted [1-9]\d* row\(s\)'))
    assert api(host, f'observe/positions?node={DISTANT}') == [], 'node history not deleted'
    assert any('Delete all stored observations of Distant node on radio "default"' in p for p in prompts), prompts
    core_before = len(api(host, 'observe/nodes', 'core'))
    priv.get_by_role('button', name='Delete all observation history').click()
    expect(priv.locator('p[role=status]', has_text='Deleted')).to_contain_text(re.compile(r'Deleted [1-9]\d* row\(s\)'))
    assert api(host, 'observe/nodes') == [], api(host, 'observe/nodes')
    assert len(api(host, 'observe/nodes', 'core')) == core_before > 0, 'deleting one radio history touched another radio'
    expect(root).to_contain_text('0 node(s) known to this radio')
    log(f'{ui.label}: retention applied; one node and then the whole "default" history deleted; "core" kept {core_before} nodes')


def start_remotesim(exe, host):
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


def watch_page(page, errors, csp):
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.on('console', lambda m: csp.append(m.text) if 'Content Security Policy' in m.text else None)


def browser_host_part(pw_browser, exe, remotesim_exe, tmp):
    host = Host(exe, Path(tmp) / 'browser', LOG); plant_stray(Path(tmp) / 'browser'); host.start()
    remote = None
    try:
        u = urlsplit(host.url); origin = f'http://{u.netloc}'
        external, csp, errors, prompts, tiles, requests = [], [], [], [], [], []
        ctx = pw_browser.new_context(accept_downloads=True)
        install_network_guard(ctx, {origin}, external)
        def on_request(r):
            su = urlsplit(r.url)
            if su.path.startswith('/api/maps/tile/'):
                assert r.headers.get('authorization') == 'Bearer ' + u.fragment, 'tile request without credentials'
                tiles.append((r.url, True))
            elif su.path.startswith('/api/observe/'):
                requests.append((su.path[len('/api/'):], parse_qs(su.query).get('radio', ['default'])[0]))
        ctx.on('request', on_request)
        page = ctx.new_page(); page.set_default_timeout(20000)
        watch_page(page, errors, csp)
        page.on('dialog', lambda d: (prompts.append(d.message), d.accept()))
        page.goto(host.url)
        connect(page, 'meshtastic')
        wait_for('observations', lambda: any(n['node'] == DISTANT for n in api(host, 'observe/nodes')))
        make_gaps(host, lambda: connect(page, 'meshtastic'), lambda: disconnect(page))
        add_radio(page, 'core'); connect(page, 'meshcore')
        wait_for('MeshCore observations', lambda: api(host, 'observe/nodes', 'core'))
        remote = start_remotesim(remotesim_exe, host)
        select_radio(page, 'default')
        page.get_by_role('button', name='Show map, topology and telemetry').click()
        ui = UI(); ui.label = 'browser host'
        def import_file(data, name):
            f = Path(tmp) / name; f.write_bytes(data)
            with page.expect_file_chooser() as fc: page.locator('.obs-root').get_by_role('button', name='Import map package').click()
            fc.value.set_files(str(f))
        def export(panel):
            with page.expect_download() as d: panel.get_by_role('button', name='Export', exact=True).click()
            expect(panel).to_contain_text('Downloaded ' + d.value.suggested_filename)
            assert re.fullmatch(r'meshbridge-nodes-default-\d{8}-\d{6}\.geojson', d.value.suggested_filename), d.value.suggested_filename
            return Path(d.value.path()).read_text(encoding='utf-8')
        ui.switch = lambda radio: select_radio(page, radio)
        ui.import_file, ui.export = import_file, export
        check_maps(page, ui, host, tiles)
        check_views(page, ui, host, prompts)
        check_radios(page, ui, host, requests, prompts)
        check_retention_delete(page, ui, host, prompts)
        assert any('Delete' in p for p in prompts)
        assert not external, f'external requests: {external}'
        assert not csp, f'CSP violations: {csp}'
        assert not errors, errors
        ctx.close()
    finally:
        stop_remotesim(remote)
        host.stop()


def react_part(pw_browser, exe, remotesim_exe, assets, tmp):
    host = Host(exe, Path(tmp) / 'react', LOG); plant_stray(Path(tmp) / 'react'); host.start()
    remote = None
    class Static(http.server.SimpleHTTPRequestHandler):
        # Module scripts and the module worker need a JavaScript MIME type (Windows registries vary).
        extensions_map = {**http.server.SimpleHTTPRequestHandler.extensions_map, '.js': 'text/javascript', '.css': 'text/css'}
        def log_message(self, *a): pass
    web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), functools.partial(Static, directory=str(assets)))
    threading.Thread(target=web.serve_forever, daemon=True).start()
    try:
        hu = urlsplit(host.url); static = f'http://127.0.0.1:{web.server_port}'
        external, csp, errors, prompts, exported, tiles, requests = [], [], [], [], [], [], []
        pending_import, observe_open = {}, {'on': False}
        def bridge(route, radio, body):
            path = route.partition('?')[0]
            if path.startswith('observe/') or path.startswith('maps/'):
                requests.append((path, radio))
            http_route = 'observe/retention' + route[len('observe/retention/set'):] if route.startswith('observe/retention/set') else route
            status, data = call(host, 'POST' if body else 'GET', http_route, radio, body)
            if status != 200:
                return json.dumps({'error': json.loads(data).get('error', str(status))})
            return json.dumps({'body': data.decode()})
        def import_package():
            status, data = call(host, 'POST', 'maps/import', raw=pending_import['data'], content_type='application/octet-stream')
            d = json.loads(data)
            return json.dumps({'error': d['error']} if status != 200 else {'name': d['name']})
        def maps_proxy(route):
            # The desktop asset server's same-origin /maps/ route, served by the real map handler (/api/maps/).
            su = urlsplit(route.request.url)
            got = {}
            status, data = call(host, 'GET', 'maps/' + su.path[len('/maps/'):], headers=got)
            keep = {k: v for k, v in got.items() if k.lower() in ('content-type', 'content-encoding')}
            if su.path.startswith('/maps/tile/'):
                tiles.append((route.request.url, True))
                return route.fulfill(status=status, body=data, headers=keep)
            # The handler names the request host in tile URLs (http://<host>/api/maps/... or //<host>/api/maps/...):
            # as on the desktop, they point back at the page's own /maps/ route.
            text = re.sub(r'(?:https?:)?//' + re.escape(hu.netloc) + '/api/maps/', static + '/maps/', data.decode())
            return route.fulfill(status=status, body=text, headers=keep)
        ctx = pw_browser.new_context()
        install_network_guard(ctx, {static}, external)
        ctx.route(static + '/maps/**', maps_proxy)
        page = ctx.new_page(); page.set_default_timeout(20000)
        watch_page(page, errors, csp)
        page.expose_function('testBridge', bridge)
        page.expose_function('testConfirm', lambda m: (prompts.append(m), True)[1])
        page.expose_function('testExport', lambda kind, contents: (exported.append((kind, contents)), True)[1])
        page.expose_function('testImport', import_package)
        page.add_init_script("""window.go={main:{Desktop:{
 Request:async(r,ra,b)=>{const x=JSON.parse(await window.testBridge(r,ra,b));if('error' in x)throw x.error;return x.body},
 Export:(k,c)=>window.testExport(k,c),OpenBackup:()=>Promise.reject('not tested'),Confirm:m=>window.testConfirm(m),SetUnreadTitle:()=>Promise.resolve(),
 ImportMapPackage:async()=>{const x=JSON.parse(await window.testImport());if('error' in x)throw x.error;return x.name},
 GetPreferences:()=>Promise.resolve(window.testPrefs),SetPreferences:p=>{window.testPrefs=p;return Promise.resolve()},
 SetCloseGuard:m=>{window.testCloseGuard=m;return Promise.resolve()}}}};window.testPrefs='{}';""")
        page.goto(static + '/')
        def go(name):
            page.get_by_role('navigation', name='Pages').get_by_role('button', name=name, exact=True).click()
        def on_radios(action):
            # Connection controls live on the Radios page; return to the map afterwards if it was open.
            go('Radios'); action()
            if observe_open['on']:
                go('Nodes & map')
        def react_form(panel, protocol):
            panel.get_by_role('radio', name='Simulator', exact=True).check()
            panel.get_by_label('Firmware', exact=True).select_option(protocol)
            panel.get_by_role('button', name='Connect', exact=True).click()
            expect(panel).to_have_count(0, timeout=15000)
        def react_connect(protocol):
            def connect():
                radio = active.text_content()
                page.get_by_role('button', name='Connect ' + radio, exact=True).click()
                if not next(r for r in api(host, 'radios') if r['id'] == radio)['spec']['kind']:  # never connected: asks how
                    react_form(page.get_by_role('complementary', name='Connection of ' + radio), protocol)
                expect(page.locator('#status')).to_have_text('Connected', timeout=15000)
            on_radios(connect)
        def react_disconnect():
            def disconnect():
                radio = active.text_content()
                page.get_by_role('button', name='Disconnect ' + radio, exact=True).click()
                expect(page.get_by_role('button', name='Connect ' + radio, exact=True)).to_be_enabled(timeout=15000)
            on_radios(disconnect)
        trigger = page.locator('.shell-switcher-trigger'); active = trigger.locator('.shell-switcher-name')
        sessions = page.get_by_role('listbox', name='Radio sessions')
        def switch(radio):
            trigger.click(); sessions.locator(f'[data-radio="{radio}"]').click()
            expect(active).to_have_text(radio)
            # Each radio reopens its own last page; return to the map, which remounts for the new radio once its
            # state is read.
            if observe_open['on']:
                go('Nodes & map')
                expect(page.locator('.obs-root')).to_have_count(1, timeout=15000)
        react_connect('meshtastic')
        wait_for('observations', lambda: any(n['node'] == DISTANT for n in api(host, 'observe/nodes')))
        make_gaps(host, lambda: react_connect('meshtastic'), react_disconnect)
        go('Radios'); page.get_by_role('button', name='Add radio', exact=True).click()
        adding = page.get_by_role('complementary', name='Add radio'); adding.get_by_label('Name', exact=True).fill('core')
        react_form(adding, 'meshcore')
        expect(active).to_have_text('core')
        wait_for('MeshCore observations', lambda: api(host, 'observe/nodes', 'core'))
        remote = start_remotesim(remotesim_exe, host)
        trigger.click(); expect(sessions.locator('[data-radio="remote"]')).to_have_count(1, timeout=15000)
        page.keyboard.press('Escape'); expect(sessions).to_have_count(0)
        switch('default')
        go('Nodes & map'); observe_open['on'] = True
        ui = UI(); ui.label = 'React desktop'
        def import_file(data, name):
            pending_import['data'] = data
            page.locator('.obs-root').get_by_role('button', name='Import map package').click()
        def export(panel):
            n = len(exported)
            panel.get_by_role('button', name='Export', exact=True).click()
            expect(panel.locator('p[role=status]', has_text='Exported')).to_contain_text(re.compile(r'Exported meshbridge-nodes-default-\d{8}-\d{6}\.geojson'))
            wait_for('export', lambda: len(exported) > n, 5)
            assert exported[-1][0] == 'observe-geojson', exported[-1][0]
            return exported[-1][1]
        ui.switch, ui.import_file, ui.export = switch, import_file, export
        check_maps(page, ui, host, tiles)
        check_views(page, ui, host, prompts)
        check_radios(page, ui, host, requests, prompts)
        check_retention_delete(page, ui, host, prompts)
        assert not external, f'external requests: {external}'
        assert not csp, f'CSP violations: {csp}'
        assert not errors, errors
        ctx.close()
    finally:
        stop_remotesim(remote)
        web.shutdown(); web.server_close()
        host.stop()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('exe'); ap.add_argument('assets'); ap.add_argument('--evidence')
    a = ap.parse_args()
    exe = Path(a.exe).resolve(); assets = Path(a.assets).resolve()
    ok = False
    with tempfile.TemporaryDirectory() as tmp:
        remotesim = Path(tmp) / ('remotesim.exe' if os.name == 'nt' else 'remotesim')
        subprocess.run(['go', 'build', '-tags', 'meshbridge_native_smoke', '-o', str(remotesim), './cmd/remotesim'], cwd=REPO / 'desktop', check=True)
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch()
                browser_host_part(browser, exe, remotesim, tmp)
                react_part(browser, exe, remotesim, assets, tmp)
                browser.close()
            ok = True
            log('Observation views (map, nodes, topology, telemetry, export, privacy) in both front ends against the real backend '
                'and simulators: PASS (offline; no external requests, no CSP violations)')
        finally:
            if a.evidence:
                out = Path(a.evidence); out.mkdir(parents=True, exist_ok=True)
                lines = ['# python test/observe_ui_smoke.py <console exe> desktop/frontend/dist  (axe-core 4.14.1)',
                         f'# result: {"PASS" if ok else "FAIL"}', '', '## Render timings (real backend data, Chromium headless)']
                lines += [f'{label:14} | {view:40} | {ms:8.1f} ms | {text}' for label, view, ms, text in TIMINGS]
                lines += ['', '## Run log'] + LOG
                (out / 'observe_ui_smoke.txt').write_text(redact('\n'.join(lines)) + '\n', encoding='utf-8')


if __name__ == '__main__':
    main()
