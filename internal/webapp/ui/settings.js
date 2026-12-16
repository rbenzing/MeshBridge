'use strict';
let settingsRead = null,
  settingsBusy = false,
  settingsState = null;
function resetSettings() {
  clearBackup();
  $('contactAdminList').replaceChildren();
  if (typeof resetMeshtasticAdmin === 'function') resetMeshtasticAdmin();
  deviceRead = null;
  $('deviceName').value = '';
  $('deviceLat').value = '';
  $('deviceLon').value = '';
  $('deviceResult').textContent = '';
  settingsRead = null;
  settingsState = null;
  $('settingsName').value = '';
  $('settingsKey').value = '';
  $('settingsResult').textContent = '';
  settingsButtons();
}
function settingsButtons() {
  deviceButtons();
  const valid =
    !!settingsRead &&
    settingsRead.radio === activeRadio &&
    settingsRead.index === Number($('settingsIndex').value) &&
    settingsState?.ready &&
    settingsState.meshcore?.self.key === settingsRead.identity;
  $('writeChannel').disabled = settingsBusy || !valid;
  $('deleteChannel').disabled = settingsBusy || !valid || settingsRead?.index === 0;
  $('readChannel').disabled = settingsBusy || !settingsState?.ready || !settingsState?.meshcore;
  $('settingsIndex').disabled = settingsBusy;
  $('settingsName').disabled = settingsBusy || !valid;
  $('settingsKey').disabled = settingsBusy || !valid;
}
function renderSettings(s) {
  if (settingsState?.ready && !s.ready) clearBackup();
  settingsState = s;
  backupButtons();
  if (!s.ready || deviceRead?.self.key !== s.meshcore?.self.key) deviceRead = null;
  const d = s.display;
  $('mtDisplay').textContent = d
    ? `OLED type ${d.oled} · timeout ${d.screenOnSeconds}s (0 = firmware default) · carousel ${d.carouselSeconds}s · flipped ${d.flip} · mode ${d.mode} · motion wake ${d.wakeOnMotion}`
    : 'No display settings reported';
  if (!s.ready || !s.meshcore || settingsRead?.identity !== s.meshcore.self.key) settingsRead = null;
  settingsButtons();
  $('mtChannels').replaceChildren(
    ...(s.channels || []).map((c) => {
      const d = document.createElement('div');
      d.className = 'record';
      d.textContent = `${c.index} · ${['Disabled', 'Primary', 'Secondary'][c.role]} · ${c.name || '(default / unnamed)'} · ${c.keyMode} · uplink ${c.uplink} · downlink ${c.downlink}`;
      return d;
    }),
  );
  $('mtConfigSections').textContent =
    'Received configuration sections: ' + (s.configSections || []).map((c) => `${c.kind}:${c.field}`).join(', ');
}
$('settingsIndex').oninput = () => {
  settingsRead = null;
  $('settingsKey').value = '';
  settingsButtons();
};
$('readChannel').onclick = () =>
  run(async () => {
    const radio = activeRadio,
      index = Number($('settingsIndex').value),
      identity = settingsState?.meshcore?.self.key,
      sel = selection;
    if (!Number.isInteger(index) || index < 0 || index >= settingsState?.meshcore?.device.maxChannels)
      throw Error('Invalid slot');
    settingsBusy = true;
    settingsRead = null;
    settingsButtons();
    try {
      const v = await api('meshcore/channel?index=' + index, undefined, radio);
      if (
        sel !== selection ||
        index !== Number($('settingsIndex').value) ||
        identity !== settingsState?.meshcore?.self.key
      )
        return;
      settingsRead = { radio, index, identity, name: v.name, revision: v.revision };
      $('settingsName').value = v.name;
      $('settingsKey').value = '';
      $('settingsResult').textContent =
        `Slot ${index}: ${v.name || '(empty)'} · key ${v.keyConfigured ? 'configured' : 'not configured'}`;
    } finally {
      settingsBusy = false;
      settingsButtons();
    }
  });
function changeChannel(del) {
  const old = settingsRead;
  if (
    !old ||
    old.radio !== activeRadio ||
    !confirm(
      `Apply ${del ? 'deletion' : 'channel change'} to ${old.radio}, slot ${old.index}? Existing channel access may be lost.`,
    )
  )
    return;
  const name = del ? '' : $('settingsName').value,
    secret = del ? '' : $('settingsKey').value;
  const sel = selection;
  $('settingsKey').value = '';
  settingsRead = null;
  settingsBusy = true;
  settingsButtons();
  run(async () => {
    try {
      const v = await api(
        'meshcore/channel/set',
        {
          identity: old.identity,
          index: old.index,
          expectedName: old.name,
          revision: old.revision,
          name,
          secret,
          delete: del,
          confirm: true,
        },
        old.radio,
      );
      if (sel === selection) {
        $('settingsResult').textContent = `Verified slot ${v.index}: ${v.name || '(empty)'}. Read again to edit.`;
        $('settingsName').value = v.name;
      }
    } finally {
      settingsBusy = false;
      settingsButtons();
    }
  });
}
$('coreSettings').onsubmit = (e) => {
  e.preventDefault();
  changeChannel(false);
};
$('deleteChannel').onclick = () => changeChannel(true);

let deviceRead = null,
  deviceBusy = false;
function deviceButtons() {
  const ready = !!settingsState?.ready && !!settingsState?.meshcore;
  const valid = ready && !!deviceRead && deviceRead.self.key === settingsState.meshcore.self.key;
  $('readDevice').disabled = deviceBusy || !ready;
  $('writeDevice').disabled = deviceBusy || !valid;
  $('syncDeviceClock').disabled = deviceBusy || !valid;
  $('deviceName').disabled = deviceBusy || !valid;
  for (const id of ['rfFrequency', 'rfBandwidth', 'rfSF', 'rfCR', 'rfPower', 'writeRF', 'writePower'])
    $(id).disabled = deviceBusy || !valid;
  for (const id of ['deviceLat', 'deviceLon', 'writePosition']) $(id).disabled = deviceBusy || !valid;
  const v = settingsState?.meshcore?.device.version ?? 0,
    p = deviceRead?.self.policy;
  const supported =
    p &&
    p.manualContacts <= 1 &&
    (v < 5 ||
      (p.location <= 1 && (p.telemetry & 240) === 0 && (p.telemetry & 3) <= 2 && ((p.telemetry >> 2) & 3) <= 2)) &&
    (v < 7 || p.multiAck <= 1);
  for (const id of ['policyManual', 'writePolicy']) $(id).disabled = deviceBusy || !valid || !supported || v < 3;
  for (const id of ['policyLocation', 'policyBase', 'policyGeo'])
    $(id).disabled = deviceBusy || !valid || !supported || v < 5;
  $('policyAck').disabled = deviceBusy || !valid || !supported || v < 7;
}
function deviceAction(mode) {
  const sel = selection,
    radio = activeRadio,
    old = deviceRead;
  if (
    mode !== 'read' &&
    (!old ||
      !confirm(
        mode === 'rf' || mode === 'power'
          ? 'Confirm these RF settings are authorized for your location, board and antenna. Modem changes require reconnect.'
          : mode === 'clock'
            ? 'Set radio clock to this computer’s time?'
            : mode === 'position'
              ? 'Set coordinates which may be shared in future radio advertisements?'
              : mode === 'policy'
                ? 'Change contact, telemetry and advertised-location policy? Other radios may receive location or telemetry.'
                : 'Rename this radio?',
      ))
  )
    return;
  const name = $('deviceName').value,
    position = {
      latE6: Math.round(Number($('deviceLat').value) * 1e6),
      lonE6: Math.round(Number($('deviceLon').value) * 1e6),
    };
  const ver = settingsState?.meshcore?.device.version ?? 0,
    prior = old?.self.policy;
  const policy =
    mode === 'policy' && prior
      ? {
          ...prior,
          manualContacts: Number($('policyManual').checked),
          ...(ver >= 5
            ? {
                location: Number($('policyLocation').checked),
                telemetry: Number($('policyBase').value) | (Number($('policyGeo').value) << 2),
              }
            : {}),
          ...(ver >= 7 ? { multiAck: Number($('policyAck').checked) } : {}),
        }
      : null;
  const rf = old?.rf
    ? mode === 'rf'
      ? {
          ...old.rf,
          frequencyKHz: Number($('rfFrequency').value),
          bandwidthHz: Number($('rfBandwidth').value),
          sf: Number($('rfSF').value),
          cr: Number($('rfCR').value),
        }
      : { ...old.rf, power: Number($('rfPower').value) }
    : null;
  deviceRead = null;
  deviceBusy = true;
  deviceButtons();
  run(async () => {
    try {
      const v =
        mode === 'read'
          ? await api('meshcore/device', undefined, radio)
          : await api(
              'meshcore/device/set',
              {
                identity: old.self.key,
                expectedName: old.self.name,
                name: mode === 'name' ? name : '',
                syncClock: mode === 'clock',
                confirm: true,
                ...(mode === 'position' ? { position, expectedPosition: old.position } : {}),
                ...(mode === 'policy' ? { policy, expectedPolicy: prior } : {}),
                ...(mode === 'rf' || mode === 'power' ? { rf, expectedRF: old.rf } : {}),
              },
              radio,
            );
      if (sel !== selection) return;
      deviceRead = v;
      $('rfFrequency').value = String(v.rf.frequencyKHz);
      $('rfBandwidth').value = String(v.rf.bandwidthHz);
      $('rfSF').value = String(v.rf.sf);
      $('rfCR').value = String(v.rf.cr);
      $('rfPower').value = String(v.rf.power);
      $('deviceName').value = v.self.name;
      $('deviceLat').value = String(v.position.latE6 / 1e6);
      $('deviceLon').value = String(v.position.lonE6 / 1e6);
      $('policyManual').checked = v.self.policy.manualContacts === 1;
      $('policyLocation').checked = v.self.policy.location === 1;
      $('policyBase').value = String(v.self.policy.telemetry & 3);
      $('policyGeo').value = String((v.self.policy.telemetry >> 2) & 3);
      $('policyAck').checked = v.self.policy.multiAck === 1;
      $('deviceResult').textContent = `${v.self.name} · clock ${new Date(v.clock * 1000).toISOString()}`;
    } finally {
      deviceBusy = false;
      deviceButtons();
    }
  });
}
$('deviceRF').onsubmit = (e) => {
  e.preventDefault();
  deviceAction('rf');
};
$('devicePower').onsubmit = (e) => {
  e.preventDefault();
  deviceAction('power');
};
$('readDevice').onclick = () => deviceAction('read');
$('deviceSettings').onsubmit = (e) => {
  e.preventDefault();
  deviceAction('name');
};
$('syncDeviceClock').onclick = () => deviceAction('clock');
$('devicePosition').onsubmit = (e) => {
  e.preventDefault();
  deviceAction('position');
};
$('devicePolicy').onsubmit = (e) => {
  e.preventDefault();
  deviceAction('policy');
};
deviceButtons();

function downloadSettingsReport() {
  const radio = activeRadio;
  run(async () => {
    const v = await api('settings/report', undefined, radio);
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([JSON.stringify(v, null, 2)], { type: 'application/json' }));
    a.download = 'meshbridge-settings-report.json';
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
}
$('mtReport').onclick = downloadSettingsReport;
$('coreReport').onclick = downloadSettingsReport;

$('contactRead').onclick = () => contactAction();
function contactAction(action, key, revision, identity) {
  const radio = activeRadio,
    sel = selection;
  if (action && !confirm(`${action} contact ${key}?`)) return;
  run(async () => {
    const v = await api(
      action ? 'meshcore/contacts/set' : 'meshcore/contacts',
      action ? { action, key, revision, identity, confirm: true } : undefined,
      radio,
    );
    if (sel !== selection || settingsState?.meshcore?.self.key !== v.identity) return;
    const list = $('contactAdminList');
    list.replaceChildren();
    for (const [kind, items] of [
      ['Pending', v.pending.map((p) => ({ ...p.contact, revision: p.revision }))],
      ['Saved', v.saved],
    ]) {
      const title = document.createElement('h4');
      title.textContent = kind;
      list.append(title);
      for (const item of items) {
        const row = document.createElement('div');
        row.className = 'record';
        const label = document.createElement('p');
        label.textContent = `${item.name} · ${item.key}`;
        row.append(label);
        for (const a of kind === 'Pending' ? ['approve', 'dismiss'] : ['remove']) {
          const b = document.createElement('button');
          b.type = 'button';
          b.textContent = a;
          b.onclick = () => contactAction(a, item.key, item.revision || '', v.identity);
          row.append(b);
        }
        list.append(row);
      }
    }
  });
}

// Encrypted local settings backup; never persist passphrases or decrypted data.
let restorePreview = null,
  backupBusy = false;
function clearBackup() {
  restorePreview = null;
  $('backupDiff').textContent = '';
  $('backupActions').replaceChildren();
  $('backupPassword').value = '';
  $('backupFile').value = '';
  $('backupChannel').value = '';
  $('backupAll').checked = false;
  $('backupExtended').checked = false;
  $('backupStatus').textContent = '';
}
function backupButtons() {
  const ready = !!settingsState?.ready && settingsState.spec.protocol !== 'raw';
  const core = ready && settingsState.spec.protocol === 'meshcore';
  $('backupExtendedLabel').hidden = !ready || core;
  $('backupExtended').disabled = backupBusy || !ready || core;
  $('backupChannelLabel').hidden = !core;
  $('backupAllLabel').hidden = !core;
  $('backupAll').disabled = backupBusy || !core;
  $('backupChannel').disabled = backupBusy || !core || $('backupAll').checked;
  $('backupChannel').max = String(Math.min(63, (settingsState?.meshcore?.device.maxChannels ?? 1) - 1));
  for (const id of ['backupCreate', 'backupPreview', 'backupPassword', 'backupFile'])
    $(id).disabled = backupBusy || !ready;
  for (const button of $('backupActions').querySelectorAll('button')) button.disabled = backupBusy || !ready;
}
function backupPass() {
  const p = $('backupPassword').value;
  const n = new TextEncoder().encode(p).length;
  if (n < 16 || n > 1024) throw Error('Use a passphrase of 16–1024 bytes');
  return p;
}
async function backupRead() {
  const file = $('backupFile').files[0];
  if (!file || file.size > 65536) throw Error('Select an encrypted backup JSON file (up to 64 KiB)');
  const parsed = JSON.parse(await file.text());
  if (typeof parsed.bundle !== 'string' || Object.keys(parsed).length !== 1) throw Error('Invalid backup file');
  return parsed.bundle;
}
function backupTask(fn) {
  if (backupBusy) return;
  backupBusy = true;
  backupButtons();
  run(async () => {
    try {
      await fn();
    } finally {
      backupBusy = false;
      backupButtons();
    }
  });
}
$('backupCreate').onclick = () =>
  backupTask(async () => {
    const radio = activeRadio,
      sel = selection;
    const req = { passphrase: backupPass() };
    if (settingsState?.spec.protocol === 'meshtastic' && $('backupExtended').checked) req.extended = true;
    const input = $('backupChannel');
    if (settingsState?.spec.protocol === 'meshcore' && $('backupAll').checked) {
      if (!confirm('Include every channel secret in the encrypted backup? Keep the file and passphrase separate.'))
        return;
      req.allChannels = true;
    } else if (settingsState?.spec.protocol === 'meshcore' && input.value !== '') {
      const n = Number(input.value);
      if (!Number.isInteger(n) || n < 0 || n > Number(input.max)) throw Error('Invalid channel slot');
      req.channel = n;
      if (!confirm('Include this channel secret in the encrypted backup? Keep the file and passphrase separate.'))
        return;
    }
    const v = await api('settings/backup', req, radio);
    if (sel !== selection) return;
    const url = URL.createObjectURL(new Blob([JSON.stringify(v, null, 2)], { type: 'application/json' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = 'meshbridge-local-settings.json';
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    $('backupPassword').value = '';
    $('backupStatus').textContent = 'Encrypted backup exported';
  });
$('backupPreview').onclick = () =>
  backupTask(async () => {
    const radio = activeRadio,
      sel = selection,
      passphrase = backupPass();
    restorePreview = null;
    $('backupDiff').textContent = '';
    $('backupActions').replaceChildren();
    const bundle = await backupRead();
    if (sel !== selection) return;
    const v = await api('settings/restore', { bundle, passphrase }, radio);
    if (sel !== selection) return;
    restorePreview = { radio, sel, bundle, revision: v.revision };
    $('backupDiff').textContent = JSON.stringify(
      {
        current: v.current,
        desired: v.desired,
        channelKeyChanged: !!v.channelKeyChanged,
        changedKeySlots: v.changedKeySlots,
      },
      null,
      2,
    );
    $('backupStatus').textContent = v.sections.length
      ? 'Review differences before restoring.'
      : 'Supported settings already match.';
    for (const section of v.sections) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.textContent = 'Restore ' + section;
      btn.onclick = () => {
        const old = restorePreview;
        if (
          !old ||
          old.sel !== selection ||
          !confirm(
            'Restore ' +
              section +
              ' to this radio? This may replace a channel key or delete an empty-backed slot, restart the radio, or change location sharing. For RF changes confirm the settings are authorized for your location and board/antenna. Reconnect after modem changes.',
          )
        )
          return;
        restorePreview = null;
        $('backupActions').replaceChildren();
        $('backupDiff').textContent = '';
        backupTask(async () => {
          const result = await api(
            'settings/restore',
            { bundle: old.bundle, passphrase: backupPass(), revision: old.revision, section, confirm: true },
            old.radio,
          );
          if (old.sel === selection)
            $('backupStatus').textContent = 'Verified ' + result.applied + '. Preview again before another restore.';
        });
      };
      $('backupActions').append(btn);
    }
  });
$('backupFile').onchange = () => {
  restorePreview = null;
  $('backupDiff').textContent = '';
  $('backupActions').replaceChildren();
  $('backupStatus').textContent = '';
};
$('backupAll').onchange = backupButtons;
backupButtons();
