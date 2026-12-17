"""Optional Chromium smoke test: python test/browser_smoke.py /path/to/meshbridge.
Requires Playwright for Python and its Chromium (CHROMIUM names another executable)."""
import os, signal, subprocess, sys, tempfile
from playwright.sync_api import sync_playwright, expect

with tempfile.TemporaryDirectory() as tmp:
    kw = {'creationflags': subprocess.CREATE_NEW_PROCESS_GROUP} if os.name == 'nt' else {}
    process = subprocess.Popen([sys.argv[1], '-no-browser', '-profiles', os.path.join(tmp,'profiles.json')],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,**kw)
    try:
        version = subprocess.check_output([sys.argv[1], '-version'], text=True).strip()
        assert version in process.stdout.readline()
        url = process.stdout.readline().split('Local session: ')[1].strip()
        with sync_playwright() as pw:
            browser = pw.chromium.launch(executable_path=os.environ.get('CHROMIUM'),args=['--no-sandbox'])
            page = browser.new_page()
            errors=[]
            page.on('pageerror',lambda e:errors.append(str(e)))
            page.goto(url)
            expect(page.locator('#version')).to_have_text('v'+version)
            page.get_by_role('button', name='Connect', exact=True).click()
            expect(page.locator('#status')).to_contain_text('Connected')
            page.locator('#text').fill('isolated-first')
            page.locator('#send button').click()
            expect(page.locator('#log')).to_contain_text('[RX] isolated-first')
            page.locator('#radioName').fill('second')
            page.locator('#addRadio').click()
            expect(page.locator('#radio')).to_have_value('second')
            expect(page.locator('#status')).to_have_text('Disconnected')
            expect(page.locator('#log')).not_to_contain_text('isolated-first')
            page.locator('#protocol').select_option('meshtastic')
            page.locator('#profileName').fill('demo')
            page.locator('#saveProfile').click()
            expect(page.locator('#profiles')).to_have_value('demo')
            page.get_by_role('button', name='Connect', exact=True).click()
            expect(page.locator('#sync')).to_contain_text('Synchronized')
            page.locator('#message').fill('second-message')
            page.locator('#chatSend').click()
            expect(page.locator('#messages')).to_contain_text('Echo: second-message')
            expect(page.locator('#historyRecords')).to_contain_text('Echo: second-message')
            # Two simulated nodes answer a broadcast: one directly, one on the channel.
            expect(page.locator('#allUnread')).to_have_text('2 unread across all radio histories')
            page.locator('#disconnect').click()
            expect(page.locator('#historyTarget')).to_contain_text('offline')
            page.locator('#historyText').fill('offline-message')
            page.locator('#queueMessage').click()
            expect(page.locator('#historyRecords')).to_contain_text('queued')
            page.get_by_role('button', name='Connect', exact=True).click()
            expect(page.locator('#historyTarget')).to_contain_text('synchronized')
            page.once('dialog',lambda dialog:dialog.accept())
            page.get_by_role('button', name='Release to radio').click()
            expect(page.locator('#historyRecords')).to_contain_text('Echo: offline-message')
            page.locator('#radio').select_option('default')
            expect(page.locator('#log')).to_contain_text('isolated-first')
            expect(page.locator('#mesh')).to_be_hidden()
            expect(page.locator('#allUnread')).not_to_contain_text('0 unread across all radio histories')
            page.locator('#radio').select_option('second')
            page.locator('#removeRadio').click()
            expect(page.locator('#radio')).to_have_value('default')
            page.locator('#disconnect').click()
            expect(page.locator('#status')).to_have_text('Disconnected')
            assert not errors,errors
            browser.close()
        print('Chromium UI smoke: PASS')
    finally:
        if process.poll() is None:
            try: process.send_signal(signal.CTRL_BREAK_EVENT if os.name == 'nt' else signal.SIGINT); process.wait(timeout=10)
            finally:
                if process.poll() is None: process.kill(); process.wait()
