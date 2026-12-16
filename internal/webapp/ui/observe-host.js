// Browser-host adapter for the shared observation views (bundle: observe.js, built from
// desktop/frontend/src/observe). Uses the page's authenticated API (token, api(), activeRadio from app.js).
import { mountObserve, mapRequest, meshtasticId } from './observe.js';

let view = null,
  mountedRadio = null,
  live = {};
// Map styles and tiles are served under /api/maps/ behind the bearer token; only those same-origin requests get it.
const resource = (url) => mapRequest(url, location.href, '/api/maps/', { Authorization: 'Bearer ' + token });
function download(f) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([f.content], { type: f.mime || 'application/octet-stream' }));
  a.download = f.filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  return `Downloaded ${f.filename}`;
}
function pickFile() {
  return new Promise((resolve) => {
    const i = document.createElement('input');
    i.type = 'file';
    i.accept = '.pmtiles,application/octet-stream';
    i.onchange = () => resolve(i.files[0] || null);
    i.addEventListener('cancel', () => resolve(null));
    i.click();
  });
}
function hostFor(radio) {
  return {
    radio,
    get: (route) => api(route, undefined, radio),
    post: (route, body) => api(route, body, radio),
    retentionSetRoute: 'observe/retention',
    styleUrl: (id) => new URL(`/api/maps/style/${encodeURIComponent(id)}`, location.href).href,
    resource,
    workerUrl: new URL('maplibre-gl-worker.js', location.href).href,
    confirm: async (message) => confirm(message),
    saveExport: async (f) => download(f),
    async importPackage() {
      const file = await pickFile();
      if (!file) return '';
      const r = await fetch(
        `/api/maps/import?radio=${encodeURIComponent(radio)}&name=${encodeURIComponent(file.name.replace(/\.pmtiles$/i, ''))}`,
        {
          method: 'POST',
          headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/octet-stream' },
          body: file,
        },
      );
      const d = await r.json().catch(() => ({}));
      if (!r.ok) throw Error(d.error || r.statusText);
      return `Imported ${d.name || file.name}`;
    },
    identity: () => live.identity,
    protocol: () => live.protocol,
  };
}
async function readLive() {
  try {
    const s = await api('state?after=999999999999', undefined, mountedRadio);
    const protocol = s.spec?.protocol;
    // Traceroute names this radio: the Meshtastic node as !xxxxxxxx, or the MeshCore companion's public key.
    live = {
      protocol,
      identity:
        protocol === 'meshtastic' && s.local
          ? meshtasticId(s.local)
          : protocol === 'meshcore'
            ? s.meshcore?.self?.key
            : undefined,
    };
  } catch {
    live = {};
  }
}
async function mount() {
  if (view) {
    view.destroy();
    view = null;
  }
  mountedRadio = activeRadio;
  live = {};
  await readLive();
  if (mountedRadio !== activeRadio || document.getElementById('observeRoot').hidden) return;
  view = mountObserve(document.getElementById('observeRoot'), hostFor(mountedRadio));
}
document.getElementById('observeOpen').onclick = () => {
  const open = document.getElementById('observeRoot').hidden;
  document.getElementById('observeRoot').hidden = !open;
  document.getElementById('observeOpen').textContent = open
    ? 'Hide map, topology and telemetry'
    : 'Show map, topology and telemetry';
  if (open) void mount();
  else if (view) {
    view.destroy();
    view = null;
    mountedRadio = null;
  }
};
// One radio at a time: switching radios remounts the views (never mixes observations).
setInterval(() => {
  if (!view) return;
  if (mountedRadio !== activeRadio) {
    void mount();
    return;
  }
  void readLive();
}, 2000);
