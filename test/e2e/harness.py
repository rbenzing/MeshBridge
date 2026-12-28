"""Process, redaction, axe-core and DOM helpers for the browser and desktop UI tests.

The host is the real compiled browser host (cmd/meshbridge) on temporary
profile/history databases. UI helpers act only through the DOM. Host.get is a
read-only API call reserved for final-state assertions.
"""
import hashlib
import json
import os
import re
import signal
import subprocess
import time
from pathlib import Path
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener

from playwright.sync_api import expect

REPO = Path(__file__).resolve().parents[2]
_http = build_opener(ProxyHandler({}))
_TOKEN = re.compile(r'\b[0-9a-f]{64}\b')
AXE_VERSION = '4.14.1'
AXE_SHA256 = '29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c'
AXE_VENDORED = REPO / 'test' / 'vendor' / 'axe-core-4.14.1' / 'axe.min.js'


def answer(page, title, *said, no=False):
    """Answers the question the desktop UI asks before an action: checks what it says, then presses its button, or
    Cancel for a No."""
    dialog = page.get_by_role('dialog', name=title, exact=True)
    for text in said:
        expect(dialog).to_contain_text(text)
    (dialog.get_by_role('button', name='Cancel') if no else dialog.locator('.mb-dialog__footer button').last).click()
    expect(dialog).to_have_count(0)


def axe_source(path=None):
    """The axe-core 4.14.1 script: `path`, else AXE_CORE, else the test-only vendored copy (test/vendor, MPL-2.0).
    Whichever file is used must match the pinned sha256, so every run audits with the same rules."""
    p = Path(path or os.environ.get('AXE_CORE') or AXE_VENDORED)
    data = p.read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    if digest != AXE_SHA256:
        raise AssertionError(f'{p}: sha256 {digest} is not the pinned axe-core {AXE_VERSION}')
    return data.decode('utf-8')


def redact(text):
    """Remove the session token, the user name and the home directory."""
    text = _TOKEN.sub('<token>', str(text))
    home = str(Path.home())
    for value in {home, home.replace('\\', '/'), home.replace('\\', '\\\\')}:
        text = text.replace(value, '<home>')
    user = os.environ.get('USERNAME') or os.environ.get('USER')
    if user:
        text = re.sub(re.escape(user), '<user>', text, flags=re.IGNORECASE)
    return text


def build_host(out_dir):
    """go build ./cmd/meshbridge into out_dir; returns the executable path."""
    exe = Path(out_dir) / ('meshbridge.exe' if os.name == 'nt' else 'meshbridge')
    subprocess.run(['go', 'build', '-o', str(exe), './cmd/meshbridge'], cwd=REPO, check=True)
    return exe


class Host:
    """One host process bound to data_dir/{profiles,messages}.json(.sqlite3)."""

    def __init__(self, exe, data_dir, log):
        self.exe, self.data_dir, self.log = str(exe), Path(data_dir), log
        self.proc = None
        self.url = None

    def start(self):
        kw = {'creationflags': subprocess.CREATE_NEW_PROCESS_GROUP} if os.name == 'nt' else {}
        self.proc = subprocess.Popen(
            [self.exe, '-no-browser', '-profiles', str(self.data_dir / 'profiles.json'),
             '-history', str(self.data_dir / 'messages.json')],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, **kw)
        banner = self.proc.stdout.readline()
        line = self.proc.stdout.readline()
        self.log.append('host start: ' + redact(banner.strip()) + ' | ' + redact(line.strip()))
        if 'Local session: ' not in line:
            self.proc.kill()
            raise RuntimeError('host did not start: ' + redact(banner + line + self.proc.stdout.read()))
        self.url = line.split('Local session: ', 1)[1].strip()
        return self

    def stop(self):
        """Graceful interrupt; the host must exit 0."""
        if not self.proc or self.proc.poll() is not None:
            return
        try:
            self.proc.send_signal(signal.CTRL_BREAK_EVENT if os.name == 'nt' else signal.SIGINT)
            out, _ = self.proc.communicate(timeout=15)
            self.log.append(f'host stop: exit {self.proc.returncode}' + (' | ' + redact(out.strip()) if out.strip() else ''))
            assert self.proc.returncode == 0, f'host exit code {self.proc.returncode}'
        finally:
            if self.proc.poll() is None:
                self.proc.kill()
                self.proc.wait()

    def get(self, route, radio='default'):
        """Read-only API GET for final-state assertions only."""
        u = urlsplit(self.url)
        sep = '&' if '?' in route else '?'
        req = Request(f'{u.scheme}://{u.netloc}/api/{route}{sep}radio={radio}',
                      headers={'Authorization': 'Bearer ' + u.fragment})
        with _http.open(req, timeout=10) as r:
            return json.load(r)

    def history(self, radio):
        return self.get('history?current=0&limit=500', radio)['records']


class Dialogs:
    """Records every dialog. confirm() answers come from a queue (default: dismiss)."""

    def __init__(self, page):
        self.seen, self.answers = [], []
        page.on('dialog', self._handle)

    def _handle(self, dialog):
        accept = self.answers.pop(0) if dialog.type == 'confirm' and self.answers else dialog.type == 'alert'
        self.seen.append((dialog.type, dialog.message, accept))
        dialog.accept() if accept else dialog.dismiss()

    def next(self, accept):
        self.answers.append(accept)


def open_ui(context, host):
    page = context.new_page()
    page.errors = []
    page.on('pageerror', lambda e: page.errors.append(str(e)))
    page.dialogs = Dialogs(page)
    page.goto(host.url)
    expect(page.locator('#version')).to_have_text(re.compile(r'^v\d'))
    return page


def add_radio(page, radio_id):
    page.locator('#radioName').fill(radio_id)
    page.locator('#addRadio').click()
    expect(page.locator('#radio')).to_have_value(radio_id)


def select_radio(page, radio_id):
    page.locator('#radio').select_option(radio_id)
    expect(page.locator('#radio')).to_have_value(radio_id)
    expect(page.locator('#status')).not_to_have_text('Loading radio…')


def connect(page, protocol):
    page.locator('#kind').select_option('simulator')
    page.locator('#protocol').select_option(protocol)
    page.get_by_role('button', name='Connect', exact=True).click()
    wait_synced(page, protocol)


def wait_synced(page, protocol):
    if protocol == 'meshtastic':
        expect(page.locator('#sync')).to_contain_text('Synchronized', timeout=15000)
    else:
        expect(page.locator('#coreStatus')).to_contain_text('Synchronized', timeout=15000)
    expect(page.locator('#historyTarget')).to_contain_text('connected and synchronized', timeout=15000)


def disconnect(page):
    page.locator('#disconnect').click()
    expect(page.locator('#status')).to_have_text('Disconnected')
    expect(page.locator('#historyTarget')).to_contain_text('offline', timeout=10000)


def rows(page):
    return page.locator('#historyRecords > .history-record')


def row(page, text):
    """The history row whose message body is exactly text."""
    return rows(page).filter(has=page.get_by_text(text, exact=True))


def settle(seconds=2.5):
    """Allow time for any duplicate frame or automatic send to show up."""
    time.sleep(seconds)


def mt_send(page, text, to='ffffffff', channel=0):
    page.locator('#to').fill(to)
    page.locator('#channel').fill(str(channel))
    page.locator('#message').fill(text)
    page.locator('#chatSend').click()


def mc_send_channel(page, text, channel=0):
    page.locator('#coreMode').select_option('channel')
    page.locator('#coreChannel').fill(str(channel))
    page.locator('#coreMessage').fill(text)
    page.locator('#coreSend').click()


def mc_send_direct(page, text, contact_name='Demo peer'):
    page.locator('#coreMode').select_option('direct')
    option = page.locator('#corePeer option', has_text=contact_name)
    expect(option).to_have_count(1)
    page.locator('#corePeer').select_option(option.get_attribute('value'))
    page.locator('#coreMessage').fill(text)
    page.locator('#coreSend').click()


def queue_draft(page, text, mode='channel', peer='', channel=0):
    page.locator('#historyMode').select_option(mode)
    if mode == 'direct':
        page.locator('#historyPeer').fill(peer)
    if page.locator('#historyChannel').is_visible():
        page.locator('#historyChannel').fill(str(channel))
    page.locator('#historyText').fill(text)
    expect(page.locator('#queueMessage')).to_be_enabled()
    page.locator('#queueMessage').click()


def wait_alert(page, text, timeout=10):
    """Wait for an alert() containing text (the UI's durable error channel)."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        if any(kind == 'alert' and text in message for kind, message, _ in page.dialogs.seen):
            return
        page.wait_for_timeout(100)
    raise AssertionError(f'no alert containing {text!r}; dialogs: {page.dialogs.seen}')


def download_json(page, button):
    with page.expect_download() as info:
        page.locator(button).click()
    d = info.value
    return d.suggested_filename, json.loads(Path(d.path()).read_text(encoding='utf-8'))
