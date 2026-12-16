'use strict';
// MeshCore local and remote administration (docs/MESHCORE.md). Every local write sends identity, the value
// previously read as `expected`, and confirm. Device strings are rendered with textContent only. Remote
// passwords are never stored or echoed; the input is cleared before the request is sent.
let mcState = null,
  mcRadio = null,
  mcIdentity = null,
  mcCaps = null,
  mcCapsLoading = false;
let mcTuning = null,
  mcAuto = null,
  mcVars = null,
  mcOpts = null,
  mcDetail = null;
let mcRemoteCaps = null,
  mcSpecs = null,
  mcGot = null,
  mcPending = null,
  mcTimer = null;
const mcRoles = { 1: 'chat', 2: 'repeater', 3: 'room server', 4: 'sensor' },
  mcRemoteRoles = [2, 3, 4],
  mcRemoteTimeout = 160;
const mcEl = (tag, text, cls) => {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
};
function mcGate(ok, min) {
  if (!mcCaps) return 'Read capabilities first.';
  if (!mcCaps.known)
    return `Companion protocol v${mcCaps.version} is not validated by MeshBridge; administration is disabled.`;
  return ok ? '' : `Requires companion protocol v${min} or newer (this radio reports v${mcCaps.version}).`;
}
function mcRemoteError(m) {
  return /no response from remote node|timed out|timeout|deadline/i.test(m)
    ? `No response from remote node (timed out). The outcome is unknown; refresh before retrying. (${m})`
    : m;
}
function mcDownload(text, name) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }));
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
function mcReset() {
  mcCaps = null;
  mcCapsLoading = false;
  mcTuning = mcAuto = mcVars = mcOpts = mcDetail = null;
  mcRemoteCaps = null;
  mcGot = null;
  $('mcVars').replaceChildren();
  $('mcDiag').replaceChildren();
  $('mcRemoteData').replaceChildren();
  $('mcSessions').replaceChildren();
  for (const id of [
    'mcTuningStatus',
    'mcAutoStatus',
    'mcVarsStatus',
    'mcOptsStatus',
    'mcAdvertStatus',
    'mcContactStatus',
    'mcContactInfo',
    'mcFreqs',
    'mcRemoteCaps',
    'mcRemoteReason',
    'mcRemoteStatus',
    'mcRemoteError',
    'mcCaps',
  ])
    $(id).textContent = '';
  $('mcPassword').value = '';
  $('mcRepeatForm').hidden = true;
  $('mcHashForm').hidden = true;
  $('mcContactActions').hidden = true;
}
function mcFillSelect(id, items, label) {
  const sel = $(id),
    prev = sel.value;
  sel.replaceChildren(
    ...items.map((c) => {
      const o = document.createElement('option');
      o.value = c.key;
      o.textContent = label(c);
      return o;
    }),
  );
  if (items.some((c) => c.key === prev)) sel.value = prev;
}
function renderMeshcoreAdmin(s) {
  const c = s.spec.protocol === 'meshcore' && s.ready ? s.meshcore : null;
  if (activeRadio !== mcRadio || (c?.self.key ?? null) !== mcIdentity) {
    mcRadio = activeRadio;
    mcIdentity = c?.self.key ?? null;
    mcReset();
  }
  mcState = c;
  $('backupNotRestorable').hidden = s.spec.protocol !== 'meshcore';
  $('backupOrder').hidden = s.spec.protocol !== 'meshcore' || !$('backupActions').children.length;
  if (!c) {
    $('mcCaps').textContent = 'Connect and synchronize a MeshCore radio.';
    mcButtons();
    return;
  }
  if (!mcCaps && !mcCapsLoading) {
    mcCapsLoading = true;
    const radio = activeRadio;
    api('meshcore/capabilities', undefined, radio)
      .then((v) => {
        if (radio === activeRadio) {
          mcCaps = v;
          mcButtons();
        }
      })
      .catch((e) => {
        $('mcCaps').textContent = 'Capabilities unavailable: ' + e.message;
      })
      .finally(() => {
        mcCapsLoading = false;
      });
  }
  mcFillSelect(
    'mcContactKey',
    c.contacts,
    (x) => `${x.name || 'Unnamed'} · ${mcRoles[x.role] ?? 'role ' + x.role} · ${x.key.slice(0, 12)}`,
  );
  const before = $('mcRemoteKey').value;
  mcFillSelect(
    'mcRemoteKey',
    c.contacts.filter((x) => mcRemoteRoles.includes(x.role)),
    (x) => `${x.name || 'Unnamed'} · ${mcRoles[x.role]} · ${x.key.slice(0, 12)}`,
  );
  if ($('mcRemoteKey').value && $('mcRemoteKey').value !== before) mcRemoteRefresh();
  mcButtons();
}
function mcButtons() {
  const ok = !!mcState && !!mcCaps && mcCaps.known;
  if (mcCaps)
    $('mcCaps').textContent =
      `Companion protocol v${mcCaps.version}${mcCaps.known ? '' : ' (not validated: administration disabled)'}`;
  const gates = {
    mcTuning: [mcCaps?.tuning, 7],
    mcAuto: [mcCaps?.autoAdd, 9],
    mcVars: [mcCaps?.customVars, 5],
    mcOpts: [mcCaps?.clientRepeat || mcCaps?.pathHashMode, 9],
    mcDiag: [true, 3],
    mcSelfTel: [mcCaps?.selfTelemetry, 6],
  };
  for (const [id, [cap, min]] of Object.entries(gates)) {
    $(id + 'Gate').textContent = mcState ? mcGate(cap, min) : '';
    $(id + 'Read').disabled = !ok || !cap;
  }
  $('mcRxDelay').disabled = $('mcAirtime').disabled = $('mcTuningWrite').disabled = !mcTuning;
  for (const b of $('mcAuto').querySelectorAll('input[data-bit]')) b.disabled = !mcAuto;
  $('mcAutoHopsLabel').hidden = !mcCaps?.autoAddMaxHops;
  $('mcAutoHops').disabled = !mcAuto;
  $('mcAutoWrite').disabled = !mcAuto;
  for (const id of ['mcAdvertZero', 'mcAdvertFlood', 'mcAdvertExport']) $(id).disabled = !ok || !mcCaps.advert;
  $('mcContactRead').disabled = !ok || !$('mcContactKey').value;
  mcRemoteButtons();
}
function mcLocal(task) {
  run(async () => {
    if (!mcState) throw Error('MeshCore radio not synchronized');
    await task(mcState.self.key, activeRadio);
  });
}

$('mcTuningRead').onclick = () =>
  mcLocal(async (_, radio) => {
    mcTuning = await api('meshcore/tuning', undefined, radio);
    $('mcRxDelay').value = mcTuning.rxDelayBaseMilli;
    $('mcAirtime').value = mcTuning.airtimeFactorMilli;
    $('mcTuningStatus').textContent = 'Tuning read';
    mcButtons();
  });
$('mcTuning').onsubmit = (e) => {
  e.preventDefault();
  const expected = mcTuning;
  if (!expected) return;
  const tuning = { rxDelayBaseMilli: Number($('mcRxDelay').value), airtimeFactorMilli: Number($('mcAirtime').value) };
  if (
    !confirm(
      `Change tuning to rx delay base ${tuning.rxDelayBaseMilli} and airtime factor ${tuning.airtimeFactorMilli} (milli-units)?`,
    )
  )
    return;
  mcLocal(async (identity, radio) => {
    $('mcTuningStatus').textContent = '';
    mcTuning = await api('meshcore/tuning/set', { identity, expected, tuning, confirm: true }, radio);
    $('mcRxDelay').value = mcTuning.rxDelayBaseMilli;
    $('mcAirtime').value = mcTuning.airtimeFactorMilli;
    $('mcTuningStatus').textContent = 'Verified tuning';
  });
};

function mcShowAuto(v, msg) {
  mcAuto = v;
  for (const b of $('mcAuto').querySelectorAll('input[data-bit]')) b.checked = (v.flags & Number(b.dataset.bit)) !== 0;
  $('mcAutoHops').value = v.maxHops ?? '';
  $('mcAutoStatus').textContent = msg;
  mcButtons();
}
$('mcAutoRead').onclick = () =>
  mcLocal(async (_, radio) =>
    mcShowAuto(await api('meshcore/autoadd', undefined, radio), 'Auto-add configuration read'),
  );
$('mcAuto').onsubmit = (e) => {
  e.preventDefault();
  const expected = mcAuto;
  if (!expected) return;
  let flags = 0;
  for (const b of $('mcAuto').querySelectorAll('input[data-bit]')) if (b.checked) flags |= Number(b.dataset.bit);
  const config = { flags };
  if (mcCaps?.autoAddMaxHops) config.maxHops = Number($('mcAutoHops').value);
  if (!confirm('Change the automatic contact-add policy?')) return;
  mcLocal(async (identity, radio) =>
    mcShowAuto(
      await api('meshcore/autoadd/set', { identity, expected, config, confirm: true }, radio),
      'Verified auto-add configuration',
    ),
  );
};

function mcShowVars(list, msg) {
  mcVars = list || [];
  $('mcVars').replaceChildren(
    ...(mcVars.length
      ? mcVars.map((v) => {
          const f = document.createElement('form');
          const l = mcEl('label', 'Variable ' + v.name);
          const i = document.createElement('input');
          i.maxLength = 64;
          i.required = true;
          i.value = v.value;
          l.append(i);
          const b = mcEl('button', `Set ${v.name} and verify`);
          f.append(l, b);
          f.onsubmit = (ev) => {
            ev.preventDefault();
            const value = i.value;
            if (!confirm(`Change custom variable ${v.name} from "${v.value}" to "${value}"?`)) return;
            mcLocal(async (identity, radio) =>
              mcShowVars(
                await api(
                  'meshcore/customvars/set',
                  { identity, name: v.name, expected: v.value, value, confirm: true },
                  radio,
                ),
                'Verified ' + v.name,
              ),
            );
          };
          return f;
        })
      : [mcEl('p', 'The firmware reports no custom variables.')]),
  );
  $('mcVarsStatus').textContent = msg;
}
$('mcVarsRead').onclick = () =>
  mcLocal(async (_, radio) => mcShowVars(await api('meshcore/customvars', undefined, radio), 'Custom variables read'));

function mcShowOpts(v, msg) {
  mcOpts = v;
  $('mcRepeatForm').hidden = v.clientRepeat === undefined;
  $('mcRepeat').checked = !!v.clientRepeat;
  $('mcHashForm').hidden = v.pathHashMode === undefined;
  $('mcHash').value = String(v.pathHashMode ?? 0);
  $('mcFreqs').textContent =
    'Allowed client-repeat frequencies (read-only firmware constants): ' +
    ((v.repeatFrequencies || [])
      .map((f) => (f.lowerKHz === f.upperKHz ? f.lowerKHz + ' kHz' : `${f.lowerKHz}–${f.upperKHz} kHz`))
      .join(', ') || 'none reported');
  $('mcOptsStatus').textContent = msg;
}
$('mcOptsRead').onclick = () =>
  mcLocal(async (_, radio) => mcShowOpts(await api('meshcore/radio-options', undefined, radio), 'Radio options read'));
function mcOptChange(body, prompt) {
  if (!mcOpts || !confirm(prompt)) return;
  mcLocal(async (identity, radio) =>
    mcShowOpts(
      await api('meshcore/radio-options/set', { identity, ...body, confirm: true }, radio),
      'Verified radio option',
    ),
  );
}
$('mcRepeatForm').onsubmit = (e) => {
  e.preventDefault();
  const v = $('mcRepeat').checked;
  mcOptChange(
    { clientRepeat: v, expectedClientRepeat: mcOpts?.clientRepeat },
    `${v ? 'Enable' : 'Disable'} client repeat? Client repeat can only be enabled on a frequency the firmware allows.`,
  );
};
$('mcHashForm').onsubmit = (e) => {
  e.preventDefault();
  const v = Number($('mcHash').value);
  mcOptChange(
    { pathHashMode: v, expectedPathHashMode: mcOpts?.pathHashMode },
    `Change path hash mode from ${mcOpts?.pathHashMode} to ${v}?`,
  );
};

$('mcDiagRead').onclick = () =>
  mcLocal(async (_, radio) => {
    const d = await api('meshcore/diagnostics', undefined, radio);
    const rows = [
      `Battery ${d.batteryMV} mV` +
        (d.storageUsedKB == null ? '' : ` · storage ${d.storageUsedKB} of ${d.storageTotalKB} KB`),
    ];
    if (d.core) rows.push(`Uptime ${d.core.uptimeSecs} s · error flags ${d.core.errFlags} · queue ${d.core.queueLen}`);
    if (d.radio)
      rows.push(
        `Noise floor ${d.radio.noiseFloor} dBm · last RSSI ${d.radio.lastRssi} dBm · last SNR ${d.radio.lastSnr} dB · air time TX ${d.radio.txAirSecs} s / RX ${d.radio.rxAirSecs} s`,
      );
    if (d.packets)
      rows.push(
        'Packets: ' +
          Object.entries(d.packets)
            .map(([k, v]) => k + ' ' + v)
            .join(' · '),
      );
    if (!d.core && !d.radio && !d.packets) rows.push('Statistics need protocol v9+; not reported.');
    $('mcDiag').replaceChildren(...rows.map((r) => mcEl('div', r, 'record')));
  });

const mcAdvertWarning = 'Adverts include this radio’s location unless location sharing is off in the privacy policy.';
function mcAdvert(flood) {
  if (
    !confirm(
      `Transmit this radio’s advertisement ${flood ? 'as a flood (relayed across the mesh)' : 'zero-hop (direct neighbours only)'}? ${mcAdvertWarning}`,
    )
  )
    return;
  mcLocal(async (identity, radio) => {
    await api('meshcore/advert', { identity, flood, confirm: true }, radio);
    $('mcAdvertStatus').textContent =
      `Advert sent (${flood ? 'flood' : 'zero-hop'}); a transmission cannot be read back`;
  });
}
$('mcAdvertZero').onclick = () => mcAdvert(false);
$('mcAdvertFlood').onclick = () => mcAdvert(true);
async function mcExport(identity, radio, key, name, statusId) {
  const v = await api(
    `meshcore/contact/export?identity=${encodeURIComponent(identity)}&key=${encodeURIComponent(key)}`,
    undefined,
    radio,
  );
  mcDownload(v.advert + '\n', name);
  $(statusId).textContent = 'Advert card downloaded';
}
$('mcAdvertExport').onclick = () =>
  mcLocal((identity, radio) => mcExport(identity, radio, '', 'meshcore-advert-self.txt', 'mcAdvertStatus'));

function mcShowDetail(d, msg) {
  mcDetail = d;
  const c = d.contact;
  $('mcContactInfo').textContent =
    `${c.name || 'Unnamed'} · ${mcRoles[c.role] ?? 'role ' + c.role} · ${c.key} · ` +
    (d.advertPath
      ? `last advert path ${d.advertPath.pathLen} hop(s) ${d.advertPath.path}, received ${new Date(d.advertPath.receivedAt * 1000).toISOString()}`
      : 'no advert path recorded');
  $('mcContactActions').hidden = false;
  $('mcContactStatus').textContent = msg;
}
$('mcContactKey').onchange = () => {
  mcDetail = null;
  $('mcContactInfo').textContent = '';
  $('mcContactActions').hidden = true;
  $('mcContactStatus').textContent = '';
};
$('mcContactRead').onclick = () => {
  const key = $('mcContactKey').value;
  mcLocal(async (_, radio) =>
    mcShowDetail(await api('meshcore/contact?key=' + encodeURIComponent(key), undefined, radio), 'Contact read'),
  );
};
function mcContactOp(action, prompt) {
  const d = mcDetail;
  if (!d || !confirm(prompt)) return;
  mcLocal(async (identity, radio) =>
    mcShowDetail(
      await api('meshcore/contact/operation', { identity, key: d.contact.key, action, confirm: true }, radio),
      action === 'share' ? 'Contact advert re-sent zero-hop' : 'Path reset verified (path unknown)',
    ),
  );
}
$('mcContactReset').onclick = () =>
  mcContactOp(
    'reset-path',
    `Reset the stored route to ${mcDetail?.contact.name || 'this contact'}? The next message floods until a new path is learned.`,
  );
$('mcContactShare').onclick = () =>
  mcContactOp('share', `Re-send ${mcDetail?.contact.name || 'this contact'}’s stored advertisement zero-hop?`);
$('mcContactExport').onclick = () => {
  const d = mcDetail;
  if (d)
    mcLocal((identity, radio) =>
      mcExport(
        identity,
        radio,
        d.contact.key,
        'meshcore-advert-' + d.contact.key.slice(0, 12) + '.txt',
        'mcContactStatus',
      ),
    );
};

// ---- Remote administration: long operations run outside run() so other controls stay usable ----
function mcRemoteButtons() {
  const c = mcRemoteCaps,
    busy = !!mcPending;
  $('mcRemoteRefresh').disabled = busy || !mcState || !$('mcRemoteKey').value;
  $('mcRemoteKey').disabled = busy;
  $('mcPassword').disabled = $('mcLoginButton').disabled = busy || !c?.login;
  $('mcLogout').disabled = busy || !c?.logout;
  $('mcRemoteStatusButton').disabled = busy || !c?.status;
  $('mcRemoteTelemetry').disabled = busy || !c?.telemetry;
  $('mcSetting').disabled = $('mcRemoteGet').disabled = busy || !c?.cli;
  const spec = (mcSpecs || []).find((s) => s.name === $('mcSetting').value),
    settable = !!c?.cli && !!spec?.writable && mcGot?.name === spec?.name;
  $('mcValueLabel').hidden = $('mcRemoteSet').hidden = !settable;
  $('mcRemoteSet').disabled = busy;
  const admin = !!c?.session?.admin;
  $('mcPassKind').disabled = $('mcNewPassword').disabled = $('mcPassSet').disabled = busy || !admin;
  $('mcPasswordNote').hidden = admin;
  $('mcPassKind').querySelector('option[value="read-only"]').hidden = c?.role === 'room';
  if (c?.role === 'room' && $('mcPassKind').value === 'read-only') $('mcPassKind').value = 'guest';
  $('mcSettingNote').className = spec?.strandRisk ? 'warning' : 'muted';
  $('mcSettingNote').textContent = spec
    ? (spec.strandRisk
        ? `${spec.name} carries a strand risk: the node is reachable only over RF. A confirmation is required. `
        : '') + (spec.pending ? `${spec.name}: ${spec.pending}` : '')
    : '';
  $('mcCliNote').textContent = c?.cli
    ? ''
    : `Remote settings need an admin login to a supported repeater or room server${c?.reason ? ' (' + c.reason + ')' : ''}.`;
  $('mcRemoteProgress').hidden = !busy;
  if (busy) $('mcRemoteProgress').value = Math.min(mcRemoteTimeout, (Date.now() - mcPending.started) / 1000);
}
async function mcRemoteOp(label, task) {
  if (mcPending) return;
  const radio = activeRadio,
    key = $('mcRemoteKey').value;
  mcPending = { label, started: Date.now() };
  $('mcRemoteError').textContent = '';
  const tick = () => {
    if (mcPending)
      $('mcRemoteStatus').textContent =
        `${label}… ${Math.round((Date.now() - mcPending.started) / 1000)} s (waiting for the remote node; up to ${mcRemoteTimeout} s)`;
    mcRemoteButtons();
  };
  tick();
  mcTimer = setInterval(tick, 500);
  try {
    const msg = await task(mcState.self.key, radio, key);
    if (radio === activeRadio) $('mcRemoteStatus').textContent = msg || '';
  } catch (e) {
    if (radio === activeRadio) {
      $('mcRemoteError').textContent = mcRemoteError(e.message);
      $('mcRemoteStatus').textContent = '';
    }
  } finally {
    clearInterval(mcTimer);
    mcPending = null;
    mcRemoteButtons();
  }
}
async function mcRemoteLoad() {
  const radio = activeRadio,
    key = $('mcRemoteKey').value;
  if (!mcState || !key) return;
  const [c, sessions] = await Promise.all([
    api('meshcore/remote/capabilities?key=' + encodeURIComponent(key), undefined, radio),
    api('meshcore/remote/sessions', undefined, radio),
  ]);
  if (!mcSpecs) mcSpecs = await api('meshcore/remote/settings', undefined, radio);
  if (radio !== activeRadio || key !== $('mcRemoteKey').value) return;
  mcRemoteCaps = c;
  const name = $('mcRemoteKey').selectedOptions[0]?.textContent || 'Node';
  $('mcRemoteCaps').textContent =
    `${name} (${c.role}): login ${c.login ? 'available' : 'unavailable'} · status ${c.status ? 'available' : 'unavailable'} · telemetry ${c.telemetry ? 'available' : 'unavailable'} · settings ${c.cli ? 'available' : 'unavailable'}${c.session ? ' · logged in as ' + c.session.accessLevel : ''}`;
  $('mcRemoteReason').textContent = c.reason ? 'Disabled: ' + c.reason : '';
  const prev = $('mcSetting').value;
  $('mcSetting').replaceChildren(
    ...mcSpecs
      .filter((s) => s.roles.includes(c.role))
      .map((s) => {
        const o = document.createElement('option');
        o.value = s.name;
        o.textContent = s.name + (s.writable ? '' : ' (read only)');
        return o;
      }),
  );
  if ([...$('mcSetting').options].some((o) => o.value === prev)) $('mcSetting').value = prev;
  $('mcSessions').replaceChildren(
    ...(sessions.length
      ? sessions.map((s) =>
          mcEl(
            'div',
            `${s.name || s.key.slice(0, 12)} · ${s.role} · ${s.accessLevel}${s.admin ? ' · admin' : ''}${s.legacy ? ' · legacy' : ''} · since ${new Date(s.loggedInAt * 1000).toLocaleTimeString()}`,
            'record',
          ),
        )
      : [mcEl('div', 'No remote sessions.', 'record')]),
  );
  mcRemoteButtons();
}
function mcRemoteRefresh() {
  mcRemoteCaps = null;
  mcGot = null;
  $('mcRemoteData').replaceChildren();
  $('mcRemoteError').textContent = '';
  $('mcRemoteStatus').textContent = '';
  mcRemoteLoad().catch((e) => {
    $('mcRemoteError').textContent = e.message;
  });
  mcRemoteButtons();
}
$('mcRemoteKey').onchange = mcRemoteRefresh;
$('mcRemoteRefresh').onclick = mcRemoteRefresh;
$('mcLogin').onsubmit = (e) => {
  e.preventDefault();
  const password = $('mcPassword').value;
  $('mcPassword').value = '';
  if (new TextEncoder().encode(password).length > 15) {
    $('mcRemoteError').textContent = 'Password exceeds 15 UTF-8 bytes';
    return;
  }
  mcRemoteOp('Logging in', async (identity, radio, key) => {
    const s = await api('meshcore/remote/login', { identity, key, password, confirm: true }, radio);
    await mcRemoteLoad();
    return `Logged in to ${s.name || 'node'} as ${s.accessLevel}${s.admin ? ' (admin)' : ''}${s.legacy ? ' · legacy reply' : ''}`;
  });
};
$('mcLogout').onclick = () =>
  mcRemoteOp('Logging out', async (identity, radio, key) => {
    await api('meshcore/remote/logout', { identity, key }, radio);
    $('mcRemoteData').replaceChildren();
    mcGot = null;
    await mcRemoteLoad();
    return 'Logged out';
  });
$('mcRemoteStatusButton').onclick = () =>
  mcRemoteOp('Requesting status', async (identity, radio, key) => {
    const v = await api('meshcore/remote/status', { identity, key }, radio);
    $('mcRemoteData').replaceChildren(...Object.entries(v).map(([k, x]) => mcEl('div', `${k}: ${x}`, 'record')));
    return 'Status received';
  });
$('mcRemoteTelemetry').onclick = () =>
  mcRemoteOp('Requesting telemetry', async (identity, radio, key) => {
    const v = await api('meshcore/remote/telemetry', { identity, key }, radio);
    const rows = (v.records || []).map((r) =>
      mcEl('div', `Channel ${r.channel} · ${r.name}: ${r.values.join(', ')}`, 'record'),
    );
    if (!rows.length) rows.push(mcEl('div', 'No decodable telemetry records.', 'record'));
    if (v.undecoded > 0)
      rows.push(mcEl('div', `${v.undecoded} record(s) used an unsupported encoding and are not shown.`, 'record'));
    $('mcRemoteData').replaceChildren(...rows);
    return 'Telemetry received';
  });
$('mcSetting').onchange = () => {
  mcGot = null;
  mcRemoteButtons();
};
$('mcSelfTelRead').onclick = () =>
  mcLocal(async (_, radio) => {
    const v = await api('meshcore/telemetry', undefined, radio);
    const rows = (v.records || []).map((r) =>
      mcEl('div', `Channel ${r.channel} · ${r.name}: ${r.values.join(', ')}`, 'record'),
    );
    if (!rows.length) rows.push(mcEl('div', 'No decodable telemetry records.', 'record'));
    if (v.undecoded > 0)
      rows.push(mcEl('div', `${v.undecoded} record(s) used an unsupported encoding and are not shown.`, 'record'));
    $('mcSelfTel').replaceChildren(...rows);
  });
// Remote password: cleared on submit, sent once, never stored or shown.
$('mcPasswordForm').onsubmit = (e) => {
  e.preventDefault();
  const kind = $('mcPassKind').value,
    password = $('mcNewPassword').value;
  $('mcNewPassword').value = '';
  if (
    !confirm(
      `Set the ${kind} password on this remote node? The new password is sent once over RF and is not stored or shown by MeshBridge.`,
    )
  )
    return;
  mcRemoteOp(`Setting the ${kind} password`, async (identity, radio, key) => {
    await api('meshcore/remote/password', { identity, key, kind, password, confirm: true }, radio);
    return `The ${kind} password was set (not shown).`;
  });
};
function mcShowValue(v) {
  mcGot = v;
  const spec = mcSpecs.find((s) => s.name === v.name);
  $('mcValueName').textContent = 'New value for ' + v.name;
  const choices = spec.kind === 'onoff' ? ['on', 'off'] : spec.kind === 'enum' ? spec.options || [] : null;
  $('mcValueSelect').hidden = !choices;
  $('mcValueText').hidden = !!choices;
  if (choices) {
    $('mcValueSelect').replaceChildren(...choices.map((o) => new Option(o, o)));
    $('mcValueSelect').value = v.value;
  } else {
    $('mcValueText').type = ['int', 'decimal', 'coordinate'].includes(spec.kind) ? 'number' : 'text';
    $('mcValueText').step = spec.step || (spec.kind === 'int' ? '1' : 'any');
    if (spec.kind === 'radio') $('mcValueName').textContent = 'New value for ' + v.name + ' (freq MHz,bw kHz,sf,cr)';
    $('mcValueText').value = v.value;
  }
  return `${v.name} = ${v.value}`;
}
$('mcRemoteGet').onclick = () => {
  const name = $('mcSetting').value;
  mcRemoteOp('Reading ' + name, async (identity, radio, key) => {
    const v = await api('meshcore/remote/get', { identity, key, name }, radio);
    return mcShowValue(v);
  });
};
$('mcRemoteSetForm').onsubmit = (e) => {
  e.preventDefault();
  const got = mcGot;
  if (!got) return;
  const value = $('mcValueSelect').hidden ? $('mcValueText').value : $('mcValueSelect').value;
  if (
    !confirm(
      `Change ${got.name} on remote node ${$('mcRemoteKey').selectedOptions[0]?.textContent || ''} from "${got.value}" to "${value}"?`,
    )
  )
    return;
  const spec = (mcSpecs || []).find((s) => s.name === got.name),
    strand = !!spec?.strandRisk;
  if (
    strand &&
    !confirm(
      `STRAND RISK: changing ${got.name} on ${$('mcRemoteKey').selectedOptions[0]?.textContent || 'this node'} can make the node unreachable. It is reachable only over RF; if the new value does not match the mesh, nobody may be able to reach it again without physical access. Continue only if you can recover it.`,
    )
  )
    return;
  mcRemoteOp('Setting ' + got.name, async (identity, radio, key) => {
    const v = await api(
      'meshcore/remote/set',
      {
        identity,
        key,
        name: got.name,
        expected: got.value,
        value,
        confirm: true,
        ...(strand ? { acceptStrandRisk: true } : {}),
      },
      radio,
    );
    mcShowValue(v);
    return `Verified ${v.name} = ${v.value}${v.pending ? ' · Pending: ' + v.pending : ''}`;
  });
};
mcButtons();
