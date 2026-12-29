"""Exercise the built React UI with real Go API via a test-only Wails binding shim.
This does NOT exercise Wails/WebView2 or native file dialogs. Run on a host with
Playwright Chromium and a built desktop/frontend/dist and console executable.
"""
import functools, http.server, json, os, re, signal, subprocess, sys, tempfile, threading
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e.harness import answer, axe_source  # noqa: E402
from urllib.error import HTTPError
from urllib.parse import urlsplit, urlencode
from urllib.request import Request, build_opener, ProxyHandler
from playwright.sync_api import sync_playwright, expect

def check_native_ble_scan(page,transport,firmware,duration_label):
    """Native BLE scan controls of the browser host against the real OS scanner. No radio is required: a running scan is
    cancelled and must render the cancelled/empty state; a host without an adapter must show the
    classified adapter error instead of an empty success."""
    transport.select_option('ble-native')
    # Raw console is not a firmware choice for Bluetooth (the browser host disables it).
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

def fill_connection(panel,by,firmware,address=None):
    """The connection form of the Radios page: how the radio is reached, its address and its firmware."""
    panel.get_by_role('radio',name=by,exact=True).check()
    if address is not None:panel.get_by_label('Address',exact=True).fill(address)
    panel.get_by_label('Firmware',exact=True).select_option(firmware)

def choose_connection(page,by):
    """The first step of the guided setup: how the radio is connected."""
    page.get_by_role('button',name=re.compile('^'+by+' ')).click()

def add_radio(page,go,name,firmware,by='Simulator'):
    """Adds a radio with the guided setup and connects it; it becomes the selected one. Ends on the Radios page."""
    go('Radios');page.get_by_role('button',name='Add radio',exact=True).click();choose_connection(page,by)
    page.get_by_label('Name in MeshBridge',exact=True).fill(name);page.get_by_label('Firmware',exact=True).select_option(firmware)
    page.get_by_role('button',name='Connect',exact=True).click()
    expect(page.get_by_role('heading',name='Set up your radio')).to_be_focused();expect(page.locator('.shell-switcher-name').first).to_have_text(name)
    page.get_by_role('button',name='Continue',exact=True).click();expect(page.get_by_role('heading',name='Your radio is connected')).to_be_focused();go('Radios')

def check_bluetooth_search(page,panel):
    """Bluetooth search in the connection panel against the real OS scanner, like check_native_ble_scan."""
    panel.get_by_role('radio',name='Bluetooth',exact=True).check()
    firmware=panel.get_by_label('Firmware',exact=True)
    expect(firmware.locator('option[value="raw"]')).to_have_count(0);assert firmware.input_value()!='raw'
    panel.get_by_role('button',name='Connect',exact=True).click()
    expect(panel.get_by_text('Search for your radio and choose it.')).to_be_visible()
    panel.get_by_role('button',name='Search for radios').click()
    stop=panel.get_by_role('button',name='Stop searching');off=panel.get_by_text('Bluetooth adapter off or unavailable')
    expect(stop.or_(off).first).to_be_visible()
    page.wait_for_timeout(1500)  # with the adapter off the OS ends the scan within milliseconds
    if stop.count():
        print('Bluetooth search running; stopping it')
        expect(panel.get_by_role('progressbar',name='Searching for radios')).to_be_visible()
        stop.click();expect(panel.get_by_text('Search stopped.')).to_be_visible()
    else:
        print('Bluetooth search failed (no usable adapter); checking the explanation')
        expect(off).to_be_visible();expect(panel.get_by_role('button',name='Search for radios')).to_be_visible()

def check_messages(page,go,bridge):
    """S6: Messages (03 §4.4) on the connected Meshtastic simulator "second": sending with Enter, a slow send, the byte
    limit, delivery in words, a new conversation by name and by node ID, unread marks, search, export, older pages, the
    outbox with its release, a message that may not have been sent, and messages of an earlier connection."""
    pane=page.locator('.messages__pane');message=page.get_by_label('Message',exact=True);send=page.get_by_role('button',name='Send',exact=True)
    conversations=page.get_by_role('listbox',name='Conversations');entry=lambda name:conversations.get_by_role('option').filter(has=page.locator('.mb-listbox__label',has_text=re.compile('^'+name+r'(, \d+ unread)?$')))
    row=lambda text:pane.get_by_role('listitem').filter(has=page.get_by_text(text,exact=True));title=lambda name:expect(pane.get_by_role('heading',name=name,exact=True)).to_be_visible()
    unread=lambda name:next(c['unread'] for c in json.loads(bridge('history/conversations','second',''))['conversations'] if c['conversation']==name)
    # The simulator answers a channel message twice: another node in the channel, and Demo peer directly.
    heard='Chatty peer heard: '
    def until(name,ok):
        for _ in range(60):
            if ok():return
            page.wait_for_timeout(100)
        raise AssertionError(name)
    def command(name,at=None):
        (at or pane.locator('.messages__head')).get_by_role('button',name=re.compile('^More for')).click();page.get_by_role('menuitem',name=name).click()
    go('Messages');title('Demo');expect(entry('Demo')).to_have_attribute('aria-selected','true')
    message.fill('desktop-message');message.press('Enter');expect(row(heard+'desktop-message')).to_be_visible();expect(entry('Demo peer')).to_contain_text('Echo: desktop-message')
    expect(row('desktop-message')).to_contain_text('You');expect(message).to_have_value('')
    # A reply can arrive before the send's own response; text typed meanwhile must survive the send finishing.
    page.evaluate("window.testDelay={chat:1500}");message.fill('slow-send');send.click();expect(row(heard+'slow-send')).to_be_visible()
    message.fill('typed-during-send');page.evaluate("window.testDelay={}");page.wait_for_timeout(1600)
    expect(send).to_be_enabled();expect(message).to_have_value('typed-during-send')
    # The limit counts bytes, not letters.
    message.fill('ä'*101);expect(pane.get_by_text('202 / 200 bytes')).to_be_visible();expect(send).to_have_attribute('aria-disabled','true')
    message.press('Enter');expect(row('ä'*101)).to_have_count(0);message.fill('')
    # What was seen for a second is read; what arrives in another conversation is marked there.
    until('seen messages are read',lambda:unread('channel:0')==0);assert unread('node:87654321')>0,'a message out of sight was marked as read'
    page.keyboard.press('Control+n');title('New message');to=page.get_by_role('combobox',name='To');expect(to).to_be_focused()
    for scheme in ('dark','light'):themed(page,scheme);run_axe(page,f'React desktop UI (New message, {scheme} theme)')
    to.press_sequentially('demo pe');page.get_by_role('listbox',name='Recipients').get_by_role('option',name=re.compile('^Demo peer')).click()
    title('Demo peer');expect(message).to_be_focused();expect(pane.get_by_text('!87654321',exact=True)).to_be_visible()
    message.fill('hello peer');message.press('Enter');expect(row('hello peer').locator('.status-delivered')).to_have_text('Delivered')
    bridge('chat','second',json.dumps({'to':4294967295,'channel':0,'text':'elsewhere'}))
    expect(entry('Demo').filter(has_text='unread')).to_be_visible();expect(row('Echo: elsewhere')).to_be_visible();expect(row(heard+'elsewhere')).to_have_count(0)
    until('the conversation is read',lambda:unread('node:87654321')==0);assert unread('channel:0')==1
    # Somebody the radio has not heard: by node ID. Outcomes are in words, and only a confirmed one reads "Delivered".
    page.get_by_role('button',name='New message').click();pane.get_by_text('More options').click();node=page.get_by_role('textbox',name='Node ID',exact=True)
    for bad in ('nobody','0','ffffffff'):
        node.fill(bad);node.press('Enter');expect(pane.get_by_text('This is not a node ID.')).to_be_visible()
    node.fill('!0badc0de');page.get_by_role('button',name='Write to this node').click();title('Offline node')
    message.fill('into the void');message.press('Enter')
    expect(row('into the void').locator('.status-failed')).to_have_text('Not delivered: nobody answered after several tries',timeout=30000)
    # The key of the recipient is missing: it can be asked for under the message, and every outcome is told as it is.
    page.get_by_role('button',name='New message').click();pane.get_by_text('More options').click();node.fill('0badc0df');node.press('Enter')
    message.fill('no key');message.press('Enter');expect(row('no key').locator('.status-failed')).to_have_text('Not delivered: the key of the recipient is not known yet',timeout=30000)
    ask=row('no key').get_by_role('button',name='Request name and key')
    page.evaluate("""()=>{const d=window.go.main.Desktop,real=d.Request;d.Request=(route,...rest)=>{if(route!=='meshtastic/request-user')return real(route,...rest);
     d.Request=real;return Promise.resolve('{"answered":false,"hasKey":false,"durationMs":1}')}}""")
    ask.click();expect(pane.get_by_text('did not send its own')).to_be_visible()
    for scheme in ('dark','light'):themed(page,scheme);run_axe(page,f'React desktop UI (Message without a key, {scheme} theme)')
    ask.click();expect(pane.get_by_text('The node was not reached')).to_be_visible();expect(pane.get_by_text('did not send its own')).to_have_count(0)
    page.get_by_role('button',name='New message').click();pane.get_by_text('More options').click();node.fill('0d15ea5e');node.press('Enter')
    message.fill('by relay');message.press('Enter');expect(row('by relay').locator('.status-unconfirmed')).to_contain_text('delivery not confirmed',timeout=30000)
    assert not re.search('MAX_RETRANSMIT|implicit|channel:0|network fingerprint',page.locator('.shell-content').inner_text())
    # All messages name their conversation and lead to it; the search covers every conversation.
    entry('All messages').click();title('All messages');expect(row('into the void')).to_be_visible();until('all are read',lambda:unread('channel:0')==0)
    page.keyboard.press('Control+f');search=page.get_by_role('searchbox',name='Search messages');expect(search).to_be_focused()
    search.fill('no-such-message');expect(pane.get_by_text('Nothing found')).to_be_visible()
    search.fill('hello peer');expect(row('hello peer')).to_be_visible();expect(row('into the void')).to_have_count(0)
    row('hello peer').get_by_role('button',name='Demo peer').click();title('Demo peer');expect(search).to_have_value('')
    exports=page.evaluate('window.testExports.length');command('Export the messages shown here…');expect(pane.get_by_text('The messages are exported.')).to_be_visible()
    kind,text=page.evaluate('window.testExports.at(-1)');assert page.evaluate('window.testExports.length')==exports+1 and kind=='history' and 'hello peer' in text and 'into the void' not in text
    # The field and its button stay in sight at every window size; only the list and the messages scroll.
    before=page.viewport_size;entry('Demo').click();title('Demo')
    for i in range(60):bridge('chat','second',json.dumps({'to':4294967295,'channel':0,'text':f'bulk {i}'}))
    expect(row(heard+'bulk 59')).to_be_visible();scroll=page.locator('.messages__scroll')
    for size in ((1280,800),(1024,700),(960,600)):
        page.set_viewport_size({'width':size[0],'height':size[1]});expect(send).to_be_in_viewport()
        fits=page.evaluate("()=>{const e=document.querySelector('.shell-content');return e.scrollHeight<=e.clientHeight+1&&e.scrollWidth<=e.clientWidth}");assert fits,size
    page.set_viewport_size(before)
    for scheme in ('dark','light'):themed(page,scheme);run_axe(page,f'React desktop UI (Messages, {scheme} theme)')
    # Scrolling up counts at once: a message that arrives before the browser reports the scrolling does not lead back to the end.
    scroll.evaluate('''e=>{window.testHold=x=>x.stopImmediatePropagation();window.addEventListener('scroll',window.testHold,true);e.scrollTop=0}''')
    bridge('chat','second',json.dumps({'to':4294967295,'channel':0,'text':'meanwhile'}));expect(row(heard+'meanwhile')).to_have_count(1)
    place=scroll.evaluate('e=>e.scrollTop');assert place<60,f'a new message moved the reader to {place}'
    scroll.evaluate('''e=>{window.removeEventListener('scroll',window.testHold,true);e.scrollTop=e.scrollHeight}''')
    # Older messages are added above without moving the one being read.
    entry('Demo peer').click();entry('Demo').click();rows=pane.get_by_role('listitem');expect(rows).to_have_count(100);until('what is above the messages in sight is read too',lambda:unread('channel:0')==0);scroll.evaluate('e=>{e.scrollTop=0}');page.wait_for_timeout(100)
    first=rows.first.locator('.message__text').inner_text();top=rows.first.bounding_box()['y'];page.get_by_role('button',name='Load older messages').click()
    expect(row('desktop-message')).to_have_count(1);moved=pane.locator('.message').filter(has=page.get_by_text(first,exact=True)).bounding_box()['y']
    assert abs(moved-top)<60,(top,moved);page.wait_for_timeout(1700);assert rows.count()>100
    scroll.evaluate('e=>{e.scrollTop=0}');bridge('chat','second',json.dumps({'to':4294967295,'channel':0,'text':'below'}));expect(row(heard+'below')).to_have_count(1)
    page.wait_for_timeout(2500);assert unread('channel:0')==1,'a message below the visible part was marked as read';scroll.evaluate('e=>{e.scrollTop=e.scrollHeight}')
    until('seen at the end',lambda:unread('channel:0')==0)
    # A send that failed for an unknown reason is not reported as "not sent", and the text stays.
    page.evaluate("window.testFail={chat:'message saved as 0123abcd; check history before resending: write COM3: broken'}")
    message.fill('uncertain');message.press('Enter');expect(pane.get_by_text('The message may not have been sent')).to_be_visible()
    expect(message).to_have_value('uncertain');expect(pane.get_by_text('0123abcd')).to_be_hidden()
    page.evaluate("window.testFail={}");message.fill('');expect(pane.get_by_text('The message may not have been sent')).to_have_count(0)
    # Offline the text waits in the outbox until it is released, only to the radio it was written for.
    go('Radios');page.get_by_role('button',name='Disconnect second',exact=True).click();go('Messages');entry('Demo').click()
    expect(pane.get_by_text('Not connected: the message is kept in the outbox')).to_be_visible()
    message.fill('queued-desktop');page.get_by_role('button',name='Save to outbox').click();queued=row('queued-desktop')
    expect(queued).to_contain_text('In outbox');release=queued.get_by_role('button',name='Release to radio');expect(release).to_have_attribute('aria-disabled','true')
    themed(page,'light');run_axe(page,'React desktop UI (Messages offline with an outbox entry, light theme)')
    message.fill('changed my mind');message.press('Enter');command('Delete from the outbox…',row('changed my mind'))
    answer(page,'Delete this message?','was not sent',no=True);expect(row('changed my mind')).to_be_visible()
    command('Delete from the outbox…',row('changed my mind'));answer(page,'Delete this message?');expect(row('changed my mind')).to_have_count(0)
    # What went wrong is said where there is no text field too, and does not follow into another conversation.
    message.fill('not deleted');message.press('Enter');expect(row('not deleted')).to_be_visible();entry('All messages').click()
    page.evaluate("window.testFail={'history/delete':'message in flight'}");command('Delete from the outbox…',row('not deleted'));answer(page,'Delete this message?')
    expect(pane.get_by_text('This message is being sent')).to_be_visible();page.evaluate("window.testFail={}")
    entry('Demo').click();title('Demo');expect(pane.get_by_text('This message is being sent')).to_have_count(0)
    spec=json.loads(bridge('state','second',''))['spec'];other={**spec,'address':'pw-other','auto':False};bridge('connect','second',json.dumps(other))
    # Another connection is another history. What is hidden is said, and the draft cannot go out over the wrong radio.
    note=pane.page.get_by_text('from an earlier connection or other channel settings are hidden');expect(note).to_be_visible();expect(row('queued-desktop')).to_have_count(0)
    page.get_by_role('button',name='Show them').click();expect(queued).to_be_visible();expect(release).to_have_attribute('aria-disabled','true');page.get_by_role('button',name='Hide them').click()
    bridge('disconnect','second','{}');bridge('connect','second',json.dumps({**spec,'auto':False}))
    entry('Demo').click();expect(release).to_be_enabled();release.click();answer(page,'Send this message now?','It is sent once','Demo');expect(row(heard+'queued-desktop')).to_be_visible();expect(release).to_have_count(0)
    print('Messages: sending, delivery in words, unread, search, paging, outbox and earlier connections: PASS')

def check_messages_meshcore(page,go,switch_to):
    """Messages on the MeshCore simulator "core": channel names read from the radio, a contact by name, a node that
    cannot be written to, and the shorter byte limit."""
    pane=page.locator('.messages__pane');message=page.get_by_label('Message',exact=True)
    row=lambda text:pane.get_by_role('listitem').filter(has=page.get_by_text(text,exact=True))
    switch_to('core');go('Messages');message.fill('core-channel');message.press('Enter');expect(row('core-channel')).to_contain_text('Sent, delivery not confirmed')
    expect(pane.get_by_text('/ 133 bytes')).to_be_visible();expect(pane.get_by_text('Demo channel reply').first).to_be_visible()
    page.get_by_role('button',name='New message').click();to=page.get_by_role('combobox',name='To');to.press('ArrowDown')
    print('MeshCore recipients:',page.get_by_role('listbox',name='Recipients').get_by_role('option').all_inner_texts());expect(pane.get_by_text('More options')).to_have_count(0)
    page.get_by_role('listbox',name='Recipients').get_by_role('option',name=re.compile('^Demo peer')).click();expect(pane.get_by_role('heading',name='Demo peer')).to_be_visible()
    message.fill('core-direct');message.press('Enter');expect(row('core-direct').locator('.mb-delivery')).to_have_text(re.compile('Delivered|waiting for confirmation'))
    expect(row('core-direct').locator('.status-delivered')).to_have_text('Delivered',timeout=15000)
    themed(page,'dark');run_axe(page,'React desktop UI (Messages, MeshCore, dark theme)')
    # A radio that was never connected has no conversations; the page says what to do.
    print('Messages on MeshCore: PASS')

def check_question(page,button,status):
    """The question before an action (04 §5.13): Cancel has the focus, so Enter and Escape both change nothing; shortcuts wait
    until it is answered, and the focus returns to where it came from."""
    dialog=page.get_by_role('dialog',name='Remove lab from the list?')
    for leave in ('Enter','Escape'):
        button('More for lab').click();page.get_by_role('menuitem',name='Remove radio…').click()
        expect(dialog.get_by_role('button',name='Cancel')).to_be_focused();page.keyboard.press('Control+k');page.keyboard.press('Control+2')
        expect(page.get_by_role('dialog')).to_have_count(1);expect(page.get_by_role('heading',name='Radios',exact=True,level=1)).to_be_visible()
        page.keyboard.press(leave);expect(dialog).to_have_count(0);expect(status('lab')).to_be_visible();expect(button('More for lab')).to_be_focused()

def check_radios_page(page,go,switch_to,bridge):
    """S6: Radios (03 §4.10) with a simulator and a closed local port: what the form refuses, a failed connection in
    plain words, saved connections and the radio they bring back, automatic reconnect that survives a disconnect, and
    removal. No USB port is opened."""
    radios=lambda:{r['id']:r for r in json.loads(bridge('radios','default',''))}
    saved=lambda:{p['name']:p for p in json.loads(bridge('profiles','default',''))}
    button=lambda name:page.get_by_role('button',name=name,exact=True)
    tab=lambda name:page.get_by_role('tab',name=name,exact=True).click()
    status=lambda name:page.get_by_role('region',name='Radios',exact=True).get_by_role('row').filter(has=page.get_by_role('rowheader',name=re.compile('^'+name)))
    go('Radios');tab('Radios');button('Add radio').click();step=page.locator('.setup');connect=step.get_by_role('button',name='Connect',exact=True)
    # The form says what is missing only once it is sent, and sends nothing.
    choose_connection(page,'Network');expect(step.get_by_role('heading',name='Find your radio')).to_be_focused()
    name=step.get_by_label('Name in MeshBridge',exact=True);assert re.fullmatch(r'radio-\d+',name.input_value()),name.input_value()
    before=radios();address=step.get_by_label('Address',exact=True);firmware=step.get_by_label('Firmware',exact=True)
    assert 'meshcore' not in firmware.locator('option').evaluate_all('o=>o.map(x=>x.value)')
    expect(step.locator('.mb-field__error')).to_have_count(0)
    name.fill('default');connect.click()
    expect(step.get_by_text('Another radio has this name.')).to_be_visible();expect(step.get_by_text('Enter the address of your radio.')).to_be_visible()
    name.fill('my lab');expect(step.get_by_text('without spaces')).to_be_visible();assert radios()==before
    both_themes(page,'Add radio')
    # A refused connection is explained; the radio is in the list and the setup goes on with it.
    name.fill('lab');step.get_by_role('switch',name='Reconnect automatically').click();address.fill('127.0.0.1:1');connect.click()
    problem=step.get_by_role('alert').filter(has_text='The radio refused the connection');expect(problem).to_be_visible(timeout=15000);expect(name).to_have_count(0)
    assert 'dial' not in step.inner_text() and radios()['lab']['spec']['address']=='127.0.0.1:1' and 'lab' not in saved()
    step.get_by_role('button',name='Cancel').click();expect(step).to_have_count(0)
    expect(status('lab')).to_contain_text('Connection failed');expect(page.get_by_text('lab: The radio refused the connection')).to_be_visible()
    themed(page,'light');run_axe(page,'React desktop UI (Radios with a failed connection, light theme)')
    # Its connection is changed in the side panel, saved, and connected from the list.
    button('Check the connection of lab').click();panel=page.get_by_role('complementary',name='Connection of lab')
    expect(panel.get_by_label('Address',exact=True)).to_have_value('127.0.0.1:1')
    fill_connection(panel,'Simulator','meshtastic');panel.get_by_role('switch',name='Reconnect automatically').click()
    panel.get_by_role('button',name='Save connection').click();expect(panel.get_by_text('The connection lab is saved.')).to_be_visible()
    assert saved()['lab']['spec']['kind']=='simulator' and saved()['lab']['auto'] is True,saved()['lab']
    panel.get_by_role('button',name='Connect',exact=True).click();expect(panel).to_have_count(0)
    expect(status('lab')).to_contain_text('Connected');expect(page.get_by_text('lab: The radio refused')).to_have_count(0)
    # The backend forgets the automatic reconnect at a disconnect; connecting again must not.
    assert radios()['lab']['auto'] is True
    button('Disconnect lab').click();expect(status('lab')).to_contain_text('Not connected');assert radios()['lab']['auto'] is False
    button('Connect lab').click();expect(status('lab')).to_contain_text('Connected');assert radios()['lab']['auto'] is True
    # A connected radio shows its connection, not a form.
    button('More for lab').click();page.get_by_role('menuitem',name='Connection settings…').click()
    expect(panel.get_by_text('Disconnect the radio to change its connection.')).to_be_visible();expect(panel.get_by_label('Firmware',exact=True)).to_have_count(0)
    page.keyboard.press('Escape');expect(panel).to_have_count(0)
    # Removing asks first and keeps the saved connection, which then brings the radio back.
    def remove(radio):
        button('More for '+radio).click();page.get_by_role('menuitem',name='Remove radio…').click();answer(page,f'Remove {radio} from the list?','Its message history is kept.');expect(status(radio)).to_have_count(0)
    check_question(page,button,status);remove('lab');assert 'lab' not in radios() and 'lab' in saved()
    button('More for default').click();expect(page.get_by_role('menuitem',name=re.compile('^Remove radio…'))).to_have_attribute('aria-disabled','true');page.keyboard.press('Escape')
    tab('Saved connections')
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (Saved connections, {scheme} theme)')
    # Slow answers make the regular refresh overtake the one after connecting; the new radio must be selected all the same.
    page.evaluate("window.testDelay={radios:1500}")
    button('Connect lab').click();expect(button('Select lab')).to_be_visible();expect(page.locator('.shell-switcher-name').first).to_have_text('lab')
    page.evaluate("window.testDelay={}");expect(page.get_by_text('lab is connected.',exact=True)).to_be_visible()
    assert radios()['lab']['connected'] and radios()['lab']['auto'] is True
    button('Edit lab').click();panel=page.get_by_role('complementary',name='Saved connection lab')
    panel.get_by_label('Firmware',exact=True).select_option('meshcore');panel.get_by_role('button',name='Save',exact=True).click();expect(panel).to_have_count(0)
    assert saved()['lab']['spec']['protocol']=='meshcore' and radios()['lab']['spec']['protocol']=='meshtastic'
    button('Delete lab').click();answer(page,'Delete the saved connection lab?');expect(button('Delete lab')).to_have_count(0);assert 'lab' not in saved()
    tab('Radios');remove('lab');expect(page.locator('.shell-switcher-name').first).to_have_text('default')
    print('Radios page: PASS')

AXE=axe_source()

def run_axe(page,view):
    """axe-core 4.14.1 (vendored under test/vendor; AXE_CORE overrides the file, which must match the pinned sha256)
    on the current view: no serious or critical violations. Always runs."""
    if not page.evaluate('() => !!window.axe'):page.evaluate(AXE)
    found=page.evaluate('''() => axe.run(document).then(r => r.violations.filter(v => ['serious','critical'].includes(v.impact)).map(v => v.id + ': ' + v.nodes.map(n => n.target.join(' ')).join(', ')))''')
    assert not found,(view,found)
    print(f'axe {page.evaluate("() => axe.version")}: no serious/critical violations in {view}')

# Test binding shim: Request goes to the real Go host; native file dialogs accept; preferences are held
# in the page (first run: '{}'); the close guard and exports are recorded, and window.testBackup is the file
# the open dialog returns. Browser dialogs must never appear. window.testDelay
# ({route: ms}) holds a route's response back after the host answered, to reproduce a slow round trip; window.testFail
# ({route: error}) loses the answer: the host did the work, the page gets the error.
SHIM="""window.go={main:{Desktop:{Request:(...a)=>window.testBridge(...a).then(v=>{if(window.testFail?.[a[0]])throw Error(window.testFail[a[0]]);return v}).then(v=>window.testDelay?.[a[0]]?new Promise(r=>setTimeout(()=>r(v),window.testDelay[a[0]])):v),Export:(kind,text)=>{window.testExports.push([kind,text]);return Promise.resolve(true)},
 OpenBackup:()=>Promise.resolve(window.testBackup),SetUnreadTitle:()=>Promise.resolve(),
 GetPreferences:()=>Promise.resolve(window.testPrefs),SetPreferences:p=>{window.testPrefs=p;return Promise.resolve()},
 SetCloseGuard:m=>{window.testCloseGuard=m;return Promise.resolve()}}}};window.testPrefs=%s;window.testExports=[];window.testBackup='';"""

def shim(prefs='{}'):return SHIM%json.dumps(prefs)

def themed(page,scheme):
    # Scan only after the app applied the emulated scheme and opening animations (the 160 ms dialog fade)
    # ended, or axe measures a half-switched or half-transparent page.
    page.emulate_media(color_scheme=scheme);expect(page.locator('html')).to_have_attribute('data-theme',scheme)
    page.wait_for_function("document.getAnimations().every(a=>a.playState!=='running')")

def check_shell_navigation(page,nav,go,trigger,active,sessions):
    """S4b shell on the real backend: breadcrumb, radio switcher by mouse and keyboard, the last page per radio,
    page shortcuts, the command palette, swallowed reload keys and the jobs item in the status bar. Expects the
    "default" radio on Diagnostics and a connected Meshtastic simulator on "second", whose last page is Messages."""
    crumbs=page.get_by_role('navigation',name='Breadcrumb')
    current=lambda name:expect(nav.get_by_role('button',name=name,exact=True)).to_have_attribute('aria-current','page')
    expect(crumbs).to_have_text(re.compile(r'^default\s*/\s*Diagnostics$'))
    crumbs.get_by_role('link',name='default').click();current('Radios');expect(crumbs).to_have_count(0)
    # Each radio keeps its last page: default ends on Configuration, second still on Messages.
    go('Configuration')
    page.keyboard.press('Control+Shift+O')
    expect(sessions.locator('[data-radio="default"]')).to_be_focused()
    expect(sessions.locator('[data-radio="default"]')).to_have_attribute('aria-selected','true')
    page.keyboard.press('ArrowDown');expect(sessions.locator('[data-radio="second"]')).to_be_focused()
    page.keyboard.press('Enter')
    expect(active).to_have_text('second');expect(trigger).to_be_focused();expect(sessions).to_have_count(0)
    expect(page.get_by_role('status').filter(has_text='Switched to second')).to_have_count(1)
    expect(crumbs).to_have_text(re.compile(r'^second\s*/\s*Messages$'));current('Messages')
    expect(trigger).to_contain_text('Meshtastic · Simulator')
    trigger.click();sessions.locator('[data-radio="default"]').click()
    expect(active).to_have_text('default');current('Configuration')
    # Esc closes the list and returns focus; "Add radio…" opens the guided setup, which any page leads away from.
    trigger.click();expect(sessions).to_be_visible()
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (radio switcher open, {scheme} theme)')
    page.keyboard.press('Escape');expect(sessions).to_have_count(0);expect(trigger).to_be_focused()
    trigger.click();page.get_by_role('button',name='Add radio…').click()
    current('Radios');expect(page.get_by_role('heading',name='How is the radio connected?')).to_be_focused();expect(crumbs).to_have_text(re.compile(r'^Radios\s*/\s*Add radio$'))
    crumbs.get_by_role('link',name='Radios').click();expect(page.locator('.setup')).to_have_count(0);expect(page.get_by_role('heading',name='Radios',exact=True,level=1)).to_be_visible()
    prefs=json.loads(page.evaluate('window.testPrefs'))
    assert prefs['lastRadio']=='default' and prefs['lastByRadio']['second']=={'page':'messages','tab':''} and prefs['lastByRadio']['default']=={'page':'radios','tab':''},prefs
    # Ctrl+1…7 open the workspace pages in sidebar order.
    for i,name in enumerate(('Overview','Messages','Nodes & map','Configuration','Maintenance','Remote nodes','Diagnostics'),1):
        page.keyboard.press(f'Control+{i}');current(name)
    # Command palette: pages, radios and actions; Esc closes.
    palette=page.get_by_role('dialog',name='Command palette')
    page.keyboard.press('Control+k');expect(palette).to_be_visible()
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (command palette, {scheme} theme)')
    palette.get_by_role('combobox').fill('configur');page.keyboard.press('Enter')
    expect(palette).to_have_count(0);current('Configuration')
    page.get_by_role('button',name='Search').click();expect(palette).to_be_visible()
    palette.get_by_role('combobox').fill('switch to second');page.keyboard.press('Enter')
    expect(active).to_have_text('second');current('Messages')
    page.keyboard.press('Control+k');page.keyboard.press('Escape');expect(palette).to_have_count(0)
    # A WebView reload or print would drop the app state: F5, Ctrl+R and Ctrl+P are swallowed.
    for key,ctrl in (('F5',False),('r',True),('p',True)):
        assert page.evaluate("([key,ctrl])=>!document.dispatchEvent(new KeyboardEvent('keydown',{key,ctrlKey:ctrl,cancelable:true,bubbles:true}))",[key,ctrl]),key
    # A long operation is a job: the status bar names it and its radio while it runs, then lists its outcome.
    go('Configuration')
    page.get_by_role('tab',name='Radio').click()
    hop=page.get_by_label('Hop limit',exact=True);expect(hop).to_be_visible()
    hop.fill('6' if hop.input_value()!='6' else '5')
    page.evaluate("window.testDelay={'meshtastic/section/set':1500}")
    page.get_by_role('button',name='Review and apply…').click()
    review=page.get_by_role('dialog');page.get_by_role('button',name='Apply 1 change').click()
    jobs=page.locator('.shell-jobs')
    expect(jobs).to_contain_text('Writing LoRa radio (second)')
    expect(review).to_contain_text('Verified',timeout=15000)
    review.get_by_role('button',name='Close').click()
    # Only the content area scrolls (03 §3): a page taller than the window keeps the status bar on screen. The smallest
    # window the app allows, because these settings fit in a larger one.
    size=page.viewport_size;page.set_viewport_size({'width':800,'height':600})
    layout=page.evaluate("""()=>{const c=document.querySelector('.shell-content'),s=document.querySelector('.shell-status');
        return {page:c.scrollHeight-innerHeight,content:c.scrollHeight-c.clientHeight,
            window:document.scrollingElement.scrollHeight-innerHeight,status:s.getBoundingClientRect().bottom-innerHeight}}""")
    assert layout['page']>0,f'Configuration with a read section should be taller than the window here: {layout}'
    assert layout['content']>0 and layout['window']<=0 and layout['status']<=0,f'the window scrolls instead of the content area: {layout}'
    page.set_viewport_size(size)
    page.evaluate("window.testDelay={}")
    expect(jobs).to_contain_text('No jobs running')
    jobs.click();popup=page.get_by_role('dialog',name='Jobs')
    expect(popup).to_contain_text('Writing LoRa radio: done')
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (jobs, {scheme} theme)')
    page.keyboard.press('Escape');expect(popup).to_have_count(0);expect(jobs).to_be_focused()
    trigger.click();sessions.locator('[data-radio="default"]').click();expect(active).to_have_text('default')

def check_background_apply(page,go,switch_to,bridge):
    """S5b: what was reviewed is what is written. While two sections are written in the background the same settings are
    edited again and another radio is selected: the radio gets the reviewed values, the later ones stay unsent, and no
    second write can start. Expects a connected Meshtastic simulator on "second"."""
    def stored(section,path):
        fields=json.loads(bridge(f'meshtastic/section?section={section}','second',''))['fields']
        return next(f['value'] for f in fields if f['path']==path)
    switch_to('second');go('Configuration')
    review=page.get_by_role('button',name='Review and apply…');footer=page.locator('.cfg-footer__summary')
    def edit_channel(name):
        page.get_by_role('tab',name='Channels').click()
        page.get_by_role('button',name='Edit channel 0').click()
        page.locator('.mb-slideout').get_by_label('Name',exact=True).fill(name)
        page.locator('.mb-slideout').get_by_role('button',name='Close',exact=True).click()
    page.get_by_role('tab',name='Radio').click()
    hop=page.get_by_label('Hop limit',exact=True);expect(hop).to_be_visible()
    before=int(hop.input_value());reviewed,later=[v for v in (2,3,4) if v!=before][:2]
    hop.fill(str(reviewed));edit_channel('reviewed')
    expect(footer).to_have_text('2 unsaved changes')
    page.evaluate("window.testDelay={'meshtastic/section/set':4000}")
    review.click();page.get_by_role('button',name='Apply 2 changes').click()
    page.get_by_role('button',name='Continue in background').click()
    edit_channel('later')
    page.get_by_role('tab',name='Radio').click();hop.fill(str(later))
    expect(review).to_be_disabled()
    switch_to('default');switch_to('second');go('Configuration')
    expect(review).to_be_disabled()
    expect(page.locator('.shell-jobs')).to_contain_text('No jobs running',timeout=20000)
    page.evaluate("window.testDelay={}")
    expect(review).to_be_enabled();expect(footer).to_have_text('2 unsaved changes')
    assert stored('config.lora','hop_limit')==reviewed,stored('config.lora','hop_limit')
    assert stored('channel.0','settings.name')=='reviewed',stored('channel.0','settings.name')
    page.get_by_role('tab',name='Radio').click();expect(hop).to_have_value(str(later))
    # A panel whose firmware section restarts on any change says so; LoRa names the settings that do.
    expect(page.get_by_text('Any change here restarts the radio')).to_have_count(0)
    page.get_by_role('tab',name='Position').click()
    expect(page.get_by_text('Any change here restarts the radio')).to_be_visible()
    page.get_by_role('button',name='Discard',exact=True).click();expect(footer).to_have_text('No unsaved changes')
    print('background apply: reviewed values written, later edits kept unsent across a radio switch')

def check_settings_search(page,go,switch_to):
    """S5c: the settings search (Ctrl+F), the palette's settings and the Modules list, on a connected Meshtastic
    simulator "second". Nothing is written."""
    switch_to('second');go('Configuration')
    footer=page.locator('.cfg-footer__summary');selected=lambda:page.locator('.cfg [role=tab][aria-selected=true]')
    tab=lambda name:page.get_by_role('tab',name=re.compile('^'+name))
    tab('General').click()
    # The search is in the page header, level with the title and at its right, and on no other page.
    find=page.get_by_role('search').filter(has=page.get_by_role('searchbox',name='Search settings'))
    title,field,tabs=(x.bounding_box() for x in (page.locator('.shell-page-title'),find,page.locator('.cfg [role=tablist]')))
    assert title['y']<=field['y'] and field['y']+field['height']<=title['y']+title['height']<=tabs['y'],(title,field,tabs)
    assert abs(field['x']+field['width']-title['x']-title['width'])<2 and field['x']>title['x']+title['width']/2,(title,field)
    go('Messages');expect(find).to_have_count(0);go('Configuration')
    # Ctrl+F works from anywhere on the page; the filter goes to the first tab with a match and counts the others.
    page.locator('body').press('Control+f');box=page.get_by_role('searchbox',name='Search settings');expect(box).to_be_focused()
    page.keyboard.type('position');expect(selected()).to_contain_text('Position')  # not General, whose help only mentions it
    box.fill('hop limit')
    expect(selected()).to_contain_text('Radio');expect(page.get_by_label('Hop limit',exact=True)).to_be_visible()
    expect(page.get_by_label('Region',exact=True)).to_have_count(0)
    expect(tab('Radio')).to_have_accessible_name(re.compile(r'^Radio \d+ match'))
    expect(find.get_by_text(re.compile(r'^\d+ settings? match'))).to_be_visible()
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (settings search, {scheme} theme)')
    # Enter steps through the rows and keeps focus in the field, so no control is changed by it.
    box.press('Enter');expect(page.locator('.mb-row[data-arrived]')).to_have_count(1);expect(box).to_be_focused()
    expect(page.locator('.cfg>p[role=status]')).to_contain_text('1 of ')
    # An advanced setting is found without opening its group.
    box.fill('sx126x');expect(page.get_by_label('Boosted receive gain',exact=True)).to_be_visible()
    box.fill('zzzz');expect(page.get_by_text('No settings match',exact=True).first).to_be_visible()
    box.press('Escape');expect(box).to_have_value('');expect(page.get_by_label('Region',exact=True)).to_be_visible()
    expect(footer).to_have_text('No unsaved changes')
    # Palette: a setting by its raw name, from another page, with focus in its control. Settings are not listed until typing.
    palette=page.get_by_role('dialog',name='Command palette')
    def open_setting(query,option):
        go('Messages');page.keyboard.press('Control+k');expect(palette).to_be_visible()
        expect(palette.get_by_role('group',name='Settings')).to_have_count(0)
        palette.get_by_role('combobox').fill(query);first=palette.get_by_role('option').first
        expect(first).to_contain_text(option);page.keyboard.press('Enter');expect(palette).to_have_count(0)
    open_setting('hop_limit','Configuration › Radio');hop=page.get_by_label('Hop limit',exact=True);expect(hop).to_be_focused()
    open_setting('sx126x_rx_boosted_gain','Advanced');gain=page.get_by_label('Boosted receive gain',exact=True);expect(gain).to_be_focused()
    # An unsent advanced change holds its group open; undoing it does not take the row away.
    gain.press('Space');expect(footer).to_have_text('1 unsaved change')
    expect(page.get_by_role('button',name='Advanced settings shown because one has unsaved changes')).to_be_visible()
    gain.press('Space');expect(footer).to_have_text('No unsaved changes');expect(gain).to_be_focused()
    open_setting('channel name','Channel 0');slide=page.locator('.mb-slideout');expect(slide.get_by_label('Name',exact=True)).to_be_focused()
    slide.get_by_role('button',name='Close',exact=True).click()
    # Modules: a list with the settings beside it, a dot for unsent changes and the modules that cannot be edited.
    open_setting('telemetry','Configuration › Modules › Telemetry')
    modules=page.get_by_role('navigation',name='Modules');expect(modules.get_by_role('button',name='Telemetry',exact=True)).to_have_attribute('aria-current','true')
    modules.get_by_role('button',name='Range test',exact=True).click();expect(page.get_by_role('heading',name='Range test')).to_be_visible()
    modules.get_by_role('button',name='About TAK').click();expect(page.get_by_text('This firmware version does not report these settings').first).to_be_visible();page.keyboard.press('Escape')
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (Modules, {scheme} theme)')
    # Ctrl+S opens the review wherever focus is; it never applies.
    open_setting('hop_limit','Configuration › Radio');hop.fill('6' if hop.input_value()!='6' else '5')
    page.evaluate('document.activeElement.blur()');page.keyboard.press('Control+s')
    review=page.get_by_role('dialog',name=re.compile('^Review 1 change'));expect(review).to_be_visible();review.get_by_role('button',name='Cancel').click()
    page.get_by_role('button',name='Discard',exact=True).click();expect(footer).to_have_text('No unsaved changes')
    print('settings search, palette settings and Modules list: PASS')

def check_meshcore_configuration(page,go,trigger,active,bridge):
    """S6: the Configuration page on a MeshCore companion (adds the simulator session "core"). It covers what the native
    smoke does not: the order of dependent writes, an outcome nobody knows, a connection that ends during a write,
    search and palette, and accessibility. Nothing leaves the simulator."""
    add_radio(page,go,'core','meshcore')
    expect(page.locator('#status')).to_have_text('Connected');go('Configuration')
    footer=page.locator('.cfg-footer__summary');cfg=page.locator('.cfg');dialog=page.get_by_role('dialog',name=re.compile('^Review '))
    tab=lambda name:cfg.get_by_role('tab',name=re.compile('^'+name)).click()
    box=lambda name:cfg.get_by_role('textbox',name=name,exact=True)
    review=lambda:page.get_by_role('button',name='Review and apply…').click()
    def apply():
        for ack in dialog.get_by_role('checkbox').all():ack.check()
        dialog.get_by_role('button',name=re.compile('^Apply ')).click()
    def stored(route):return json.loads(bridge(route,'core',''))
    expect(box('Name')).to_have_value('Demo local');expect(cfg.get_by_text('matches this computer')).to_be_visible()
    names=cfg.get_by_role('tab');assert [names.nth(i).inner_text() for i in range(names.count())]==['General','Radio','Channels','Privacy & contacts','Advanced']
    for name in ('General','Radio','Privacy','Advanced'):
        tab(name);expect(cfg.locator('[aria-busy=true]')).to_have_count(0)
        for scheme in ('dark','light'):
            themed(page,scheme);run_axe(page,f'React desktop UI (MeshCore {name}, {scheme} theme)')
    # A frequency the radio cannot store is refused here; an RF change needs the authorisation.
    tab('Radio');box('Frequency').fill('915.1255');expect(cfg.get_by_text('Use steps of 0.001')).to_be_visible()
    review();expect(dialog.get_by_role('button',name=re.compile('^Apply '))).to_be_disabled();dialog.get_by_role('button',name='Cancel').click()
    # 918 MHz allows repeating, 910.525 does not: the modem is written first, then repeating is switched on.
    box('Frequency').fill('918')
    cfg.get_by_role('switch',name='Repeat traffic for others').click();box('Transmit power').fill('12');expect(footer).to_have_text('3 unsaved changes')
    review();expect(dialog.get_by_role('button',name=re.compile('^Apply '))).to_be_disabled()
    titles=dialog.locator('.mb-review__title');assert titles.all_inner_texts()==['Modem','Transmit power','Repeat options'],titles.all_inner_texts()
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (MeshCore review, {scheme} theme)')
    apply();expect(dialog.get_by_text('Verified',exact=True)).to_have_count(3);dialog.get_by_role('button',name='Close',exact=True).click()
    expect(footer).to_have_text('No unsaved changes')
    rf=stored('meshcore/device')['rf'];assert (rf['frequencyKHz'],rf['power'])==(918000,12),rf
    assert stored('meshcore/radio-options')['clientRepeat'] is True
    # Back to a frequency without repeating: now repeating is switched off before the modem changes.
    box('Frequency').fill('910.525');cfg.get_by_role('switch',name='Repeat traffic for others').click()
    review();assert titles.all_inner_texts()==['Repeat options','Modem'],titles.all_inner_texts()
    apply();expect(dialog.get_by_text('Verified',exact=True)).to_have_count(2);dialog.get_by_role('button',name='Close',exact=True).click()
    # Channels: used slots only, a primary channel that cannot be deleted, and a refusal when the slots are full.
    tab('Channels');slots=page.get_by_role('list',name='Channel slots').get_by_role('listitem');expect(slots).to_have_count(1)
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI (MeshCore Channels, {scheme} theme)')
    page.get_by_role('button',name='Edit channel 0').click();slide=page.locator('.mb-slideout')
    expect(slide.get_by_text('The primary channel cannot be deleted.')).to_be_visible();slide.get_by_role('button',name='Close',exact=True).click()
    # Settings search and the palette know the MeshCore settings.
    page.locator('body').press('Control+f');page.keyboard.type('duty cycle');expect(box('Airtime factor')).to_be_visible();page.keyboard.press('Escape')
    go('Messages');page.keyboard.press('Control+k');page.get_by_role('dialog',name='Command palette').get_by_role('combobox').fill('path hash');page.keyboard.press('Enter')
    expect(cfg.get_by_label('Path ID size',exact=True)).to_be_focused()
    # An answer that never comes: the radio may hold the change, so it must not read as "Not applied".
    tab('General');box('Name').fill('Maybe renamed')
    page.evaluate("window.testFail={'meshcore/device/set':'MeshCore response timeout; reconnect to avoid mismatched replies'}")
    review();apply();expect(dialog.get_by_text('Written, unverified')).to_be_visible();dialog.get_by_role('button',name='Close',exact=True).click()
    expect(cfg.get_by_text('The radio may or may not have applied the change.',exact=False)).to_be_visible();expect(cfg.get_by_text('Not applied')).to_have_count(0)
    page.evaluate("window.testFail={}")
    go('Activity');expect(page.get_by_role('row').filter(has_text='Writing').first).to_contain_text('Not confirmed');go('Configuration')
    # The radio did hold the change: the read after the write found it, so nothing is left to send.
    expect(box('Name')).to_have_value('Maybe renamed');expect(footer).to_have_text('No unsaved changes')
    # The page and that warning stay when the connection ends.
    bridge('disconnect','core','{}');expect(page.locator('#status')).not_to_have_text('Connected')
    expect(cfg.get_by_text('Written, unverified')).to_be_visible()
    # The other pages say what is missing instead of showing controls that cannot work.
    go('Remote nodes');expect(page.get_by_text('Connect a MeshCore radio')).to_be_visible()
    go('Diagnostics');expect(page.get_by_text('No radio to check')).to_be_visible()
    go('Maintenance');expect(page.get_by_role('button',name='Create backup…')).to_have_attribute('aria-disabled','true')
    go('Radios');page.get_by_role('button',name='Connect core',exact=True).click();expect(page.locator('#status')).to_have_text('Connected');go('Configuration')
    cfg.get_by_role('button',name='Read again').click();expect(cfg.get_by_text('Written, unverified')).to_have_count(0)
    print('MeshCore configuration: order of writes, unknown outcome, lost connection, channels and search: PASS')

def fresh(page):
    """Forgets the exports recorded so far."""
    page.evaluate('()=>{window.testExports=[]}')

def both_themes(page,view):
    for scheme in ('dark','light'):
        themed(page,scheme);run_axe(page,f'React desktop UI ({view}, {scheme} theme)')

def check_maintenance(page,go,switch_to,bridge):
    """S6 Maintenance: a backup made, compared and restored through the page for both firmwares, a wrong passphrase, and
    an outcome nobody knows. Differences are in words, never raw field names or JSON."""
    panel=lambda name:page.locator('.mb-panel').filter(has=page.get_by_role('heading',name=name,exact=True))
    create,restore=panel('Create a backup'),panel('Restore a backup');secret='browser-smoke-passphrase-3'
    differences=restore.get_by_role('list',name='Differences')
    def backup(options,included):
        fresh(page);button=create.get_by_role('button',name='Create backup…')
        create.get_by_label('Backup passphrase').fill('too short');expect(button).to_have_attribute('aria-disabled','true')
        create.get_by_label('Backup passphrase').fill(secret);options();button.click();answer(page,'Save secrets in the backup?',included);expect(create.get_by_text('Backup saved.')).to_be_visible()
        expect(create.get_by_label('Backup passphrase')).to_have_value('')
        page.evaluate('()=>{window.testBackup=JSON.parse(window.testExports[0][1]).bundle}')
    def compare(passphrase=secret):
        restore.get_by_role('button',name='Choose backup file…').click();expect(restore.get_by_text('Backup file chosen.')).to_be_visible()
        restore.get_by_label('Passphrase of the backup').fill(passphrase);restore.get_by_role('button',name='Show differences').click()
    switch_to('second');go('Maintenance')
    backup(lambda:create.get_by_label('Include keys and passwords').check(),'Channel keys, Wi-Fi and MQTT passwords')
    compare('browser-smoke-passphrase-X');expect(restore.get_by_text('The passphrase is wrong, or the file is damaged.')).to_be_visible()
    compare();expect(restore.get_by_text('The radio already has these settings.')).to_be_visible()
    lora=json.loads(bridge('meshtastic/section?section=config.lora','second',''))
    before={f['path']:f['value'] for f in lora['fields']}['hop_limit'];changed=2 if before!=2 else 4
    request={'local':lora['local'],'section':'config.lora','revision':lora['revision'],'expected':{'hop_limit':before},'changes':{'hop_limit':changed}}
    bridge('meshtastic/section/set','second',json.dumps({**request,'confirm':True}))
    restore.get_by_role('button',name='Show differences').click();row=differences.get_by_role('listitem').filter(has_text='LoRa radio')
    expect(row).to_contain_text('Hop limit');expect(row).to_contain_text(f'{changed} → {before}');both_themes(page,'Maintenance, Meshtastic')
    assert not re.search(r'hop_limit|config\.|settings\.|[{}]',restore.inner_text()),restore.inner_text()
    row.get_by_role('button',name='Restore LoRa radio').click();answer(page,'Restore LoRa radio?','second','Hop limit',f'{changed} → {before}');expect(restore.get_by_text('LoRa radio was restored and checked.')).to_be_visible()
    expect(restore.get_by_text('The radio already has these settings.')).to_be_visible()
    panel('Configuration report').get_by_role('button',name='Export configuration report…').click();expect(page.get_by_text('Report saved.')).to_be_visible()
    # MeshCore: a restore whose answer is lost must not read as done, nor as nothing happened.
    switch_to('core');go('Maintenance')
    backup(lambda:create.get_by_label('Channels in the backup').select_option('all'),'Every channel key')
    device=json.loads(bridge('meshcore/device','core',''))
    def rename(old,new):bridge('meshcore/device/set','core',json.dumps({'identity':device['self']['key'],'expectedName':old,'name':new,'syncClock':False,'confirm':True}))
    name=device['self']['name'];rename(name,'Renamed elsewhere');compare()
    row=differences.get_by_role('listitem').filter(has_text='Name');expect(row).to_contain_text(f'Renamed elsewhere → {name}');both_themes(page,'Maintenance, MeshCore')
    page.evaluate("window.testFail={'settings/restore':'restore not verified; read live settings before retrying: MeshCore response timeout; reconnect to avoid mismatched replies'}")
    row.get_by_role('button',name='Restore Name').click();answer(page,'Restore Name?');expect(restore.get_by_text('Written, unverified')).to_be_visible()
    expect(restore.get_by_text('The differences could not be read again')).to_be_visible();expect(restore.get_by_text('was restored and checked')).to_have_count(0)
    page.evaluate("window.testFail={}");restore.get_by_role('button',name='Show differences').click()
    expect(restore.get_by_text('The radio already has these settings.')).to_be_visible();expect(restore.get_by_text('Written, unverified')).to_have_count(0)
    print('Maintenance: backup, differences in words, restore, wrong passphrase and unknown outcome for both firmwares: PASS')

def ask_about_contacts(bridge):
    """New contacts wait for a decision only when the radio is told to ask."""
    device=json.loads(bridge('meshcore/device','core',''))['self']
    if not device['policy']['manualContacts']:
        bridge('meshcore/device/set','core',json.dumps({'identity':device['key'],'expectedName':device['name'],'name':'','syncClock':False,'confirm':True,'expectedPolicy':device['policy'],'policy':{**device['policy'],'manualContacts':1}}))

def check_first_start(browser,url,bridge):
    """A first start that skips the setup: it asks nothing twice, and the Overview of a radio that was never connected
    leads back to it. Nothing is stored before a decision."""
    page=browser.new_page(bypass_csp=True);page.set_default_timeout(20000);page.add_init_script(shim());page.expose_function('testBridge',bridge);page.goto(url)
    expect(page.get_by_role('heading',name='Welcome to MeshBridge')).to_be_visible();expect(page.get_by_role('heading',name='Connect your first radio')).to_be_focused()
    assert page.evaluate('window.testPrefs')=='{}';both_themes(page,'Welcome')
    page.get_by_role('button',name='Skip setup').click();expect(page.locator('.setup')).to_have_count(0)
    page.wait_for_function("JSON.parse(window.testPrefs).onboarding");kept=json.loads(page.evaluate('window.testPrefs'))['onboarding'];assert (kept['state'],kept['reason'])==('dismissed','skipped'),kept
    expect(page.get_by_role('heading',name='Overview',exact=True)).to_be_visible();expect(page.locator('.overview__strip')).to_have_count(0)
    both_themes(page,'Overview before the first connection')
    page.get_by_role('button',name='Connect a radio',exact=True).click();expect(page.get_by_role('heading',name='Radio setup')).to_be_visible();both_themes(page,'Setup, kind of connection')
    page.get_by_role('button',name='Cancel').click();expect(page.get_by_role('heading',name='Overview',exact=True)).to_be_visible();page.close()

def check_setup(page,go,bridge):
    """S7 guided setup (05 §2) on simulated radios: the region and the name of a radio after a factory reset, written after
    one review; what is offered on MeshCore; a radio that does not send its settings; and that nothing is lost by going back."""
    button=lambda name:page.get_by_role('button',name=name,exact=True);step=page.locator('.setup');region=lambda name:step.get_by_role('region',name=name,exact=True)
    heading=lambda name:expect(step.get_by_role('heading',name=name,exact=True)).to_be_focused()
    value=lambda section,path:next(f['value'] for f in json.loads(bridge('meshtastic/section?section='+section,'fresh',''))['fields'] if f['path']==path)
    again=lambda:(page.keyboard.press('F1'),button('Run setup again').click())
    def fits(name):
        for size in ((1280,800),(960,600)):
            page.set_viewport_size({'width':size[0],'height':size[1]});over=page.evaluate("()=>{const e=document.querySelector('.shell-content');return e.scrollWidth-e.clientWidth}");assert over<=0,(name,size,over)
    before=page.viewport_size
    add_radio(page,go,'fresh','meshtastic')
    device=json.loads(bridge('meshtastic/device-state','fresh',''))
    reset={'operation':'meshtastic.factory-reset-config','params':{'local':device['local'],'revision':device['revision']}}
    approval=json.loads(bridge('admin/plan','fresh',json.dumps(reset)));bridge('admin/execute','fresh',json.dumps({**reset,'approval':approval['token'],'acknowledgement':approval['acknowledgement']}))
    assert value('config.lora','region')=='UNSET'
    # A connected radio starts at its settings. Without a region the last step says what that means and leads back.
    again();expect(page.get_by_role('heading',name='Radio setup')).to_be_visible();heading('Set up your radio');expect(step.get_by_role('list',name='Setup steps').locator('[aria-current=step]')).to_contain_text('Settings')
    button('Continue').click();heading('Your radio is connected');expect(step.get_by_text('No region is set')).to_be_visible();both_themes(page,'Setup done without a region');button('Set the region').click()
    # Only the settings a new radio needs, not marked as search results.
    expect(region('Region').locator('.mb-row')).to_have_count(1);expect(region('Name').locator('.mb-row')).to_have_count(2);expect(step.locator('[data-highlighted]')).to_have_count(0)
    region('Region').get_by_label('Region',exact=True).select_option('EU_868');region('Name').get_by_label('Long name',exact=True).fill('Setup radio');fits('settings');both_themes(page,'Setup, settings')
    button('Change later').click();heading('Your radio is connected');assert value('config.lora','region')=='UNSET';button('Set the region').click()
    expect(region('Name').get_by_label('Long name',exact=True)).to_have_value('Setup radio')
    button('Review and apply…').click();review=page.get_by_role('dialog');expect(review.get_by_text('Setup radio')).to_be_visible()
    for box in review.get_by_role('checkbox').all():box.check()
    review.get_by_role('button',name='Apply 2 changes').click();expect(review.get_by_text('Verified',exact=True)).to_have_count(2,timeout=60000);review.get_by_role('button',name='Close').click()
    assert value('config.lora','region')=='EU_868' and value('owner','long_name')=='Setup radio'
    button('Continue').click();heading('Your radio is connected');expect(region('Summary')).to_contain_text('European Union 868 MHz');expect(region('Summary')).to_contain_text('Setup radio');expect(step.get_by_text('No region is set')).to_have_count(0)
    expect(step.get_by_text('This radio is simulated')).to_be_visible();fits('done');both_themes(page,'Setup done');button('Open the map').click();expect(page.get_by_role('heading',name='Nodes & map',exact=True)).to_be_visible();expect(step).to_have_count(0)
    # Back to the connection and connecting again ends the old connection first.
    again();button('Back').click();heading('Choose a simulated radio');expect(step.get_by_label('Name in MeshBridge')).to_have_count(0);button('Connect').click();heading('Set up your radio')
    # The switcher, the sidebar and the shortcuts lead away from the setup.
    page.keyboard.press('Control+1');expect(step).to_have_count(0);expect(page.get_by_role('heading',name='Overview',exact=True)).to_be_visible()
    # MeshCore: name, location and clock.
    add_radio(page,go,'freshcore','meshcore');again();heading('Set up your radio')
    for name,rows in (('Name',1),('Location',1),('Clock',1)):expect(region(name).locator('.mb-row')).to_have_count(rows)
    both_themes(page,'Setup, MeshCore settings');button('Continue').click();expect(region('Summary')).to_contain_text('Share location in adverts')
    for radio in ('fresh','freshcore'):bridge('radios/remove',radio,'{}');bridge('profiles/delete','default',json.dumps({'name':radio}))
    page.set_viewport_size(before);expect(page.locator('.shell-switcher-name').first).to_have_text('default')
    assert json.loads(page.evaluate('window.testPrefs'))['onboarding']['state']=='completed'
    print('Guided setup: PASS')

def check_overview(page,go,switch_to,bridge):
    """S6 Overview (03 §4.3): the state of the radio, links to what it shows, what needs a look, a connection that is
    ended, refused and made again from here, and what is not claimed when a check failed."""
    button=lambda name:page.get_by_role('button',name=name,exact=True);text=lambda t:page.get_by_text(t,exact=True)
    region=lambda name:page.get_by_role('region',name=name,exact=True);tab=lambda name:page.get_by_role('tab',name=re.compile('^'+name))
    strip=page.locator('.overview__strip');settings=region('Key settings');latest=region('Latest messages');fine=text('Everything looks fine')
    heading=lambda name:expect(page.get_by_role('heading',name=name,exact=True)).to_be_visible()
    def reopen():go('Radios');go('Overview')
    # "Open" in the list of radios leads here.
    go('Radios');button('Open second').click();heading('Overview');expect(page.locator('.shell-switcher-name').first).to_have_text('second')
    expect(strip).to_contain_text('Connected');expect(strip).to_contain_text('!12345678');expect(strip.get_by_role('button',name=re.compile(r'^\d+ nodes?$'))).to_be_visible()
    expect(settings).to_contain_text(re.compile(r'Read \d'));expect(fine).to_be_visible()
    bridge('chat','second',json.dumps({'to':4294967295,'channel':0,'text':'overview-hello'}))
    expect(latest.get_by_role('listitem')).not_to_have_count(0);heard=latest.get_by_role('button').filter(has_text='heard: overview-hello');expect(heard).to_be_visible()
    before=page.viewport_size
    for size in ((1280,800),(960,600)):
        page.set_viewport_size({'width':size[0],'height':size[1]});both_themes(page,f'Overview at {size[0]} px')
        over=page.evaluate("()=>{const e=document.querySelector('.shell-content');return [e.scrollWidth-e.clientWidth,e.scrollHeight-e.clientHeight]}")
        assert over[0]<=0 and (size[0]<1280 or over[1]<=0),('the page needs scrolling',size,over)
    page.set_viewport_size(before)
    # Everything shown leads to the page it comes from.
    channel=heard.locator('.overview__from').inner_text().split(' · ')[1]
    heard.click();heading(channel);go('Overview')
    button('Send message').click();heading('New message');go('Overview')
    strip.get_by_role('button',name=re.compile('nodes?$')).click();heading('Nodes & map');expect(tab('Nodes')).to_have_attribute('aria-selected','true');go('Overview')
    settings.get_by_role('button',name=re.compile('^Hop limit: ')).click();heading('Configuration');expect(page.get_by_label('Hop limit',exact=True)).to_be_focused();go('Overview')
    settings.get_by_role('button',name=re.compile('^Channels: ')).click();expect(tab('Channels')).to_have_attribute('aria-selected','true');expect(page.locator('.mb-slideout')).to_have_count(0)
    # A radio without a region cannot send; the simulator has one, so its answer is changed on the way.
    page.evaluate("""()=>{const d=window.go.main.Desktop,was=d.Request;window.testRestore=()=>{d.Request=was};d.Request=async(...a)=>{const v=await was(...a);
        if(a[0]!=='meshtastic/section?section=config.lora')return v;const s=JSON.parse(v);s.fields.find(f=>f.path==='region').value='UNSET';return JSON.stringify(s)}}""")
    go('Overview');expect(text('No region is set')).to_be_visible();expect(fine).to_have_count(0);both_themes(page,'Overview with a warning')
    page.evaluate('window.testRestore()');button('Set the region').click();expect(page.get_by_label('Region',exact=True)).to_be_focused()
    # A check that failed is said, and then nothing is called fine.
    page.evaluate("window.testFail={'maps/problems':'disk I/O error'}");go('Overview');expect(text('Some things could not be checked')).to_be_visible()
    expect(settings.get_by_role('button',name=re.compile('^Region: '))).to_be_visible();expect(fine).to_have_count(0);expect(text('disk I/O error')).to_be_hidden()
    page.evaluate("window.testFail={}");reopen();expect(fine).to_be_visible()
    # Without a connection the values read last stay, marked as such, and the outbox is mentioned.
    button('Disconnect').click();expect(strip).to_contain_text('Not connected');expect(settings).to_contain_text('may have changed');expect(settings).to_contain_text('Hop limit');expect(fine).to_have_count(0)
    go('Messages');page.get_by_role('listbox',name='Conversations').get_by_role('option').filter(has_text=channel).first.click();heading(channel);page.get_by_label('Message',exact=True).fill('overview-waits');button('Save to outbox').click()
    queued=page.locator('.messages__pane').get_by_role('listitem').filter(has=text('overview-waits'));expect(queued).to_be_visible()
    go('Overview');expect(text('1 message waits in the outbox')).to_be_visible();expect(strip).to_contain_text('1 in the outbox');both_themes(page,'Overview without a connection')
    button('Open the conversation').click();expect(queued).to_be_visible();queued.get_by_role('button',name=re.compile('^More for')).click();page.get_by_role('menuitem',name='Delete from the outbox…').click();answer(page,'Delete this message?');expect(queued).to_have_count(0)
    # An attempt that seemed to fail is forgotten once the radio is connected after all.
    refused=page.get_by_text('The radio refused the connection',exact=True).locator('visible=true')
    go('Overview');page.evaluate("window.testFail={connect:'dial tcp 192.0.2.1:4403: connectex: No connection could be made because the target machine actively refused it.'}")
    button('Connect').click();expect(strip).to_contain_text('Connected');expect(button('Disconnect')).to_be_enabled();expect(refused).to_have_count(0);page.evaluate("window.testFail={}")
    # A connection that is refused is explained once, also after another try, but not on the page of another radio.
    bridge('radios/add','default',json.dumps({'id':'closed'}))
    try:bridge('connect','closed',json.dumps({'kind':'tcp','address':'127.0.0.1:1','baud':115200,'protocol':'meshtastic','auto':False}));raise AssertionError('a closed port was connected')
    except RuntimeError:pass
    switch_to('closed');go('Overview');expect(refused).to_have_count(1);expect(strip).to_contain_text('Connection failed');expect(settings).to_contain_text('Connect the radio to read its settings.')
    button('Connect').click();expect(button('Connect')).to_be_enabled(timeout=15000);expect(refused).to_have_count(1);both_themes(page,'Overview with a failed connection')
    button('Check the connection').click();panel=page.get_by_role('complementary',name='Connection of closed');expect(panel).to_be_visible();page.keyboard.press('Escape');expect(panel).to_have_count(0)
    switch_to('core');go('Overview');expect(strip).to_contain_text('Demo local');expect(refused).to_have_count(0);bridge('radios/remove','closed','{}')
    # MeshCore: its own settings, and contacts that wait for a decision.
    expect(settings.get_by_role('button',name=re.compile(r'^Radio channel: \d+(\.\d+)? MHz, .*spreading factor \d+$'))).to_be_visible()
    ask_about_contacts(bridge);reopen();expect(text('1 new contact waits for your decision')).to_be_visible();both_themes(page,'Overview of a MeshCore radio')
    button('Review contacts').click();expect(page.get_by_role('list',name='New contacts')).to_contain_text('Demo pending')
    # A raw console has nothing but its connection; the page leads to the console.
    if not json.loads(bridge('state','default',''))['connected']:bridge('connect','default',json.dumps({'kind':'simulator','address':'','baud':115200,'protocol':'raw','auto':False}))
    switch_to('default');go('Overview');expect(text('This is a raw serial console')).to_be_visible();expect(settings).to_have_count(0);expect(button('Send message')).to_have_count(0)
    button('Open the console').click();expect(page.get_by_label('Radio console')).to_be_visible()
    print('Overview: state, links, warnings, failed checks, connection, contacts and raw console: PASS')

def check_health_and_contacts(page,go,switch_to,bridge):
    """S6 Diagnostics and Contacts: readings with their time, the console kept behind its tab, and contact decisions."""
    switch_to('second');go('Diagnostics');expect(page.get_by_role('tab',name='Device health')).to_have_attribute('aria-selected','true')
    expect(page.get_by_role('heading',name='Radio',exact=True)).to_be_visible();expect(page.get_by_label('Radio console')).to_be_hidden()
    switch_to('core');go('Diagnostics');expect(page.get_by_text('Battery',exact=True)).to_be_visible();expect(page.get_by_text('21.5 °C')).to_be_visible()
    expect(page.get_by_text(re.compile('^Read \\d'))).to_have_count(2);both_themes(page,'Device health')
    page.evaluate("window.testFail={'meshcore/diagnostics':'MeshCore client is busy'}");page.get_by_role('button',name='Refresh Radio').click()
    expect(page.get_by_text('MeshCore client is busy')).to_be_visible();expect(page.get_by_text('Battery',exact=True)).to_be_visible()
    page.evaluate("window.testFail={}");page.get_by_role('button',name='Refresh Radio').click();expect(page.get_by_text('MeshCore client is busy')).to_have_count(0)
    page.get_by_role('tab',name='Console').click();expect(page.get_by_label('Radio console')).to_be_visible()
    # Contacts exist only on MeshCore radios.
    switch_to('second');go('Nodes & map');expect(page.locator('.nodes')).to_be_visible();expect(page.get_by_role('tab',name='Contacts')).to_have_count(0)
    ask_about_contacts(bridge);switch_to('core');go('Nodes & map');page.get_by_role('tab',name='Contacts').click()
    waiting=page.get_by_role('list',name='New contacts');expect(waiting).to_contain_text('Demo pending')
    assert re.search(r'\b[0-9a-f]{64}\b',waiting.inner_text()),'the whole key is shown before a contact is saved'
    both_themes(page,'Contacts');waiting.get_by_role('button',name='Save Demo pending').click()
    key=re.search(r'\b[0-9a-f]{64}\b',waiting.inner_text()).group();both_themes(page,'a question before an action');answer(page,'Save Demo pending as a contact?',key)
    saved=page.get_by_role('region',name='Saved contacts');expect(saved).to_contain_text('Demo pending');expect(page.get_by_text('Nobody is waiting.',exact=False)).to_be_visible()
    saved.get_by_role('button',name='Details of Demo peer').click();slide=page.locator('.mb-slideout')
    expect(slide.get_by_text('Reading…')).to_have_count(0);both_themes(page,'contact details')
    slide.get_by_role('button',name='Reset route').click();answer(page,'Reset the route to Demo peer?');expect(slide.get_by_text('The route was reset.')).to_be_visible()
    slide.get_by_role('button',name='Export contact card…').click();expect(slide.get_by_text('The contact card was saved.')).to_be_visible()
    slide.get_by_role('button',name='Close',exact=True).click();expect(slide).to_have_count(0)
    page.get_by_role('button',name='Announce nearby').click();answer(page,'Announce this radio?','location sharing','Radios in direct range');expect(page.get_by_text('Sent to radios nearby.',exact=False)).to_be_visible()
    saved.get_by_role('button',name='Details of Demo pending').click();slide.get_by_role('button',name='Remove contact').click();answer(page,'Remove Demo pending?')
    expect(slide).to_have_count(0);expect(saved).not_to_contain_text('Demo pending');expect(page.get_by_text('Demo pending was removed.')).to_be_visible()
    go('Remote nodes');expect(page.get_by_text('No repeaters, room servers or sensors')).to_be_visible()
    page.get_by_role('button',name='Open contacts').click();expect(saved).to_be_visible()
    print('Diagnostics and Contacts: readings, failed refresh, decisions, details and announcement: PASS')

def check_remote_nodes(page,go,switch_to):
    """S6 Remote nodes against the simulated ones of desktop/cmd/remotesim: opened from a contact, refused and accepted
    login, readings, a checked change, a change that can cut the node off, and passwords that never stay in the page."""
    switch_to('remote');go('Nodes & map');page.get_by_role('tab',name='Contacts').click()
    page.get_by_role('button',name='Details of Sim repeater').click();page.get_by_role('button',name='Administer this node').click()
    nodes=page.get_by_role('navigation',name='Remote nodes');expect(nodes.locator('[aria-current]')).to_contain_text('Sim repeater')
    node=page.locator('.remote .mb-panel');password=node.get_by_label('Password',exact=True);login=node.get_by_role('button',name='Log in',exact=True)
    password.fill('é'*8);expect(login).to_have_attribute('aria-disabled','true');both_themes(page,'Remote nodes, login')
    password.fill('wrong');login.click();expect(password).to_have_value('');expect(node.get_by_text('The node refused the login.',exact=False)).to_be_visible(timeout=60000)
    password.fill('sim-admin');login.click();expect(node.get_by_text('Logged in to Sim repeater as admin.')).to_be_visible(timeout=60000)
    expect(nodes.locator('[aria-current]')).to_contain_text('logged in, admin')
    node.get_by_role('button',name='Ask for status').click();expect(node.get_by_text('Running for')).to_be_visible(timeout=60000);both_themes(page,'Remote nodes, status')
    node.get_by_role('tab',name='Telemetry').click();node.get_by_role('button',name='Ask for telemetry').click();expect(node.get_by_text('Voltage')).to_be_visible(timeout=60000)
    node.get_by_role('tab',name='Settings').click();setting=node.get_by_label('Setting',exact=True);read=node.get_by_role('button',name='Read from the node')
    apply=node.get_by_role('button',name='Apply to the node…')
    setting.select_option(label='Advert interval, nearby');read.click();expect(node.get_by_text('On the node: 120 min')).to_be_visible(timeout=60000)
    value=node.get_by_role('textbox',name='New value');value.fill('61');expect(node.locator('.mb-field__error')).to_have_text('Use a multiple of 2.');expect(apply).to_have_attribute('aria-disabled','true')
    value.fill('240');apply.click();answer(page,'Change “Advert interval, nearby”?','Sim repeater','120 min','240 min');expect(node.get_by_text('“Advert interval, nearby” is now 240 min, checked on the node.')).to_be_visible(timeout=60000)
    setting.select_option(label='Radio settings');expect(node.get_by_text('This change can cut the node off')).to_be_visible();read.click()
    expect(node.get_by_role('textbox',name='Frequency (MHz)')).to_be_visible(timeout=60000);node.get_by_label('Coding rate').select_option('6')
    parts=page.locator('.remote__parts').bounding_box();assert parts['height']<100,('the radio fields are stretched apart',parts)
    both_themes(page,'Remote nodes, radio settings')
    # A change that can cut the node off needs the start of its key typed; Enter alone never sends it.
    apply.click();risk=page.get_by_role('dialog',name='Change “Radio settings”?');expect(risk).to_contain_text('This can cut the node off');go_on=risk.get_by_role('button',name='Change',exact=True)
    expect(go_on).to_have_attribute('aria-disabled','true');typed=risk.get_by_label('Type 44444444 to confirm');typed.fill('4444');typed.press('Enter');expect(go_on).to_have_attribute('aria-disabled','true');both_themes(page,'a change that can cut a node off')
    typed.fill('44444444');go_on.click();expect(risk).to_have_count(0);expect(node.get_by_text('It takes effect when the node restarts.',exact=False)).to_be_visible(timeout=60000)
    node.get_by_role('tab',name='Access').click();node.get_by_label('Password to set').select_option('read-only');node.get_by_label('New password').fill('browser-ro-pw')
    both_themes(page,'Remote nodes, access');node.get_by_role('button',name='Set password…').click();answer(page,'Set a new read-only password?','Sim repeater');expect(node.get_by_label('New password')).to_have_value('')
    expect(node.get_by_text('The read-only password was set.')).to_be_visible(timeout=60000)
    assert 'browser-ro-pw' not in page.content() and 'sim-admin' not in page.content(),'a password stayed in the page'
    node.get_by_role('button',name='Log out').click();expect(node.get_by_text('Logged out.')).to_be_visible(timeout=60000);expect(password).to_be_visible()
    # One node at a time, but the rest of the app stays usable while a request is under way.
    page.evaluate("window.testDelay={'meshcore/remote/login':4000}");password.fill('sim-admin');login.click();expect(node.get_by_role('progressbar')).to_be_visible()
    expect(nodes.get_by_role('button').filter(has_text='Sim room')).to_have_attribute('aria-disabled','true');go('Configuration')
    expect(page.get_by_role('heading',name='Name',exact=True)).to_be_visible();go('Remote nodes');expect(node.get_by_text('Logged in to Sim repeater as admin.')).to_be_visible(timeout=60000)
    page.evaluate("window.testDelay={}")
    print('Remote nodes: login, readings, checked change, strand risk, passwords and concurrency: PASS')

def start_remotesim(tmp,url):
    """Adds the radio "remote" with simulated remote nodes to the running host; it stays until its input closes."""
    exe=Path(tmp)/('remotesim.exe' if os.name=='nt' else 'remotesim')
    subprocess.run(['go','build','-tags','meshbridge_native_smoke','-o',str(exe),'./cmd/remotesim'],cwd=Path(__file__).resolve().parents[1]/'desktop',check=True)
    p=subprocess.Popen([str(exe),'-url',url,'-radio','remote'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)
    line=p.stdout.readline();assert line.strip()=='ready','remotesim did not start'
    return p

def check_application_pages(page,go,switch_to,bridge):
    """S6 Activity, Settings and Help (03 §4.11–4.13): reached by key, everything visible without scrolling where it
    fits, choices used and stored at once, and a failure listed in words with its original text folded away."""
    button=lambda name:page.get_by_role('button',name=name,exact=True);prefs=lambda:json.loads(page.evaluate('window.testPrefs'))
    heading=lambda name:expect(page.get_by_role('heading',name=name,exact=True,level=1)).to_be_visible()
    content=page.locator('.shell-content');before=page.viewport_size
    def fits(view):
        over=page.evaluate("()=>{const e=document.querySelector('.shell-content');return [e.scrollWidth-e.clientWidth,e.scrollHeight-e.clientHeight]}")
        assert max(over)<=0,('the page needs scrolling',view,over)
    page.set_viewport_size({'width':1280,'height':800})
    # Windows would show a real icon for this switch, so its answers are made here.
    page.evaluate("""()=>{const d=window.go.main.Desktop,was=d.Request,s=window.testNotify={enabled:false};window.testRestore=()=>{d.Request=was};
        d.Request=async(...a)=>{if(a[0]==='notifications/set'){s.enabled=JSON.parse(a[2]).enabled;return '{}'}return a[0]==='notifications'?JSON.stringify(s):was(...a)}}""")
    switch_to('second');go('Radios');expect(page.get_by_role('button',name=re.compile('notifications'))).to_have_count(0)
    button('Disconnect second').click();button('Connect second').click();expect(page.locator('#status')).to_have_text('Connected')
    page.keyboard.press('Control+,');heading('Settings');both_themes(page,'Settings');fits('Settings')
    theme=page.get_by_label('Theme',exact=True);html=page.locator('html');expect(theme).to_have_value('system')
    theme.select_option('light');page.emulate_media(color_scheme='dark');expect(html).to_have_attribute('data-theme','light');assert prefs()['theme']=='light',prefs()
    theme.select_option('system');expect(html).to_have_attribute('data-theme','dark')
    start=page.get_by_label('Open MeshBridge with',exact=True);expect(start).to_have_value('last');start.select_option('overview');assert prefs()['startPage']=='overview',prefs()
    notify=page.get_by_role('switch',name='Tell me about new messages');expect(notify).to_have_attribute('aria-checked','false');notify.click()
    expect(notify).to_have_attribute('aria-checked','true');assert page.evaluate('window.testNotify.enabled') is True
    # A failed notification is mentioned on the Overview, which leads back here.
    page.evaluate("window.testNotify.lastError='Shell_NotifyIcon failed'");go('Overview');button('Notification settings').click();heading('Settings')
    expect(page.get_by_text('Windows did not show a notification',exact=True).locator('visible=true')).to_be_visible();expect(page.get_by_text('Shell_NotifyIcon failed').locator('visible=true')).to_have_count(0)
    page.evaluate('window.testRestore()')
    # Limits that were not stored: said here, and kept in Activity.
    page.get_by_role('tab',name='Maps & data',exact=True).click();days=page.get_by_label('Locations',exact=True);expect(days).not_to_have_value('')
    both_themes(page,'Maps and data');fits('Maps and data')
    page.evaluate("window.testFail={'observe/retention/set':'disk I/O error'}");days.fill('91');button('Save…').click();answer(page,'Use these limits for all radios?')
    expect(content.get_by_text('That did not work',exact=True)).to_be_visible();raw=content.get_by_text('disk I/O error');expect(raw).to_have_count(1);expect(raw).to_be_hidden();page.evaluate("window.testFail={}")
    jobs=page.locator('.shell-jobs');jobs.click();popup=page.get_by_role('dialog',name='Jobs');expect(popup).to_contain_text('Changing how long observations are kept: failed')
    expect(popup).not_to_contain_text('disk I/O error');popup.get_by_role('button',name='All activity').click();expect(popup).to_have_count(0);heading('Activity')
    row=page.get_by_role('row').filter(has_text='Changing how long observations are kept').first;expect(row).to_contain_text('Failed')
    raw=row.get_by_text('disk I/O error');expect(raw).to_have_count(1);expect(raw).to_be_hidden();row.get_by_text('Technical details').click();expect(raw).to_be_visible();both_themes(page,'Activity')
    # Both filters; connecting counts as something the radio did.
    page.get_by_label('Radio',exact=True).select_option('second');expect(row).to_have_count(0);expect(page.get_by_role('rowheader',name='Connecting second').first).to_be_visible()
    page.get_by_label('Result',exact=True).select_option('running');expect(content).to_contain_text('Nothing matches these filters.')
    page.keyboard.press('F1');heading('Help');expect(content).to_contain_text('GPL-3.0-only');expect(content).to_contain_text(page.locator('.shell-status-end ~ span').last.inner_text().lstrip('v'))
    both_themes(page,'Help');fits('Help')
    button('Open Activity').click();heading('Activity');page.keyboard.press('F1');button('Run setup again').click();expect(page.locator('.setup')).to_be_visible();go('Help')
    # The smallest window still shows every page in the sidebar.
    page.set_viewport_size({'width':800,'height':600});over=page.evaluate("()=>{const e=document.querySelector('.shell-sidebar');return e.scrollHeight-e.clientHeight}");assert over<=0,('the sidebar needs scrolling',over)
    page.set_viewport_size(before);page.evaluate("window.testPrefs=JSON.stringify({...JSON.parse(window.testPrefs),startPage:'last'})")
    print('Activity, Settings and Help: PASS')

def check_themes(browser,url,bridge):
    """Theme selection (docs/ux/04-design-system.md §2.2): a stored preference wins over the system setting, "system"
    follows it live, and an unreadable preferences value falls back to the defaults with a visible reason. The app
    writes preferences on its own at start-up only once: that someone who used it before needs no setup."""
    page=browser.new_page(bypass_csp=True);page.add_init_script(shim());page.expose_function('testBridge',bridge);page.goto(url)
    page.wait_for_function("JSON.parse(window.testPrefs).onboarding");own=json.loads(page.evaluate('window.testPrefs'));assert set(own)=={'version','onboarding'} and (own['onboarding']['state'],own['onboarding']['reason'])==('dismissed','existing-data'),own
    expect(page.get_by_role('heading',name='Overview',exact=True)).to_be_visible();expect(page.locator('.setup')).to_have_count(0);page.close()
    known={'version':1,'onboarding':{'state':'dismissed','reason':'','at':'2026-12-11T10:00:00Z'}};system=json.dumps(known);theme=lambda t:json.dumps({**known,'theme':t})
    for prefs,scheme,want in [(system,'dark','dark'),(system,'light','light'),(theme('dark'),'light','dark'),(theme('light'),'dark','light')]:
        page=browser.new_page(bypass_csp=True,color_scheme=scheme);page.add_init_script(shim(prefs));page.expose_function('testBridge',bridge)
        page.goto(url);expect(page.locator('html')).to_have_attribute('data-theme',want)
        expect(page.get_by_role('heading',name='Overview',exact=True)).to_be_visible()
        assert page.evaluate('window.testPrefs')==prefs,'preferences written at start-up'
        if prefs==system:
            page.emulate_media(color_scheme='light' if scheme=='dark' else 'dark')
            expect(page.locator('html')).to_have_attribute('data-theme','light' if scheme=='dark' else 'dark')
        page.close()
    for start,want in (('last','Messages'),('overview','Overview')):
        page=browser.new_page(bypass_csp=True);page.add_init_script(shim(json.dumps({'version':1,'startPage':start,'lastRadio':'second','lastByRadio':{'second':{'page':'messages','tab':''}}})));page.expose_function('testBridge',bridge)
        page.goto(url);expect(page.locator('.shell-switcher-name').first).to_have_text('second');expect(page.get_by_role('heading',name=want,exact=True,level=1)).to_be_visible();page.close()
    page=browser.new_page(bypass_csp=True);page.add_init_script(shim('{"version":1,"theme":"neon"}'));page.expose_function('testBridge',bridge)
    page.goto(url);expect(page.get_by_role('alert').filter(has_text='MeshBridge started with its default settings')).to_be_visible();expect(page.get_by_text('Preferences could not be read',exact=False)).to_be_hidden()
    expect(page.locator('html')).to_have_attribute('data-theme',re.compile('^(light|dark)$'));page.close()
    print('themes and start page: stored preference, live system theme and invalid-preferences fallback: PASS')

def check_browser_meshtastic_admin(host,bridge,tmp,prompts):
    """Browser host Meshtastic settings against a named simulator (settings survive the simulated reboot and the
    automatic reconnect): direct write without reboot prompt, stale value refused, rebooting write verified after
    reconnect, full backup preview and per-section restore. The "written, unverified" path needs the simulator to be
    held down, which only the tag-gated native smoke can do (desktop/smoke_hold.go)."""
    host.locator('#radioName').fill('pw-mt');host.locator('#addRadio').click();expect(host.locator('#radio')).to_have_value('pw-mt')
    host.locator('#kind').select_option('simulator');host.locator('#address').fill('pw-mt-sim');host.locator('#auto').check()
    host.locator('#protocol').select_option('meshtastic');host.get_by_role('button',name='Connect',exact=True).click()
    expect(host.locator('#sync')).to_contain_text('Synchronized')
    expect(host.locator('#mtSection option')).not_to_have_count(0)
    # Delivery outcomes: implicit relay ACK is styled unconfirmed (never like a delivery), routing failure as an error.
    for dest,text,cls in [('87654321','acknowledged by destination','status-delivered'),('0d15ea5e','relayed (implicit acknowledgment; delivery unconfirmed)','status-unconfirmed'),('0badc0de','routing failed: MAX_RETRANSMIT','status-failed')]:
        host.locator('#to').fill(dest);host.locator('#message').fill('pw-dlv-'+dest);host.locator('#chatSend').click()
        expect(host.locator(f'#messages .record.{cls}').filter(has_text='pw-dlv-'+dest)).to_contain_text(text,timeout=30000)
    def read(section):
        host.locator('#mtSection').select_option(section);host.locator('#mtRead').click();expect(host.locator('#mtStatus')).to_have_text('Section read')
    def field(path):return host.locator(f'#mtFields [data-path="{path}"]').locator('input:not([type=password]),select').first
    read('channel.0');field('settings.name').fill('pw-ch');host.locator('#mtApply').click()
    expect(host.locator('#mtStatus')).to_have_text('Verified channel.0 (no reboot)')
    assert 'REBOOTS' not in prompts[-1],prompts[-1]
    # Role-only enable of an empty slot: no secret opt-in, nothing secret sent.
    read('channel.1');expect(host.locator('#mtSectionInfo')).to_contain_text('An empty key on a SECONDARY channel uses the primary')
    field('role').select_option('SECONDARY');host.locator('#mtApply').click()
    expect(host.locator('#mtStatus')).to_have_text('Verified channel.1 (no reboot)')
    assert 'secret' not in prompts[-1],prompts[-1]
    # One-byte stored key: enabling is refused until an explicit key is supplied; the key editor is offered.
    read('channel.2');field('role').select_option('SECONDARY');host.locator('#mtSecretEdit').check()
    host.locator('#mtFields').get_by_label('New settings.psk (base64)').fill('AQ==');host.locator('#mtApply').click()
    expect(host.locator('#mtStatus')).to_have_text('Verified channel.2 (no reboot)')
    field('role').select_option('DISABLED');host.locator('#mtApply').click();expect(host.locator('#mtStatus')).to_have_text('Verified channel.2 (no reboot)')
    expect(field('role')).to_have_value('DISABLED')
    field('role').select_option('SECONDARY');host.locator('#mtApply').click()
    expect(host.locator('#mtWarning')).to_contain_text('publicly known default key')
    host.locator('#mtWarning').get_by_role('button',name='Set a key for this channel').click()
    host.locator('#mtFields').get_by_label('New settings.psk (base64)').fill('AAECAwQFBgcICQoLDA0ODw==');host.locator('#mtApply').click()
    expect(host.locator('#mtStatus')).to_have_text('Verified channel.2 (no reboot)')
    read('config.lora')
    # Enum options from metadata; client-side bounds refusal (nothing sent).
    presets=field('modem_preset').locator('option').all_inner_texts()
    assert 'MEDIUM_FAST' in presets and not any(p.startswith(('LITE_','NARROW_')) for p in presets),presets
    before=len(prompts);field('hop_limit').fill('9');host.locator('#mtApply').click()
    expect(host.locator('#mtFields')).to_contain_text('hop_limit must be 1–7');expect(host.locator('#mtStatus')).to_have_text('Not sent: fix the highlighted fields')
    assert len(prompts)==before,'out-of-bounds value reached the confirmation'
    read('config.lora')
    lora=json.loads(bridge('meshtastic/section?section=config.lora','pw-mt',''));hop=next(f['value'] for f in lora['fields'] if f['path']=='hop_limit')
    bridge('meshtastic/section/set','pw-mt',json.dumps({'local':lora['local'],'section':'config.lora','revision':lora['revision'],'expected':{'hop_limit':hop},'changes':{'hop_limit':4 if hop!=4 else 5},'confirm':True}))
    field('hop_limit').fill('6');host.locator('#mtApply').click()
    expect(host.locator('#mtWarning')).to_contain_text('refresh before editing')
    read('config.position');field('position_broadcast_secs').fill('900');host.locator('#mtApply').click()
    expect(host.locator('#mtStatus')).to_have_text('Verified config.position after reboot and reconnect',timeout=120000)
    assert 'REBOOTS' in prompts[-1],prompts[-1]
    run_axe(host,'browser host Meshtastic settings')
    host.locator('#mtBackupPass').fill('browser-smoke-passphrase-2')
    with host.expect_download() as d:host.locator('#mtBackupCreate').click()
    backup=tmp/'mt-backup.json';d.value.save_as(backup)
    read('config.lora');field('hop_limit').fill('2');host.locator('#mtApply').click();expect(host.locator('#mtStatus')).to_have_text('Verified config.lora (no reboot)')
    host.locator('#mtBackupFile').set_input_files(str(backup));host.locator('#mtBackupPass').fill('browser-smoke-passphrase-2')
    host.locator('#mtBackupPreview').click();expect(host.locator('#mtBackupStatus')).to_have_text('Review the differences, then restore one section at a time.')
    expect(host.locator('#mtRestore')).to_contain_text('hop_limit: 2 →');expect(host.locator('#mtRestore')).to_contain_text('settings.psk')
    host.locator('#mtRestore').get_by_role('button',name='Restore config.lora').click()
    expect(host.locator('#mtBackupStatus')).to_contain_text('Verified config.lora',timeout=60000)

def check_browser_meshcore_admin(host,bridge,tmp,prompts):
    """Browser host MeshCore local administration against the built-in companion simulator (protocol v14).
    The plain simulator has no saved remote nodes, so remote administration in this UI is covered only by
    internal/application/meshcore_admin_test.go; the native smoke drives the React remote panel."""
    host.locator('#kind').select_option('simulator');host.locator('#protocol').select_option('meshcore')
    host.get_by_role('button',name='Connect',exact=True).click()
    expect(host.locator('#mcCaps')).to_contain_text('Companion protocol v14')
    identity=json.loads(bridge('state','default',''))['meshcore']['self']['key']
    # Tuning, then a stale write: another client changes it after this UI read it.
    host.locator('#mcTuningRead').click();expect(host.locator('#mcTuningStatus')).to_have_text('Tuning read')
    host.locator('#mcAirtime').fill('2000');host.locator('#mcTuningWrite').click();expect(host.locator('#mcTuningStatus')).to_have_text('Verified tuning')
    host.locator('#mcTuningRead').click();expect(host.locator('#mcTuningStatus')).to_have_text('Tuning read')
    read=json.loads(bridge('meshcore/tuning','default',''))
    bridge('meshcore/tuning/set','default',json.dumps({'identity':identity,'expected':read,'tuning':{**read,'airtimeFactorMilli':3000},'confirm':True}))
    host.locator('#mcAirtime').fill('2500');host.locator('#mcTuningWrite').click()
    expect(host.locator('#error')).to_contain_text('tuning parameters changed; refresh before editing')
    host.locator('#mcAutoRead').click();expect(host.locator('#mcAutoStatus')).to_have_text('Auto-add configuration read')
    host.locator('#mcAuto input[data-bit="4"]').check();host.locator('#mcAutoHops').fill('3');host.locator('#mcAutoWrite').click()
    expect(host.locator('#mcAutoStatus')).to_have_text('Verified auto-add configuration')
    host.locator('#mcVarsRead').click();host.get_by_label('Variable gps',exact=True).fill('1');host.get_by_role('button',name='Set gps and verify').click()
    expect(host.locator('#mcVarsStatus')).to_have_text('Verified gps')
    host.locator('#mcOptsRead').click();host.locator('#mcHash').select_option('1');host.locator('#mcHashWrite').click()
    expect(host.locator('#mcOptsStatus')).to_have_text('Verified radio option')
    host.locator('#mcRepeat').check();host.locator('#mcRepeatWrite').click()
    expect(host.locator('#error')).to_contain_text('current frequency is not an allowed client repeat frequency')
    host.locator('#mcDiagRead').click();expect(host.locator('#mcDiag')).to_contain_text('Battery')
    host.locator('#mcSelfTelRead').click();expect(host.locator('#mcSelfTel')).to_contain_text('21.5')
    host.locator('#mcAdvertZero').click();expect(host.locator('#mcAdvertStatus')).to_contain_text('Advert sent (zero-hop)')
    assert any('location sharing' in m for m in prompts),prompts
    with host.expect_download() as d:host.locator('#mcAdvertExport').click()
    assert d.value.suggested_filename=='meshcore-advert-self.txt'
    host.locator('#mcContactKey').select_option('22'*32);host.locator('#mcContactRead').click();expect(host.locator('#mcContactInfo')).to_contain_text('Demo peer')
    host.locator('#mcContactReset').click();expect(host.locator('#mcContactStatus')).to_have_text('Path reset verified (path unknown)')
    host.locator('#mcContactShare').click();expect(host.locator('#mcContactStatus')).to_have_text('Contact advert re-sent zero-hop')
    with host.expect_download() as d:host.locator('#mcContactExport').click()
    assert d.value.suggested_filename.startswith('meshcore-advert-2222'),d.value.suggested_filename
    expect(host.locator('#mcRemoteKey option')).to_have_count(0)
    # Backup preview shows the new sections and the not-restorable list.
    host.locator('#backupPassword').fill('browser-smoke-passphrase-1')
    with host.expect_download() as d:host.locator('#backupCreate').click()
    backup=tmp/'browser-backup.json';d.value.save_as(backup)
    host.locator('#mcTuningRead').click();expect(host.locator('#mcTuningStatus')).to_have_text('Tuning read')
    host.locator('#mcAirtime').fill('4000');host.locator('#mcTuningWrite').click();expect(host.locator('#mcTuningStatus')).to_have_text('Verified tuning')
    host.locator('#backupFile').set_input_files(str(backup));host.locator('#backupPassword').fill('browser-smoke-passphrase-1')
    host.locator('#backupPreview').click();expect(host.locator('#backupStatus')).to_have_text('Review differences before restoring.')
    expect(host.locator('#backupNotRestorable')).to_be_visible();expect(host.locator('#backupOrder')).to_be_visible()
    host.get_by_role('button',name='Restore tuning').click();expect(host.locator('#backupStatus')).to_contain_text('Verified tuning')
    assert json.loads(bridge('meshcore/tuning','default',''))['airtimeFactorMilli']==3000

exe = str(Path(sys.argv[1]).resolve())
assets = Path(sys.argv[2]).resolve()
assert (assets/'app.js').is_file(), 'build React assets first'
# Bypass any system proxy for loopback calls (do not shadow the http module).
opener = build_opener(ProxyHandler({}))
with tempfile.TemporaryDirectory() as tmp:
    kw={'creationflags':subprocess.CREATE_NEW_PROCESS_GROUP} if os.name=='nt' else {}
    remote=None
    p=subprocess.Popen([exe,'-no-browser','-profiles',str(Path(tmp)/'profiles.json')],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,**kw)
    web=http.server.ThreadingHTTPServer(('127.0.0.1',0),functools.partial(http.server.SimpleHTTPRequestHandler,directory=str(assets)))
    thread=threading.Thread(target=web.serve_forever,daemon=True);thread.start()
    try:
        version=p.stdout.readline();line=p.stdout.readline();assert line.startswith('Local session: '),version+line
        u=urlsplit(line.split('Local session: ',1)[1].strip())
        def bridge(route,radio,body):
            if route=='observe/retention/set':route='observe/retention'  # as in internal/application/bridge.go
            request=Request(f'http://{u.netloc}/api/{route}'+('&' if '?' in route else '?')+urlencode({'radio':radio}),data=body.encode() if body else None,headers={'Authorization':'Bearer '+u.fragment,'Content-Type':'application/json'})
            try:
                with opener.open(request,timeout=20) as r:return r.read().decode()
            except HTTPError as e:raise RuntimeError(json.loads(e.read())['error']) from None  # the backend's own text, as Wails passes it on (internal/application/bridge.go)
        with sync_playwright() as pw:
            browser=pw.chromium.launch()
            page=browser.new_page(bypass_csp=True);page.set_default_timeout(20000)
            errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
            page.expose_function('testBridge',bridge)
            # The native file dialogs are exercised only by the WebView2 smoke; here every one accepts.
            # Browser dialogs must never appear.
            page.add_init_script(shim())
            page.on('dialog',lambda d:(errors.append('unexpected browser dialog: '+d.message),d.dismiss()))
            page.goto(f'http://127.0.0.1:{web.server_port}/')
            expect(page.locator('.shell-status').get_by_text('v'+version.split()[1],exact=True)).to_be_visible()
            expect(page.locator('.shell-brand')).to_have_text('MeshBridge')
            page.wait_for_function("document.querySelector('.shell-brand img').naturalWidth>0")  # the icon is in the bundle
            nav=page.get_by_role('navigation',name='Pages')
            go=lambda name:nav.get_by_role('button',name=name,exact=True).click()
            # The radio switcher (docs/ux/03 §4.1): a button naming the selected radio, opening the session list.
            trigger=page.locator('.shell-switcher-trigger');active=trigger.locator('.shell-switcher-name')
            sessions=page.get_by_role('listbox',name='Radio sessions')
            def switch_to(radio):
                trigger.click();sessions.locator(f'[data-radio="{radio}"]').click();expect(active).to_have_text(radio)
            # The app opens on the setup. A raw console has no settings, so the setup ends once it is connected.
            check_first_start(browser,f'http://127.0.0.1:{web.server_port}/',bridge)
            page.get_by_role('button',name='Connect a radio',exact=True).click();choose_connection(page,'Simulator')
            page.get_by_label('Firmware',exact=True).select_option('raw');page.get_by_role('button',name='Connect',exact=True).click()
            expect(page.get_by_role('heading',name='Your radio is connected')).to_be_focused();expect(page.locator('#status')).to_have_text('Connected')
            assert json.loads(page.evaluate('window.testPrefs'))['onboarding']['state']=='completed';page.get_by_role('button',name='Open the console').click()
            page.get_by_label('Input',exact=True).fill('desktop-raw')
            page.get_by_role('button',name='Send',exact=True).click()
            expect(page.get_by_label('Radio console')).to_contain_text('[RX] desktop-raw')
            add_radio(page,go,'second','meshtastic')
            expect(page.get_by_label('Radio console')).not_to_contain_text('desktop-raw')
            page.get_by_role('tab',name='Saved connections').click();expect(page.get_by_role('rowheader',name='second')).to_be_visible();page.get_by_role('tab',name='Radios',exact=True).click()
            check_messages(page,go,bridge)
            switch_to('default')
            go('Diagnostics')
            expect(page.get_by_label('Radio console')).to_contain_text('desktop-raw')
            check_shell_navigation(page,nav,go,trigger,active,sessions);check_setup(page,go,bridge);check_radios_page(page,go,switch_to,bridge)
            check_background_apply(page,go,switch_to,bridge);check_settings_search(page,go,switch_to);check_meshcore_configuration(page,go,trigger,active,bridge)
            check_messages_meshcore(page,go,switch_to);check_maintenance(page,go,switch_to,bridge);check_overview(page,go,switch_to,bridge);check_application_pages(page,go,switch_to,bridge);check_health_and_contacts(page,go,switch_to,bridge)
            remote=start_remotesim(tmp,line.split('Local session: ',1)[1].strip());check_remote_nodes(page,go,switch_to);switch_to('default')
            go('Diagnostics')
            # Both themes: "system" follows the emulated colour scheme live.
            for scheme in ('dark','light'):
                page.emulate_media(color_scheme=scheme);expect(page.locator('html')).to_have_attribute('data-theme',scheme)
                run_axe(page,f'React desktop UI (console view, {scheme} theme)')
            go('Radios')
            for scheme in ('dark','light'):
                page.emulate_media(color_scheme=scheme);run_axe(page,f'React desktop UI (Radios page, {scheme} theme)')
            page.get_by_role('button',name='Disconnect default',exact=True).click()
            page.get_by_role('button',name='More for default').click();page.get_by_role('menuitem',name='Connection settings…').click()
            check_bluetooth_search(page,page.get_by_role('complementary',name='Connection of default'))
            assert not errors,errors
            check_themes(browser,f'http://127.0.0.1:{web.server_port}/',bridge)
            # Browser host UI: the native-BLE controls are separate from the Web Bluetooth lease option.
            host=browser.new_page(bypass_csp=True);host.set_default_timeout(20000)
            host.on('pageerror',lambda e:errors.append(str(e)))
            prompts=[];host.on('dialog',lambda d:(prompts.append(d.message),d.accept()))
            host.goto(f'http://{u.netloc}/#{u.fragment}')
            expect(host.locator('#version')).to_have_text('v'+version.split()[1])
            expect(host.locator('#kind option[value="ble"]')).to_have_count(1)
            check_native_ble_scan(host,host.locator('#kind'),host.locator('#protocol'),'Scan duration (seconds)')
            check_browser_meshcore_admin(host,bridge,Path(tmp),prompts)
            run_axe(host,'browser host MeshCore administration')
            check_browser_meshtastic_admin(host,bridge,Path(tmp),prompts)
            assert not errors,errors
            browser.close()
        print('React frontend + browser host native-BLE, MeshCore and Meshtastic administration + real Go backend smoke: PASS (test binding, not Wails)')
    finally:
        if remote:
            remote.stdin.close()
            try:remote.wait(timeout=10)
            except subprocess.TimeoutExpired:remote.kill();remote.wait()
        web.shutdown();web.server_close();thread.join(timeout=3)
        if p.poll() is None:
            try:p.send_signal(signal.CTRL_BREAK_EVENT if os.name=='nt' else signal.SIGINT);p.wait(timeout=10)
            finally:
                if p.poll() is None:p.kill();p.wait()
