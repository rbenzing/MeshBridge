'use strict';
// The browser owns GATT and permission prompts. Go owns the protocol and state.
const bleSessions = new Map(),
  blePending = new Set();
const bleProfiles = {
  meshtastic: {
    service: '6ba1b218-15a8-461f-9fa8-5dcae273eafd',
    tx: 'f75c76d2-129e-4dad-a1dd-7866124401e7',
    rx: '2c55e69e-4993-11ed-b878-0242ac120002',
    notify: 'ed9da18c-a800-4f66-a670-aa7547e34453',
    pull: true,
  },
  meshcore: {
    service: '6e400001-b5a3-f393-e0a9-e50e24dcca9e',
    tx: '6e400002-b5a3-f393-e0a9-e50e24dcca9e',
    notify: '6e400003-b5a3-f393-e0a9-e50e24dcca9e',
    pull: false,
  },
};
const bytesToHex = (b) => Array.from(b, (v) => v.toString(16).padStart(2, '0')).join('');
const hexToBytes = (h) => Uint8Array.from(h.match(/../g) || [], (v) => parseInt(v, 16));
const viewBytes = (v) => new Uint8Array(v.buffer, v.byteOffset, v.byteLength).slice();
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
function bleCall(s, path, body) {
  return api('ble/' + path + '?lease=' + encodeURIComponent(s.lease), body, s.id);
}
function stopBLE(id) {
  const s = bleSessions.get(id);
  if (!s) return;
  bleSessions.delete(id);
  s.stopped = true;
  s.device.removeEventListener('gattserverdisconnected', s.onDisconnect);
  s.notify?.removeEventListener('characteristicvaluechanged', s.onNotify);
  if (s.device.gatt.connected) s.device.gatt.disconnect();
  if (s.lease) bleCall(s, 'close', {}).catch(() => {});
}
async function connectBLE(id, spec) {
  if (!navigator.bluetooth) throw Error('Web Bluetooth unavailable; use a supported Chrome/Edge browser or USB');
  const p = bleProfiles[spec.protocol];
  if (!p) throw Error('Select Meshtastic or MeshCore first');
  if (bleSessions.has(id) || blePending.has(id)) throw Error('Bluetooth connection already active or pending');
  blePending.add(id);
  let s;
  try {
    const device = await navigator.bluetooth.requestDevice({ filters: [{ services: [p.service] }] });
    if ([...bleSessions.values()].some((x) => x.device.id === device.id))
      throw Error('Device already used by another radio');
    s = { id, device, profile: p, queue: [], wake: true, stopped: false, lease: null };
    bleSessions.set(id, s);
    s.onDisconnect = () => stopBLE(id);
    device.addEventListener('gattserverdisconnected', s.onDisconnect);
    const gatt = await device.gatt.connect();
    const service = await gatt.getPrimaryService(p.service);
    s.tx = await service.getCharacteristic(p.tx);
    s.notify = await service.getCharacteristic(p.notify);
    if (p.pull) s.rx = await service.getCharacteristic(p.rx);
    s.onNotify = (e) => {
      if (s.stopped) return;
      if (p.pull) {
        s.wake = true;
        return;
      }
      if (s.queue.length >= 64) {
        stopBLE(id);
        return;
      }
      s.queue.push(viewBytes(e.target.value));
    };
    s.notify.addEventListener('characteristicvaluechanged', s.onNotify);
    await s.notify.startNotifications();
    if (s.stopped) throw Error('Bluetooth disconnected during setup');
    const r = await api('connect', { ...spec, address: device.id, auto: false }, id);
    s.lease = r.lease;
    if (s.stopped) {
      await bleCall(s, 'close', {}).catch(() => {});
      throw Error('Bluetooth disconnected during setup');
    }
    void pumpBLE(s);
  } catch (e) {
    if (s && bleSessions.get(id) === s) stopBLE(id);
    throw e;
  } finally {
    blePending.delete(id);
  }
}
async function pumpBLE(s) {
  try {
    let nextDrain = 0;
    while (!s.stopped) {
      const out = await bleCall(s, 'next');
      if (out.hex) {
        const bytes = hexToBytes(out.hex);
        if (s.tx.properties.write) await s.tx.writeValueWithResponse(bytes);
        else if (!s.profile.pull && s.tx.properties.writeWithoutResponse) await s.tx.writeValueWithoutResponse(bytes);
        else throw Error('Required GATT write property missing');
        s.wake = true;
      }
      if (s.profile.pull) {
        if (s.wake || Date.now() >= nextDrain) {
          s.wake = false;
          nextDrain = Date.now() + 1000;
          for (let i = 0; i < 32 && !s.stopped; i++) {
            const data = viewBytes(await s.rx.readValue());
            if (!data.length) break;
            await bleCall(s, 'push', { hex: bytesToHex(data) });
            if (i === 31) s.wake = true;
          }
        }
      } else {
        for (let i = 0; i < 32 && s.queue.length && !s.stopped; i++) {
          const data = s.queue.shift();
          await bleCall(s, 'push', { hex: bytesToHex(data) });
        }
      }
      if (!out.hex && !s.wake && !s.queue.length) await delay(100);
      else if (!s.profile.pull) {
        s.wake = false;
        await delay(50);
      }
    }
  } catch (e) {
    if (!s.stopped && s.id === activeRadio) $('error').textContent = 'Bluetooth: ' + e.message;
    if (bleSessions.get(s.id) === s) stopBLE(s.id);
  }
}

// Native (OS) Bluetooth: discovery runs in the Go core (ble/scan*); connecting uses kind "ble-native".
// Separate from the Web Bluetooth lease above. Device strings are rendered with textContent only.
let bleScanTimer = null,
  bleScanStarted = 0;
// Classifies native BLE errors from internal/transport (gatt.go, ble_windows.go); keep in step with
// desktop/frontend/src/api.ts bleProblem().
const bleNativeProblems = [
  [
    ['pairing required'],
    'Pairing required',
    'Pair the radio in Windows Settings › Bluetooth & devices and enter its PIN there, then connect again.',
  ],
  [
    ['expected firmware GATT profile', 'GATT service not found', 'GATT characteristic not found'],
    'Firmware profile mismatch',
    'The radio does not expose the selected firmware’s Bluetooth service. Check the firmware selection and that Bluetooth is enabled in its firmware.',
  ],
  [
    ['Bluetooth link lost'],
    'Bluetooth link lost',
    'The radio disconnected or went out of range. Nothing is resent automatically; reconnect and check delivery state.',
  ],
  [
    ['exceeds the Bluetooth write bound', 'larger than the firmware frame bound'],
    'Payload too large',
    'The data exceeds the Bluetooth frame limit. Shorten the message; oversized frames are refused rather than split.',
  ],
  [
    ['adapter off or unavailable'],
    'Bluetooth adapter off or unavailable',
    'Turn Bluetooth on in Windows Settings › Bluetooth & devices (or connect an adapter) and try again.',
  ],
  [
    ['Bluetooth operation timed out'],
    'Bluetooth operation timed out',
    'The outcome is unknown and was not retried; the link was closed. Reconnect before trying again.',
  ],
  [
    ['not supported on this operating system'],
    'Native Bluetooth unsupported',
    'Native Bluetooth is implemented for Windows only. Use USB / COM or TCP.',
  ],
];
function showBleProblem(id, message) {
  const el = $(id);
  const p = message && bleNativeProblems.find(([f]) => f.some((x) => message.includes(x)));
  if (!p) {
    el.replaceChildren();
    return;
  }
  const t = document.createElement('strong');
  t.textContent = p[1];
  const h = document.createElement('p');
  h.textContent = p[2];
  el.replaceChildren(t, h);
}
function nativeBleMode(kind) {
  const on = kind === 'ble-native';
  $('bleNativePanel').hidden = !on;
  const raw = $('protocol').querySelector('option[value="raw"]');
  raw.disabled = on;
  if (on && $('protocol').value === 'raw') $('protocol').value = 'meshtastic';
  $('address').placeholder = on ? 'Select a scan result (identifier)' : 'COM5 or host:4403';
}
function renderBleScan(s) {
  const results = s.results || [],
    n = results.length,
    plural = n === 1 ? '' : 's';
  $('bleScanStart').disabled = s.running;
  $('bleScanCancel').disabled = !s.running;
  $('bleScanSeconds').disabled = s.running;
  $('bleScanProgress').hidden = !s.running;
  if (s.running) {
    const max = Number($('bleScanSeconds').value) || 10;
    $('bleScanProgress').max = max;
    $('bleScanProgress').value = Math.min(max, (Date.now() - bleScanStarted) / 1000);
  }
  $('bleScanStatus').textContent = s.running
    ? `Scanning… ${n} radio${plural} found`
    : s.error
      ? 'Scan failed: ' + s.error
      : s.cancelled
        ? `Scan cancelled · ${n} radio${plural} found`
        : bleScanStarted
          ? `Scan complete · ${n} radio${plural} found`
          : '';
  showBleProblem('bleScanProblem', s.error || '');
  $('bleScanEmpty').hidden = s.running || !!s.error || n > 0 || !(bleScanStarted || s.cancelled);
  $('bleScanTruncated').hidden = !s.truncated;
  $('bleScanResults').replaceChildren(
    ...results.map((r) => {
      const row = document.createElement('div');
      row.className = 'record';
      const label = document.createElement('span');
      label.textContent = `${r.name || 'Unnamed radio'} · ${r.rssi} dBm · ${r.protocol === 'meshcore' ? 'MeshCore' : 'Meshtastic'} (identifier ${r.address}) `;
      const b = document.createElement('button');
      b.type = 'button';
      b.textContent = $('address').value === r.address ? 'Selected' : 'Select';
      b.onclick = () => {
        $('address').value = r.address;
        $('protocol').value = r.protocol;
        renderBleScan(s);
      };
      row.append(label, b);
      return row;
    }),
  );
  if (!s.running && bleScanTimer) {
    clearInterval(bleScanTimer);
    bleScanTimer = null;
  }
}
async function pollBleScan() {
  try {
    const s = await api('ble/scan', undefined, 'default');
    renderBleScan(s);
    return s;
  } catch (e) {
    $('bleScanStatus').textContent = 'Scan status unavailable: ' + e.message;
  }
}
$('bleScanStart').onclick = () =>
  run(async () => {
    const seconds = Number($('bleScanSeconds').value);
    if (!Number.isInteger(seconds) || seconds < 1 || seconds > 30) throw Error('Scan duration must be 1–30 seconds');
    const s = await api('ble/scan/start', { seconds }, 'default');
    bleScanStarted = Date.now();
    renderBleScan(s);
    if (!bleScanTimer) bleScanTimer = setInterval(pollBleScan, 500);
  });
$('bleScanCancel').onclick = () =>
  run(async () => {
    renderBleScan(await api('ble/scan/cancel', {}, 'default'));
  });
nativeBleMode($('kind').value);
pollBleScan().then((s) => {
  if (s?.running && !bleScanTimer) bleScanTimer = setInterval(pollBleScan, 500);
});
