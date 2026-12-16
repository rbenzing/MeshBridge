// Offline map: MapLibre GL JS over a locally installed PMTiles package. There is no online fallback: without a
// package the view shows setup guidance. The style (GET maps/style/{id}) references only the local tile URL and no
// glyphs or sprites; markers are HTML elements and trails/uncertainty are GeoJSON layers, so nothing remote is needed.
import { Map as MapLibre, Marker, setWorkerUrl, type GeoJSONSource, type LngLatBoundsLike } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import type { ObserveHost } from './host';
import { freshnessOf, type MapPackage, type ObservedNode } from './contract';
import { h, errorText } from './dom';
import { circleRing, precisionRadiusMetres } from './geo';

let workerSet = '';
type Feature = GeoJSON.Feature;
export class MapView {
  private map?: MapLibre;
  private markers = new Map<string, Marker>();
  private pending?: { nodes: ObservedNode[]; selected: Set<string> };
  private trail: Feature[] = [];
  private pkgSelect = h('select', { 'aria-label': 'Map package' });
  private packages: MapPackage[] = [];
  private canvas = h('div', { className: 'obs-map-canvas' });
  private notice = h('div', { className: 'obs-map-notice', role: 'status' });
  constructor(
    private host: ObserveHost,
    container: HTMLElement,
    private attribution: HTMLElement,
    private onSelect: (node: string) => void,
  ) {
    container.append(
      h('div', { className: 'toolbar' }, h('label', {}, 'Map package ', this.pkgSelect)),
      this.notice,
      this.canvas,
    );
    this.pkgSelect.addEventListener(
      'change',
      () => void this.show(this.packages.find((p) => p.id === this.pkgSelect.value)),
    );
  }
  async setPackages(pkgs: MapPackage[]) {
    const current = this.pkgSelect.value;
    this.packages = pkgs;
    this.pkgSelect.replaceChildren(...pkgs.map((p) => h('option', { value: p.id }, p.name)));
    this.pkgSelect.disabled = !pkgs.length;
    const keep = pkgs.find((p) => p.id === current) ?? pkgs[0];
    if (keep) this.pkgSelect.value = keep.id;
    await this.show(keep);
  }
  private async show(pkg?: MapPackage) {
    this.destroyMap();
    if (!pkg) {
      this.attribution.textContent = '';
      this.notice.replaceChildren(
        h('strong', {}, 'No offline map package installed.'),
        h(
          'p',
          {},
          'Import a PMTiles map package you are licensed to use under "Privacy & maps" (for example a regional extract made with the pmtiles tool on another computer). MeshBridge renders maps only from packages stored on this computer and never loads an online map. The node list works without a map.',
        ),
      );
      return;
    }
    // Always visible, independent of the map's own control; plain text (never HTML).
    this.attribution.textContent = `Map data: ${pkg.attribution || 'attribution not provided by package'}`;
    try {
      if (workerSet !== this.host.workerUrl) {
        setWorkerUrl(this.host.workerUrl);
        workerSet = this.host.workerUrl;
      }
      this.notice.replaceChildren();
      const view = pkg.center
        ? { center: [pkg.center[0], pkg.center[1]] as [number, number], zoom: pkg.center[2] }
        : { bounds: pkg.bounds as LngLatBoundsLike };
      const map = new MapLibre({
        container: this.canvas,
        style: this.host.styleUrl(pkg.id),
        attributionControl: { compact: false },
        maplibreLogo: false,
        transformRequest: (url) => this.host.resource(url),
        renderWorldCopies: true,
        maxZoom: Math.max(pkg.maxZoom + 4, 6),
        ...view,
      });
      this.map = map;
      map.on('error', (e) => {
        this.notice.replaceChildren(
          h('p', { className: 'error' }, `Map: ${errorText((e as { error?: unknown }).error ?? e)}`),
        );
      });
      map.on('load', () => {
        map.addSource('uncertainty', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } });
        map.addLayer({
          id: 'uncertainty',
          type: 'fill',
          source: 'uncertainty',
          paint: { 'fill-color': '#f3d48a', 'fill-opacity': 0.18, 'fill-outline-color': '#f3d48a' },
        });
        map.addSource('trail', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } });
        map.addLayer({
          id: 'trail',
          type: 'line',
          source: 'trail',
          paint: { 'line-color': '#78d6bd', 'line-width': 3 },
        });
        this.applyTrail();
        if (this.pending) this.setNodes(this.pending.nodes, this.pending.selected);
        this.canvas.dataset.loaded = 'true';
      });
      // Marks the first frame drawn with every visible tile loaded (the offline rendering checks wait for it).
      map.on('idle', () => {
        if (map.areTilesLoaded()) this.canvas.dataset.tiles = 'rendered';
      });
    } catch (e) {
      this.notice.replaceChildren(
        h('p', { className: 'error' }, `Map rendering unavailable: ${errorText(e)}. Use the node list.`),
      );
    }
  }
  setNodes(nodes: ObservedNode[], selected: Set<string>) {
    this.pending = { nodes, selected };
    const map = this.map;
    if (!map) return;
    const keep = new Set<string>(),
      uncertain: Feature[] = [];
    for (const n of nodes) {
      const p = n.position!;
      keep.add(n.node);
      let m = this.markers.get(n.node);
      if (!m) {
        const el = h('button', {
          type: 'button',
          className: 'obs-marker',
          onclick: (e: Event) => {
            e.stopPropagation();
            this.onSelect(n.node);
          },
        });
        m = new Marker({ element: el }).setLngLat([p.lon, p.lat]).addTo(map);
        this.markers.set(n.node, m);
      }
      m.setLngLat([p.lon, p.lat]);
      const el = m.getElement();
      const visible = n.shortName || n.name?.slice(0, 4) || n.node.slice(-4);
      el.textContent = visible;
      const r = precisionRadiusMetres(p.precisionBits);
      el.className = `obs-marker obs-${freshnessOf(n)}${r ? ' obs-imprecise' : ''}${selected.has(n.node) ? ' obs-selected' : ''}`;
      // The accessible name starts with the visible text (WCAG 2.5.3 label in name).
      el.setAttribute(
        'aria-label',
        `${visible} (${n.name || n.node}), ${p.source} position${r ? `, reduced precision` : ''}; select for distance`,
      );
      el.setAttribute('aria-pressed', String(selected.has(n.node)));
      if (r)
        uncertain.push({
          type: 'Feature',
          properties: { node: n.node },
          geometry: { type: 'Polygon', coordinates: [circleRing(p.lat, p.lon, r)] },
        });
    }
    for (const [id, m] of this.markers)
      if (!keep.has(id)) {
        m.remove();
        this.markers.delete(id);
      }
    (map.getSource('uncertainty') as GeoJSONSource | undefined)?.setData({
      type: 'FeatureCollection',
      features: uncertain,
    });
  }
  /** Sets the trail and resolves once the map has finished rendering it (or at once without a map). */
  setTrail(segments: [number, number][][]): Promise<void> {
    // A one-point segment has nothing to join; the node's marker already shows its latest position.
    this.trail = segments
      .filter((s) => s.length > 1)
      .map((c) => ({ type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates: c } }));
    const map = this.map;
    if (!map || !map.getSource('trail')) {
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      map.once('idle', () => resolve());
      this.applyTrail();
      map.triggerRepaint();
    });
  }
  private applyTrail() {
    (this.map?.getSource('trail') as GeoJSONSource | undefined)?.setData({
      type: 'FeatureCollection',
      features: this.trail,
    });
  }
  private destroyMap() {
    for (const m of this.markers.values()) m.remove();
    this.markers.clear();
    this.map?.remove();
    this.map = undefined;
    delete this.canvas.dataset.loaded;
    delete this.canvas.dataset.tiles;
  }
  destroy() {
    this.destroyMap();
  }
}
