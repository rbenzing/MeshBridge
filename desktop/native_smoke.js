// Embedded only in the meshbridge_native_smoke Go build. No remote debugging,
// test HTTP server, or simulated Wails binding is used: every action below goes
// through the real React UI, the real Wails binding and the real Go core, against
// isolated simulator radios. Only the OS prompt windows are scripted (see smoke_enabled.go).
(async () => {
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  let current = 'start';
  const step = (name) => {
    current = name;
    window.runtime.EventsEmit('meshbridge:native-smoke-step', name);
  };
  const wait = async (name, fn, ms = 15000) => {
    const until = Date.now() + ms;
    while (Date.now() < until) {
      const value = await fn();
      if (value) return value;
      await sleep(100);
    }
    throw new Error('Timeout: ' + name);
  };
  const visible = (e) => e.getClientRects().length > 0 && !e.closest('[hidden]');
  // Design-system buttons that cannot be used stay focusable and say so with aria-disabled instead of disabled.
  const usable = (e) =>
    visible(e) &&
    !e.disabled &&
    e.getAttribute('aria-disabled') !== 'true' &&
    e.getAttribute('aria-busy') !== 'true' &&
    !e.closest('fieldset:disabled');
  const button = (name, root = document) =>
    [...root.querySelectorAll('button')].find((e) => e.textContent.trim() === name && usable(e));
  // Let React commit the busy state before the next lookup, so no click lands on a stale enabled button.
  const click = async (name, root = document) => {
    (await wait('button ' + name, () => button(name, root))).click();
    await sleep(150);
  };
  // A control is inside its label or named by the label's "for".
  const field = (name, root = document) => {
    // The whole label, or its first part when the label also holds its control or a hint.
    const l = [...root.querySelectorAll('label')].find(
      (e) => visible(e) && [e.textContent.trim(), e.firstChild?.textContent.trim()].includes(name),
    );
    return l && (l.querySelector('input,textarea,select') ?? document.getElementById(l.htmlFor));
  };
  const check = (name, root = document) =>
    [...root.querySelectorAll('label.mb-checkbox')]
      .find((e) => visible(e) && e.textContent.trim() === name)
      ?.querySelector('input');
  const fill = async (name, value, root = document) => {
    const e = await wait('field ' + name, () => {
      const f = field(name, root);
      return f && usable(f) && f;
    });
    const proto =
      e.tagName === 'SELECT'
        ? HTMLSelectElement.prototype
        : e.tagName === 'TEXTAREA'
          ? HTMLTextAreaElement.prototype
          : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(e, String(value));
    e.dispatchEvent(new Event(e.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true }));
    await sleep(80);
  };
  const setCheck = async (name, value, root = document) => {
    const e = await wait('checkbox ' + name, () => {
      const f = check(name, root);
      return f && !f.disabled && !f.closest('fieldset:disabled') && f;
    });
    if (e.checked !== value) e.click();
    await wait('checkbox state ' + name, () => check(name, root)?.checked === value);
  };
  // Configuration page (S5b): settings are .mb-row rows driven by their label; edits are drafts that are reviewed in a
  // dialog and applied from there. These helpers speak only what a user sees: tabs, row labels, the review dialog.
  const cfgRow = (label) =>
    [...document.querySelectorAll('.mb-row')].find(
      (r) => visible(r) && r.querySelector('.mb-row__label')?.textContent.trim() === label,
    );
  const cfgControl = (label) => {
    const l = cfgRow(label)?.querySelector('label.mb-row__label');
    return l && document.getElementById(l.htmlFor);
  };
  const cfgTab = async (name) => {
    const t = await wait('tab ' + name, () =>
      [...document.querySelectorAll('[role=tab]')].find((e) => visible(e) && e.textContent.trim().startsWith(name)),
    );
    t.click();
    await wait('tab selected ' + name, () => t.getAttribute('aria-selected') === 'true');
  };
  const cfgSet = async (label, value) => {
    const e = await wait('row ' + label, () => {
      const c = cfgControl(label);
      return c && c.getAttribute('aria-disabled') !== 'true' && !c.disabled && c;
    });
    if (e.getAttribute('role') === 'switch') {
      if ((e.getAttribute('aria-checked') === 'true') !== value) e.click();
    } else {
      const proto = e.tagName === 'SELECT' ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
      Object.getOwnPropertyDescriptor(proto, 'value').set.call(e, String(value));
      e.dispatchEvent(new Event(e.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true }));
    }
    await sleep(100);
  };
  const cfgValue = (label) => cfgControl(label)?.value;
  const byAria = (name, root = document) =>
    [...root.querySelectorAll('button')].find((e) => e.getAttribute('aria-label') === name && usable(e));
  const clickAria = async (name, root = document) => {
    (await wait('button ' + name, () => byAria(name, root))).click();
    await sleep(150);
  };
  // Radios page (S6): one slide-out holds the connection form of a radio in the list or a saved connection.
  const panel = () => [...document.querySelectorAll('.mb-slideout')].find(visible);
  const panelSays = (text, ms) => wait('panel: ' + text, () => panel()?.textContent.includes(text), ms);
  const connectedBy = async (kind) => {
    const option = await wait('connected by ' + kind, () =>
      [...(panel()?.querySelectorAll('.mb-segmented__option') ?? [])].find((e) => e.textContent.trim() === kind),
    );
    option.querySelector('input').click();
    await sleep(100);
  };
  const moreOptions = async (root = panel) => {
    const d = await wait('more options', () => root()?.querySelector('details'));
    if (!d.open) d.querySelector('summary').click();
    await wait('more options open', () => d.open);
  };
  // Guided setup (S7): it takes the place of the page. Every step has a heading of its own.
  const setup = () => [...document.querySelectorAll('.setup')].find(visible);
  const setupStep = (heading, ms) =>
    wait('setup step: ' + heading, () => setup()?.querySelector('h2')?.textContent === heading, ms);
  const chooseSimulator = async () => {
    const choice = await wait('simulator offered', () =>
      [...(setup()?.querySelectorAll('.setup__choices button') ?? [])].find(
        (e) => e.querySelector('strong').textContent === 'Simulator',
      ),
    );
    choice.click();
    await setupStep('Choose a simulated radio');
  };
  // Adds a simulated radio, connects it and saves its connection; it becomes the selected radio.
  const addSimulator = async (name, firmware, address = '') => {
    await page('Radios');
    await click('Add radio');
    await chooseSimulator();
    await fill('Name in MeshBridge', name, setup());
    await fill('Firmware', firmware, setup());
    await moreOptions(setup);
    if (address) await fill('Name of the simulated radio', address, setup());
    await click('Connect', setup());
    await setupStep('Set up your radio', 30000);
    await wait(name + ' selected', () => activeRadio() === name);
    await click('Continue', setup());
    await setupStep('Your radio is connected');
    await page('Radios');
  };
  const chooseItem = async (item) => {
    const entry = await wait('menu item ' + item, () =>
      [...document.querySelectorAll('[role=menuitem]')].find((e) => usable(e) && e.textContent.trim() === item),
    );
    entry.click();
    await sleep(150);
  };
  const radioMenu = async (name, item) => {
    await clickAria('More for ' + name);
    await chooseItem(item);
  };
  // Messages page (S6): the conversation list beside one thread with its text field.
  const thread = () => [...document.querySelectorAll('.messages__pane')].find(visible);
  const threadSays = (text, ms) => wait('messages: ' + text, () => thread()?.textContent.includes(text), ms);
  const messageRow = (text) =>
    [...(thread()?.querySelectorAll('.message') ?? [])].find(
      (e) => e.querySelector('.message__text')?.textContent === text,
    );
  const openConversation = async (name) => {
    const option = await wait('conversation ' + name, () =>
      [...document.querySelectorAll('[aria-label="Conversations"] [role=option]')].find(
        // The unread count follows the name in a node of its own.
        (e) => e.querySelector('.mb-listbox__label')?.firstChild.textContent === name,
      ),
    );
    option.click();
    await wait(name + ' open', () => thread()?.querySelector('h2')?.textContent === name);
  };
  const reviewDialog = () => [...document.querySelectorAll('dialog[open]')].find(visible);
  // Opens the review of every unsent change; returns the dialog.
  const openReview = async () => {
    await click('Review and apply…');
    return wait('review dialog', () => reviewDialog());
  };
  const applyButton = (dlg) =>
    [...dlg.querySelectorAll('button')].find((e) => visible(e) && /^Apply \d+ changes?$/.test(e.textContent.trim()));
  // Acknowledges what the review asks for (restarts, conflicts), applies, and waits for the dialog to finish with every unit
  // verified. Returns the review's text from before it was applied.
  const applyAll = async (ms = 30000) => {
    const dlg = await openReview(),
      text = dlg.textContent;
    for (const c of dlg.querySelectorAll('input[type=checkbox]')) if (!c.checked) c.click();
    await sleep(150);
    (
      await wait('Apply enabled', () => {
        const b = applyButton(dlg);
        return b && !b.getAttribute('aria-disabled') && !b.disabled && b;
      })
    ).click();
    await wait('review finished', () => dlg.textContent.includes('Verified') && !applyButton(dlg), ms);
    await click('Close', dlg);
    await wait('review closed', () => !reviewDialog());
    return text;
  };
  const cfgReady = () => wait('configuration loaded', () => cfgValue('Long name'), 30000);
  const closeSlideOut = async () => {
    await click('Close', document.querySelector('.mb-slideout'));
    await wait('slide-out closed', () => !document.querySelector('.mb-slideout'));
  };
  const section = (title) =>
    [...document.querySelectorAll('section')].find(
      (e) => visible(e) && e.querySelector('h1,h2,h3')?.textContent.trim() === title,
    );
  const contains = (title, str) => section(title)?.textContent.includes(str);
  const waitIn = (title, str) => wait(`${title}: ${str}`, () => contains(title, str));
  // Problems that belong to no page are banners above the pages.
  const alertText = () =>
    [...document.querySelectorAll('.shell-content>.mb-banner[role=alert]')].map((e) => e.textContent).join(' ');
  // Every action that transmits, deletes or changes a radio asks first, in a dialog of the app. It is answered by its
  // button, or by Cancel for a No.
  const answer = async (title, { says = [], no = false } = {}) => {
    const dialog = await wait('question: ' + title, () =>
      [...document.querySelectorAll('dialog[open]')].find((d) => d.querySelector('h2')?.textContent === title),
    );
    for (const text of says)
      if (!dialog.textContent.includes(text)) throw Error(`Question without "${text}": ${dialog.textContent}`);
    if (no) await click('Cancel', dialog);
    else {
      const last = () => [...dialog.querySelectorAll('.mb-dialog__footer button')].at(-1);
      (await wait('answer to: ' + title, () => usable(last()) && last())).click();
      await sleep(150);
    }
    await wait('question closed: ' + title, () => !dialog.isConnected);
  };
  const scripted = (name) => window.go.main.SmokeControl[name]();
  const consoleText = () => document.querySelector('[aria-label="Radio console"]')?.textContent || '';
  // Sidebar pages (S4a shell); a page keeps its state while another is shown.
  const page = (name) => click(name, document.querySelector('nav[aria-label="Pages"]'));
  // The radio switcher (docs/ux/03 §4.1): the selected radio is named on its button; the list opens on a click.
  const activeRadio = () => document.querySelector('.shell-switcher-trigger .shell-switcher-name')?.textContent;
  const radioOptions = () => [...document.querySelectorAll('.shell-switcher-option')].map((o) => o.dataset.radio);
  const openSwitcher = async () => {
    document.querySelector('.shell-switcher-trigger').click();
    await wait('radio list', () => document.querySelector('[role=listbox][aria-label="Radio sessions"]'));
  };
  const closeSwitcher = async () => {
    document
      .querySelector('[role=dialog][aria-label="Switch radio"]')
      .dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await wait('radio list closed', () => !document.querySelector('[aria-label="Radio sessions"]'));
  };
  const radio = async (id) => {
    await openSwitcher();
    const o = document.querySelector(`.shell-switcher-option[data-radio="${id}"]`);
    if (!o) throw Error('radio not listed: ' + id);
    o.click();
    await wait('radio ' + id, () => activeRadio() === id);
  };
  const passphrase = 'native-smoke-passphrase-0123';
  const errors = [];
  const record = (e) => errors.push(String(e.message || e.reason || e));
  window.addEventListener('error', record);
  window.addEventListener('unhandledrejection', record);
  // A person using this window changes what the script sees. The script's own events are never trusted, so a trusted one is
  // real input: it is kept from the page, and a failure names it (what was clicked or that a key was pressed, not which key).
  const outside = [];
  const inputEvents =
    'pointerdown pointerup mousedown mouseup click auxclick dblclick contextmenu keydown keypress keyup wheel'.split(
      ' ',
    );
  const blockInput = (e) => {
    if (!e.isTrusted) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (['pointerdown', 'keydown'].includes(e.type) && outside.length < 20)
      outside.push(
        `${e.type === 'keydown' ? 'key press' : `click on "${e.target.closest?.('button,a,label,input,select')?.textContent.trim().slice(0, 40) ?? ''}"`} in "${current}"`,
      );
  };
  for (const type of inputEvents) window.addEventListener(type, blockInput, { capture: true, passive: false });
  try {
    await wait('native binding', () => {
      const d = window.go?.main?.Desktop;
      return (
        d?.Request &&
        d.OpenBackup &&
        d.GetPreferences &&
        d.SetPreferences &&
        d.SetCloseGuard &&
        window.go.main.SmokeControl?.DeclineNext &&
        window.runtime?.EventsEmit &&
        window.runtime.Quit
      );
    });
    step('version');
    const version = JSON.parse(await window.go.main.Desktop.Request('version', 'default', '')).version;
    await wait(
      'version render',
      () =>
        document.querySelector('.shell-status')?.textContent.includes('v' + version) &&
        document.querySelector('.shell-brand')?.textContent.trim() === 'MeshBridge' &&
        document.querySelector('.shell-brand img').naturalWidth > 0,
    );

    step('first start');
    await setupStep('Connect your first radio');
    // Not before: with a connected radio in the list this would not be a first start.
    await window.go.main.SmokeControl.StartRemote();

    step('preferences, window theme and close guard');
    const desktop = window.go.main.Desktop;
    if (!['dark', 'light'].includes(document.documentElement.dataset.theme))
      throw Error('Theme not applied before the app rendered');
    if ((await desktop.GetPreferences()) !== '{}')
      throw Error('Fresh preferences are not empty: ' + (await desktop.GetPreferences()));
    await desktop.SetPreferences(
      JSON.stringify({
        version: 1,
        theme: 'light',
        experienceLevel: 'advanced',
        lastRadio: 'default',
        lastByRadio: { default: { page: 'overview', tab: '' } },
      }),
    );
    const savedPrefs = JSON.parse(await desktop.GetPreferences());
    if (savedPrefs.theme !== 'light' || savedPrefs.experienceLevel !== 'advanced' || 'window' in savedPrefs)
      throw Error('Preferences round trip: ' + JSON.stringify(savedPrefs));
    for (const bad of [
      { version: 1, window: { x: 0, y: 0, width: 900, height: 700, maximised: false } },
      { version: 1, theme: 'blue' },
      { version: 1, secret: 'x' },
    ]) {
      let refused = false;
      try {
        await desktop.SetPreferences(JSON.stringify(bad));
      } catch {
        refused = true;
      }
      if (!refused) throw Error('Invalid preferences accepted: ' + JSON.stringify(bad));
    }
    // Restore what the renderer loaded ('{}', the defaults): its own saves build on that copy, not on this direct write.
    await desktop.SetPreferences(JSON.stringify({ version: 1 }));
    // A guarded quit asks first; answering No keeps the window (and this script) running.
    const guard = 'Native smoke: 1 unsaved change will be lost.';
    await desktop.SetCloseGuard(guard);
    await scripted('DeclineNext');
    window.runtime.Quit();
    const asked = guard + '\n\nQuit anyway?';
    let prompt = '';
    for (
      const until = Date.now() + 15000;
      Date.now() < until && (prompt = await window.go.main.SmokeControl.LastPrompt()) !== asked;
    )
      await sleep(100);
    if (prompt !== asked) throw Error('Close guard prompt: ' + prompt);
    await desktop.SetCloseGuard('');

    step('theme from the command palette');
    // Chosen the way a user does (Ctrl+K, search, Enter); the restart check reads the theme this saves.
    const command = async (query, label) => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
      const input = await wait('command palette', () =>
        document.querySelector('[role=combobox][aria-label="Search commands, pages and settings"]'),
      );
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(input, query);
      input.dispatchEvent(new Event('input', { bubbles: true }));
      await wait('command ' + label, () =>
        document.getElementById(input.getAttribute('aria-activedescendant') ?? '')?.textContent.includes(label),
      );
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
      await wait(
        'command palette closed',
        () => !document.querySelector('[role=combobox][aria-label="Search commands, pages and settings"]'),
      );
    };
    const storedTheme = async () => JSON.parse(await desktop.GetPreferences()).theme;
    await command('dark theme', 'Use the dark theme');
    await wait(
      'dark theme applied and saved',
      async () => document.documentElement.dataset.theme === 'dark' && (await storedTheme()) === 'dark',
    );
    await command('system theme', 'Use the system theme');
    await wait('system theme saved', async () => (await storedTheme()) === 'system');

    step('settings and help');
    await page('Settings');
    await fill('Theme', 'dark');
    await wait('dark theme from the settings', () => document.documentElement.dataset.theme === 'dark');
    await fill('Theme', 'system');
    await wait('system theme saved again', async () => (await storedTheme()) === 'system');
    await fill('Open MeshBridge with', 'overview');
    await wait('start page saved', async () => JSON.parse(await desktop.GetPreferences()).startPage === 'overview');
    await fill('Open MeshBridge with', 'last');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'F1', bubbles: true }));
    await waitIn('About MeshBridge', 'GPL-3.0-only');
    await page('Overview');

    step('raw console');
    // The setup was left through the sidebar; the Overview of a radio that was never connected leads back to it.
    await click('Connect a radio');
    await chooseSimulator();
    await fill('Firmware', 'raw', setup());
    await click('Connect', setup());
    await setupStep('Your radio is connected', 30000);
    await wait('connected', () => document.querySelector('#status')?.textContent === 'Connected');
    await wait(
      'setup remembered',
      async () => JSON.parse(await desktop.GetPreferences()).onboarding?.state === 'completed',
    );
    await click('Open the console');
    await fill('Input', 'native-raw-smoke');
    await click('Send');
    await wait('raw echo', () => consoleText().includes('[RX] native-raw-smoke'));
    await setCheck('Hex view', true);
    await wait('hex view', () => consoleText().includes('[RX] 6e61746976652d7261772d736d6f6b65'));
    await setCheck('Hex view', false);
    await wait('text view', () => consoleText().includes('[RX] native-raw-smoke'));

    step('console export via native save dialog');
    await click('Export log…');
    await waitIn('Raw console', 'The console log was exported.');
    await scripted('ReuseNext');
    await click('Export log…');
    await waitIn('Raw console', 'choose a new export file');
    await scripted('CancelNext');
    await click('Export log…');
    await waitIn('Raw console', 'Nothing was exported.');
    if (contains('Raw console', 'choose a new export file')) throw Error('The error of the last export is still shown');

    step('second radio and profile');
    await addSimulator('second', 'meshtastic', 'smoke-mt');
    await wait(
      'isolated console',
      () => document.querySelector('[aria-label="Radio console"]') && !consoleText().includes('native-raw-smoke'),
    );
    await cfgTab('Saved connections');
    await wait('connection saved', () => byAria('Edit second'));
    await cfgTab('Radios');

    step('overview');
    await page('Overview');
    await wait('radio connected', () => document.querySelector('.overview__strip')?.textContent.includes('Connected'));
    await waitIn('Key settings', 'United States');
    await wait('nothing to look at', () =>
      document.querySelector('main').textContent.includes('Everything looks fine'),
    );
    section('Key settings').querySelector('button[aria-label^="Hop limit: "]').click();
    await wait(
      'setting opened',
      () => cfgControl('Hop limit') && document.activeElement === cfgControl('Hop limit'),
      30000,
    );

    step('meshtastic chat');
    await page('Messages');
    // The simulator answers a channel message in the channel and, as "Demo peer", directly.
    await wait('channel open', () => thread()?.querySelector('h2')?.textContent === 'Demo');
    await fill('Message', 'native-chat-smoke');
    await click('Send');
    await threadSays('Chatty peer heard: native-chat-smoke');
    await openConversation('Demo peer');
    await threadSays('Echo: native-chat-smoke');
    // Delivery outcomes from the simulator's routing: destination ACK, implicit relay ACK (unconfirmed), routing failure.
    for (const [dest, text, cls] of [
      ['87654321', 'Delivered', 'status-delivered'],
      ['0d15ea5e', 'Passed on by another radio, delivery not confirmed', 'status-unconfirmed'],
      ['0badc0de', 'Not delivered: nobody answered after several tries', 'status-failed'],
    ]) {
      await click('New message');
      const more = await wait('more options', () => thread()?.querySelector('details'));
      if (!more.open) more.querySelector('summary').click();
      await fill('Node ID', dest, thread());
      await click('Write to this node');
      await fill('Message', 'dlv-' + dest);
      await click('Send');
      await wait(
        'delivery ' + dest,
        () => messageRow('dlv-' + dest)?.querySelector('.' + cls)?.textContent === text,
        30000,
      );
    }

    step('history, search and export');
    await openConversation('All messages');
    await threadSays('Echo: native-chat-smoke');
    const messageSearch = document.querySelector('[aria-label="Search messages"]');
    const searchFor = async (text) => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(messageSearch, text);
      messageSearch.dispatchEvent(new Event('input', { bubbles: true }));
      await sleep(80);
    };
    await searchFor('no-such-message-text');
    await threadSays('Nothing found');
    await searchFor('');
    await threadSays('Echo: native-chat-smoke');
    await clickAria('More for these messages');
    await chooseItem('Mark all as read');
    await threadSays('All are marked as read.');
    await clickAria('More for these messages');
    await chooseItem('Export the messages shown here…');
    await threadSays('The messages are exported.');

    step('offline outbox and explicit release');
    await page('Radios');
    await clickAria('Disconnect second');
    await page('Messages');
    await openConversation('Demo');
    await threadSays('Not connected: the message is kept in the outbox');
    await fill('Message', 'native-offline-draft');
    await click('Save to outbox');
    await wait('draft in the outbox', () => messageRow('native-offline-draft')?.textContent.includes('In outbox'));
    await page('Radios');
    await clickAria('Connect second');
    await page('Messages');
    await openConversation('Demo');
    await click('Release to radio');
    await answer('Send this message now?', { no: true });
    await sleep(600);
    if (messageRow('Chatty peer heard: native-offline-draft') || !button('Release to radio'))
      throw Error('Declined release still transmitted');
    await click('Release to radio');
    await answer('Send this message now?', { says: ['It is sent once', 'second'] });
    await threadSays('Chatty peer heard: native-offline-draft');

    step('meshtastic settings: direct channel write and secrets');
    await page('Configuration');
    await cfgTab('General'); // the overview step opened a setting on another tab
    await cfgReady();
    // Channels are a list; a slot opens in a slide-out with the same rows as every other panel.
    await cfgTab('Channels');
    await wait('channel list', () =>
      document.querySelector('[aria-label="Channel slots"]')?.textContent.includes('Primary'),
    );
    // Direct write: rename the primary channel (firmware saves channels without a reboot).
    await click('Edit', document.querySelector('[aria-label="Channel slots"] li:nth-child(1)'));
    await cfgSet('Name', 'smoke-ch');
    let review = await applyAll(),
      dlg;
    if (/restart/i.test(review)) throw Error('Direct channel write asked for a restart: ' + review);
    if (!review.includes('smoke-ch')) throw Error('Review did not list the new name: ' + review);
    await closeSlideOut();
    // Enabling an empty slot is a role-only change: no secret opt-in, nothing secret is sent (empty key = primary key).
    await wait('channel list', () =>
      document.querySelector('[aria-label="Channel slots"]')?.textContent.includes('smoke-ch'),
    );
    await click('Edit', document.querySelector('[aria-label="Channel slots"] li:nth-child(2)'));
    const roleOptions = [...(await wait('role', () => cfgControl('Role'))).options].map((o) => o.value);
    if (!roleOptions.includes('SECONDARY') || !roleOptions.includes('DISABLED'))
      throw Error('Channel role select options: ' + roleOptions);
    await cfgSet('Name', 'smoke-ch1');
    await cfgSet('Role', 'SECONDARY');
    review = await applyAll();
    if (/secret|\bKey\b/.test(review)) throw Error('Role-only enable involved a key: ' + review);
    await closeSlideOut();
    // A slot whose stored key is one byte (public default) is refused on enable until an explicit key is supplied.
    await wait('channel list', () =>
      document.querySelector('[aria-label="Channel slots"]')?.textContent.includes('smoke-ch1'),
    );
    await click('Edit', document.querySelector('[aria-label="Channel slots"] li:nth-child(3)'));
    await cfgSet('Role', 'SECONDARY');
    await click('Change…', cfgRow('Key'));
    await wait('key field', () => cfgControl('Key'));
    await cfgSet('Key', 'AQ==');
    review = await applyAll();
    if (review.includes('AQ==')) throw Error('Written secret shown in the review: ' + review);
    if (!review.includes('Changed (not shown)')) throw Error('Secret change not marked in the review: ' + review);
    await cfgSet('Role', 'DISABLED');
    await applyAll();
    await cfgSet('Role', 'SECONDARY');
    // The radio refuses this enable before anything is written: the review is not offered and the panel says why, in words.
    await click('Review and apply…');
    await wait('one-byte key refused', () => document.body.textContent.includes('publicly known default key'), 60000);
    await wait('key needed shown on the panel', () => document.body.textContent.includes('A key is needed'));
    if (/settings\.psk|allowSecrets/.test(document.body.textContent))
      throw Error('Raw field text shown for the key refusal');
    if (reviewDialog()) throw Error('A review was offered for a refused section');
    await click('Change…', cfgRow('Key'));
    await wait('key field', () => cfgControl('Key'));
    await cfgSet('Key', 'AAEC'); // client-side length check (3 bytes): nothing is sent
    await wait('length refused', () => cfgRow('Key')?.textContent.includes('Must be exactly'));
    await cfgSet('Key', 'AAECAwQFBgcICQoLDA0ODw==');
    review = await applyAll(60000);
    if (review.includes('AAECAwQFBgcICQoLDA0ODw')) throw Error('Written secret shown in the review: ' + review);
    if (!review.includes('Changed (not shown)')) throw Error('Secret write not marked in the review');
    await closeSlideOut();
    await wait('channel list', () =>
      document.querySelector('[aria-label="Channel slots"]')?.textContent.includes('Slot 2'),
    );
    await wait('slot 2 in use', () =>
      [...document.querySelectorAll('[aria-label="Channel slots"] li')][2]?.textContent.includes('Secondary'),
    );

    step('meshtastic settings: stale value refused');
    await cfgTab('Radio');
    // Enum options come from the field metadata: policy-excluded presets are not offered.
    const presets = [...(await wait('modem preset', () => cfgControl('Modem preset'))).options].map((o) => o.value);
    if (!presets.includes('MEDIUM_FAST') || presets.some((v) => /^(LITE|NARROW)_/.test(v)))
      throw Error('modem_preset options: ' + presets);
    // Bounds are checked client-side: the row says so and the review refuses to apply.
    await cfgSet('Hop limit', 9);
    await wait('bound shown', () => cfgRow('Hop limit')?.textContent.includes('Must be 1–7'));
    dlg = await openReview();
    if (!dlg.textContent.includes('must be 1–7'))
      throw Error('Out-of-bounds value not refused in the review: ' + dlg.textContent);
    if (applyButton(dlg) && !applyButton(dlg).getAttribute('aria-disabled') && !applyButton(dlg).disabled)
      throw Error('Apply was offered for an invalid value');
    await click('Cancel', dlg);
    const lora = JSON.parse(
      await window.go.main.Desktop.Request('meshtastic/section?section=config.lora', 'second', ''),
    );
    const hop = lora.fields.find((f) => f.path === 'hop_limit').value;
    // Another client changes the same setting after it was read here.
    await cfgSet('Hop limit', hop === 6 ? 7 : 6);
    await window.go.main.Desktop.Request(
      'meshtastic/section/set',
      'second',
      JSON.stringify({
        local: lora.local,
        section: 'config.lora',
        revision: lora.revision,
        expected: { hop_limit: hop },
        changes: { hop_limit: hop === 4 ? 5 : 4 },
        confirm: true,
      }),
    );
    dlg = await openReview();
    for (const c of dlg.querySelectorAll('input[type=checkbox]')) if (!c.checked) c.click();
    await sleep(150);
    applyButton(dlg).click();
    await wait(
      'stale refused',
      () => dlg.textContent.includes('changed on the radio after you read it') && dlg.textContent.includes('Failed'),
      60000,
    );
    if (/refresh before editing|hop_limit/.test(dlg.textContent))
      throw Error('Raw refusal text shown in the review: ' + dlg.textContent);
    await click('Close', dlg);
    await wait('review closed', () => !reviewDialog());
    await wait('stale shown on the panel', () => document.body.textContent.includes('Changed on the radio'));
    await click('Read again');
    await wait('panel read again', () => !document.body.textContent.includes('Changed on the radio'));
    await click('Discard');

    step('meshtastic settings: rebooting writes');
    await cfgTab('Position');
    await cfgSet('Share position every', 900);
    review = await applyAll(120000);
    if (!/restart/i.test(review)) throw Error('Rebooting write did not say the radio restarts: ' + review);
    await cfgTab('General');
    await cfgSet('Long name', 'Smoke Owner');
    review = await applyAll(120000);
    if (!/restart/i.test(review)) throw Error('Owner write did not say the radio restarts: ' + review);

    step('meshtastic settings: written, unverified (radio held down after reboot)');
    await cfgTab('Position');
    await cfgSet('Share position every', 1200);
    await window.go.main.SmokeControl.HoldMeshtasticSimulator('smoke-mt');
    dlg = await openReview();
    for (const c of dlg.querySelectorAll('input[type=checkbox]')) if (!c.checked) c.click();
    await sleep(150);
    applyButton(dlg).click();
    await wait('write shown as a job', () =>
      document.querySelector('.shell-jobs')?.textContent.includes('Writing Position (second)'),
    );
    await wait('progress', () => dlg.textContent.includes('Waiting for the radio to restart'));
    await click('Continue in background', dlg);
    if (!button('Diagnostics', document.querySelector('nav[aria-label="Pages"]')))
      throw Error('UI blocked during a rebooting write');
    const heldAt = Date.now();
    let lastNote = 0;
    await wait(
      'written, unverified',
      () => {
        if (Date.now() - lastNote > 10000) {
          lastNote = Date.now();
          const s = current;
          step(
            `written, unverified: ${Math.round((Date.now() - heldAt) / 1000)} s jobs=[${document.querySelector('.shell-jobs')?.textContent}] footer=[${document.querySelector('.cfg-footer__summary')?.textContent}] banners=[${[...document.querySelectorAll('.mb-banner')].map((b) => b.textContent.slice(0, 70)).join(' | ')}]`,
          );
          current = s;
        }
        return [...document.querySelectorAll('[role=alert],[role=status]')].some(
          (e) => visible(e) && e.textContent.includes('Written, unverified'),
        );
      },
      150000,
    );
    if (document.body.textContent.includes('Verified config.position'))
      throw Error('Unverified write rendered as success');
    if (!(await window.go.main.SmokeControl.ReleaseMeshtasticSimulator())) throw Error('Simulator hold never engaged');
    await wait('reconnected after hold', () => document.querySelector('#status')?.textContent === 'Connected', 60000);
    // The warning stays until a read works; the radio can still be synchronizing, so ask again as a user would.
    await wait(
      'panel read again',
      async () => {
        button('Read again')?.click();
        await sleep(1000);
        return !document.body.textContent.includes('Written, unverified');
      },
      60000,
    );
    // The radio saved the change before it restarted: the read shows it and nothing is left to send or discard.
    await wait(
      'written value read back',
      () =>
        cfgValue('Share position every') === '1200' &&
        document.querySelector('.cfg-footer__summary')?.textContent === 'No unsaved changes',
    );
    if (button('Discard')) throw Error('Discard is offered although nothing is unsent');

    step('settings search and settings in the command palette');
    await command('hop_limit', 'Hop limit');
    await wait(
      'setting opened and focused',
      () => {
        const c = cfgControl('Hop limit');
        return !!c && document.activeElement === c;
      },
      30000,
    );
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'f', ctrlKey: true, bubbles: true }));
    const search = await wait('search focused', () => {
      const e = document.activeElement;
      return e?.getAttribute('aria-label') === 'Search settings' && e;
    });
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(search, 'telemetry');
    search.dispatchEvent(new Event('input', { bubbles: true }));
    await wait(
      'search result in Modules',
      () =>
        document.querySelector('nav[aria-label=Modules] [aria-current]')?.textContent.startsWith('Telemetry') &&
        document.querySelectorAll('.mb-row').length > 0 &&
        !cfgRow('Hop limit'),
      30000,
    );
    search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await wait('search cleared', () => search.value === '');
    if (document.querySelector('.cfg-footer__summary')?.textContent !== 'No unsaved changes')
      throw Error('Searching changed a setting');

    step('meshtastic full backup and restore');
    const making = 'Create a backup',
      restoring = 'Restore a backup';
    await page('Maintenance');
    await fill('Backup passphrase', passphrase);
    await click('Create backup…');
    await waitIn(making, 'Backup saved.');
    await page('Configuration');
    await cfgTab('Radio');
    await cfgSet('Hop limit', 2);
    review = await applyAll();
    if (/restart/i.test(review)) throw Error('Hop limit write asked for a restart: ' + review);
    await page('Maintenance');
    const compareBackup = async () => {
      await click('Choose backup file…');
      await waitIn(restoring, 'Backup file chosen.');
      await fill('Passphrase of the backup', passphrase);
      await click('Show differences');
    };
    await compareBackup();
    await wait('differences in words', () => /Hop limit\s*2 → /.test(section(restoring)?.textContent), 60000);
    if (!contains(restoring, 'The backup was made without keys and passwords.'))
      throw Error('Skipped channel key not explained: ' + section(restoring).textContent);
    if (/hop_limit|settings\.psk|config\./.test(section(restoring).textContent))
      throw Error('Raw field names in the differences: ' + section(restoring).textContent);
    await clickAria('Restore LoRa radio');
    await answer('Restore LoRa radio?', { says: ['second', 'Hop limit', '2 → '] });
    await wait('restored', () => contains(restoring, 'LoRa radio was restored and checked.'), 60000);
    await click('Export configuration report…');
    await waitIn('Configuration report', 'Report saved.');

    step('meshcore radio');
    await addSimulator('third', 'meshcore');
    await page('Messages');
    await wait('channel name read from the radio', () => thread()?.querySelector('h2')?.textContent === 'Public');
    await fill('Message', 'native-core-smoke');
    await click('Send');
    await threadSays('Demo channel reply');

    step('meshcore device administration');
    await page('Configuration');
    const coreIdentity = JSON.parse(await window.go.main.Desktop.Request('state', 'third', '')).meshcore.self.key;
    const direct = async (route, body) =>
      JSON.parse(await window.go.main.Desktop.Request(route, 'third', body ? JSON.stringify(body) : ''));
    await wait('device read', () => cfgValue('Name') === 'Demo local', 30000);
    await cfgSet('Name', 'Native smoke core');
    await cfgSet('Latitude', '12.5');
    await cfgSet('Longitude', '-45.25');
    await click('Sync clock');
    await answer('Set the radio clock?', { says: ['third'] });
    await waitIn('Clock', 'matches this computer');
    await cfgTab('Radio');
    await cfgSet('Frequency', '915.125');
    await cfgSet('Transmit power', 14);
    await cfgTab('Privacy & contacts');
    await cfgSet('Approve contacts manually', true);
    // One review for sections that share one device record: every write must expect what the one before left behind.
    dlg = await openReview();
    if (!applyButton(dlg).getAttribute('aria-disabled')) throw Error('RF change offered without the authorisation');
    await click('Cancel', dlg);
    review = await applyAll(60000);
    for (const text of ['Demo local', '915.125 MHz', '14 dBm', 'authorised for my location'])
      if (!review.includes(text)) throw Error(`MeshCore review without "${text}": ` + review);
    const written = await direct('meshcore/device');
    if (
      written.self.name !== 'Native smoke core' ||
      written.position.latE6 !== 12500000 ||
      written.position.lonE6 !== -45250000 ||
      written.rf.frequencyKHz !== 915125 ||
      written.rf.power !== 14 ||
      written.self.policy.manualContacts !== 1
    )
      throw Error('MeshCore device settings not written: ' + JSON.stringify(written));

    step('meshcore contact approval');
    const savedContacts = () => document.querySelector('[role=region][aria-label="Saved contacts"]')?.textContent ?? '';
    await page('Nodes & map');
    await cfgTab('Contacts');
    await waitIn('New contacts', 'Demo pending');
    await clickAria('Save Demo pending');
    await answer('Save Demo pending as a contact?', { says: ['Compare the key'] });
    await wait(
      'approved',
      () => savedContacts().includes('Demo pending') && contains('New contacts', 'Nobody is waiting.'),
    );
    await clickAria('Details of Demo peer');
    await click('Remove contact');
    await answer('Remove Demo peer?', { no: true });
    await sleep(600);
    if (!savedContacts().includes('Demo peer')) throw Error('Declined removal changed contacts');
    await closeSlideOut();
    await page('Configuration');

    step('meshcore channel administration');
    const channelKey = '00112233445566778899aabbccddeeff',
      channelList = () => document.querySelector('[aria-label="Channel slots"]')?.textContent ?? '';
    await cfgTab('Channels');
    await wait('channels read', () => channelList().includes('Public') && button('Add channel'), 30000);
    await click('Add channel');
    await cfgSet('Name', 'smoke-gone');
    // The radio needs the key with every channel write; the row says so, and the review refuses to apply without it.
    await wait('key asked for', () => cfgRow('Key')?.textContent.includes('needs it with every change'));
    dlg = await openReview();
    if (!applyButton(dlg).getAttribute('aria-disabled')) throw Error('Channel without a key could be applied');
    await click('Cancel', dlg);
    const giveKey = async () => {
      await click('Change…', cfgRow('Key'));
      await wait('key field', () => cfgControl('Key'));
      await cfgSet('Key', channelKey);
    };
    await giveKey();
    review = await applyAll();
    if (review.includes(channelKey)) throw Error('Written channel key shown in the review: ' + review);
    if (!review.includes('Changed (not shown)')) throw Error('Channel key not marked in the review: ' + review);
    await closeSlideOut();
    await wait('slot 1 listed', () => channelList().includes('smoke-gone'), 30000);
    // The next free slot is slot 2.
    await click('Add channel');
    await wait('slot 2 opened', () => document.querySelector('.mb-slideout')?.textContent.includes('Channel 2'));
    await cfgSet('Name', 'smoke-slot');
    await giveKey();
    await applyAll();
    await closeSlideOut();
    await wait('slot 2 listed', () => channelList().includes('smoke-slot'), 30000);
    byAria('Edit channel 1').click();
    await cfgSet('Delete this channel', true);
    review = await applyAll();
    if (!review.includes('removed from the radio')) throw Error('Channel deletion without its warning: ' + review);
    await closeSlideOut();
    await wait(
      'slot 1 gone, slot 2 kept',
      () => !channelList().includes('smoke-gone') && channelList().includes('smoke-slot'),
      30000,
    );
    if (document.documentElement.outerHTML.includes(channelKey)) throw Error('Channel key left in the page');

    step('meshcore local administration');
    await cfgTab('Advanced');
    await cfgSet('Airtime factor', 2);
    await applyAll();
    // Stale value: another client changes tuning after this page read it; the page's expected value must be refused.
    const readTuning = await direct('meshcore/tuning');
    if (readTuning.airtimeFactorMilli !== 2000) throw Error('Tuning not written: ' + JSON.stringify(readTuning));
    await wait('tuning shown', () => cfgValue('Airtime factor') === '2' && cfgValue('gps') !== undefined);
    await cfgSet('Airtime factor', 2.5);
    await direct('meshcore/tuning/set', {
      identity: coreIdentity,
      expected: readTuning,
      tuning: { ...readTuning, airtimeFactorMilli: 3000 },
      confirm: true,
    });
    dlg = await openReview();
    applyButton(dlg).click();
    await wait('stale tuning refused', () => dlg.textContent.includes('changed on the radio after you read it'), 30000);
    await click('Close', dlg);
    await wait('review closed', () => !reviewDialog());
    await wait('stale shown on the panel', () => contains('Tuning', 'Changed on the radio'));
    await click('Read again', section('Tuning'));
    await wait('panel read again', () => !contains('Tuning', 'Changed on the radio'));
    await click('Discard');
    await wait('tuning reread', () => cfgValue('Airtime factor') === '3');
    await cfgSet('gps', 1);
    await applyAll();
    await cfgTab('Privacy & contacts');
    await cfgSet('Add repeaters automatically', true);
    await click('Show 1 advanced setting', section('Automatic contact add'));
    await cfgSet('Hop limit for automatic adding', 3);
    await applyAll();
    // Two options of one section go out as two requests. The second is refused: the first stays applied, and both are said.
    await cfgTab('Radio');
    await cfgSet('Path ID size', 1);
    await cfgSet('Repeat traffic for others', true);
    dlg = await openReview();
    applyButton(dlg).click();
    await wait(
      'repeating refused on a disallowed frequency',
      () => dlg.textContent.includes('does not allow repeating on the current frequency') && button('Close', dlg),
      30000,
    );
    await click('Close', dlg);
    await wait('partial result shown', () => contains('Repeat options', 'Path ID size was applied and verified'));
    await click('Read again', section('Repeat options'));
    await wait('only the refused option is unsent', () =>
      document.querySelector('.cfg-footer__summary')?.textContent.startsWith('1 unsaved'),
    );
    await click('Discard');
    const options = await direct('meshcore/radio-options');
    if (options.pathHashMode !== 1 || options.clientRepeat !== false)
      throw Error('Repeat options: ' + JSON.stringify(options));
    await page('Diagnostics');
    await waitIn('Radio', 'Battery');
    await waitIn('Sensors', '21.5');
    await page('Nodes & map');
    await cfgTab('Contacts');
    const announce = 'Announce this radio',
      slide = () => document.querySelector('.mb-slideout'),
      slideSays = (text) => wait('contact: ' + text, () => slide()?.textContent.includes(text));
    await click('Announce nearby');
    await answer('Announce this radio?', { says: ['location sharing', 'Radios in direct range'] });
    await waitIn(announce, 'Sent to radios nearby.');
    await click('Export my contact card…');
    await waitIn(announce, 'Your contact card was saved.');
    await clickAria('Details of Demo peer');
    await slideSays('22'.repeat(32));
    await click('Reset route', slide());
    await answer('Reset the route to Demo peer?');
    await slideSays('The route was reset.');
    await click('Share nearby', slide());
    await answer('Share Demo peer?', { says: ['radios in direct range'] });
    await slideSays('Sent to radios nearby.');
    await click('Export contact card…', slide());
    await slideSays('The contact card was saved.');
    await closeSlideOut();
    await page('Remote nodes');
    await wait('no remote nodes', () => document.body.textContent.includes('No repeaters, room servers or sensors'));

    step('meshcore encrypted backup and restore');
    await page('Maintenance');
    await fill('Backup passphrase', passphrase);
    await fill('Channels in the backup', 'all');
    await click('Create backup…');
    await answer('Save secrets in the backup?', { says: ['Every channel key'] });
    await waitIn(making, 'Backup saved.');
    await page('Configuration');
    await cfgTab('General');
    await wait('name reread', () => cfgValue('Name') === 'Native smoke core');
    await cfgSet('Name', 'Changed before restore');
    await cfgTab('Advanced');
    await cfgSet('Airtime factor', 4);
    await applyAll();
    await page('Maintenance');
    await compareBackup();
    await wait(
      'both differences',
      () => byAria('Restore Tuning') && contains(restoring, 'What a backup never restores'),
      30000,
    );
    await clickAria('Restore Name');
    await answer('Restore Name?', { says: ['Changed before restore → Native smoke core'] });
    await wait('name restored', () => contains(restoring, 'Name was restored and checked.'), 30000);
    await page('Configuration');
    await cfgTab('General');
    await wait('restored name shown', () => cfgValue('Name') === 'Native smoke core', 30000);
    await page('Maintenance');
    // The differences were read again after the restore, so the next part can follow at once.
    await clickAria('Restore Tuning');
    await answer('Restore Tuning?');
    await wait('tuning restored', () => contains(restoring, 'Tuning was restored and checked.'), 30000);

    step('meshcore remote administration (simulated remote nodes)');
    const remote = () => document.querySelector('.remote .mb-panel'),
      says = (text) => remote()?.textContent.includes(text),
      node = (name) =>
        [...document.querySelectorAll('nav[aria-label="Remote nodes"] button')].find(
          (b) => usable(b) && b.textContent.startsWith(name),
        ),
      openNode = async (name) => {
        (await wait('node ' + name, () => node(name), 30000)).click();
        await wait('opened ' + name, () => remote()?.querySelector('h2').textContent === name && field('Password'));
      },
      login = async (password) => {
        await fill('Password', password, remote());
        await click('Log in', remote());
        if (field('Password')?.value) throw Error('Password input not cleared after submit');
      };
    await radio('remote');
    await page('Remote nodes');
    await openNode('Sim repeater');
    await fill('Password', 'é'.repeat(8), remote());
    await wait('over-long password refused', () => says('This password is too long.') && !button('Log in', remote()));
    await login('wrong-password');
    await wait('bad password', () => says('The node refused the login.'), 60000);
    await login('sim-admin');
    await wait('admin login', () => says('Logged in to Sim repeater as admin'), 60000);
    if (document.body.textContent.includes('sim-admin')) throw Error('Password echoed in the UI');
    await wait('login listed', () => node('Sim repeater')?.textContent.includes('logged in'));
    await click('Ask for status', remote());
    await wait('status', () => says('Running for'), 60000);
    await cfgTab('Telemetry');
    await click('Ask for telemetry', remote());
    await wait('telemetry', () => says('Voltage'), 60000);
    // A setting that can cut the node off needs the start of its key typed; then the deferred effect is shown.
    await cfgTab('Settings');
    await fill('Setting', 'radio', remote());
    await wait('strand risk note', () => says('This change can cut the node off'));
    await click('Read from the node', remote());
    await wait('radio read', () => field('Spreading factor', remote()), 60000);
    await fill('Spreading factor', '11', remote());
    await click('Apply to the node…', remote());
    const risk = await wait('strand risk question', () => document.querySelector('dialog[open]'));
    if (button('Change', risk)) throw Error('A change that can cut the node off was offered without typing');
    await fill('Type 44444444 to confirm', '44444444', risk);
    await answer('Change “Radio settings”?', { says: ['This can cut the node off', 'Sim repeater'] });
    await wait('radio set with pending note', () => says('It takes effect when the node restarts.'), 60000);
    // Remote password: sent once, cleared on submit, never echoed.
    await cfgTab('Access');
    await fill('Password to set', 'read-only', remote());
    await fill('New password', 'smoke-ro-pass', remote());
    await click('Set password…', remote());
    await answer('Set a new read-only password?', { says: ['Sim repeater'] });
    if (field('New password')?.value) throw Error('Remote password input not cleared');
    await wait('password set', () => says('The read-only password was set.'), 60000);
    if (document.body.textContent.includes('smoke-ro-pass')) throw Error('Remote password echoed');
    await cfgTab('Settings');
    await fill('Setting', 'advert.interval', remote());
    await click('Read from the node', remote());
    await wait('remote get', () => says('On the node: 120 min'), 60000);
    await fill('New value', 240, remote());
    await click('Apply to the node…', remote());
    await answer('Change “Advert interval, nearby”?', { says: ['Sim repeater', '120 min', '240 min'] });
    await wait('remote set', () => says('is now 240 min'), 60000);
    // Stale remote value: changed elsewhere after this UI read it.
    await click('Read again', remote());
    await wait('remote reread', () => says('On the node: 240 min') && button('Read again', remote()), 60000);
    await window.go.main.Desktop.Request(
      'meshcore/remote/set',
      'remote',
      JSON.stringify({
        identity: JSON.parse(await window.go.main.Desktop.Request('state', 'remote', '')).meshcore.self.key,
        key: '44'.repeat(32),
        name: 'advert.interval',
        expected: '240',
        value: '200',
        confirm: true,
      }),
    );
    await fill('New value', 180, remote());
    await click('Apply to the node…', remote());
    await answer('Change “Advert interval, nearby”?');
    await wait('stale remote value refused', () => says('changed on the node after you read it'), 60000);
    await click('Log out', remote());
    await wait('logout', () => says('Logged out.') && field('Password', remote()), 60000);
    // Local administration over the same browser-BLE lease (blocked by a core deadlock before def9efe).
    await page('Diagnostics');
    await wait('lease diagnostics', () => contains('Radio', 'Battery'), 30000);
    await page('Configuration');
    await cfgTab('Advanced');
    await wait('lease tuning', () => cfgValue('Airtime factor'), 30000);
    await page('Remote nodes');
    await openNode('Sim legacy');
    await login('sim-admin');
    await wait('legacy reason', () => says('too old for MeshBridge to change its settings'), 60000);
    // Silent node: the request times out; the rest of the UI stays usable and the result is never success.
    await openNode('Sim silent');
    await login('sim-admin');
    await wait('progress', () => remote().querySelector('[role=progressbar]'));
    await page('Maintenance');
    if (!button('Export configuration report…')) throw Error('Rest of the UI blocked during a remote operation');
    await page('Remote nodes');
    await wait('no response', () => says('The node did not answer in time.'), 120000);
    if (says('Logged in to Sim silent')) throw Error('Timeout rendered as success');

    step('observations: real simulator data with telemetry gaps (radio obs)');
    // Every connection gives one real battery sample. The last one comes more than three times as long after the
    // others as they are apart, which the views must show as a pause. A slow computer stretches every interval, so
    // the long one follows from those measured.
    await addSimulator('obs', 'meshtastic', 'smoke-obs');
    const connected = () =>
      wait('obs connected', () => document.querySelector('#status')?.textContent === 'Connected', 20000);
    const offline = () =>
      wait('obs disconnected', () => document.querySelector('#status')?.textContent !== 'Connected', 20000);
    const bridge = async (route, r = 'obs') => JSON.parse(await window.go.main.Desktop.Request(route, r, ''));
    const until = async (name, fn, ms = 30000) => {
      const end = Date.now() + ms;
      while (Date.now() < end) {
        const v = await fn();
        if (v) return v;
        await sleep(250);
      }
      throw new Error('Timeout: ' + name);
    };
    const batterySamples = async (count) => {
      const times = await until(`battery samples: ${count}`, async () => {
        const { points } = await bridge('observe/telemetry?node=!87654321&metric=device.battery_level');
        return points?.length >= count && points.map((p) => Date.parse(p.t)).sort((a, b) => a - b);
      });
      return Math.max(0, ...times.slice(1).map((t, i) => t - times[i])); // the longest interval in ms
    };
    for (const count of [1, 2, 3]) {
      await connected();
      const longest = await batterySamples(count);
      await sleep(count < 3 ? 2500 : Math.max(15000, 3 * longest + 2000));
      await clickAria('Disconnect obs');
      await offline();
      await clickAria('Connect obs');
    }
    await connected();
    await batterySamples(4);
    const timings = {};
    const ms = (selector) => Number(document.querySelector(selector)?.dataset.renderMs);
    const nodesPage = () => document.querySelector('.nodes');
    // The page reads what a radio heard every few seconds, so a change can take that long to show.
    const nodesSay = (text, ms = 20000) => wait('nodes: ' + text, () => nodesPage()?.textContent.includes(text), ms);
    const choose = async (name, text) => {
      await fill(name, text, nodesPage());
      const option = await wait(`${name}: ${text}`, () =>
        [...nodesPage().querySelectorAll('[role=listbox] [role=option]')].find(
          (e) => visible(e) && e.textContent.startsWith(text),
        ),
      );
      option.click();
      await wait(`${name} chosen`, () => field(name, nodesPage())?.value === text);
    };
    const csp = [];
    const onCsp = (e) => csp.push(e.blockedURI || e.violatedDirective);
    document.addEventListener('securitypolicyviolation', onCsp);
    const settingsPanel = () => document.getElementById('settings-panel-data');
    const settingsSay = (text) => wait('settings: ' + text, () => settingsPanel()?.textContent.includes(text), 20000);
    const mapsAndData = async () => {
      await page('Settings');
      await cfgTab('Maps & data');
    };
    step('observations: map package import through the native open dialog');
    await mapsAndData();
    await scripted('PickBrokenMap');
    await click('Import a map…', settingsPanel());
    await settingsSay('This is not a map file');
    await scripted('PickFixtureMap');
    await click('Import a map…', settingsPanel());
    await settingsSay('test_fixture_1.pmtiles was imported.');
    await waitIn('Offline maps', 'the file does not say who made it');
    // The production /maps/ asset route serves the style and tiles; the style points only at this origin.
    const pkg = (await bridge('maps/packages', 'default'))[0];
    const style = await (await fetch(`/maps/style/${pkg.id}`)).json();
    const tileUrls = Object.values(style.sources)
      .flatMap((x) => x.tiles ?? [])
      .map((u) => new URL(u.replaceAll(/[{}]/g, ''), location.href));
    if (
      !tileUrls.length ||
      tileUrls.some((u) => u.origin !== location.origin || !u.pathname.startsWith(`/maps/tile/${pkg.id}/`))
    )
      throw Error('style references a non-local tile URL: ' + tileUrls.join(', '));
    const tile = await fetch(`/maps/tile/${pkg.id}/0/0/0`);
    const body = new Uint8Array(await tile.arrayBuffer());
    if (!tile.ok || !body.byteLength) throw Error(`tile route: HTTP ${tile.status}`);
    // The fixture stores gzip tiles. The WebView must receive decoded tile data, or MapLibre cannot parse any tile.
    if (body[0] === 0x1f && body[1] === 0x8b) throw Error('tile route delivered gzip-compressed bytes to the WebView');
    step('observations: offline tiles, nodes and the dateline trail');
    await page('Nodes & map');
    await cfgTab('Map');
    await wait(
      'tiles rendered offline',
      () => nodesPage().querySelector('.obs-map-canvas[data-tiles=rendered]'),
      30000,
    );
    const mapProblem = nodesPage().querySelector('.nodes__main .mb-banner');
    if (mapProblem) throw Error('map problem shown: ' + mapProblem.textContent);
    await wait('markers', () => nodesPage().querySelectorAll('.obs-marker').length === 2);
    if (!nodesPage().querySelector('.obs-marker.obs-imprecise')) throw Error('reduced-precision marker missing');
    await wait('unplaced node', () =>
      nodesPage().querySelector('[aria-label="Without a location"]')?.textContent.includes('Chatty peer'),
    );
    await click('Distant node', nodesPage());
    await clickAria('Track of Distant node');
    await wait('dateline track', () => /[2-9]\d* places reported/.test(nodesPage().textContent), 30000);
    await click('Demo peer', nodesPage());
    await nodesSay('Distance: About ');
    step('observations: topology and Meshtastic traceroute');
    await cfgTab('Topology');
    await wait('confirmed links', () => nodesPage().querySelectorAll('line.obs-link-confirmed').length === 2);
    await choose('To', 'Distant node');
    await nodesSay('No traceroute to Distant node yet.');
    await click('Send traceroute', nodesPage());
    await answer('Send a traceroute to Distant node?', { says: ['It is sent by radio'] });
    await nodesSay('There: This radio → Demo peer (6.5 dB) → Chatty peer (2.25 dB) → Distant node', 70000);
    await wait('possible hop', () => nodesPage().querySelectorAll('line.obs-link-path').length === 1);
    timings.topology = ms('.nodes__graph');
    step('observations: telemetry gaps');
    await cfgTab('Readings');
    await choose('Node', 'Demo peer');
    await fill('Reading', 'device.battery_level', nodesPage());
    await wait(
      'a pause in the readings',
      () => /\d+ readings, [1-9]\d* pauses?\./.test(nodesPage().textContent),
      20000,
    );
    timings.telemetry = ms('.nodes__chart');
    const asList = [...nodesPage().querySelectorAll('.mb-segmented__option')].find(
      (e) => e.textContent.trim() === 'List',
    );
    asList.querySelector('input').click();
    await nodesSay('No readings for ');
    step('observations: export location opt-in');
    await click('Export…', nodesPage());
    const ex = await wait('export panel', panel);
    const optIn = field('Include locations', ex) ?? ex.querySelector('[role=switch]');
    if (optIn.getAttribute('aria-checked') !== 'false') throw Error('location opt-in must default to off');
    await fill('What', 'positions', ex);
    await panelSays('This is a list of locations.');
    if (button('Export…', ex)) throw Error('a list of locations could be exported without the opt-in');
    await fill('Format', 'kml', ex);
    await fill('What', 'telemetry', ex);
    if (field('Format', ex).value !== 'geojson' || field('Format', ex).querySelector('option[value=kml]'))
      throw Error('KML offered for readings');
    await fill('What', 'nodes', ex);
    // The panel remembers that KML was chosen.
    if (field('Format', ex).value !== 'kml') throw Error('the chosen format was forgotten');
    await fill('Format', 'geojson', ex);
    await click('Export…', ex);
    await panelSays('The file was saved.');
    optIn.click();
    await wait('location opt-in', () => optIn.getAttribute('aria-checked') === 'true');
    await click('Export…', ex);
    await answer('Include locations in the export?', { says: ['Anyone with the file'] });
    await panelSays('The file was saved.');
    await closeSlideOut();
    step('observations: retention and delete');
    await mapsAndData();
    const keep = await wait(
      'limits',
      () => section('Keep observations for')?.querySelector('input') && section('Keep observations for'),
    );
    for (const [name, value] of [
      ['Locations', 45],
      ['Readings', 46],
      ['Links', 47],
      ['At most, of each kind', 150000],
    ])
      await fill(name, value, keep);
    await click('Save…', keep);
    await answer('Use these limits for all radios?', { says: ['cannot be brought back'] });
    await settingsSay('The new limits are in use.');
    await page('Nodes & map');
    await cfgTab('Nodes');
    await click('Distant node', nodesPage());
    await click('Delete what is stored…', await wait('node details', panel));
    await answer('Delete everything stored about Distant node?', { says: ['obs'] });
    await wait('node history deleted', () => /[1-9]\d* stored entries were deleted\./.test(nodesPage().textContent));
    step('observations: radio separation and MeshCore trace');
    await radio('third');
    await page('Nodes & map');
    await cfgTab('Nodes');
    await nodesSay('Demo peer');
    if (nodesPage().textContent.includes('Distant node')) throw Error('a node of another radio is shown');
    await cfgTab('Topology');
    await nodesSay('There is nothing to trace yet');
    await radio('remote');
    await page('Nodes & map');
    await cfgTab('Topology');
    await wait(
      'route paths',
      () =>
        nodesPage().querySelector('line.obs-link-path') &&
        !nodesPage().querySelector('line.obs-link-confirmed') &&
        nodesPage().textContent.includes('Known route or possible hop, not a direct link'),
      20000,
    );
    timings.routePaths = ms('.nodes__graph');
    await choose('To', 'Sim repeater');
    await click('Send traceroute', nodesPage());
    await answer('Send a traceroute to Sim repeater?');
    await nodesSay('There: This radio → Repeater ab… (6 dB) → Sim repeater (4.5 dB)', 30000);
    document.removeEventListener('securitypolicyviolation', onCsp);
    const offsite = performance
      .getEntriesByType('resource')
      .map((e) => e.name)
      .filter((u) => !u.startsWith(location.origin + '/'));
    if (csp.length || offsite.length) throw Error(`external or blocked requests: ${[...csp, ...offsite].join(', ')}`);
    window.runtime.EventsEmit(
      'meshbridge:native-smoke-step',
      'observe render timings (ms, real simulator data): ' + JSON.stringify(timings),
    );
    step('native Bluetooth search in a saved connection (no device required)');
    await addSimulator('fourth', 'meshtastic');
    await cfgTab('Saved connections');
    await clickAria('Edit fourth');
    await panelSays('Saved connection fourth');
    await connectedBy('Bluetooth');
    if ([...field('Firmware', panel()).options].some((o) => o.value === 'raw'))
      throw Error('Raw console offered for Bluetooth');
    await click('Save', panel());
    await panelSays('Search for your radio and choose it.');
    await click('Search for radios', panel());
    // With the adapter off the OS ends the scan within milliseconds, so settle before choosing the path.
    const adapterOff = 'Bluetooth adapter off or unavailable';
    await wait(
      'search running or failed',
      () => button('Stop searching', panel()) || panel().textContent.includes(adapterOff),
    );
    await sleep(1500);
    if (button('Stop searching', panel())) {
      if (!panel().querySelector('[role=progressbar][aria-label="Searching for radios"]'))
        throw Error('Bluetooth search without progress');
      await click('Stop searching', panel());
      await panelSays('Search stopped.');
    } else {
      // No usable adapter on this host: the failure must be explained, not shown as an empty success.
      await panelSays(adapterOff);
      if (!button('Search for radios', panel())) throw Error('Search not offered again after it failed');
    }
    await moreOptions();
    await fill('Bluetooth address', 'AA:BB:CC:DD:EE:FF', panel());
    await fill('Firmware', 'meshcore', panel());
    await click('Save', panel());
    await wait('saved connection changed', () => !panel());

    step('remove radio');
    await cfgTab('Radios');
    await radioMenu('fourth', 'Remove radio…');
    await answer('Remove fourth from the list?', { no: true });
    await sleep(600);
    if (activeRadio() !== 'fourth') throw Error('Declined removal removed the radio');
    await radioMenu('fourth', 'Remove radio…');
    await answer('Remove fourth from the list?', { says: ['Its message history is kept.'] });
    await wait('radio removed', () => activeRadio() === 'default');
    await openSwitcher();
    await wait(
      'removed radio unlisted',
      () => radioOptions().includes('default') && !radioOptions().includes('fourth'),
    );
    await closeSwitcher();

    step('radio isolation');
    await radio('default');
    await wait('raw isolation', () => consoleText().includes('native-raw-smoke'));
    if (alertText()) throw Error('Unexpected UI error: ' + alertText());
    if (errors.length) throw Error(errors.join('; '));
    window.runtime.EventsEmit('meshbridge:native-smoke-result', 'PASS');
  } catch (e) {
    const radios = await window.go?.main?.Desktop?.Request('radios', 'default', '').catch((x) => String(x));
    const remotePanel = document.querySelector('.remote')?.textContent ?? '(none)';
    const mtPanel = (section('Meshtastic settings')?.textContent ?? '(none)').slice(-900);
    const chatPanel = (thread()?.textContent ?? '(none)').slice(-900);
    const shown = document.querySelector('nav[aria-label="Pages"] [aria-current="page"]')?.textContent ?? '(none)';
    const headings = [...document.querySelectorAll('h1,h2,h3')]
      .filter(visible)
      .map((h) => h.textContent.trim())
      .join(' | ');
    // On one line: CI shows the first line of the failure publicly.
    const content = (document.querySelector('.shell-content')?.innerText ?? '(none)').replace(/\s+/g, ' ').slice(-1200);
    window.runtime?.EventsEmit(
      'meshbridge:native-smoke-result',
      `step "${current}": ${String(e)}; alert: ${alertText()}; side panel: ${panel()?.textContent ?? '(none)'}; remote panel: ${remotePanel}; meshtastic panel: ${mtPanel}; chat panel: ${chatPanel}; outside input: ${outside.join(', ') || 'none'}; page: ${shown}; status: ${document.querySelector('#status')?.textContent ?? '(none)'}; visible headings: ${headings}; page text: ${content}; radios: ${radios}`,
    );
  } finally {
    window.removeEventListener('error', record);
    window.removeEventListener('unhandledrejection', record);
    for (const type of inputEvents) window.removeEventListener(type, blockInput, true);
  }
})();
