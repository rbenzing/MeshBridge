import React, { useEffect, useRef } from 'react';
import { api, ask, save, importMapPackage, nodeID, type Protocol } from './api';
import { mountObserve, mapRequest, type ObserveHost } from './observe/index';

type Live = { identity?: string; protocol?: Protocol };

/** Desktop adapter for the shared observation views: Wails bridge for routes, native dialogs for files. */
function desktopHost(radio: string, live: () => Live): ObserveHost {
  return {
    radio,
    get: (route) => api(route, radio),
    post: (route, body) => api(route, radio, body),
    retentionSetRoute: 'observe/retention/set',
    // Tiles and styles come from the map handler mounted on the Wails asset server at /maps/ (same origin, no token).
    styleUrl: (id) => new URL(`/maps/style/${encodeURIComponent(id)}`, location.href).href,
    resource: (url) => mapRequest(url, location.href, '/maps/'),
    workerUrl: 'maplibre-gl-worker.js',
    confirm: ask,
    async saveExport(f) {
      const ext = f.filename.split('.').pop()?.toLowerCase();
      if (ext !== 'geojson' && ext !== 'kml' && ext !== 'csv') throw Error('Unsupported export file type');
      return (await save(`observe-${ext}`, f.content)) ? `Exported ${f.filename}` : 'Export cancelled';
    },
    async importPackage() {
      const name = await importMapPackage();
      return name ? `Imported ${name}` : '';
    },
    identity: () => live().identity,
    protocol: () => live().protocol,
  };
}

/** Mounts the shared views for exactly one radio; remounts (never mixes) when the radio changes. The views are
 * built for the radio's protocol (trace destinations, trace rules), so they mount only once its state has said
 * which protocol it speaks, as the browser host does: mounted earlier, a MeshCore radio got Meshtastic lists. */
export function ObserveTab({
  radio,
  local,
  coreKey,
  protocol,
}: {
  radio: string;
  local?: number;
  coreKey?: string;
  protocol?: Protocol;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const live = useRef<Live>({});
  // Traceroute names this radio: the Meshtastic node as !xxxxxxxx, or the MeshCore companion's public key.
  live.current = {
    protocol,
    identity: protocol === 'meshtastic' && local ? nodeID(local) : protocol === 'meshcore' ? coreKey : undefined,
  };
  useEffect(() => {
    if (!ref.current || !protocol) return;
    const v = mountObserve(
      ref.current,
      desktopHost(radio, () => live.current),
    );
    return () => v.destroy();
  }, [radio, protocol]);
  return (
    <section aria-labelledby="observe-title">
      <h2 id="observe-title">Map, topology and telemetry</h2>
      {!protocol && (
        <p className="muted" role="status">
          Loading this radio’s state…
        </p>
      )}
      <div ref={ref} />
    </section>
  );
}
