"""Every page and tab of the desktop UI in every size, theme and display setting (docs/ux/06 §4, 07 §8).

The pages are found in the sidebar and the tabs on the pages, so a new page is checked without a change here. For each
view:
  sizes      1280x800, 1024x700, 800x600 (the smallest window) and 640x400 (1280x800 at 200 % zoom): nothing is wider
             than the page, and no text is cut off
  axe        dark, light and high contrast (forced colours), with the target size rule: no serious or critical violation
  text       the spacing of WCAG 1.4.12: nothing is cut off
  keyboard   Tab reaches the controls; the focus is visible and nothing covers it
  structure  one h1, and no animation under reduced motion
All problems are collected and reported together. What the pages do is tested by desktop_frontend_smoke.py and
observe_ui_smoke.py.

Usage: python test/desktop_matrix.py <meshbridge-console.exe> <desktop/frontend/dist>
       [--part meshtastic|meshcore|other] [--screenshots <dir>]
       (the parts are independent and can run side by side)
"""
import argparse, json, re, sys, tempfile, time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e.desktop import DesktopApp, api, build_remotesim, call, start_remotesim, stop_remotesim, wait_for  # noqa: E402
from e2e.harness import REPO, Host, axe_source  # noqa: E402
from playwright.sync_api import expect, sync_playwright  # noqa: E402

AXE = axe_source()
FIXTURE = REPO / 'internal' / 'maps' / 'testdata' / 'test_fixture_1.pmtiles'
SIZES = ((1280, 800), (1024, 700), (800, 600), (640, 400))
APPLICATION_PAGES = ('Radios', 'Activity', 'Settings', 'Help')  # the same for every radio

# Elements that leave the page to the right although nothing around them scrolls, and text that is cut off without an
# ellipsis. Screen reader texts and the measuring copies of the tabs are no part of the picture.
LAYOUT = r'''() => {
  const found = [], root = document.querySelector('dialog[open]') ?? document.querySelector('.shell');
  const name = (e) => `${e.tagName.toLowerCase()}${e.classList.length ? '.' + [...e.classList].join('.') : ''} "${(e.textContent ?? '').trim().slice(0, 40)}"`;
  const scrolls = (e) => /auto|scroll/.test(getComputedStyle(e).overflowX) && e.scrollWidth > e.clientWidth;
  if (document.documentElement.scrollWidth > innerWidth) found.push(`the window scrolls sideways by ${document.documentElement.scrollWidth - innerWidth} px`);
  const content = document.querySelector('.shell-content');
  if (content.scrollWidth > content.clientWidth + 1) found.push(`the page scrolls sideways by ${content.scrollWidth - content.clientWidth} px`);
  for (const e of root.querySelectorAll('*')) {
    const s = getComputedStyle(e), r = e.getBoundingClientRect();
    if (!r.width || !r.height || s.visibility === 'hidden' || e.closest('[aria-hidden=true],.sr-only,.visually-hidden,svg,.maplibregl-map,option')) continue;
    if (s.clipPath !== 'none' || s.position === 'absolute' && r.width <= 1) continue;
    let own = false, scroller = false;
    for (const n of e.childNodes) own ||= n.nodeType === 3 && n.textContent.trim() !== '';
    for (let p = e.parentElement; p && p !== root; p = p.parentElement) scroller ||= p !== content && scrolls(p);
    if (own && !scroller && r.right > innerWidth + 1) found.push(`outside the window: ${name(e)}`);
    if (own && s.textOverflow !== 'ellipsis' && /hidden|clip/.test(s.overflow) && (e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 2))
      found.push(`cut off: ${name(e)}`);
    if (e.matches('button,[role=tab]') && e.scrollWidth > e.clientWidth + 2 && s.textOverflow !== 'ellipsis' && !e.querySelector('[class*=ellipsis],[class*=name]'))
      found.push(`text wider than its button: ${name(e)}`);
  }
  return found;
}'''

SPACING = '*{line-height:1.5!important;letter-spacing:.12em!important;word-spacing:.16em!important}p{margin-bottom:2em!important}'

# The focused element: its name, whether an outline shows the focus (on it, its label or the box drawn for it), and
# what lies above its middle.
FOCUS = r'''() => {
  const e = document.activeElement;
  if (!e || e === document.body) return null;
  const shown = (x) => { const s = x && getComputedStyle(x); return !!s && s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) >= 2; };
  const underlined = e.closest('.mb-palette__search') && getComputedStyle(e.closest('.mb-palette__search')).boxShadow !== 'none';
  const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + Math.min(r.height / 2, 200);
  const top = document.elementFromPoint(x, y), label = e.closest('label') ?? e.labels?.[0];
  const key = [...document.querySelectorAll('*')].indexOf(e);
  return {
    key, inside: !!e.closest(document.querySelector('dialog[open]') ? 'dialog' : document.querySelector('.mb-slideout') ? '.mb-slideout' : '.shell-content'), map: !!e.closest('.maplibregl-map'),
    name: `${e.tagName.toLowerCase()} "${(e.getAttribute('aria-label') ?? e.textContent ?? '').trim().slice(0, 40)}"`,
    visible: underlined || [e, e.parentElement, e.nextElementSibling, label].some(shown),
    covered: !!top && !e.contains(top) && !top.contains(e) && !label?.contains(top) ? top.className || top.tagName : '',
  };
}'''


# Buttons that mark the current entry only with what forced colours take away: they look like the ones beside them.
SAME = r'''() => {
  // What is painted behind the text: a transparent button shows what is below it.
  const ground = (e) => { const c = getComputedStyle(e).backgroundColor; return /, 0\)$/.test(c) && e.parentElement ? ground(e.parentElement) : c; };
  const look = (e) => { const s = getComputedStyle(e); return [ground(e), s.borderTopWidth, s.borderTopColor, s.outlineStyle].join(); };
  return [...document.querySelectorAll('button[aria-current],button[aria-pressed=true]')].filter((e) => e.getClientRects().length).flatMap((e) => {
    const list = e.closest('nav,ul,ol,[role=group]');
    const parts = getComputedStyle(e).forcedColorAdjust === 'none' ? [e, ...e.querySelectorAll('span')] : [];
    const system = (name) => { const d = document.body.appendChild(document.createElement('i')); d.style.color = name; const c = getComputedStyle(d).color; d.remove(); return c; };
    if (parts.some((p) => ground(p) !== system('Highlight') || getComputedStyle(p).color !== system('HighlightText')))
      return [`the current entry is not in the colours of a selection: "${e.textContent.trim().slice(0, 40)}"`];
    const other = [...(list?.querySelectorAll('button') ?? [])].find((o) => o.getClientRects().length && !o.matches('[aria-current],[aria-pressed=true]') && o.className === e.className);
    return other && look(other) === look(e) ? [`the current entry is not marked: "${e.textContent.trim().slice(0, 40)}"`] : [];
  });
}'''


class Matrix:
    def __init__(self, page, shots):
        self.page, self.shots, self.problems, self.views = page, shots, [], 0

    def view(self, name):
        """All checks of the page as it is."""
        page, problems = self.page, []
        self.views += 1
        started = time.time()
        note = lambda what, found: problems.extend(f'{name}, {what}: {f}' for f in dict.fromkeys(found))
        page.wait_for_timeout(150)
        heads = page.locator('h1:visible').count()
        if heads != 1: note('structure', [f'{heads} main headings'])
        for width, height in SIZES:
            page.set_viewport_size({'width': width, 'height': height})
            page.wait_for_timeout(120)  # tabs and lists measure themselves again
            note(f'{width}x{height}', page.evaluate(LAYOUT))
            self.shot(name, f'{width}')
        page.set_viewport_size({'width': 1280, 'height': 800})
        # A constructed style sheet: the Content Security Policy of the app refuses a style element.
        page.evaluate('(css) => { const s = new CSSStyleSheet(); s.replaceSync(css); document.adoptedStyleSheets = [s]; }', SPACING)
        page.wait_for_timeout(120)
        note('text spacing', page.evaluate(LAYOUT))
        page.evaluate('() => { document.adoptedStyleSheets = []; }')
        for scheme in ('light', 'dark'):
            page.emulate_media(color_scheme=scheme, reduced_motion='reduce')
            expect(page.locator('html')).to_have_attribute('data-theme', scheme)
            note(f'axe {scheme}', self.axe())
            if scheme == 'light': self.shot(name, 'light')
        moving = page.evaluate("document.getAnimations().filter((a) => a.playState === 'running').length")
        if moving: note('reduced motion', [f'{moving} animations run'])
        page.emulate_media(color_scheme='dark', reduced_motion='reduce', forced_colors='active')
        note('axe high contrast', self.axe(contrast=False))
        note('high contrast', page.evaluate(SAME))
        self.shot(name, 'contrast')
        page.emulate_media(color_scheme='dark', reduced_motion='reduce', forced_colors='none')
        for width, height in (SIZES[0], SIZES[2]):
            page.set_viewport_size({'width': width, 'height': height})
            note(f'keyboard at {width}x{height}', self.walk())
        page.set_viewport_size({'width': 1280, 'height': 800})
        self.problems += problems
        print(f'{"ok  " if not problems else "FAIL"} {name} ({time.time() - started:.1f} s)', flush=True)

    def axe(self, contrast=True):
        """With forced colours the system chooses the colours, but axe 4.14 computes the contrast from those of the style
        sheet (a primary button is painted white on black and reported as unreadable), so that rule is left out."""
        if not self.page.evaluate('() => !!window.axe'): self.page.evaluate(AXE)
        return self.page.evaluate('''(contrast) => axe.run(document, {rules: {'target-size': {enabled: true}, 'color-contrast': {enabled: contrast}}}).then((r) => r.violations
          .filter((v) => ['serious', 'critical'].includes(v.impact)).map((v) => v.id + ': ' + v.nodes.map((n) => n.target.join(' ')).join(', ')))''', contrast)

    def walk(self):
        """Tab from the start of the page, or of what is open above it, to its end, or through the first 40 controls."""
        page, found, seen = self.page, [], set()
        page.evaluate('''() => { const c = document.querySelector('dialog[open]') ?? document.querySelector('.mb-slideout') ?? document.querySelector('.shell-content');
          c.scrollTop = 0; const had = c.hasAttribute('tabindex'); if (!had) c.tabIndex = -1; c.focus(); if (!had) c.addEventListener('blur', () => c.removeAttribute('tabindex'), {once: true}); }''')
        for _ in range(40):
            page.keyboard.press('Tab')
            at = page.evaluate(FOCUS)
            if not at or not at['inside'] or at['key'] in seen: break
            seen.add(at['key'])
            if not at['visible']: found.append(f'no visible focus: {at["name"]}')
            if at['covered'] and not at['map']: found.append(f'focus covered by {at["covered"]}: {at["name"]}')
        return found

    def shot(self, name, kind):
        if self.shots: self.page.screenshot(path=str(self.shots / f'{re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-")}--{kind}.png'))

    def pages(self, radio, skip=()):
        """Every page of the sidebar with every tab."""
        nav = self.page.get_by_role('navigation', name='Pages')
        names = [n for n in nav.get_by_role('button').evaluate_all("(b) => b.map((e) => e.querySelector('span')?.textContent.trim() ?? e.textContent.trim())") if n not in skip]
        assert len(names) >= 2, names
        for name in names:
            nav.get_by_role('button', name=re.compile('^' + re.escape(name))).click()
            expect(self.page.get_by_role('heading', level=1)).to_be_visible()
            self.tabs(f'{radio} {name}')

    def tabs(self, name, label=None):
        self.settle()  # some tabs exist only once the radio has answered
        lists = self.page.get_by_role('tablist') if label is None else self.page.get_by_role('tablist', name=label)
        labels = lists.first.get_by_role('tab').evaluate_all("(t) => t.map((e) => e.id)") if lists.count() else []
        if not labels: return self.view(name)
        for tab in labels:
            t = self.page.locator('#' + tab)
            t.click(); expect(t).to_have_attribute('aria-selected', 'true')
            self.settle()
            self.view(f'{name} / {t.locator(".mb-tabs__label").first.text_content()}')

    def settle(self):
        self.page.wait_for_timeout(300)
        wait_for('the page to load', lambda: not self.page.locator('.shell-content .mb-skeleton:visible').count(), 20, self.page)


def connect(host, radio, protocol, address=None):
    """A connected, synchronized simulator."""
    if radio != 'default': post(host, 'radios/add', 'default', {'id': radio})
    post(host, 'connect', radio, {'kind': 'simulator', 'address': address or radio, 'baud': 115200, 'protocol': protocol, 'auto': False})
    wait_for(radio, lambda: next(r for r in api(host, 'radios') if r['id'] == radio)['ready'])


def post(host, route, radio, body):
    status, data = call(host, 'POST', route, radio, json.dumps(body))
    assert status == 200, (route, status, data)


def switch(page, radio):
    page.locator('.shell-switcher-trigger').click()
    page.get_by_role('listbox', name='Radio sessions').locator(f'[data-radio="{radio}"]').click()
    expect(page.locator('.shell-switcher-trigger .shell-switcher-name')).to_have_text(radio)


def go(page, name):
    page.get_by_role('navigation', name='Pages').get_by_role('button', name=name, exact=True).click()


def meshtastic(m, host, app, browser, tmp):
    """All pages of a Meshtastic radio, those of the application, and what opens above them."""
    page = m.page
    status, _ = call(host, 'POST', 'maps/import?name=Test%20map', raw=FIXTURE.read_bytes(), content_type='application/octet-stream')
    assert status == 200
    connect(host, 'base', 'meshtastic'); page.reload(); expect(page.locator('.shell-switcher-trigger')).to_be_visible()
    # The first Tab stop of the window leads past the sidebar (WCAG 2.4.1).
    page.keyboard.press('Tab')
    skip = page.get_by_role('link', name='Skip to content'); expect(skip).to_be_focused(); expect(skip).to_be_in_viewport()
    page.keyboard.press('Enter'); expect(page.get_by_role('main')).to_be_focused(); expect(skip).not_to_be_in_viewport()
    switch(page, 'base'); wait_for('nodes', lambda: len(api(host, 'observe/nodes', 'base')) > 2, page=page)
    m.pages('Meshtastic')
    page.keyboard.press('Control+k'); expect(page.get_by_role('dialog')).to_be_visible(); m.view('Command palette'); page.keyboard.press('Escape')
    go(page, 'Configuration'); page.get_by_role('tab', name='Radio', exact=True).click()
    hops = page.get_by_label('Hop limit', exact=True); hops.fill('5'); page.get_by_role('button', name='Review and apply').click()
    expect(page.get_by_role('dialog')).to_be_visible(); m.view('Review of a change'); page.keyboard.press('Escape')
    expect(page.get_by_role('dialog')).to_have_count(0); m.view('Configuration with a change')


def meshcore(m, host, app, browser, tmp):
    """All pages of a MeshCore radio, the details of a contact, and a question."""
    page = m.page
    connect(host, 'core', 'meshcore'); page.reload(); switch(page, 'core')
    go(page, 'Nodes & map'); expect(page.get_by_role('tab', name='Contacts')).to_be_visible()
    m.pages('MeshCore', APPLICATION_PAGES)
    go(page, 'Nodes & map'); page.get_by_role('tab', name='Contacts').click()
    page.get_by_role('button', name='Details of Demo peer').click(); slide = page.locator('.mb-slideout')
    expect(slide.get_by_text('Reading…')).to_have_count(0); m.view('Contact details')
    slide.get_by_role('button', name='Reset route').click(); expect(page.get_by_role('dialog')).to_be_visible(); m.view('Question before an action')
    page.keyboard.press('Escape')


def other(m, host, app, browser, tmp):
    """The first start, a radio without a connection, a raw console, and the administration of a remote node."""
    page = m.page
    m.pages('Not connected', APPLICATION_PAGES)
    first = Matrix(app.open(browser, preferences='{}'), m.shots); first.view('First start')
    first.page.get_by_role('button', name='Connect a radio', exact=True).click(); first.view('Setup, finding the radio'); first.page.context.close()
    m.problems += first.problems; m.views += first.views
    connect(host, 'default', 'raw', 'raw'); m.pages('Raw console', APPLICATION_PAGES)
    remote = start_remotesim(build_remotesim(tmp), host)
    try:
        page.reload(); switch(page, 'remote'); go(page, 'Nodes & map'); page.get_by_role('tab', name='Contacts').click()
        page.get_by_role('button', name='Details of Sim repeater').click(); page.get_by_role('button', name='Administer this node').click()
        node = page.locator('.remote .mb-panel'); m.view('Remote node, login')
        node.get_by_label('Password', exact=True).fill('sim-admin'); node.get_by_role('button', name='Log in', exact=True).click()
        expect(node.get_by_text('Logged in to Sim repeater as admin.')).to_be_visible(timeout=60000)
        node.get_by_role('button', name='Ask for status').click(); expect(node.get_by_text('Running for')).to_be_visible(timeout=60000)
        m.tabs('Remote node', 'Sim repeater administration')
    finally:
        stop_remotesim(remote)


PARTS = {'meshtastic': meshtastic, 'meshcore': meshcore, 'other': other}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('exe', type=Path); ap.add_argument('assets', type=Path)
    ap.add_argument('--part', choices=PARTS, help='only these views; the parts can run side by side')
    ap.add_argument('--screenshots', type=Path, help='folder for a picture of every view in every size and theme')
    a = ap.parse_args()
    if a.screenshots: a.screenshots.mkdir(parents=True, exist_ok=True)
    problems, views = [], 0
    with sync_playwright() as pw, tempfile.TemporaryDirectory() as tmp:
        browser = pw.chromium.launch()
        for part in [a.part] if a.part else PARTS:
            host = Host(a.exe.resolve(), Path(tmp) / part, []).start(); app = DesktopApp(host, a.assets.resolve())
            try:
                page = app.open(browser, viewport={'width': 1280, 'height': 800}, color_scheme='dark', reduced_motion='reduce')
                m = Matrix(page, a.screenshots)
                PARTS[part](m, host, app, browser, tmp)
                problems += m.problems; views += m.views
                app.assert_clean(); page.context.close()
            finally:
                app.close(); host.stop()
        browser.close()
    if problems:
        print(f'\n{len(problems)} problems:'); print('\n'.join(problems)); sys.exit(1)
    print(f'Desktop UI matrix{" (" + a.part + ")" if a.part else ""}: {views} views in 4 sizes, 2 themes and high contrast: PASS')


if __name__ == '__main__':
    main()
