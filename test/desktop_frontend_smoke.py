"""Exercise the built React UI with real Go API via a test-only Wails binding shim.
This does NOT exercise Wails/WebView2 or native file dialogs. Run on a host with
Playwright Chromium and a built desktop/frontend/dist and console executable.
"""
import functools, http.server, json, os, signal, subprocess, sys, tempfile, threading
from pathlib import Path
from urllib.parse import urlsplit, urlencode
from urllib.request import Request, build_opener, ProxyHandler
from playwright.sync_api import sync_playwright, expect

exe = str(Path(sys.argv[1]).resolve())
assets = Path(sys.argv[2]).resolve()
assert (assets/'app.js').is_file(), 'build React assets first'
http = build_opener(ProxyHandler({}))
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
            with http.open(request,timeout=20) as r:return r.read().decode()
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
            page.get_by_label('Protocol',exact=True).select_option('meshtastic')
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
            assert not errors,errors
            browser.close()
        print('React frontend + real Go backend smoke: PASS (test binding, not Wails)')
    finally:
        web.shutdown();web.server_close();thread.join(timeout=3)
        if p.poll() is None:
            try:p.send_signal(signal.CTRL_BREAK_EVENT if os.name=='nt' else signal.SIGINT);p.wait(timeout=10)
            finally:
                if p.poll() is None:p.kill();p.wait()
