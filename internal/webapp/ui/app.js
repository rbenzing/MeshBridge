'use strict';
const $ = (id) => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem('meshToken');
if (location.hash) {
  sessionStorage.setItem('meshToken', token);
  history.replaceState(null, '', location.pathname);
}
let cursor = 0,
  events = [],
  polling = false,
  activeRadio = 'default',
  selection = 0;
async function api(path, body, radio = activeRadio) {
  const r = await fetch('/api/' + path + (path.includes('?') ? '&' : '?') + 'radio=' + encodeURIComponent(radio), {
    method: body === undefined ? 'GET' : 'POST',
    headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const d = await r.json();
  if (!r.ok) throw Error(d.error || r.statusText);
  return d;
}
async function run(fn) {
  try {
    $('error').textContent = '';
    if (typeof showBleProblem === 'function') showBleProblem('bleProblem', '');
    await fn();
  } catch (e) {
    $('error').textContent = e.message;
    if (typeof showBleProblem === 'function') showBleProblem('bleProblem', e.message);
  }
}
function render() {
  const hex = $('hexView').checked;
  $('log').textContent = events
    .map((e) => `${e.time} [${e.kind.toUpperCase()}] ${hex && e.hex ? e.hex : e.text}`)
    .join('\n');
  $('log').scrollTop = $('log').scrollHeight;
}
async function poll() {
  if (polling) return;
  polling = true;
  try {
    const current = selection;
    const s = await api('state?after=' + cursor);
    if (current !== selection) return;
    cursor = s.cursor;
    events.push(...s.events);
    events = events.slice(-1000);
    $('status').textContent = s.connected ? 'Connected: ' + s.spec.kind : 'Disconnected';
    if (s.events.length) render();
    renderMesh(s);
    renderCore(s);
    if (typeof renderSettings === 'function') renderSettings(s);
    if (typeof renderMeshcoreAdmin === 'function') renderMeshcoreAdmin(s);
    if (typeof renderMeshtasticAdmin === 'function') renderMeshtasticAdmin(s);
    $('archiveStatus').textContent = s.historyError || s.meshcore?.historyError || '';
    await refreshRadios();
  } catch (e) {
    $('status').textContent = 'Local service unavailable';
  } finally {
    polling = false;
  }
}
function spec() {
  return {
    kind: $('kind').value,
    address: $('address').value.trim(),
    baud: Number($('baud').value),
    protocol: $('protocol').value,
  };
}
$('connect').onsubmit = (e) => {
  e.preventDefault();
  const id = activeRadio,
    v = spec(),
    auto = $('auto').checked;
  run(async () => {
    if (v.kind === 'ble') {
      await connectBLE(id, v);
    } else {
      await api('connect', { ...v, auto }, id);
    }
    await poll();
  });
};
$('disconnect').onclick = () => {
  const id = activeRadio;
  run(async () => {
    if (blePending.has(id)) throw Error('Wait for Bluetooth pairing to finish or cancel the picker');
    await api('disconnect', {}, id);
    stopBLE(id);
    await poll();
  });
};
$('send').onsubmit = (e) => {
  e.preventDefault();
  run(async () => {
    const hex = $('hexSend').checked;
    await api('send', { text: $('text').value + ($('newline').checked ? (hex ? ' 0a' : '\n') : ''), hex });
    $('text').value = '';
    await poll();
  });
};
$('hexView').onchange = render;
$('clear').onclick = () => {
  events = [];
  render();
};
$('download').onclick = () => {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([$('log').textContent], { type: 'text/plain' }));
  a.download = 'meshbridge-console.txt';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
};
run(async () => {
  $('version').textContent = 'v' + (await api('version')).version;
  await loadProfiles();
  await poll();
});
setInterval(poll, 500);

$('scan').onclick = () =>
  run(async () => {
    const devices = await api('devices');
    $('ports').replaceChildren(
      ...devices.map((d) => {
        const o = document.createElement('option');
        o.value = d.address;
        o.label = d.name + (d.vid ? ' [' + d.vid + ':' + d.pid + ']' : '');
        return o;
      }),
    );
    $('kind').value = 'serial';
    transportMode();
    if (devices.length === 1) $('address').value = devices[0].address;
    if (!devices.length) $('error').textContent = 'No serial ports found';
  });

function nodeID(n) {
  return '!' + n.toString(16).padStart(8, '0');
}
// Delivery state class; keep in step with desktop/frontend/src/api.ts deliveryClass(). Implicit/unconfirmed never looks delivered.
function deliveryClass(status) {
  if (/^routing failed|failed|rejected/.test(status)) return 'status-failed';
  if (
    /unconfirmed|uncertain|implicit|ambiguous|ACK timeout|not tracked|awaiting/.test(status) &&
    !/^mesh acknowledged after ACK timeout$/.test(status)
  )
    return 'status-unconfirmed';
  if (status === 'acknowledged by destination' || /^mesh acknowledged/.test(status)) return 'status-delivered';
  return 'status-neutral';
}
function markDelivery(id, values) {
  [...$(id).children].forEach((d, i) => {
    if (values[i]) d.classList.add(deliveryClass(values[i].status));
  });
}
function renderMesh(s) {
  $('mesh').hidden = s.spec.protocol !== 'meshtastic';
  $('sync').textContent =
    (s.ready ? 'Synchronized' : 'Not synchronized') +
    ' | Local ' +
    nodeID(s.local) +
    ' | ' +
    s.configRecords +
    ' config records received';
  $('chatSend').disabled = !s.ready || !s.connected;
  $('send').querySelector('button').disabled = s.spec.protocol !== 'raw' || !s.connected;
  const list = (id, values, format) => {
    const el = $(id);
    el.replaceChildren(
      ...values.map((v) => {
        const d = document.createElement('div');
        d.className = 'record';
        d.textContent = format(v);
        return d;
      }),
    );
  };
  list(
    'messages',
    s.messages,
    (m) =>
      `${m.outgoing ? 'Sent' : 'Received'} ${nodeID(m.from)} → ${nodeID(m.to)} [${m.status}] ch ${m.channel}: ${m.text}`,
  );
  markDelivery('messages', s.messages);
  list(
    'nodes',
    s.nodes,
    (n) =>
      `${nodeID(n.id)} ${n.name || n.short || ''}${n.snr == null ? '' : ' | SNR ' + n.snr.toFixed(1)}${n.lat == null ? '' : ' | ' + n.lat.toFixed(5) + ', ' + n.lon.toFixed(5)}${n.metrics?.battery == null ? '' : ' | Battery ' + (n.metrics.battery > 100 ? 'external power' : n.metrics.battery + '%')}${n.metrics?.voltage == null ? '' : ' | ' + n.metrics.voltage.toFixed(2) + ' V'}${n.metrics?.channelUtil == null ? '' : ' | Util ' + n.metrics.channelUtil.toFixed(1) + '%'}`,
  );
}
$('chat').onsubmit = (e) => {
  e.preventDefault();
  run(async () => {
    const raw = $('to')
      .value.trim()
      .replace(/^!|^0x/i, '');
    if (!/^[0-9a-f]{1,8}$/i.test(raw)) throw Error('Invalid hexadecimal node ID');
    await api('chat', { to: parseInt(raw, 16), channel: Number($('channel').value), text: $('message').value });
    $('message').value = '';
    await poll();
  });
};

function coreMode() {
  const direct = $('coreMode').value === 'direct';
  $('coreChannelLabel').hidden = direct;
  $('corePeerLabel').hidden = !direct;
}
$('coreMode').onchange = coreMode;
coreMode();
function renderCore(s) {
  const c = s.meshcore;
  $('core').hidden = s.spec.protocol !== 'meshcore';
  $('coreSend').disabled = !c?.ready;
  if (!c) return;
  $('coreStatus').textContent =
    (c.ready ? 'Synchronized' : c.connected ? 'Synchronizing' : 'Disconnected') + (c.error ? ' | ' + c.error : '');
  $('coreDevice').textContent =
    `${c.device.model} ${c.device.firmware} | ${c.self.name} | ${c.self.frequency} MHz | SF ${c.self.sf} | ${c.batteryMV ? c.batteryMV + ' mV' : 'Battery pending'}`;
  $('coreChannel').max = Math.max(0, c.device.maxChannels - 1);
  const selected = $('corePeer').value;
  const opts = c.contacts.map((n) => {
    const o = document.createElement('option');
    o.value = n.key;
    o.textContent = (n.name || 'Unnamed') + ' · ' + n.key.slice(0, 12);
    return o;
  });
  $('corePeer').replaceChildren(...opts);
  if (c.contacts.some((n) => n.key === selected)) $('corePeer').value = selected;
  const list = (id, vals, fn) => {
    $(id).replaceChildren(
      ...vals.map((v) => {
        const d = document.createElement('div');
        d.className = 'record';
        d.textContent = fn(v);
        return d;
      }),
    );
  };
  list(
    'coreContacts',
    c.contacts,
    (n) =>
      `${n.name || 'Unnamed'} · ${n.key} | role ${n.role}${n.lat == null ? '' : ' | ' + n.lat.toFixed(5) + ', ' + n.lon.toFixed(5)}`,
  );
  list(
    'coreMessages',
    c.messages,
    (m) =>
      `${m.outgoing ? 'Sent' : 'Received'} ${m.peer ?? 'channel ' + m.channel} [${m.status}] ${m.text}${m.snr == null ? '' : ' | SNR ' + m.snr}`,
  );
  markDelivery('coreMessages', c.messages);
}
$('coreChat').onsubmit = (e) => {
  e.preventDefault();
  run(async () => {
    const direct = $('coreMode').value === 'direct';
    await api('meshcore/chat', {
      peer: direct ? $('corePeer').value : '',
      channel: direct ? null : Number($('coreChannel').value),
      text: $('coreMessage').value,
    });
    $('coreMessage').value = '';
    await poll();
  });
};

let radios = [],
  profiles = [];
function fillSpec(v, auto) {
  $('kind').value = v.kind || 'simulator';
  $('address').value = v.address || '';
  $('baud').value = v.baud || 115200;
  $('protocol').value = v.protocol || 'raw';
  $('auto').checked = !!auto;
  transportMode();
}
function transportMode() {
  const kind = $('kind').value;
  $('auto').disabled = kind !== 'serial' && kind !== 'tcp' && kind !== 'ble-native' && kind !== 'simulator';
  if (typeof nativeBleMode === 'function') nativeBleMode(kind);
  if ($('auto').disabled) $('auto').checked = false;
  $('address').disabled = kind === 'ble';
  $('baud').disabled = kind !== 'serial';
  $('bleStatus').textContent =
    kind === 'ble'
      ? 'Requires a compatible browser (Chrome/Edge), Bluetooth adapter and BLE firmware. Keep this tab open.'
      : '';
}
$('kind').onchange = transportMode;
transportMode();
async function refreshRadios() {
  const list = await api('radios', undefined, 'default');
  radios = list;
  const sel = $('radio');
  sel.replaceChildren(
    ...list.map((x) => {
      const o = document.createElement('option');
      o.value = x.id;
      o.textContent = x.id + (x.connected ? ' · connected' : x.retrying ? ' · retrying' : '');
      return o;
    }),
  );
  sel.value = activeRadio;
  const r = list.find((x) => x.id === activeRadio);
  $('radioDetails').textContent = r ? (r.retrying ? 'Automatic reconnect active. ' : '') + (r.lastError || '') : '';
  if (typeof showBleProblem === 'function') showBleProblem('bleLinkProblem', r?.lastError || '');
  $('removeRadio').disabled = activeRadio === 'default';
}
function selectRadio(id) {
  if (typeof resetSettings === 'function') resetSettings();
  activeRadio = id;
  if (typeof resetHistory === 'function') {
    historyData = null;
    $('historyRecords').replaceChildren();
    $('queueMessage').disabled = true;
    resetHistory();
  }
  selection++;
  cursor = 0;
  events = [];
  render();
  $('mesh').hidden = true;
  $('core').hidden = true;
  $('status').textContent = 'Loading radio…';
  $('send').querySelector('button').disabled = true;
  $('chatSend').disabled = true;
  $('coreSend').disabled = true;
  $('text').value = '';
  $('message').value = '';
  $('coreMessage').value = '';
  const v = radios.find((x) => x.id === id);
  fillSpec(v?.spec || {}, v?.auto);
  $('radio').value = id;
  poll();
}
$('radio').onchange = () => selectRadio($('radio').value);
$('addRadio').onclick = () =>
  run(async () => {
    const id = $('radioName').value.trim();
    await api('radios/add', { id }, 'default');
    await refreshRadios();
    selectRadio(id);
    $('radioName').value = '';
  });
$('removeRadio').onclick = () => {
  const id = activeRadio;
  run(async () => {
    if (blePending.has(id)) throw Error('Cancel Bluetooth pairing first');
    await api('radios/remove', {}, id);
    stopBLE(id);
    await refreshRadios();
    selectRadio('default');
  });
};
async function loadProfiles() {
  profiles = await api('profiles', undefined, 'default');
  const sel = $('profiles'),
    prev = sel.value;
  sel.replaceChildren(new Option('Select profile', ''), ...profiles.map((p) => new Option(p.name, p.name)));
  if (profiles.some((p) => p.name === prev)) sel.value = prev;
}
$('profiles').onchange = () => {
  const p = profiles.find((x) => x.name === $('profiles').value);
  if (p) {
    fillSpec(p.spec, p.auto);
    $('profileName').value = p.name;
  }
};
$('saveProfile').onclick = () =>
  run(async () => {
    const name = $('profileName').value.trim();
    await api('profiles/save', { name, spec: spec(), auto: $('auto').checked }, 'default');
    await loadProfiles();
    $('profiles').value = name;
  });
$('deleteProfile').onclick = () =>
  run(async () => {
    await api('profiles/delete', { name: $('profiles').value }, 'default');
    await loadProfiles();
  });
