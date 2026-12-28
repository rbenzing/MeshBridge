"""Design-system component tests on the development gallery (docs/ux/07-implementation-plan.md §8.2).

Builds nothing: run `npm run gallery` in desktop/frontend first. The gallery renders every component of
desktop/frontend/src/ui in every state with fixed data; this suite drives it in Chromium (Playwright) and checks
the keyboard behaviour and ARIA patterns of docs/ux/04-design-system.md §5, axe-core 4.14.1 (vendored, pinned) in
the dark and light themes with the open states (menus, dialogs, palette, slide-out), reduced motion, and takes
screenshots of every section in both themes at 1280x800 and 1024x700.

Usage: python test/desktop_components.py <desktop/frontend/dist-gallery> [--screenshots DIR]
"""
import argparse, functools, http.server, re, sys, threading, time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e.harness import AXE_VERSION, axe_source  # noqa: E402
from playwright.sync_api import sync_playwright, expect  # noqa: E402

sys.stdout.reconfigure(encoding='utf-8')
AXE = axe_source()
SIZES = [(1280, 800), (1024, 700)]
CHECKS = []


def passed(name):
    CHECKS.append(name)
    print('ok  ', name, flush=True)


SETTLE = '() => Promise.all(document.getAnimations().filter(a => a.effect?.getTiming().iterations !== Infinity).map(a => a.finished.catch(() => {})))'


def settle(page):
    """Wait for entry animations (dialog fade, menu and slide-out motion) to finish; spinners loop forever."""
    page.evaluate(SETTLE)


def shot(page, path):
    settle(page); page.screenshot(path=str(path))


def run_axe(page, view, root='document'):
    """WCAG 2.0/2.1/2.2 A and AA rules: serious or critical violations fail; best-practice results are reported."""
    if not page.evaluate('() => !!window.axe'):
        page.evaluate(AXE)
    assert page.evaluate('() => axe.version') == AXE_VERSION
    settle(page)  # colours are measured at rest
    result = page.evaluate('''root => axe.run(root === 'document' ? document : document.querySelector(root),
        {runOnly: {type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice']}}).then(r => r.violations.map(v => ({
        id: v.id, impact: v.impact, bp: v.tags.includes('best-practice') && !v.tags.some(t => t.startsWith('wcag')),
        nodes: v.nodes.slice(0, 6).map(n => n.target.join(' '))})))''', root)
    blocking = [v for v in result if v['impact'] in ('serious', 'critical') and not v['bp']]
    other = [f"{v['id']}({v['impact']}{', best-practice' if v['bp'] else ''})x{len(v['nodes'])}" for v in result if v not in blocking]
    assert not blocking, (view, blocking)
    print(f'axe {AXE_VERSION}: no serious/critical WCAG violations in {view}' + (f'; reported: {", ".join(other)}' if other else ''), flush=True)


def sec(page, name):
    return page.locator(f'[data-component="{name}"]')


def focused_text(page):
    return page.evaluate('() => (document.activeElement?.getAttribute("aria-label") || document.activeElement?.textContent || "").trim()')


# --- component checks (one theme, 1280x800) --------------------------------------------------------------

def check_buttons(page):
    s = sec(page, 'button')
    off = s.get_by_role('button', name='Unavailable').first
    expect(off).to_have_attribute('aria-disabled', 'true')
    off.focus(); expect(off).to_be_focused()
    desc = off.get_attribute('aria-describedby'); assert desc and page.locator(f'[id="{desc}"]').inner_text() == 'Connect the radio first.'
    expect(page.locator(f'[id="{desc}"]')).to_be_visible()  # keyboard focus shows the reason at once
    page.keyboard.press('Escape'); expect(page.locator(f'[id="{desc}"]')).to_be_hidden()
    expect(s.get_by_role('button', name='Applying').first).to_have_attribute('aria-busy', 'true')
    for b in s.get_by_role('button').all():
        box = b.bounding_box(); assert box['height'] >= 24, ('target size', b.inner_text(), box)
    passed('Button: disabled stays focusable with its reason (aria-disabled, describedby, tooltip; Esc hides); busy; ≥24 px')


def check_icon_buttons(page):
    s = sec(page, 'icon-button')
    b = s.get_by_role('button', name='Read again', exact=True)
    assert b.get_attribute('aria-describedby') is None
    b.focus(); tip = s.get_by_role('tooltip').filter(has_text='Read again').first
    expect(tip).to_be_visible(); page.keyboard.press('Escape'); expect(tip).to_be_hidden()
    page.mouse.move(0, 0); b.hover(); page.wait_for_timeout(200); assert not tip.is_visible(), 'tooltip appeared before 500 ms'
    expect(tip).to_be_visible(timeout=2000)
    for x in s.get_by_role('button').all():
        box = x.bounding_box(); assert box['width'] >= 24 and box['height'] >= 24, box
    passed('IconButton/Tooltip: aria-label = tooltip text; immediate on keyboard focus, 500 ms on hover, Esc dismisses')


def open_menu_with(page, trigger, key):
    trigger.focus(); page.keyboard.press(key)
    menu = page.get_by_role('menu'); expect(menu).to_be_visible(); return menu


def check_menu(page):
    s = sec(page, 'menu'); trig = s.get_by_role('button', name='Actions for Demo peer')
    expect(trig).to_have_attribute('aria-haspopup', 'menu'); expect(trig).to_have_attribute('aria-expanded', 'false')
    menu = open_menu_with(page, trig, 'Enter')
    expect(trig).to_have_attribute('aria-expanded', 'true'); assert trig.get_attribute('aria-controls') == menu.get_attribute('id')
    expect(menu.get_by_role('menuitem', name=re.compile('^Read again'))).to_be_focused()
    page.keyboard.press('ArrowDown'); expect(menu.get_by_role('menuitem', name=re.compile('^Copy node ID'))).to_be_focused()
    page.keyboard.press('End'); expect(menu.get_by_role('menuitem', name=re.compile('^Delete stored'))).to_be_focused()
    page.keyboard.press('ArrowDown'); expect(menu.get_by_role('menuitem', name=re.compile('^Read again'))).to_be_focused()  # wraps
    page.keyboard.press('ArrowUp'); expect(menu.get_by_role('menuitem', name=re.compile('^Delete stored'))).to_be_focused()
    page.keyboard.press('Home'); page.keyboard.press('t'); expect(menu.get_by_role('menuitem', name=re.compile('^Traceroute'))).to_be_focused()
    expect(menu.get_by_role('menuitem', name=re.compile('^Traceroute'))).to_have_attribute('aria-disabled', 'true')
    page.keyboard.press('Enter'); expect(menu).to_be_visible()  # disabled item does not run
    expect(menu.get_by_role('separator')).to_have_count(1)
    page.keyboard.press('Escape'); expect(page.get_by_role('menu')).to_have_count(0); expect(trig).to_be_focused()
    menu = open_menu_with(page, trig, 'ArrowUp'); expect(menu.get_by_role('menuitem', name=re.compile('^Delete stored'))).to_be_focused()
    page.keyboard.press('Home'); page.keyboard.press('ArrowDown'); page.keyboard.press('Enter')
    expect(page.get_by_role('menu')).to_have_count(0); expect(trig).to_be_focused(); expect(page.get_by_test_id('menu-result')).to_have_text('Chosen: Copy node ID')
    menu = open_menu_with(page, s.get_by_role('button', name='Export'), 'Space'); page.keyboard.press('Tab'); expect(page.get_by_role('menu')).to_have_count(0)
    trig.click(); expect(page.get_by_role('menu')).to_be_visible(); page.mouse.click(5, 5); expect(page.get_by_role('menu')).to_have_count(0)
    passed('Menu: Enter/Space/Down open on the first item, Up on the last; arrows wrap; Home/End; type-ahead; disabled item inert; Enter runs; Esc returns focus; Tab and outside click close')


def check_split_button(page):
    s = sec(page, 'split-button')
    s.get_by_role('button', name='Send', exact=True).first.click(); expect(page.get_by_test_id('split-result')).to_have_text('Chosen: Send')
    chevron = s.get_by_role('button', name='More send options').first
    menu = open_menu_with(page, chevron, 'ArrowDown'); page.keyboard.press('Enter')
    expect(page.get_by_test_id('split-result')).to_have_text('Chosen: Save to outbox instead'); expect(chevron).to_be_focused()
    passed('SplitButton: main action plus a menu button of alternatives')


def check_context_menu(page):
    s = sec(page, 'context-menu'); row = page.get_by_test_id('context-target')
    row.focus(); page.keyboard.press('Shift+F10')
    menu = page.get_by_role('menu', name='Actions for Demo peer'); expect(menu).to_be_visible()
    expect(menu.get_by_role('menuitem').first).to_be_focused(); page.keyboard.press('Escape'); expect(row).to_be_focused()
    row.focus(); page.keyboard.press('ContextMenu'); expect(menu).to_be_visible(); page.keyboard.press('ArrowDown'); page.keyboard.press('Enter')
    expect(page.get_by_test_id('context-result')).to_have_text('Chosen: Send a message')
    box = row.bounding_box(); page.mouse.click(box['x'] + 30, box['y'] + 10, button='right'); expect(menu).to_be_visible()
    page.wait_for_timeout(250); mb = menu.bounding_box(); assert abs(mb['x'] - (box['x'] + 30)) < 2 and abs(mb['y'] - (box['y'] + 10)) < 2, (mb, box)
    page.keyboard.press('Escape'); expect(menu).to_have_count(0)
    passed('ContextMenu: Shift+F10, Menu key and right-click (at the pointer); Esc returns focus')


def check_fields(page):
    s = sec(page, 'text-field')
    over = s.get_by_label('Long name').nth(1)
    expect(over).to_have_attribute('aria-invalid', 'true'); assert 'bytes' in page.locator(f'[id="{over.get_attribute("aria-describedby").split()[-1]}"]').inner_text()
    ok = s.get_by_label('Long name').first; ok.fill('é' * 20)
    expect(s.get_by_text('40 / 39 bytes').first).to_be_visible(); expect(ok).to_have_attribute('aria-invalid', 'true')
    expect(s.get_by_text('Over the limit of 39 bytes')).to_have_count(1)
    ok.fill('Base station'); expect(ok).not_to_have_attribute('aria-invalid', 'true')
    bad = s.get_by_label('Radio session ID'); expect(bad).to_have_attribute('aria-invalid', 'true')
    assert 'Use letters' in ' '.join(page.locator(f'[id="{i}"]').inner_text() for i in bad.get_attribute('aria-describedby').split())
    locked = s.get_by_label('Short name'); expect(locked).to_have_attribute('aria-disabled', 'true'); expect(locked).to_have_attribute('readonly', '')
    locked.focus(); expect(locked).to_be_focused()
    n = sec(page, 'number-field').get_by_label('Hop limit'); n.focus()
    page.keyboard.press('ArrowUp'); expect(n).to_have_value('4'); page.keyboard.press('Shift+ArrowUp'); expect(n).to_have_value('7')
    page.keyboard.press('Shift+ArrowDown'); expect(n).to_have_value('1'); expect(n).to_have_attribute('inputmode', 'numeric')
    secret = sec(page, 'secret-field'); pw = secret.get_by_label('Backup passphrase'); show = secret.get_by_role('button', name='Show').nth(1)
    expect(pw).to_have_attribute('type', 'password'); expect(pw).to_have_attribute('autocomplete', 'new-password'); expect(show).to_have_attribute('aria-pressed', 'false')
    show.click(); expect(pw).to_have_attribute('type', 'text'); expect(show).to_have_attribute('aria-pressed', 'true'); show.click()
    expect(secret.get_by_label('Remote password')).to_have_attribute('autocomplete', 'off')
    passed('Text, number and secret fields: labels, byte counter crossing the limit, invalid/disabled semantics, Up/Down stepping, Show toggle')


def check_choices(page):
    c = sec(page, 'checkbox'); box = c.get_by_label('Reconnect automatically'); box.focus(); page.keyboard.press('Space'); expect(box).to_be_checked()
    locked = c.get_by_label('Share location in adverts'); locked.focus(); page.keyboard.press('Space'); expect(locked).not_to_be_checked()
    expect(locked).to_have_attribute('aria-disabled', 'true'); h = c.locator('label.mb-checkbox', has_text='Share location in adverts').bounding_box(); assert h['height'] >= 24, h
    r = sec(page, 'radio-group'); usb = r.get_by_label('USB'); usb.focus(); page.keyboard.press('ArrowDown'); expect(r.get_by_label('Bluetooth')).to_be_checked()
    expect(r.get_by_role('group', name='Connection type')).to_have_count(1)
    g = sec(page, 'segmented'); g.get_by_label('System').focus(); page.keyboard.press('ArrowRight'); expect(g.get_by_label('Light')).to_be_checked()
    sel = sec(page, 'select'); locked = sel.get_by_label('Baud'); locked.focus(); page.keyboard.press('ArrowDown'); expect(locked).to_have_value('115200')
    sw = sec(page, 'switch'); notif = sw.get_by_role('switch', name='Native notifications'); expect(notif).to_have_attribute('aria-checked', 'true')
    notif.focus(); page.keyboard.press('Space'); expect(notif).to_have_attribute('aria-checked', 'false')
    off = sw.get_by_role('switch', name='Client repeat'); off.focus(); page.keyboard.press('Space'); expect(off).to_have_attribute('aria-checked', 'false')
    passed('Checkbox, radio group, segmented, select, switch: native keys, role="switch" aria-checked, disabled ones keep their value')


def check_combobox(page):
    s = sec(page, 'combobox'); box = s.get_by_role('combobox', name='To')
    expect(box).to_have_attribute('aria-expanded', 'false'); box.focus(); page.keyboard.press('ArrowDown')
    expect(box).to_have_attribute('aria-expanded', 'true'); lb = page.get_by_role('listbox', name='Recipients'); expect(lb).to_be_visible()
    assert box.get_attribute('aria-controls') == lb.get_attribute('id')
    page.keyboard.press('ArrowDown'); active = box.get_attribute('aria-activedescendant'); expect(page.locator(f'[id="{active}"]')).to_contain_text('Demo peer')
    page.keyboard.press('Escape'); expect(box).to_have_attribute('aria-expanded', 'false')
    box.fill('dem'); page.keyboard.press('Tab'); expect(box).to_have_value('')  # closing without a choice shows the value again
    box.focus(); box.fill('dist'); expect(lb.get_by_role('option')).to_have_count(1); page.keyboard.press('Enter')
    expect(page.get_by_test_id('combobox-result')).to_have_text('Selected: !0d15ea5e'); expect(box).to_have_value('Distant node')
    page.keyboard.press('Escape'); expect(box).to_have_value(''); expect(page.get_by_test_id('combobox-result')).to_have_text('Nothing selected.')
    passed('Combobox: Down opens, aria-activedescendant moves, typing filters, Enter selects, Esc closes then clears')


def check_search(page):
    s = sec(page, 'search-field'); box = s.get_by_role('searchbox', name='Search settings')
    expect(s.get_by_role('search')).to_have_count(1); expect(s.locator('kbd').first).to_be_visible()
    box.fill('limit'); expect(page.get_by_test_id('search-result')).to_contain_text('“limit”')
    expect(s.get_by_text('1 setting match')).to_be_visible(); assert box.get_attribute('aria-describedby')
    expect(s.locator('.mb-search-field__hint')).to_have_count(0)
    page.keyboard.press('Enter'); expect(page.get_by_test_id('search-result')).to_contain_text('Enter pressed 1 time')
    page.keyboard.press('Escape'); expect(box).to_have_value(''); expect(box).to_be_focused()
    page.keyboard.press('Escape'); expect(box).not_to_be_focused()
    passed('SearchField: role=search, debounced filtering, count as description, Enter next, Esc clears then blurs')


def check_settings(page):
    s = sec(page, 'settings-row')
    hop = s.get_by_label('Hop limit', exact=True); expect(hop).to_have_attribute('aria-invalid', 'true')
    described = ' '.join(page.locator(f'[id="{i}"]').inner_text() for i in hop.get_attribute('aria-describedby').split())
    assert '1–7' in described and 'Hop limit must be 1–7.' in described, described
    preset = s.get_by_label('Modem preset', exact=True)
    described = ' '.join(page.locator(f'[id="{i}"]').text_content() for i in preset.get_attribute('aria-describedby').split())
    assert 'Changed from Long Fast' in described, described
    expect(s.get_by_text('Was: Long Fast')).to_be_visible()
    # Info button (04 §5.25a): help lives in a toggletip, so the row is one line; the description stays in describedby.
    assert 'Speed and range' in described, described
    expect(s.get_by_text('Speed and range of the radio link.')).to_be_hidden()
    info = s.get_by_role('button', name='About Modem preset', exact=True); expect(info).to_have_attribute('aria-expanded', 'false')
    tip = page.locator(f'[id="{info.get_attribute("aria-controls")}"]'); expect(tip).to_have_attribute('aria-live', 'polite')
    info.focus(); page.keyboard.press('Enter')
    expect(info).to_be_focused(); expect(info).to_have_attribute('aria-expanded', 'true')  # focus stays on the button
    expect(tip).to_be_visible(); expect(tip).to_contain_text('Speed and range of the radio link.'); expect(tip).to_contain_text('Affects: Bandwidth')
    assert tip.evaluate('e => getComputedStyle(e).userSelect') != 'none'
    assert tip.evaluate('e => e.getBoundingClientRect().width') <= 360
    run_axe(page, f'info button popover ({page.locator("html").get_attribute("data-theme")})')
    page.keyboard.press('Escape'); expect(tip).to_be_hidden(); expect(info).to_be_focused(); expect(info).to_have_attribute('aria-expanded', 'false')
    page.keyboard.press('Space'); expect(tip).to_be_visible(); page.keyboard.press('Space'); expect(tip).to_be_hidden()  # a second activation closes it
    info.click(); expect(tip).to_be_visible(); s.get_by_role('heading').first.click(); expect(tip).to_be_hidden()  # so does a click outside
    expect(s.get_by_role('button', name='More')).to_have_count(0)
    smart = s.get_by_label('Smart position interval', exact=True); expect(smart).to_have_attribute('aria-disabled', 'true')
    expect(s.get_by_text('Available when GPS is on.')).to_be_visible()  # a disabled reason is never behind the button
    assert 'Available when GPS is on.' in ' '.join(page.locator(f'[id="{i}"]').inner_text() for i in smart.get_attribute('aria-describedby').split())
    s.get_by_role('switch', name='GPS').click(); expect(smart).not_to_have_attribute('aria-disabled', 'true')
    expect(s.get_by_role('region', name='LoRa')).to_have_count(1)
    toggle = s.get_by_role('button', name='Show 2 advanced settings')
    expect(toggle).to_have_attribute('aria-expanded', 'false'); toggle.click()
    expect(s.get_by_role('button', name='Hide advanced settings')).to_have_attribute('aria-expanded', 'true')
    expect(s.get_by_label('Channel number', exact=True)).to_be_visible(); s.get_by_role('button', name='Hide advanced settings').click()
    expect(s.get_by_label('Channel number', exact=True)).to_have_count(0)
    forced = s.get_by_role('button', name='Advanced settings shown because one has unsaved changes')
    expect(forced).to_have_attribute('aria-expanded', 'true'); expect(forced).to_have_attribute('aria-disabled', 'true')
    forced.click(force=True); expect(s.get_by_label('Frequency offset', exact=True)).to_be_visible()  # cannot be collapsed while forced
    expect(s.locator('[aria-busy=true]')).to_have_count(1)
    passed('SettingsRow/Panel/Disclosure: label for control; description, "Changed from" and error in describedby; info button toggletip; visible dependency reason; disclosure aria-expanded; forced open')


def check_tabs(page):
    s = sec(page, 'tabs'); lst = s.get_by_role('tablist', name='Configuration sections')
    radio = lst.get_by_role('tab', name='Radio, unsaved changes'); expect(radio).to_have_attribute('aria-selected', 'true')
    panel = s.locator(f'[id="{radio.get_attribute("aria-controls")}"]'); expect(panel).to_have_attribute('role', 'tabpanel')
    assert panel.get_attribute('aria-labelledby') == radio.get_attribute('id')
    radio.focus(); page.keyboard.press('ArrowRight'); expect(lst.get_by_role('tab', name='Channels')).to_be_focused()
    expect(lst.get_by_role('tab', name='Channels')).to_have_attribute('aria-selected', 'true')
    page.keyboard.press('Home'); expect(lst.get_by_role('tab', name='General')).to_be_focused()
    page.keyboard.press('ArrowLeft'); last = lst.get_by_role('tab').last; expect(last).to_be_focused(); expect(last).to_have_attribute('aria-selected', 'true')
    page.keyboard.press('Home'); page.keyboard.press('Control+Tab'); expect(lst.get_by_role('tab', name='Radio, unsaved changes')).to_have_attribute('aria-selected', 'true')
    page.keyboard.press('Control+Shift+Tab'); expect(lst.get_by_role('tab', name='General')).to_have_attribute('aria-selected', 'true')
    assert lst.get_by_role('tab').evaluate_all('ts => ts.filter(t => t.tabIndex === 0).length') == 1
    narrow = s.get_by_role('tablist', name='Narrow sections'); n = narrow.get_by_role('tab').count(); assert 1 <= n < 7, n
    more = s.get_by_role('button', name='More', exact=True).last; more.click()
    item = page.get_by_role('menuitem').last; label = item.inner_text(); item.click()
    chosen = narrow.get_by_role('tab', name=re.compile('^' + re.escape(label.split(' (')[0])))
    expect(chosen).to_have_attribute('aria-selected', 'true'); expect(chosen).to_be_focused()  # focus follows into the row
    passed(f'Tabs: automatic activation with Left/Right/Home/End, Ctrl+Tab, roving tabindex, dirty marker in the name, {7 - n} tab(s) in the More menu when narrow')


def check_breadcrumb_banner_table(page):
    nav = sec(page, 'breadcrumb').get_by_role('navigation', name='Breadcrumb').first
    expect(nav.locator('[aria-current=page]')).to_have_text('Radio'); expect(nav.locator('li [aria-hidden=true]')).to_have_count(2)
    longc = sec(page, 'breadcrumb').get_by_role('link', name=re.compile('^Hilltop repeater'))
    assert len(longc.inner_text()) == 24 and longc.inner_text().endswith('…')
    nav.get_by_role('link', name='Configuration').focus(); page.keyboard.press('Tab'); expect(longc).to_be_focused()  # keyboard focus
    expect(sec(page, 'breadcrumb').get_by_role('tooltip').filter(has_text='Hilltop repeater at the north ridge station')).to_be_visible()
    b = sec(page, 'banner'); expect(b.get_by_role('alert')).to_have_count(1); expect(b.get_by_role('alert')).to_contain_text('Factory reset erases')
    b.get_by_role('button', name='Dismiss').click(); expect(b.get_by_text('Info banner dismissed.')).to_be_visible()
    t = sec(page, 'table').get_by_role('table', name='Nodes heard by Base station'); head = t.get_by_role('columnheader', name=re.compile('^SNR'))
    expect(head).to_have_attribute('aria-sort', 'descending'); head.get_by_role('button').click(); expect(head).to_have_attribute('aria-sort', 'ascending')
    expect(t.get_by_role('columnheader', name=re.compile('^Name'))).to_have_attribute('aria-sort', 'none')
    expect(t.get_by_role('rowheader', name='Demo peer')).to_have_count(1); expect(t.locator('caption').first).to_have_text('Nodes heard by Base station')
    t.get_by_role('button', name='Open Distant node').click(); expect(t.get_by_role('row', name=re.compile('Distant node'))).to_have_attribute('data-selected', 'true')
    passed('Breadcrumb (aria-current, separators hidden, 24-character truncation with tooltip), Banner roles and dismiss, Table (caption, th scope, aria-sort)')


def check_listbox(page):
    s = sec(page, 'listbox'); lb = s.get_by_role('listbox', name='Conversations')
    first = lb.get_by_role('option', name=re.compile('^Primary channel ?, 3 unread')); expect(first).to_have_attribute('aria-selected', 'true')
    first.focus(); page.keyboard.press('ArrowDown'); expect(lb.get_by_role('option', name=re.compile('^Demo peer'))).to_be_focused()
    expect(lb.get_by_role('option', name=re.compile('^Demo peer'))).to_have_attribute('aria-selected', 'true')
    page.keyboard.press('End'); expect(lb.get_by_role('option', name=re.compile('^Offline node'))).to_be_focused()
    page.keyboard.press('Home'); page.keyboard.press('d'); expect(lb.get_by_role('option', name=re.compile('^Demo peer'))).to_be_focused()
    page.keyboard.press('d'); expect(lb.get_by_role('option', name=re.compile('^Distant node ?, 1 unread'))).to_be_focused()
    assert lb.get_by_role('option').evaluate_all('os => os.filter(o => o.tabIndex === 0).length') == 1
    passed('Listbox: roving focus with Up/Down/Home/End and type-ahead; unread count in the option name')


def check_dialogs(page, shots=None, theme=''):
    s = sec(page, 'dialogs'); result = page.get_by_test_id('dialog-result')
    opener = s.get_by_role('button', name='Dialog…'); opener.click()
    d = page.get_by_role('dialog', name='Rename radio session'); expect(d).to_be_visible(); expect(d.get_by_label('Session name')).to_be_focused()
    page.keyboard.press('Tab'); page.keyboard.press('Tab'); expect(d.get_by_role('button', name='Rename')).to_be_focused()
    page.keyboard.press('Tab'); expect(d.get_by_label('Session name')).to_be_focused()  # Tab cycles inside
    page.keyboard.press('Shift+Tab'); expect(d.get_by_role('button', name='Rename')).to_be_focused()
    assert page.evaluate('() => document.querySelector("dialog[open]").matches(":modal")')
    page.keyboard.press('Escape'); expect(d).to_have_count(0); expect(opener).to_be_focused(); expect(result).to_have_text('Result: cancelled')
    opener = s.get_by_role('button', name='Release message…'); opener.click()
    d = page.get_by_role('dialog', name='Release this message to the radio?'); expect(d.get_by_role('button', name='Cancel')).to_be_focused()
    expect(d).to_have_attribute('aria-describedby', re.compile('.'))
    assert 'cannot be recalled' in page.locator(f'[id="{d.get_attribute("aria-describedby")}"]').inner_text()
    if shots: shot(page, shots / f'open-confirm-{theme}.png')
    run_axe(page, f'confirmation dialog ({theme})')
    page.keyboard.press('Enter'); expect(d).to_have_count(0); expect(result).to_have_text('Result: cancelled'); expect(opener).to_be_focused()
    opener.click(); page.get_by_role('dialog').get_by_role('button', name='Release').click(); expect(result).to_have_text('Result: released')
    s.get_by_role('button', name='Factory reset…').click()
    d = page.get_by_role('dialog', name='Factory reset Base station?'); field = d.get_by_label('Type !a1b2c3d4 to confirm')
    reset = d.get_by_role('button', name='Factory reset'); expect(field).to_be_focused(); expect(reset).to_have_attribute('aria-disabled', 'true')
    expect(d.get_by_role('alert')).to_contain_text('This cannot be undone')
    page.keyboard.press('Enter'); expect(d).to_be_visible(); expect(result).to_have_text('Result: released')  # Enter on an empty field does not apply
    field.fill('!a1b2c3d'); page.keyboard.press('Tab'); expect(d.get_by_text('The text does not match !a1b2c3d4')).to_be_visible(); expect(field).to_have_attribute('aria-invalid', 'true')
    reset.click(force=True); expect(d).to_be_visible()  # an unavailable button does nothing
    if shots: shot(page, shots / f'open-typed-{theme}.png')
    run_axe(page, f'typed acknowledgement dialog ({theme})')
    field.fill('!A1B2C3D4'); expect(reset).not_to_have_attribute('aria-disabled', 'true')  # case-insensitive for hex
    field.press('Enter'); expect(d).to_be_visible()  # Enter never confirms a destructive action
    reset.click(); expect(result).to_have_text('Result: reset')
    s.get_by_role('button', name='Review and apply…').click()
    d = page.get_by_role('dialog', name='Review 4 changes to Base station'); apply = d.get_by_role('button', name='Apply 4 changes')
    expect(apply).to_have_attribute('aria-disabled', 'true'); expect(d).to_contain_text('The radio will restart once')
    expect(d.get_by_text('Changed (not shown)')).to_be_visible(); assert 'secret-value' not in d.inner_text()
    titles = d.locator('h3').all_inner_texts(); assert titles == ['Channel 0', 'LoRa'], titles  # restarting unit last
    if shots: shot(page, shots / f'open-review-{theme}.png')
    run_axe(page, f'review dialog ({theme})')
    key = d.get_by_role('row', name=re.compile('^Key')); expect(key.get_by_role('cell').first).to_have_text('Not set')  # the read state, never the value
    # A value the radio changed after it was edited (05 §3.3) is listed, and replacing it must be acknowledged.
    expect(d).to_contain_text('Changed on the radio since you edited it'); expect(d).to_contain_text('Name: now Valley')
    apply.click(force=True); expect(d).to_be_visible()
    d.get_by_label('I understand the radio will restart and reconnect').check(); expect(apply).to_have_attribute('aria-disabled', 'true')
    d.get_by_label('Replace the values changed on the radio with mine').check(); expect(apply).not_to_have_attribute('aria-disabled', 'true')
    apply.click(); expect(result).to_have_text('Result: applied')
    s.get_by_role('button', name='Review with an invalid value…').click()
    d = page.get_by_role('dialog'); expect(d.get_by_role('button', name='Cancel')).to_be_focused()
    expect(d.locator('h3').first).to_have_text('LoRa'); apply = d.get_by_role('button', name=re.compile('^Apply'))
    d.get_by_label('I understand the radio will restart and reconnect').check(); expect(apply).to_have_attribute('aria-disabled', 'true')
    assert 'Fix 1 setting before applying.' in page.locator(f'[id="{apply.get_attribute("aria-describedby")}"]').inner_text()
    page.keyboard.press('Escape'); expect(d).to_have_count(0)
    s.get_by_role('button', name='Review while applying…').click()
    d = page.get_by_role('dialog'); page.keyboard.press('Escape'); expect(d).to_be_visible(); expect(d.get_by_role('status')).to_contain_text('cannot be cancelled')
    if shots: shot(page, shots / f'open-review-applying-{theme}.png')
    d.get_by_role('button', name='Continue in background').click(); expect(result).to_have_text('Result: background')
    s.get_by_role('button', name='Review results…').click(); d = page.get_by_role('dialog')
    expect(d.get_by_text('Written, unverified')).to_be_visible(); expect(d.get_by_role('button', name=re.compile('^Apply'))).to_have_count(0)
    d.get_by_role('button', name='Close').click(); expect(result).to_have_text('Result: closed')
    passed('Dialogs: modal, initial focus, Tab cycles, Esc cancels and focus returns; confirmation defaults to Cancel; typed acknowledgement; review acknowledgements, ordering, invalid and applying states')


def check_palette(page, shots=None, theme=''):
    s = sec(page, 'dialogs'); opener = s.get_by_role('button', name='Command palette…'); opener.click()
    d = page.get_by_role('dialog', name='Command palette'); box = d.get_by_role('combobox'); expect(box).to_be_focused()
    lb = d.get_by_role('listbox'); assert box.get_attribute('aria-controls') == lb.get_attribute('id')
    first = page.locator(f'[id="{box.get_attribute("aria-activedescendant")}"]'); expect(first).to_contain_text('Configuration › Radio')  # recent first
    expect(lb.get_by_role('group')).to_have_count(4)
    if shots: shot(page, shots / f'open-palette-{theme}.png')
    run_axe(page, f'command palette ({theme})')
    box.fill('hop_limit'); expect(lb.get_by_role('option')).to_have_count(1); page.keyboard.press('Enter')
    expect(d).to_have_count(0); expect(page.get_by_test_id('dialog-result')).to_have_text('Result: Hop limit'); expect(opener).to_be_focused()
    opener.click(); box = page.get_by_role('dialog').get_by_role('combobox'); box.fill('advert')
    opt = page.get_by_role('option', name=re.compile('Send advert')); expect(opt).to_have_attribute('aria-disabled', 'true'); expect(opt).to_contain_text('Connect the radio first.')
    page.keyboard.press('Enter'); expect(page.get_by_role('dialog')).to_be_visible()
    box.fill('mqtt'); expect(page.get_by_role('option', name=re.compile('Ignore MQTT'))).to_contain_text('Advanced')
    box.fill('zzzz'); expect(page.get_by_role('dialog')).to_contain_text('No command, page or setting matches')
    page.keyboard.press('Escape'); expect(page.get_by_role('dialog')).to_have_count(0)
    passed('CommandPalette: modal combobox + grouped listbox, aria-activedescendant, recent first, raw identifiers, disabled with reason, Esc')


def check_slideout_toast_rest(page, shots=None, theme='dark'):
    s = sec(page, 'slide-out'); opener = s.get_by_role('button', name='Connection settings…'); opener.click()
    aside = page.get_by_role('complementary', name='Connection'); expect(aside).to_be_visible()
    expect(aside.get_by_role('heading', name='Connection')).to_be_focused()
    opener.click(); expect(aside).to_be_visible()  # non-modal: the page stays usable
    aside.get_by_label('Transport').focus()
    if shots: shot(page, shots / f'open-slideout-{theme}.png')
    run_axe(page, f'slide-out ({theme})')
    page.keyboard.press('Escape'); expect(aside).to_have_count(0); expect(opener).to_be_focused()
    # From the page behind, Esc uncovers the control that has the focus and leaves the focus there.
    opener.click(); behind = page.get_by_role('button', name='Connection settings…').first; behind.focus(); page.keyboard.press('Escape')
    expect(aside).to_have_count(0); expect(behind).to_be_focused()
    # At full width nothing behind can be seen: Tab stays inside.
    size = page.viewport_size; page.set_viewport_size({'width': 800, 'height': 600}); opener.click()
    for _ in range(12):
        page.keyboard.press('Tab'); assert aside.evaluate('(e) => e.contains(document.activeElement)'), 'Tab left the slide-out'
    page.keyboard.press('Escape'); expect(aside).to_have_count(0); page.set_viewport_size(size)
    # Toasts on a fresh page, so the 6 s auto-dismissal is timed from a known start.
    tp = page.context.browser.new_page(viewport={'width': 1280, 'height': 800}); tp.goto(page.url.split('?')[0] + '?only=toast&theme=' + theme); t = sec(tp, 'toast')
    region = t.get_by_role('region', name='Notifications'); expect(region.locator('li')).to_have_count(3)
    region.get_by_role('button', name='Dismiss notification').last.click(); expect(region.locator('li')).to_have_count(2)  # error toast dismissed by hand
    region.get_by_text('Verified LoRa on Base station.').hover(); time.sleep(6.6)
    expect(region.get_by_text('Verified LoRa on Base station.')).to_be_visible()  # hover pauses the timer
    t.get_by_role('button', name='Add an info toast').click(); tp.mouse.move(0, 0)  # the list grows under the pointer
    expect(region.get_by_text('Map package imported.')).to_be_visible()
    time.sleep(6.6); expect(region.get_by_text('Map package imported.')).to_have_count(0); expect(region.get_by_text('Verified LoRa on Base station.')).to_have_count(0)
    expect(region.get_by_text('1 change unverified')).to_be_visible()  # a warning with an action stays
    tp.close()
    p = sec(page, 'progress'); bars = p.get_by_role('progressbar')
    expect(bars.first).to_have_attribute('aria-valuenow', '412'); expect(bars.first).to_have_attribute('aria-valuetext', '412 / 1 024 KB')
    expect(bars.nth(1)).not_to_have_attribute('aria-valuenow', re.compile('.')); expect(bars.nth(1)).to_have_attribute('aria-valuetext', '34 s of up to 160 s')
    st = sec(page, 'stepper'); steps = st.get_by_role('list', name='Setup steps')
    expect(steps.locator('[aria-current=step]')).to_contain_text('Find your radio'); steps.get_by_role('button', name=re.compile('^Welcome')).click()
    expect(steps.locator('[aria-current=step]')).to_contain_text('Welcome')
    dl = sec(page, 'delivery-state')
    for text, cls in [('Passed on by another radio, delivery not confirmed', 'status-unconfirmed'), ('Not delivered: nobody answered after several tries', 'status-failed'),
                      ('Sent to the radio', 'status-neutral'), ('In outbox', 'status-neutral')]:
        expect(dl.locator(f'.{cls}').filter(has_text=text)).to_have_count(1)
    # Exact: "Not delivered: …" contains the word as well.
    expect(dl.locator('.status-delivered')).to_have_text(['Delivered', 'Delivered'])
    expect(dl.locator('.mb-delivery').filter(has_text=re.compile('^Delivered'))).to_have_count(2)
    passed('SlideOut (focus to title, non-modal, Esc from inside and behind, focus return, Tab at full width), Toast (dismiss, 6 s auto-dismiss only for info/success), Progress values, Stepper, DeliveryState classes')


def check_reduced_motion(browser, url):
    page = browser.new_page(viewport={'width': 1280, 'height': 800}, reduced_motion='reduce')
    page.goto(url + '?theme=dark'); page.wait_for_selector('.gallery-section')
    page.wait_for_timeout(300)
    assert page.evaluate('() => document.getAnimations().length') == 0, 'animations run under reduced motion'
    sec(page, 'slide-out').get_by_role('button', name='Connection settings…').click()
    dur = page.evaluate('() => getComputedStyle(document.querySelector(".mb-slideout")).animationDuration'); assert dur in ('0s', '0ms'), dur
    page.keyboard.press('Escape'); sec(page, 'dialogs').get_by_role('button', name='Dialog…').click()
    assert page.evaluate('() => document.getAnimations().length') == 0
    page.close()
    passed('Reduced motion: no running animations (spinners, progress, dialog, slide-out)')


def screenshots(browser, url, out):
    for theme in ('dark', 'light'):
        for w, h in SIZES:
            page = browser.new_page(viewport={'width': w, 'height': h})
            page.goto(f'{url}?theme={theme}'); page.wait_for_selector('.gallery-section'); page.wait_for_timeout(200)
            page.screenshot(path=str(out / f'gallery-{theme}-{w}x{h}.png'), full_page=True)
            for s in page.locator('.gallery-section').all():
                s.screenshot(path=str(out / f'{s.get_attribute("data-component")}-{theme}-{w}x{h}.png'))
            # Open floating states
            sec(page, 'menu').get_by_role('button', name='Actions for Demo peer').click(); shot(page, out / f'open-menu-{theme}-{w}x{h}.png'); page.keyboard.press('Escape')
            box = sec(page, 'combobox').get_by_role('combobox'); box.focus(); page.keyboard.press('ArrowDown'); shot(page, out / f'open-combobox-{theme}-{w}x{h}.png'); page.keyboard.press('Escape')
            page.close()
    print('screenshots:', out, flush=True)


def main():
    ap = argparse.ArgumentParser(); ap.add_argument('gallery'); ap.add_argument('--screenshots')
    a = ap.parse_args()
    root = Path(a.gallery).resolve(); assert (root / 'gallery.js').is_file(), 'run npm run gallery first'
    shots = Path(a.screenshots).resolve() if a.screenshots else None
    if shots: shots.mkdir(parents=True, exist_ok=True)

    class Static(http.server.SimpleHTTPRequestHandler):
        extensions_map = {**http.server.SimpleHTTPRequestHandler.extensions_map, '.js': 'text/javascript', '.css': 'text/css'}
        def log_message(self, *args): pass
    web = http.server.ThreadingHTTPServer(('127.0.0.1', 0), functools.partial(Static, directory=str(root)))
    threading.Thread(target=web.serve_forever, daemon=True).start()
    url = f'http://127.0.0.1:{web.server_port}/'
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch()
            for theme in ('dark', 'light'):
                for w, h in SIZES:
                    page = browser.new_page(viewport={'width': w, 'height': h})
                    errors = []; page.on('pageerror', lambda e: errors.append(str(e)))
                    page.on('console', lambda m: errors.append(m.text) if m.type == 'error' or 'Content Security Policy' in m.text else None)
                    page.goto(f'{url}?theme={theme}'); page.wait_for_selector('.gallery-section')
                    expect(page.locator('html')).to_have_attribute('data-theme', theme)
                    run_axe(page, f'gallery, all components ({theme}, {w}x{h})')
                    if (w, h) == SIZES[0]:
                        for check in (check_buttons, check_icon_buttons, check_menu, check_split_button, check_context_menu, check_fields, check_choices,
                                      check_combobox, check_search, check_settings, check_tabs, check_breadcrumb_banner_table, check_listbox):
                            check(page)
                        check_dialogs(page, shots, theme); check_palette(page, shots, theme); check_slideout_toast_rest(page, shots, theme)
                        run_axe(page, f'gallery after interaction ({theme})')
                    assert not errors, errors
                    page.close()
            check_reduced_motion(browser, url)
            if shots: screenshots(browser, url, shots)
            browser.close()
    finally:
        web.shutdown(); web.server_close()
    print(f'Design-system components ({len(set(CHECKS))} checks, axe in both themes at {", ".join(f"{w}x{h}" for w, h in SIZES)}): PASS')


if __name__ == '__main__':
    main()
