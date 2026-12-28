// Offline map: MapLibre GL JS over locally installed PMTiles packages. There is no online fallback: without a
// package it stays empty and the front end says what to do. The style (GET maps/style/{ids}) references only local
// tile URLs and no glyphs or sprites; markers are HTML elements and trails/uncertainty are GeoJSON layers, so nothing
// remote is needed.
import { Map as MapLibre, Marker, setWorkerUrl, type GeoJSONSource } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import type { ObserveHost } from './host';
import { freshnessOf, type ObservedNode } from './contract';
import { openingView, type MapChoice } from './maps';
import { h, errorText } from './dom';
import { circleRing, precisionRadiusMetres } from './geo';

/** Trails and areas of uncertainty: a colour that no basemap uses for its roads, water or parks. */
const OVERLAY = '#7b1fa2';
let workerSet = '';
type Feature = GeoJSON.Feature;
export class MapView {
  private map?: MapLibre;
  private markers = new Map<string, Marker>();
  private pending?: { nodes: ObservedNode[]; selected: Set<string> };
  private trail: Feature[] = [];
  private centre?: [number, number];
  constructor(
    private host: Pick<ObserveHost, 'styleUrl' | 'resource' | 'workerUrl'>,
    private canvas: HTMLElement,
    private onSelect: (node: string) => void,
    /** `usable`: the map is there, but something of it could not be drawn. */
    private onProblem: (error: string, usable: boolean) => void,
  ) {}
  /** Draws a map in place of the current one; without one it is empty. */
  show(pkg?: MapChoice) {
    this.destroyMap();
    if (!pkg) return;
    try {
      if (workerSet !== this.host.workerUrl) {
        setWorkerUrl(this.host.workerUrl);
        workerSet = this.host.workerUrl;
      }
      const map = new MapLibre({
        container: this.canvas,
        style: this.host.styleUrl(pkg.id),
        attributionControl: { compact: false },
        maplibreLogo: false,
        transformRequest: (url) => this.host.resource(url),
        renderWorldCopies: true,
        maxZoom: Math.max(pkg.maxZoom + 4, 6),
        ...openingView(pkg),
      });
      this.map = map;
      map.on('error', (e) => {
        this.onProblem(errorText((e as { error?: unknown }).error ?? e), true);
      });
      map.on('load', () => {
        map.addSource('uncertainty', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } });
        map.addLayer({
          id: 'uncertainty',
          type: 'fill',
          source: 'uncertainty',
          paint: { 'fill-color': OVERLAY, 'fill-opacity': 0.14, 'fill-outline-color': OVERLAY },
        });
        map.addSource('trail', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } });
        const joined = { 'line-cap': 'round', 'line-join': 'round' } as const;
        map.addLayer({
          id: 'trail-edge',
          type: 'line',
          source: 'trail',
          layout: joined,
          paint: { 'line-color': '#ffffff', 'line-width': 7 },
        });
        map.addLayer({
          id: 'trail',
          type: 'line',
          source: 'trail',
          layout: joined,
          paint: { 'line-color': OVERLAY, 'line-width': 4 },
        });
        this.applyTrail();
        if (this.pending) this.setNodes(this.pending.nodes, this.pending.selected);
        if (this.centre) map.jumpTo({ center: this.centre });
        this.canvas.dataset.loaded = 'true';
      });
      // Marks the first frame drawn with every visible tile loaded (the offline rendering checks wait for it).
      map.on('idle', () => {
        if (map.areTilesLoaded()) this.canvas.dataset.tiles = 'rendered';
      });
    } catch (e) {
      this.onProblem(errorText(e), false);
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
  /** Moves a place into the middle, now or as soon as there is a map. */
  centreOn(lat: number, lon: number) {
    this.centre = [lon, lat];
    this.map?.easeTo({ center: this.centre });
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
