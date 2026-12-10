"""Exercise the built React UI with real Go API via a test-only Wails binding shim.
This does NOT exercise Wails/WebView2 or native file dialogs. Run on a host with
Playwright Chromium and a built desktop/frontend/dist and console executable.
"""
import functools, http.server, json, os, signal, subprocess, sys, tempfile, threading
from pathlib import Path
from urllib.parse import urlsplit, urlencode
from urllib.request import Request, build_opener, ProxyHandler
from playwright.sync_api import sync_playwright, expect

def check_native_ble_scan(page,transport,firmware,duration_label):
    """Native BLE scan controls against the real OS scanner. No radio is required: a running scan is
    cancelled and must render the cancelled/empty state; a host without an adapter must show the
    classified adapter error instead of an empty success."""
    transport.select_option('ble-native')
    # Raw console is not a firmware choice for Bluetooth (React removes it, the browser host disables it).
    expect(firmware.locator('option[value="raw"]:not([disabled])')).to_have_count(0)
    assert firmware.input_value()!='raw'
    page.get_by_label(duration_label).fill('30')
    page.get_by_role('button',name='Scan for radios').click()
    expect(page.get_by_text('Scanning…').or_(page.get_by_text('Scan failed')).first).to_be_visible()
    page.wait_for_timeout(1500)  # with the adapter off the OS ends the scan within milliseconds
    if page.get_by_text('Scanning…').count():
        print('native BLE scan running; cancelling')
        page.get_by_role('button',name='Cancel scan').click()
        expect(page.get_by_text('Scan cancelled')).to_be_visible()
        if not page.get_by_label('Bluetooth scan results').locator('.record').count():
            expect(page.get_by_text('No Meshtastic or MeshCore radios found')).to_be_visible()
    else:
        print('native BLE scan failed (no usable adapter); checking classified error')
        expect(page.get_by_text('Scan failed').first).to_be_visible()
        expect(page.get_by_text('Bluetooth adapter off or unavailable').first).to_be_visible()
        expect(page.get_by_role('button',name='Cancel scan')).to_be_disabled()

exe = str(Path(sys.argv[1]).resolve())
assets = Path(sys.argv[2]).resolve()
assert (assets/'app.js').is_file(), 'build React assets first'
# Bypass any system proxy for loopback calls (do not shadow the http module).
opener = build_opener(ProxyHandler({}))
with tempfile.TemporaryDirectory() as tmp:
    kw={'creationflags':subprocess.CREATE_NEW_PROCESS_GROUP} if os.name=='nt' else {}
    p=subprocess.Popen([exe,'-no-browser','-profiles',str(Path(tmp)/'profiles.json')],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,**kw)
    web=http.server.ThreadingHTTPServer(('127.0.0.1',0),functools.partial(http.server.SimpleHTTPRequestHandler,directory=str(assets)))
    thread=threading.Thread(target=web.serve_forever,daemon=True);thread.start()
    try:
        version=p.stdout.readline();line=p.stdout.readline();assert line.startswith('Local session: '),version+line
        u=urlsplit(line.split('Local session: ',1)[1].strip())
        def bridge(route,radio,body):
            request=Request(f'http://{u.netloc}/api/{route}'+('&' if '?' in route else '?')+urlencode({'radio':radio}),data=body.encode() if body else None,headers={'Authorization':'Bearer '+u.fragment,'Content-Type':'application/json'})
            with opener.open(request,timeout=20) as r:return r.read().decode()
        with sync_playwright() as pw:
            browser=pw.chromium.launch()
            page=browser.new_page();page.set_default_timeout(20000)
            errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
            page.expose_function('testBridge',bridge)
            # Native dialogs (Export/OpenBackup/Confirm) are exercised only by the WebView2 smoke; here every
            # confirmation is accepted and file dialogs are unavailable. Browser dialogs must never appear.
            page.add_init_script("window.go={main:{Desktop:{Request:(...a)=>window.testBridge(...a),Export:()=>Promise.reject(Error('native export not tested')),OpenBackup:()=>Promise.reject(Error('native open not tested')),Confirm:()=>Promise.resolve(true),SetUnreadTitle:()=>Promise.resolve()}}};")
            page.on('dialog',lambda d:(errors.append('unexpected browser dialog: '+d.message),d.dismiss()))
            page.goto(f'http://127.0.0.1:{web.server_port}/')
            expect(page.get_by_text('v'+version.split()[1],exact=True)).to_be_visible()
            page.get_by_role('button',name='Connect',exact=True).click()
            expect(page.locator('#status')).to_have_text('Connected')
            page.get_by_label('Input',exact=True).fill('desktop-raw')
            page.get_by_role('button',name='Send',exact=True).click()
            expect(page.get_by_label('Radio console')).to_contain_text('[RX] desktop-raw')
            page.get_by_label('New radio ID').fill('second')
            page.get_by_role('button',name='Add radio').click()
            expect(page.get_by_label('Active radio')).to_have_value('second')
            expect(page.get_by_label('Radio console')).not_to_contain_text('desktop-raw')
            page.get_by_label('Protocol').select_option('meshtastic')
            page.get_by_label('Profile name',exact=True).fill('mesh-demo')
            page.get_by_role('button',name='Save profile',exact=True).click()
            expect(page.get_by_label('Saved profile')).to_have_value('mesh-demo')
            page.get_by_role('button',name='Connect',exact=True).click()
            page.get_by_role('button',name='Live chat & nodes').click()
            mesh=page.locator('section').filter(has=page.get_by_role('heading',name='Meshtastic chat'))
            expect(mesh).to_contain_text('Synchronized')
            mesh.get_by_label('Message',exact=True).fill('desktop-message')
            mesh.get_by_role('button',name='Send',exact=True).click()
            expect(mesh).to_contain_text('Echo: desktop-message')
            page.get_by_role('button',name='History & outbox').click()
            history=page.locator('section').filter(has=page.get_by_role('heading',name='Persistent chat & outbox'))
            expect(history).to_contain_text('Echo: desktop-message')
            page.get_by_role('button',name='Disconnect',exact=True).click()
            expect(history).to_contain_text('offline / not synchronized')
            history.get_by_label('Message',exact=True).fill('queued-desktop')
            history.get_by_role('button',name='Save to outbox').click()
            expect(history).to_contain_text('queued-desktop')
            page.get_by_role('button',name='Connect',exact=True).click()
            expect(history).to_contain_text('connected and synchronized')
            history.get_by_role('button',name='Release to radio').click()
            expect(history).to_contain_text('Echo: queued-desktop')
            page.get_by_label('Active radio').select_option('default')
            expect(page.get_by_label('Radio console')).to_contain_text('desktop-raw')
            page.get_by_role('button',name='Disconnect',exact=True).click()
            check_native_ble_scan(page,page.get_by_label('Transport'),page.get_by_label('Firmware'),'Scan duration (seconds)')
            assert not errors,errors
            # Browser host UI: the native-BLE controls are separate from the Web Bluetooth lease option.
            host=browser.new_page();host.set_default_timeout(20000)
            host.on('pageerror',lambda e:errors.append(str(e)))
            host.goto(f'http://{u.netloc}/#{u.fragment}')
            expect(host.locator('#version')).to_have_text('v'+version.split()[1])
            expect(host.locator('#kind option[value="ble"]')).to_have_count(1)
            check_native_ble_scan(host,host.locator('#kind'),host.locator('#protocol'),'Scan duration (seconds)')
            assert not errors,errors
            browser.close()
        print('React frontend + browser host native-BLE controls + real Go backend smoke: PASS (test binding, not Wails)')
    finally:
        web.shutdown();web.server_close();thread.join(timeout=3)
        if p.poll() is None:
            try:p.send_signal(signal.CTRL_BREAK_EVENT if os.name=='nt' else signal.SIGINT);p.wait(timeout=10)
            finally:
                if p.poll() is None:p.kill();p.wait()
