'use strict';
// Meshtastic settings administration (docs/DEVICE-SETTINGS.md 0.6.21, docs/CHANNELS.md). Every write is planned by
// the server first; only a write that reboots asks for (and sends) confirmReboot. Secrets are redacted unless a read
// explicitly reveals them, and are edited only with a per-write opt-in. Device strings use textContent only.
let mtSections = null,
  mtView = null,
  mtEdits = {},
  mtSecretInputs = {},
  mtWritePending = null,
  mtTimer = null,
  mtRadio = null,
  mtState = null,
  mtRestoreBundle = null,
  mtRestorePreview = null,
  mtBackupPending = null;
const mtIntRanges = {
  uint32: [0, 4294967295],
  fixed32: [0, 4294967295],
  int32: [-2147483648, 2147483647],
  sint32: [-2147483648, 2147483647],
  sfixed32: [-2147483648, 2147483647],
};
const mtShow = (v) => (v === null || v === undefined ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v));
const mtSame = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const mtUnverified = (m) => m.includes('written, unverified');
function mtRebootPrompt(p, what) {
  return `${what} REBOOTS the radio: ${p.reason}.${p.rebootFields?.length ? ' Reboot fields: ' + p.rebootFields.join(', ') + '.' : ''} MeshBridge sends begin/set/commit; the radio restarts, Bluetooth drops${p.bluetoothDropOnSet ? ' (this section also turns Bluetooth off when set)' : ''}, and the change is verified only after the automatic reconnect.`;
}
function mtWarn(id, message) {
  const el = $(id);
  if (!message) {
    el.replaceChildren();
    el.className = '';
    return;
  }
  if (mtUnverified(message)) {
    el.className = 'warning';
    const t = mcEl('strong', 'Written, unverified');
    el.replaceChildren(
      t,
      mcEl('p', message),
      mcEl(
        'p',
        'The radio may or may not have applied the change. Nothing was retried. Read the section again before any further change.',
      ),
    );
  } else {
    el.className = 'error';
    el.replaceChildren(mcEl('p', message));
  }
}
function resetMeshtasticAdmin() {
  mtView = null;
  mtEdits = {};
  mtSecretInputs = {};
  mtRestoreBundle = null;
  mtRestorePreview = null;
  $('mtFields').replaceChildren();
  $('mtStatus').textContent = '';
  mtWarn('mtWarning', '');
  $('mtChannelList').replaceChildren();
  $('mtRestore').replaceChildren();
  $('mtBackupStatus').textContent = '';
  mtWarn('mtBackupWarning', '');
  $('mtBackupPass').value = '';
  $('mtBackupFile').value = '';
  mtRender();
}
function renderMeshtasticAdmin(s) {
  mtState = s;
  $('localBackupPanel').hidden = s.spec.protocol === 'meshtastic';
  if (mtRadio !== activeRadio) {
    mtRadio = activeRadio;
    resetMeshtasticAdmin();
  }
  if (!mtSections && s.spec.protocol === 'meshtastic') {
    mtSections = [];
    api('meshtastic/sections', undefined, activeRadio)
      .then((v) => {
        mtSections = v;
        $('mtSection').replaceChildren(
          ...v.map((x) => new Option(x.id + (x.access === 'editable' ? '' : ` (${x.access})`), x.id)),
        );
        mtSectionInfo();
      })
      .catch((e) => {
        mtSections = null;
        $('mtStatus').textContent = 'Sections unavailable: ' + e.message;
      });
  }
  mtRender();
}
function mtSectionInfo() {
  const i = (mtSections || []).find((x) => x.id === $('mtSection').value);
  if (!i) {
    $('mtSectionInfo').textContent = '';
    return;
  }
  const f = i.firmware,
    slot = /^channel\.[1-7]$/.test(i.id);
  $('mtSectionInfo').textContent =
    (i.access === 'editable'
      ? 'Editable'
      : i.access === 'read-only'
        ? 'Read only in MeshBridge'
        : 'Unsupported in MeshBridge (shown, never written)') +
    (i.note ? ' · ' + i.note : '') +
    (f
      ? ` · firmware: ${f.rebootWithoutTransaction === 'never' ? 'saves without rebooting' : f.rebootWithoutTransaction === 'always' ? 'reboots after every set' : 'reboots when ' + (f.rebootFields || []).join(', ') + ' change'}${f.bluetoothDropOnSet ? '; turns Bluetooth off when set' : ''}`
      : '') +
    (slot ? ' · ' + mtPskHint : '');
}
function mtRender() {
  const busy = !!mtWritePending,
    ready = !!mtState?.ready && mtState.spec.protocol === 'meshtastic';
  $('mtRead').disabled = busy || !ready;
  $('mtSection').disabled = busy;
  $('mtReveal').disabled = busy;
  $('mtChannelsRead').disabled = !ready;
  $('mtOwnerEdit').disabled = busy || !ready;
  const editable = (mtSections || []).find((x) => x.id === mtView?.section)?.access === 'editable';
  $('mtApply').hidden = !mtView || !editable;
  $('mtApply').disabled = busy;
  $('mtApply').textContent = mtView ? `Apply ${mtView.section} and verify` : 'Apply and verify';
  $('mtSecretEditLabel').hidden =
    !mtView || !editable || !mtView.fields.some((f) => f.secret && f.access === 'editable');
  $('mtHide').hidden = !mtView?.fields.some((f) => f.secret && !f.redacted);
  $('mtProgress').hidden = !busy;
  if (busy) $('mtProgress').value = Math.min(160, (Date.now() - mtWritePending.started) / 1000);
  for (const i of $('mtFields').querySelectorAll('input,select')) i.disabled = busy;
  $('mtBackupCreate').disabled = $('mtBackupPreview').disabled = !!mtBackupPending || !ready;
  for (const b of $('mtRestore').querySelectorAll('button')) b.disabled = !!mtBackupPending;
  $('mtBackupProgress').hidden = !mtBackupPending;
}
// Bounds text and client-side validation from FieldMeta (internal/protocol/meshtastic/metadata.go); keep in step with
// desktop/frontend/src/api.ts boundsText/validateField. UX only: the server stays authoritative and enforces
// cross-field rules on write.
function mtBounds(f) {
  const parts = [];
  if (f.min !== undefined || f.max !== undefined) parts.push(`${f.min ?? '…'}–${f.max ?? '…'}`);
  if (f.zeroDefault) parts.push('0 = firmware default');
  if (f.extra?.length)
    parts.push('also ' + f.extra.map((v) => (v === 4294967295 ? v + ' (always on)' : String(v))).join(', '));
  if (f.lengths?.length) parts.push(`exactly ${f.lengths.join(', ')} bytes`);
  else if (f.maxBytes) parts.push(`${f.minBytes ? f.minBytes + '–' : 'up to '}${f.maxBytes} bytes`);
  if (f.printableAscii) parts.push('printable ASCII');
  if (f.notBlank) parts.push('not blank');
  return parts.join('; ');
}
function mtB64Len(s) {
  if (!/^[A-Za-z0-9+/]*={0,2}$/.test(s) || s.length % 4 !== 0) return -1;
  try {
    return atob(s).length;
  } catch {
    return -1;
  }
}
function mtValidate(f, v) {
  const t = f.type.replace(/^optional /, '');
  if (f.options) {
    const o = f.options.find((x) => x.name === v);
    return o && o.allowed ? '' : o ? `${f.path}: ${o.name} is not allowed` : `${f.path}: unknown value`;
  }
  if (typeof v === 'number') {
    if (!Number.isFinite(v)) return `${f.path}: enter a number`;
    if (mtIntRanges[t] && !Number.isInteger(v)) return `${f.path}: whole numbers only`;
    if ((f.zeroDefault && v === 0) || (f.extra || []).includes(v)) return '';
    if ((f.min !== undefined && v < f.min) || (f.max !== undefined && v > f.max))
      return `${f.path} must be ${mtBounds(f)}`;
    return '';
  }
  if (typeof v === 'string') {
    const n = t === 'bytes' ? mtB64Len(v) : new TextEncoder().encode(v).length;
    if (t === 'bytes' && n < 0) return `${f.path}: enter base64`;
    if (f.lengths?.length && !f.lengths.includes(n))
      return `${f.path} must be exactly ${f.lengths.join(', ')} bytes (got ${n})`;
    if ((f.maxBytes && n > f.maxBytes) || (f.minBytes && n < f.minBytes))
      return `${f.path} must be ${mtBounds(f)} (got ${n})`;
    if (f.printableAscii && !/^[\x20-\x7e]*$/.test(v)) return `${f.path}: printable ASCII only`;
    if (f.notBlank && !v.trim()) return `${f.path} must not be blank`;
  }
  return '';
}
const mtPskHint =
  'An empty key on a SECONDARY channel uses the primary channel’s key. One-byte keys (0 = no encryption, 1–10 = public default key) are refused when enabling a slot unless set explicitly.';
function mtTyped(f, text) {
  const t = f.type.replace(/^optional /, '');
  return mtIntRanges[t] || t === 'float' || t === 'double' ? (text === '' ? NaN : Number(text)) : text;
}
function mtFieldRow(f) {
  const t = f.type.replace(/^optional /, ''),
    row = mcEl('div', undefined, 'field-row'),
    hint = mtBounds(f);
  row.dataset.path = f.path;
  const tag = mcEl(
    'small',
    `${f.type}${f.access !== 'editable' ? ' · ' + f.access : ''}${f.secret ? ' · secret' : ''}${hint ? ' · ' + hint : ''}`,
    'field-type',
  );
  const extras = () => {
    if (f.note) row.append(mcEl('small', f.note, 'muted field-note'));
    const e = mcEl('small', '', 'error field-error');
    e.setAttribute('role', 'alert');
    row.append(e);
  };
  if (f.secret) {
    row.classList.add('field-secret');
    row.append(
      mcEl('span', f.path),
      tag,
      f.redacted ? mcEl('span', `redacted (${f.set ? 'set' : 'not set'})`) : mcEl('code', mtShow(f.value)),
    );
    if (f.access === 'editable' && $('mtSecretEdit').checked) {
      const l = mcEl('label', `New ${f.path} (base64)`);
      const i = document.createElement('input');
      i.type = 'password';
      i.autocomplete = 'off';
      i.oninput = () => {
        mtSecretInputs[f.path] = i.value;
        mtFieldError(f.path, '');
      };
      l.append(i);
      row.append(l);
    }
    extras();
    return row;
  }
  if (
    f.access !== 'editable' ||
    t.startsWith('repeated') ||
    !/^(bool|string|bytes|float|double|enum |u?int32|s?fixed32|sint32)/.test(t)
  ) {
    row.classList.add('field-' + f.access);
    row.append(mcEl('span', f.path), tag, mcEl('span', mtShow(f.value)));
    if (f.note) row.append(mcEl('small', f.note, 'muted field-note'));
    return row;
  }
  const current = f.path in mtEdits ? mtEdits[f.path] : f.value;
  if (t === 'bool') {
    const l = mcEl('label');
    const i = document.createElement('input');
    i.type = 'checkbox';
    i.checked = current === true;
    i.onchange = () => {
      mtEdits[f.path] = i.checked;
    };
    l.append(i, ' ' + f.path);
    row.append(l, tag);
    extras();
    return row;
  }
  const l = mcEl('label', f.path);
  if (f.options) {
    const sel = document.createElement('select'),
      cur = mtShow(current),
      curOpt = f.options.find((o) => o.name === cur);
    if (!curOpt?.allowed)
      sel.append(
        new Option(
          `${cur} (current; ${curOpt?.deprecated ? 'deprecated' : curOpt ? 'not allowed by MeshBridge' : 'unknown'})`,
          cur,
        ),
      );
    for (const o of f.options) if (o.allowed) sel.append(new Option(o.name, o.name));
    sel.value = cur;
    sel.onchange = () => {
      mtEdits[f.path] = sel.value;
      mtFieldError(f.path, '');
    };
    l.append(sel);
    row.append(l, tag);
    extras();
    return row;
  }
  const i = document.createElement('input'),
    range = mtIntRanges[t];
  if (range || t === 'float' || t === 'double') {
    i.type = 'number';
    i.step = range ? '1' : 'any';
  } else if (t === 'string' && f.maxBytes) i.maxLength = f.maxBytes;
  i.value = mtShow(current);
  i.oninput = () => {
    mtEdits[f.path] = mtTyped(f, i.value);
    mtFieldError(f.path, '');
  };
  l.append(i);
  row.append(l, tag);
  extras();
  return row;
}
function mtFieldError(path, message) {
  const row = [...$('mtFields').children].find((r) => r.dataset.path === path);
  const e = row?.querySelector('.field-error');
  if (e) e.textContent = message;
  const i = row?.querySelector('input,select');
  if (i) i.setAttribute('aria-invalid', message ? 'true' : 'false');
}
function mtShowView(v, status) {
  mtView = v;
  mtEdits = {};
  mtSecretInputs = {};
  $('mtSecretEdit').checked = false;
  $('mtFields').replaceChildren(
    ...(v.unknownFields
      ? [mcEl('p', 'The radio reported fields newer than the pinned schema; they are preserved on write.', 'muted')]
      : []),
    ...v.fields.map(mtFieldRow),
  );
  $('mtStatus').textContent = status;
  mtRender();
}
async function mtRead(section, reveal) {
  const radio = activeRadio;
  mtWarn('mtWarning', '');
  const v = await api(
    `meshtastic/section?section=${encodeURIComponent(section)}${reveal ? '&secrets=1' : ''}`,
    undefined,
    radio,
  );
  if (radio !== activeRadio) return;
  $('mtReveal').checked = false;
  mtShowView(v, reveal ? 'Section read with secrets revealed (hide them when done)' : 'Section read');
}
$('mtSection').onchange = () => {
  mtView = null;
  $('mtFields').replaceChildren();
  $('mtStatus').textContent = '';
  mtWarn('mtWarning', '');
  mtSectionInfo();
  mtRender();
};
$('mtRead').onclick = () => run(() => mtRead($('mtSection').value, $('mtReveal').checked));
$('mtHide').onclick = () => {
  if (mtView)
    mtShowView(
      { ...mtView, fields: mtView.fields.map((f) => (f.secret ? { ...f, value: null, redacted: true } : f)) },
      'Secrets hidden',
    );
};
$('mtSecretEdit').onchange = () => {
  mtSecretInputs = {};
  if (mtView) $('mtFields').replaceChildren(...mtView.fields.map(mtFieldRow));
  mtRender();
};
$('mtOwnerEdit').onclick = () => {
  $('mtSection').value = 'owner';
  mtSectionInfo();
  run(() => mtRead('owner', false));
};
$('mtEdit').onsubmit = (e) => {
  e.preventDefault();
  const v = mtView;
  if (!v || mtWritePending) return;
  const changes = {},
    expected = {};
  let invalid = 0;
  for (const f of v.fields) {
    if (f.access !== 'editable') continue;
    let val;
    if (f.secret) {
      if ($('mtSecretEdit').checked && mtSecretInputs[f.path]) val = changes[f.path] = mtSecretInputs[f.path];
      else continue;
    } else if (f.path in mtEdits && !mtSame(mtEdits[f.path], f.value)) {
      val = changes[f.path] = mtEdits[f.path];
      expected[f.path] = f.value;
    } else continue;
    const err = mtValidate(f, val);
    mtFieldError(f.path, err);
    if (err) invalid++;
  }
  if (invalid) {
    $('mtStatus').textContent = 'Not sent: fix the highlighted fields';
    return;
  }
  const n = Object.keys(changes).length;
  if (!n) {
    $('mtStatus').textContent = 'No changes';
    return;
  }
  const allowSecrets = Object.keys(changes).some((p) => v.fields.find((f) => f.path === p)?.secret),
    radio = activeRadio,
    base = { local: v.local, section: v.section, changes, allowSecrets };
  mtSecretInputs = {};
  for (const i of $('mtFields').querySelectorAll('input[type=password]')) i.value = '';
  mtWritePending = { started: Date.now() };
  mtWarn('mtWarning', '');
  $('mtStatus').textContent = '';
  const tick = () => {
    if (mtWritePending)
      $('mtStatus').textContent =
        `Writing ${v.section}… ${Math.round((Date.now() - mtWritePending.started) / 1000)} s (a rebooting write waits for the radio to restart and reconnect; up to 160 s)`;
    mtRender();
  };
  tick();
  mtTimer = setInterval(tick, 500);
  (async () => {
    try {
      const plan = await api('meshtastic/section/plan', base, radio);
      const prompt = plan.reboot
        ? mtRebootPrompt(plan, `Writing ${n} change(s) to ${v.section}`) + ' Continue?'
        : `Write ${n} change(s) to ${v.section}? ${plan.reason}; no reboot.${allowSecrets ? ' This includes a secret.' : ''}`;
      if (!confirm(prompt)) {
        $('mtStatus').textContent = 'Write cancelled';
        return;
      }
      const r = await api(
        'meshtastic/section/set',
        { ...base, revision: v.revision, expected, confirm: true, confirmReboot: plan.reboot },
        radio,
      );
      if (radio === activeRadio) {
        clearInterval(mtTimer);
        mtWritePending = null;
        mtShowView(
          r.after,
          r.status === 'verified'
            ? `Verified ${v.section}${r.rebooted ? ' after reboot and reconnect' : ' (no reboot)'}`
            : 'Write returned status ' + r.status,
        );
      }
    } catch (e) {
      if (radio === activeRadio) {
        $('mtStatus').textContent = '';
        mtWarn('mtWarning', e.message);
        if (e.message.includes('set an explicit settings.psk')) {
          const b = mcEl('button', 'Set a key for this channel');
          b.type = 'button';
          b.onclick = () => {
            $('mtSecretEdit').checked = true;
            $('mtSecretEdit').onchange();
            mtWarn('mtWarning', '');
          };
          $('mtWarning').append(b);
        }
      }
    } finally {
      clearInterval(mtTimer);
      mtWritePending = null;
      mtRender();
    }
  })();
};
$('mtChannelsRead').onclick = () =>
  run(async () => {
    const radio = activeRadio;
    const slots = await api('meshtastic/channels', undefined, radio);
    if (radio !== activeRadio) return;
    const val = (s, p) => s.fields.find((f) => f.path === p);
    $('mtChannelList').replaceChildren(
      ...slots.map((s, i) => {
        const row = mcEl('div', undefined, 'record record-row');
        row.append(
          mcEl(
            'span',
            `Slot ${i} · ${mtShow(val(s, 'role')?.value)} · ${mtShow(val(s, 'settings.name')?.value) || '(no name)'} · key ${val(s, 'settings.psk')?.set ? 'set' : 'not set'}`,
            'record-body',
          ),
        );
        const b = mcEl('button', `Edit channel ${i}`);
        b.type = 'button';
        b.onclick = () => {
          $('mtSection').value = 'channel.' + i;
          mtSectionInfo();
          run(() => mtRead('channel.' + i, false));
        };
        row.append(b);
        return row;
      }),
    );
  });

// Full encrypted backup and per-section restore.
function mtPassphrase() {
  const p = $('mtBackupPass').value,
    n = new TextEncoder().encode(p).length;
  if (n < 16 || n > 1024) throw Error('Use a passphrase of 16–1024 bytes');
  return p;
}
async function mtBackupOp(label, task) {
  if (mtBackupPending) return;
  const radio = activeRadio;
  mtBackupPending = { started: Date.now() };
  mtWarn('mtBackupWarning', '');
  $('mtBackupStatus').textContent = label + '…';
  mtRender();
  try {
    const msg = await task(radio);
    if (radio === activeRadio && msg !== undefined) $('mtBackupStatus').textContent = msg;
  } catch (e) {
    if (radio === activeRadio) {
      $('mtBackupStatus').textContent = '';
      mtWarn('mtBackupWarning', e.message);
    }
  } finally {
    mtBackupPending = null;
    mtRender();
  }
}
$('mtBackupCreate').onclick = () =>
  mtBackupOp('Creating backup', async (radio) => {
    const passphrase = mtPassphrase(),
      includeSecrets = $('mtBackupSecrets').checked;
    if (
      includeSecrets &&
      !confirm(
        'Include channel keys, Wi-Fi and MQTT passwords and the Bluetooth PIN in the encrypted backup? Keep the file and passphrase separate.',
      )
    )
      return 'Backup cancelled';
    const v = await api('meshtastic/backup', { passphrase, includeSecrets }, radio);
    mcDownload(JSON.stringify(v, null, 2), 'meshbridge-meshtastic-settings.json');
    $('mtBackupPass').value = '';
    return 'Full Meshtastic backup downloaded';
  });
$('mtBackupFile').onchange = () => {
  mtRestoreBundle = null;
  mtRestorePreview = null;
  $('mtRestore').replaceChildren();
};
$('mtBackupPreview').onclick = () =>
  mtBackupOp('Previewing restore', async (radio) => {
    const file = $('mtBackupFile').files[0];
    if (!file || file.size > 65536) throw Error('Select an encrypted backup JSON file (up to 64 KiB)');
    const parsed = JSON.parse(await file.text());
    if (typeof parsed.bundle !== 'string' || Object.keys(parsed).length !== 1) throw Error('Invalid backup file');
    mtRestoreBundle = parsed.bundle;
    const v = await api('meshtastic/restore', { bundle: mtRestoreBundle, passphrase: mtPassphrase() }, radio);
    mtRestorePreview = v;
    mtShowRestore(v);
    return (v.sections || []).some((s) => (s.changes || []).length || (s.secretChanges || []).length)
      ? 'Review the differences, then restore one section at a time.'
      : 'Restorable settings already match.';
  });
function mtShowRestore(v) {
  const out = [
    mcEl('p', `Backup of ${v.model} ${v.firmware} · secrets ${v.secrets ? 'included' : 'not included'}`),
    mcEl('h3', 'Sections that differ'),
  ];
  const changed = (v.sections || []).filter((s) => (s.changes || []).length || (s.secretChanges || []).length);
  if (!changed.length) out.push(mcEl('p', 'None.'));
  for (const s of changed) {
    const row = mcEl('div', undefined, 'record');
    row.append(
      mcEl('strong', s.section),
      ' · ' +
        (s.plan ? (s.plan.reboot ? `reboots (${s.plan.reason})` : `direct, no reboot (${s.plan.reason})`) : 'no plan'),
    );
    const ul = document.createElement('ul');
    for (const c of s.changes || []) ul.append(mcEl('li', `${c.path}: ${mtShow(c.current)} → ${mtShow(c.desired)}`));
    for (const p of s.secretChanges || []) ul.append(mcEl('li', `${p}: secret differs (value not shown)`));
    const b = mcEl('button', 'Restore ' + s.section);
    b.type = 'button';
    b.onclick = () => mtRestoreSection(s);
    row.append(ul, b);
    out.push(row);
  }
  const skipped = (v.sections || []).flatMap((s) =>
    (s.skipped || []).map((k) => `${s.section} · ${k.path}: ${k.reason}`),
  );
  if (skipped.length) {
    out.push(mcEl('h3', 'Skipped fields'));
    const list = mcEl('div', undefined);
    list.setAttribute('role', 'region');
    list.setAttribute('aria-label', 'Skipped fields');
    list.append(...skipped.map((t) => mcEl('div', t, 'record')));
    out.push(list);
  }
  if ((v.unsupported || []).length)
    out.push(mcEl('p', 'Not restorable sections: ' + v.unsupported.map((u) => u.id).join(', '), 'muted'));
  $('mtRestore').replaceChildren(...out);
  mtRender();
}
function mtRestoreSection(s) {
  const old = mtRestorePreview;
  if (!old) return;
  const prompt = s.plan?.reboot
    ? mtRebootPrompt(s.plan, 'Restoring ' + s.section) + ' Continue?'
    : `Restore ${s.section}? ${s.plan?.reason || ''}; no reboot.`;
  if (!confirm(prompt)) return;
  mtBackupOp('Restoring ' + s.section, async (radio) => {
    mtRestorePreview = null;
    $('mtRestore').replaceChildren();
    const v = await api(
      'meshtastic/restore',
      {
        bundle: mtRestoreBundle,
        passphrase: mtPassphrase(),
        section: s.section,
        revision: old.revision,
        confirm: true,
        confirmReboot: !!s.plan?.reboot,
        allowSecrets: old.secrets && !!(s.secretChanges || []).length,
      },
      radio,
    );
    return `Verified ${v.applied}${v.result?.rebooted ? ' after reboot and reconnect' : ''}. Preview again before another restore.`;
  });
}
mtRender();
