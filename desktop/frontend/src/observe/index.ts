// Shared map, node, topology, telemetry, export and privacy views for both front ends (0.7 maps-topology).
// Contract: docs/MAPS-TOPOLOGY.md. The React desktop imports this from source; the browser host loads the bundle
// emitted into internal/webapp/ui/observe.js. Framework-free DOM; every radio string is rendered as text.
import './observe.css';
import type { ObserveHost } from './host';
import {
  RANGES,
  traceable,
  seconds,
  freshnessOf,
  exportProblem,
  type ObservedNode,
  type Link,
  type MetricInfo,
  type Series,
  type TracerouteResult,
  type RouteRecord,
  type Hop,
  type ExportFormat,
  type ExportKind,
  type ExportFile,
  type Retention,
  type Stats,
  type MapPackage,
  type Position,
} from './contract';
import { topologySvg, chartSvg } from './draw';
import { h, labelled, errorText, uid, when } from './dom';
import {
  validCoordinate,
  distanceMetres,
  formatDistance,
  seriesRuns,
  trailSegments,
  precisionRadiusMetres,
} from './geo';
import { MapView } from './map';
import { mapChoices, type MapChoice } from './maps';

export type { ObserveHost } from './host';
export { mapRequest } from './host';
export { meshtasticId, exportProblem } from './contract';

function rangeSelect(id: string, initial = 86400) {
  const sel = h('select', { id });
  for (const [t, v] of RANGES) {
    const o = h('option', { value: v }, t);
    if (v === initial) o.selected = true;
    sel.append(o);
  }
  return sel;
}
/** Query window in Unix milliseconds (the API accepts RFC 3339 or Unix ms, inclusive). */
function rangeOf(sel: HTMLSelectElement) {
  const to = Date.now();
  return { from: to - Number(sel.value) * 1000, to };
}
/**
 * Answers can arrive in another order than they were asked for. Each call starts a load that replaces the ones before;
 * the function it returns tells whether that load is still the newest.
 */
function newestLoad() {
  let newest = 0;
  return () => {
    const mine = ++newest;
    return () => mine === newest;
  };
}
const q = (params: Record<string, string | number | undefined>) =>
  Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== '')
    .map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`)
    .join('&');
const nodeLabel = (n: ObservedNode) => n.name || n.shortName || n.node;
const hasPosition = (n: ObservedNode) => !!n.position && validCoordinate(n.position.lat, n.position.lon);
export const meshcoreTraceNote =
  'MeshCore trace: sends RF; one per radio per 30 s. Only saved repeaters with a stored path can be traced (out along the stored path and back); the radio refuses any other contact without transmitting and the reason is shown. Intermediate hops are repeater hash prefixes: a short hash can match more than one repeater.';
const meshtasticTraceNote = 'Meshtastic traceroute: sends RF; one per radio per 30 s; times out after 60 s.';
const topologyWords = {
  title: (nodes: number, confirmed: number, others: number) =>
    `Topology graph: ${nodes} nodes, ${confirmed} confirmed links, ${others} unconfirmed paths. The link table lists the same data.`,
  link: (l: Link) =>
    l.confirmed
      ? l.snr !== undefined
        ? `${l.snr} dB`
        : 'confirmed'
      : l.kind === 'route-path'
        ? 'path, not adjacency'
        : 'unconfirmed hop',
};

/** A status line plus an alert line; long operations show elapsed seconds. */
class Feedback {
  status = h('p', { role: 'status', className: 'statusline' });
  alert = h('p', { role: 'alert', className: 'error' });
  private timer?: ReturnType<typeof setInterval>;
  nodes() {
    return [this.status, this.alert];
  }
  ok(msg: string, renderMs?: number) {
    this.stop();
    this.status.textContent = msg;
    this.alert.textContent = '';
    if (renderMs === undefined) delete this.status.dataset.renderMs;
    else this.status.dataset.renderMs = renderMs.toFixed(1);
  }
  fail(e: unknown) {
    this.stop();
    this.status.textContent = '';
    this.alert.textContent = errorText(e);
  }
  progress(label: string, limit = 160) {
    this.stop();
    const start = Date.now();
    this.alert.textContent = '';
    const tick = () => {
      this.status.textContent = `${label}… ${Math.round((Date.now() - start) / 1000)} s (up to ${limit} s)`;
    };
    tick();
    this.timer = setInterval(tick, 500);
  }
  stop() {
    if (this.timer) clearInterval(this.timer);
    this.timer = undefined;
  }
}

export type ObserveView = { destroy(): void; refresh(): Promise<void> };

/** Mounts all observation views for one radio into `root`. Call destroy() before mounting for another radio. */
export function mountObserve(root: HTMLElement, host: ObserveHost): ObserveView {
  root.replaceChildren();
  const state = { nodes: [] as ObservedNode[], links: [] as Link[], selected: new Set<string>() };
  const views: { id: string; el: HTMLElement }[] = [];
  const feedbacks: Feedback[] = [];
  const fb = () => {
    const f = new Feedback();
    feedbacks.push(f);
    return f;
  };
  const tablist = h('div', { role: 'tablist', 'aria-label': 'Map and observation views', className: 'obs-tabs' });
  const panels = h('div', { className: 'obs-panels' });
  const refreshButton = h('button', { type: 'button', onclick: () => void refresh() }, 'Refresh observations');
  root.append(
    h(
      'div',
      { className: 'obs-root' },
      h(
        'p',
        { className: 'muted obs-scope' },
        `Observations for radio "${host.radio}" only. MeshBridge shows what this radio heard; it is not complete mesh visibility, and no position is ever estimated.`,
      ),
      h('div', { className: 'toolbar' }, refreshButton),
      tablist,
      panels,
    ),
  );
  const select = (id: string) => {
    for (const v of views) {
      const on = v.id === id;
      v.el.hidden = !on;
      const tab = tablist.querySelector<HTMLButtonElement>(`#tab-${v.id}`)!;
      tab.setAttribute('aria-selected', String(on));
      tab.tabIndex = on ? 0 : -1;
    }
  };
  const add = (id: string, title: string, el: HTMLElement) => {
    const tab = h(
      'button',
      { type: 'button', role: 'tab', id: `tab-${id}`, 'aria-controls': `panel-${id}`, onclick: () => select(id) },
      title,
    );
    tab.addEventListener('keydown', (e) => {
      const k = (e as KeyboardEvent).key;
      if (k !== 'ArrowRight' && k !== 'ArrowLeft') return;
      const i = views.findIndex((v) => v.id === id);
      const n = views[(i + (k === 'ArrowRight' ? 1 : views.length - 1)) % views.length];
      select(n.id);
      tablist.querySelector<HTMLButtonElement>(`#tab-${n.id}`)!.focus();
    });
    el.id = `panel-${id}`;
    el.setAttribute('role', 'tabpanel');
    el.setAttribute('aria-labelledby', `tab-${id}`);
    views.push({ id, el });
    tablist.append(tab);
    panels.append(el);
  };
  const name = (id: string) => {
    if (id === host.identity()) return 'This radio';
    const n = state.nodes.find((x) => x.node === id);
    return n ? nodeLabel(n) : id.startsWith('hash:') ? `${id} (repeater hash)` : id;
  };

  // ---- Map and the node list (the accessible alternative to the map) ----
  const nodesFb = fb(),
    trailFb = fb();
  const search = h('input', { type: 'search', maxlength: 64 });
  const filter = h(
    'select',
    {},
    h('option', { value: 'all' }, 'All nodes'),
    h('option', { value: 'recent' }, 'Recently heard'),
    h('option', { value: 'stale' }, 'Stale (over 2 hours)'),
    h('option', { value: 'nolocation' }, 'No reported location'),
  );
  const list = h('div', {
    role: 'region',
    'aria-label': 'Nodes heard by this radio',
    className: 'obs-list',
    tabindex: 0,
  });
  const noLocation = h('div', {
    role: 'region',
    'aria-label': 'Nodes without a reported position',
    className: 'obs-list',
    tabindex: 0,
  });
  const distance = h('p', { role: 'status', className: 'statusline' });
  const trailRange = rangeSelect(uid('trail-range'), 86400);
  const mapHost = h('div', {
    className: 'obs-map',
    'aria-label': 'Map of node positions (the node list below has the same data)',
    role: 'region',
  });
  const attribution = h('p', { className: 'obs-attribution' });
  const { map, setPackages } = mapWithPackages(host, mapHost, attribution, (id) => toggleSelected(id));
  const toggleSelected = (id: string) => {
    if (state.selected.has(id)) state.selected.delete(id);
    else {
      if (state.selected.size >= 2) state.selected.delete([...state.selected][0]);
      state.selected.add(id);
    }
    renderNodes();
  };
  function renderNodes() {
    const term = search.value.trim().toLowerCase(),
      mode = filter.value;
    const matches = state.nodes
      .filter(
        (n) =>
          !term ||
          n.node.toLowerCase().includes(term) ||
          (n.name ?? '').toLowerCase().includes(term) ||
          (n.shortName ?? '').toLowerCase().includes(term),
      )
      .filter((n) => mode === 'all' || (mode === 'nolocation' ? !hasPosition(n) : freshnessOf(n) === mode));
    const placed = matches.filter(hasPosition),
      unplaced = matches.filter((n) => !hasPosition(n));
    list.replaceChildren(
      ...(placed.length ? placed.map(nodeRow) : [h('p', {}, 'No nodes with a reported position match.')]),
    );
    noLocation.replaceChildren(
      h('h4', {}, `Without a reported position (${unplaced.length}) — never placed on the map`),
      ...unplaced.map(nodeRow),
    );
    map.setNodes(placed, state.selected);
    const sel = [...state.selected]
      .map((id) => state.nodes.find((n) => n.node === id))
      .filter((n): n is ObservedNode => !!n);
    if (sel.length === 2 && hasPosition(sel[0]) && hasPosition(sel[1])) {
      const a = sel[0].position!,
        b = sel[1].position!;
      distance.textContent = `Great-circle distance ${nodeLabel(sel[0])} ↔ ${nodeLabel(sel[1])}: ${formatDistance(distanceMetres(a.lat, a.lon, b.lat, b.lon))}${precisionRadiusMetres(a.precisionBits) || precisionRadiusMetres(b.precisionBits) ? ' (at least one position has reduced precision)' : ''}`;
    } else
      distance.textContent = sel.length
        ? 'Select a second node with a position to measure distance.'
        : 'Select two nodes to measure the great-circle distance.';
  }
  function nodeRow(n: ObservedNode) {
    const f = freshnessOf(n),
      p = n.position;
    const check = h('input', { type: 'checkbox', 'aria-label': `Select ${nodeLabel(n)}` });
    check.checked = state.selected.has(n.node);
    check.addEventListener('change', () => toggleSelected(n.node));
    const d = [n.node, n.firmware, `last heard ${when(seconds(n.lastHeard))}${f === 'stale' ? ' (stale)' : ''}`];
    if (n.role) d.push(n.role);
    if (n.hops !== undefined) d.push(`${n.hops} hop${n.hops === 1 ? '' : 's'}`);
    if (n.snr !== undefined) d.push(`SNR ${n.snr} dB (measured)`);
    if (n.rssi !== undefined) d.push(`RSSI ${n.rssi} dBm (measured)`);
    if (n.battery !== undefined) d.push(`battery ${n.battery} %`);
    if (p && validCoordinate(p.lat, p.lon)) {
      const r = precisionRadiusMetres(p.precisionBits);
      d.push(
        `${p.lat.toFixed(5)}, ${p.lon.toFixed(5)}${r ? ` ±${formatDistance(r)} (${p.precisionBits}-bit precision)` : ''} · source: ${p.source} · ${when(seconds(p.observedAt))}`,
      );
    }
    return h(
      'div',
      { className: `obs-node obs-${f}` },
      h('label', { className: 'check' }, check, h('strong', {}, nodeLabel(n))),
      h('span', { className: 'muted' }, d.join(' · ')),
      hasPosition(n)
        ? h('button', { type: 'button', onclick: () => void loadTrail(n) }, `Trail for ${nodeLabel(n)}`)
        : null,
    );
  }
  const trailLoad = newestLoad();
  async function loadTrail(n: ObservedNode) {
    const wanted = trailLoad();
    const { from, to } = rangeOf(trailRange);
    trailFb.progress('Loading trail', 30);
    try {
      const pts =
        (await host.get<Position[]>(`observe/positions?${q({ node: n.node, from, to, limit: 10000 })}`)) ?? [];
      if (!wanted()) return;
      const started = performance.now();
      const segs = trailSegments(pts);
      await map.setTrail(segs);
      if (!wanted()) return;
      const ms = performance.now() - started;
      const invalid = pts.length - segs.reduce((a, x) => a + x.length, 0);
      trailFb.ok(
        `Trail for ${nodeLabel(n)}: ${pts.length} position(s) in ${segs.length} segment(s)${invalid ? `, ${invalid} invalid not drawn` : ''}; prepared and rendered in ${ms.toFixed(1)} ms`,
        ms,
      );
    } catch (e) {
      if (wanted()) trailFb.fail(e);
    }
  }
  search.addEventListener('input', renderNodes);
  filter.addEventListener('change', renderNodes);
  add(
    'map',
    'Map & nodes',
    h(
      'section',
      { className: 'obs-panel' },
      h('h3', {}, 'Map'),
      mapHost,
      attribution,
      h(
        'div',
        { className: 'toolbar' },
        labelled('Search nodes', search),
        labelled('Show', filter),
        labelled('Trail time range', trailRange),
      ),
      distance,
      ...trailFb.nodes(),
      ...nodesFb.nodes(),
      h('h4', {}, 'Nodes with a position'),
      list,
      noLocation,
    ),
  );

  // ---- Topology and traceroute ----
  const trFb = fb(),
    topoFb = fb();
  const graph = h('div', { className: 'obs-graph' });
  const linkTable = h('div', { role: 'region', 'aria-label': 'Links', className: 'obs-list', tabindex: 0 });
  const trNode = h('select', {});
  const trResult = h('div', { role: 'region', 'aria-label': 'Traceroute result', className: 'obs-list', tabindex: 0 });
  const trHistory = h('div', {
    role: 'region',
    'aria-label': 'Earlier traceroutes',
    className: 'obs-list',
    tabindex: 0,
  });
  const trNote = h('p', { className: 'muted', role: 'note' });
  function renderTopology() {
    const started = performance.now();
    graph.replaceChildren(topologySvg(state.nodes, state.links, name, topologyWords));
    linkTable.replaceChildren(
      h(
        'table',
        {},
        h('caption', {}, 'Links seen by this radio (a → b: measured by b receiving from a)'),
        h(
          'thead',
          {},
          h(
            'tr',
            {},
            ...['From (a)', 'To (b)', 'Kind', 'Evidence', 'SNR', 'RSSI', 'Source', 'Observed'].map((t) =>
              h('th', { scope: 'col' }, t),
            ),
          ),
        ),
        h(
          'tbody',
          {},
          ...state.links.map((l) =>
            h(
              'tr',
              { className: l.confirmed ? 'obs-confirmed' : 'obs-path' },
              h('td', {}, name(l.a)),
              h('td', {}, name(l.b)),
              h('td', {}, l.kind),
              h(
                'td',
                {},
                l.confirmed
                  ? 'confirmed radio link'
                  : l.kind === 'route-path'
                    ? 'path, not adjacency'
                    : 'unconfirmed hop (SNR not reported)',
              ),
              h('td', {}, l.snr !== undefined ? `${l.snr} dB` : '—'),
              h('td', {}, l.rssi !== undefined ? `${l.rssi} dBm` : '—'),
              h('td', {}, l.source),
              h('td', {}, when(seconds(l.observedAt))),
            ),
          ),
        ),
      ),
    );
    const keep = trNode.value,
      self = host.identity();
    const meshcore = host.protocol() === 'meshcore',
      firmware = meshcore ? 'meshcore' : 'meshtastic';
    // MeshCore: traceable repeaters first; every other contact stays selectable so the radio's own refusal is shown.
    const dests = state.nodes
      .filter((n) => n.firmware === firmware && n.node !== self)
      .sort((a, b) => Number(meshcore && traceable(b, state.links)) - Number(meshcore && traceable(a, state.links)));
    trNode.replaceChildren(
      ...dests.map((n) =>
        h(
          'option',
          { value: n.node },
          `${nodeLabel(n)} (${meshcore ? n.node.slice(0, 12) + '…' : n.node})${meshcore ? (traceable(n, state.links) ? ' · repeater with stored path' : ' · not expected to be traceable') : ''}`,
        ),
      ),
    );
    if (keep && [...trNode.options].some((o) => o.value === keep)) trNode.value = keep;
    trButton.disabled = !trNode.options.length;
    trNote.textContent = meshcore ? meshcoreTraceNote : meshtasticTraceNote;
    topoFb.ok(
      `${state.links.length} link(s) between ${new Set(state.links.flatMap((l) => [l.a, l.b])).size} node(s)`,
      performance.now() - started,
    );
  }
  const trButton = h(
    'button',
    {
      type: 'button',
      onclick: async () => {
        const node = trNode.value;
        if (!node) return;
        const identity = host.identity();
        if (!identity) {
          trFb.fail('The radio identity is not known yet; wait for synchronization.');
          return;
        }
        if (
          !(await host.confirm(
            `Send a traceroute to ${name(node)}? This transmits on RF and asks every relaying node to report.`,
          ))
        )
          return;
        trButton.disabled = true;
        trFb.progress(`Traceroute to ${name(node)}`, 60);
        try {
          const r = await host.post<TracerouteResult>('observe/traceroute', { identity, node, confirm: true });
          trFb.ok(`Traceroute to ${name(node)} completed in ${(r.durationMs / 1000).toFixed(1)} s`);
          trResult.replaceChildren(...tracerouteView(r, name));
          await refresh();
        } catch (e) {
          trFb.fail(e);
          trResult.replaceChildren();
        } finally {
          trButton.disabled = !trNode.options.length;
        }
      },
    },
    'Send traceroute',
  );
  trNode.addEventListener('change', () => void loadRoutes());
  async function loadRoutes() {
    const node = trNode.value;
    if (!node) {
      trHistory.replaceChildren();
      return;
    }
    try {
      const rs = (await host.get<RouteRecord[]>(`observe/routes?${q({ node, limit: 20 })}`)) ?? [];
      if (trNode.value !== node) return;
      trHistory.replaceChildren(
        h('h4', {}, `Earlier traceroutes to ${name(node)} (${rs.length})`),
        ...rs
          .slice()
          .reverse()
          .map((r) =>
            h(
              'div',
              { className: 'record' },
              h('strong', {}, `${name(r.node)} · ${when(seconds(r.observedAt))}`),
              ...tracerouteView(r, name),
            ),
          ),
      );
    } catch (e) {
      trFb.fail(e);
    }
  }
  add(
    'topology',
    'Topology',
    h(
      'section',
      { className: 'obs-panel' },
      h('h3', {}, 'Topology'),
      h(
        'p',
        { className: 'warning', role: 'note' },
        'Not complete mesh visibility: only links this radio has evidence for are shown. Solid lines are confirmed radio links (with the SNR measured by the receiving node). Dashed lines are route paths or unconfirmed hops: path, not adjacency.',
      ),
      ...topoFb.nodes(),
      graph,
      linkTable,
      h('h4', {}, 'Traceroute'),
      trNote,
      h('div', { className: 'toolbar' }, labelled('Destination', trNode), trButton),
      ...trFb.nodes(),
      trResult,
      trHistory,
    ),
  );

  // ---- Telemetry ----
  const telFb = fb();
  const telNode = h('select', {});
  const telMetric = h('select', {});
  const telRange = rangeSelect(uid('tel-range'));
  const chart = h('div', { className: 'obs-chart' });
  const table = h('div', { role: 'region', 'aria-label': 'Telemetry data table', className: 'obs-list', tabindex: 0 });
  const metricsLoad = newestLoad();
  const seriesLoad = newestLoad();
  async function loadMetrics() {
    const wanted = metricsLoad();
    seriesLoad(); // readings of the node before are no longer wanted
    telMetric.replaceChildren();
    chart.replaceChildren();
    table.replaceChildren();
    if (!telNode.value) return;
    try {
      const m = (await host.get<MetricInfo[]>(`observe/telemetry/metrics?${q({ node: telNode.value })}`)) ?? [];
      if (!wanted()) return;
      telMetric.replaceChildren(
        ...m.map((x) => h('option', { value: x.metric }, `${x.metric} (${x.unit}) · ${x.count} sample(s)`)),
      );
      if (!m.length) telFb.ok('No telemetry recorded for this node.');
      else await loadSeries();
    } catch (e) {
      if (wanted()) telFb.fail(e);
    }
  }
  async function loadSeries() {
    if (!telNode.value || !telMetric.value) return;
    const wanted = seriesLoad();
    const { from, to } = rangeOf(telRange);
    telFb.progress('Loading telemetry', 30);
    try {
      const sr = await host.get<Series>(
        `observe/telemetry?${q({ node: telNode.value, metric: telMetric.value, from, to, limit: 10000 })}`,
      );
      if (!wanted()) return;
      const started = performance.now();
      const pts = (sr.points ?? []).map((p) => ({ t: seconds(p.t) ?? NaN, v: p.v }));
      const runs = seriesRuns(pts);
      chart.replaceChildren(chartSvg(`${sr.metric} (${sr.unit})`, sr.unit, runs, from / 1000, to / 1000));
      table.replaceChildren(seriesTable(sr, runs));
      telFb.ok(
        `${pts.length} sample(s) in ${runs.length} continuous run(s)${runs.length > 1 ? '; gaps are shown as breaks' : ''}`,
        performance.now() - started,
      );
    } catch (e) {
      if (wanted()) telFb.fail(e);
    }
  }
  telNode.addEventListener('change', () => void loadMetrics());
  telMetric.addEventListener('change', () => void loadSeries());
  telRange.addEventListener('change', () => void loadSeries());
  add(
    'telemetry',
    'Telemetry',
    h(
      'section',
      { className: 'obs-panel' },
      h('h3', {}, 'Telemetry'),
      h('p', { className: 'muted' }, 'Absent values are absent, never zero-filled; gaps in time are drawn as breaks.'),
      h(
        'div',
        { className: 'toolbar' },
        labelled('Node', telNode),
        labelled('Metric', telMetric),
        labelled('Time range', telRange),
      ),
      ...telFb.nodes(),
      chart,
      table,
    ),
  );

  // ---- Export ----
  const exFb = fb();
  const exFormat = h(
    'select',
    {},
    ...(['geojson', 'kml', 'csv'] as ExportFormat[]).map((f) => h('option', { value: f }, f.toUpperCase())),
  );
  const exKind = h(
    'select',
    {},
    ...(['nodes', 'positions', 'links', 'telemetry'] as ExportKind[]).map((k) => h('option', { value: k }, k)),
  );
  const exLocation = h('input', { type: 'checkbox' }); // default OFF
  const exRange = rangeSelect(uid('ex-range'), 7 * 86400);
  const exNote = h('p', { className: 'muted', role: 'note' });
  const exButton = h(
    'button',
    {
      type: 'button',
      onclick: async () => {
        const { from, to } = rangeOf(exRange);
        const includeLocation = exLocation.checked,
          kind = exKind.value as ExportKind,
          format = exFormat.value as ExportFormat;
        const problem = exportProblem(kind, format, includeLocation);
        if (problem) {
          exFb.fail(problem);
          return;
        }
        if (
          includeLocation &&
          !(await host.confirm(
            'Include locations in the export? Anyone with the file can see where these radios were.',
          ))
        )
          return;
        exFb.progress('Exporting', 30);
        try {
          const f = await host.post<ExportFile>('observe/export', {
            format,
            kind,
            includeLocation,
            from: new Date(from).toISOString(),
            to: new Date(to).toISOString(),
          });
          exFb.ok(await host.saveExport(f));
        } catch (e) {
          exFb.fail(e);
        }
      },
    },
    'Export',
  );
  const exUpdate = () => {
    const p = exportProblem(exKind.value as ExportKind, exFormat.value as ExportFormat, exLocation.checked);
    exNote.textContent = p || '';
    exButton.disabled = !!p;
    const kml = exFormat.querySelector<HTMLOptionElement>('option[value=kml]')!;
    kml.disabled = exKind.value === 'telemetry';
  };
  for (const c of [exFormat, exKind, exLocation]) c.addEventListener('change', exUpdate);
  add(
    'export',
    'Export',
    h(
      'section',
      { className: 'obs-panel' },
      h('h3', {}, 'Export'),
      h(
        'p',
        { className: 'muted' },
        'Exports contain only this radio’s observations, never network fingerprints or this radio’s identity; MeshCore keys are shortened. Locations are omitted unless you opt in.',
      ),
      h(
        'div',
        { className: 'toolbar' },
        labelled('Format', exFormat),
        labelled('Data', exKind),
        labelled('Time range', exRange),
        h('label', { className: 'check' }, exLocation, 'Include location (off by default)'),
        exButton,
      ),
      exNote,
      ...exFb.nodes(),
    ),
  );
  exUpdate();

  // ---- Privacy, retention, statistics and map packages ----
  const privFb = fb(),
    pkgFb = fb();
  const ret = {
    positionDays: num(1, 3650),
    telemetryDays: num(1, 3650),
    linkDays: num(1, 3650),
    maxRowsPerRadio: num(1000, 2000000),
  };
  const stats = h('p', { role: 'status', className: 'statusline' });
  const delNode = h('select', {});
  const pkgProblems = h('div', { role: 'region', 'aria-label': 'Map package problems', className: 'warning' });
  const pkgList = h('div', {
    role: 'region',
    'aria-label': 'Installed map packages',
    className: 'obs-list',
    tabindex: 0,
  });
  async function loadRetention() {
    try {
      const r = await host.get<Retention>('observe/retention');
      for (const k of Object.keys(ret) as (keyof Retention)[]) ret[k].value = String(r[k]);
    } catch (e) {
      privFb.fail(e);
    }
  }
  async function loadStats() {
    try {
      const st = await host.get<Stats>('observe/stats');
      stats.textContent = `Ingestion: ${st.written} batch(es) written, ${st.dropped} dropped, ${st.rejected} observation(s) rejected by validation, ${st.failed} failed${st.lastError ? `; last error: ${st.lastError}` : ''}`;
    } catch (e) {
      privFb.fail(e);
    }
  }
  async function loadPackages() {
    try {
      const [p, problems] = await Promise.all([
        host.get<MapPackage[]>('maps/packages'),
        host.get<string[]>('maps/problems'),
      ]);
      pkgProblems.hidden = !problems?.length;
      pkgProblems.replaceChildren(
        ...(problems?.length
          ? [
              h('h4', {}, `Problems found when the package store opened (${problems.length})`),
              h('ul', {}, ...problems.map((x) => h('li', {}, x))),
            ]
          : []),
      );
      renderPackages(p ?? []);
      setPackages(p ?? []);
    } catch (e) {
      pkgFb.fail(e);
    }
  }
  function renderPackages(p: MapPackage[]) {
    pkgList.replaceChildren(
      ...(p.length
        ? p.map((x) =>
            h(
              'div',
              { className: 'record' },
              h('strong', {}, x.name),
              ` · ${x.kind} ${x.format} · zoom ${x.minZoom}–${x.maxZoom} · ${(x.sizeBytes / 1048576).toFixed(2)} MiB · imported ${when(seconds(x.importedAt))}`,
              h('br'),
              h('small', {}, `Attribution: ${x.attribution || 'attribution not provided by package'}`),
              h(
                'button',
                {
                  type: 'button',
                  onclick: async () => {
                    if (
                      !(await host.confirm(
                        `Delete the offline map package "${x.name}"? Maps using it stop rendering until another package is imported.`,
                      ))
                    )
                      return;
                    try {
                      await host.post('maps/delete', { id: x.id, confirm: true });
                      pkgFb.ok(`Deleted ${x.name}`);
                      await loadPackages();
                    } catch (e) {
                      pkgFb.fail(e);
                    }
                  },
                },
                `Delete ${x.name}`,
              ),
            ),
          )
        : [h('p', {}, 'No offline map package installed.')]),
    );
  }
  const saveRetention = async () => {
    const body: Record<string, number> = {};
    for (const [k, input] of Object.entries(ret)) {
      const v = Number(input.value);
      if (!Number.isInteger(v) || v < Number(input.min) || v > Number(input.max)) {
        privFb.fail(`${k} must be ${input.min}–${input.max}`);
        return;
      }
      body[k] = v;
    }
    if (
      !(await host.confirm(
        'Apply these retention settings now? Older positions, telemetry and links beyond them are deleted immediately.',
      ))
    )
      return;
    try {
      const r = await host.post<Retention>(host.retentionSetRoute, body);
      privFb.ok(
        `Retention applied: positions ${r.positionDays} d, telemetry ${r.telemetryDays} d, links ${r.linkDays} d, at most ${r.maxRowsPerRadio} rows per table`,
      );
    } catch (e) {
      privFb.fail(e);
    }
  };
  const deleteHistory = async (node?: string) => {
    if (
      !(await host.confirm(
        node
          ? `Delete all stored observations of ${name(node)} on radio "${host.radio}"? This cannot be undone.`
          : `Delete this radio's entire observation history ("${host.radio}")? This cannot be undone.`,
      ))
    )
      return;
    try {
      const r = await host.post<{ deleted: number }>(
        'observe/delete',
        node ? { node, confirm: true } : { all: true, confirm: true },
      );
      privFb.ok(`Deleted ${r.deleted} row(s)`);
      await refresh();
    } catch (e) {
      privFb.fail(e);
    }
  };
  add(
    'privacy',
    'Privacy & maps',
    h(
      'section',
      { className: 'obs-panel' },
      h('h3', {}, 'Retention'),
      h(
        'div',
        { className: 'toolbar' },
        labelled('Positions (days)', ret.positionDays),
        labelled('Telemetry (days)', ret.telemetryDays),
        labelled('Links (days)', ret.linkDays),
        labelled('Max rows per table', ret.maxRowsPerRadio),
        h('button', { type: 'button', onclick: () => void saveRetention() }, 'Save retention'),
      ),
      h('h3', {}, 'Delete history'),
      h(
        'div',
        { className: 'toolbar' },
        labelled('Node', delNode),
        h(
          'button',
          {
            type: 'button',
            onclick: () => {
              if (delNode.value) void deleteHistory(delNode.value);
            },
          },
          'Delete this node’s history',
        ),
        h('button', { type: 'button', onclick: () => void deleteHistory() }, 'Delete all observation history'),
      ),
      ...privFb.nodes(),
      stats,
      h('h3', {}, 'Offline map packages'),
      h(
        'p',
        { className: 'muted' },
        'Maps are rendered only from PMTiles packages stored on this computer. MeshBridge never loads an online map. Check the package licence and attribution before sharing screenshots.',
      ),
      h(
        'button',
        {
          type: 'button',
          onclick: async () => {
            pkgFb.progress('Importing map package', 120);
            try {
              const m = await host.importPackage();
              pkgFb.ok(m || 'No file selected');
              await loadPackages();
            } catch (e) {
              pkgFb.fail(e);
            }
          },
        },
        'Import map package',
      ),
      ...pkgFb.nodes(),
      pkgProblems,
      pkgList,
    ),
  );

  async function refresh() {
    nodesFb.progress('Loading observations', 30);
    try {
      const [n, l] = await Promise.all([
        host.get<ObservedNode[]>('observe/nodes?limit=4096'),
        host.get<Link[]>('observe/links?limit=5000'),
      ]);
      state.nodes = n ?? [];
      state.links = l ?? [];
      for (const id of [...state.selected]) if (!state.nodes.some((x) => x.node === id)) state.selected.delete(id);
      const started = performance.now();
      renderNodes();
      nodesFb.ok(`${state.nodes.length} node(s) known to this radio`, performance.now() - started);
      renderTopology();
      const keep = telNode.value;
      telNode.replaceChildren(...state.nodes.map((x) => h('option', { value: x.node }, nodeLabel(x))));
      if (keep && state.nodes.some((x) => x.node === keep)) telNode.value = keep;
      delNode.replaceChildren(...state.nodes.map((x) => h('option', { value: x.node }, nodeLabel(x))));
      if (telNode.value && telNode.value !== keep) void loadMetrics();
      void loadStats();
      void loadRoutes();
    } catch (e) {
      nodesFb.fail(e);
    }
  }
  select('map');
  void refresh();
  void loadPackages();
  void loadRetention();
  return {
    refresh,
    destroy() {
      map.destroy();
      for (const f of feedbacks) f.stop();
      root.replaceChildren();
    },
  };
}

/** The map with the choice of its package, guidance when there is none, and the attribution. */
function mapWithPackages(
  host: ObserveHost,
  container: HTMLElement,
  attribution: HTMLElement,
  onSelect: (node: string) => void,
) {
  const pkgSelect = h('select', { 'aria-label': 'Map package' });
  const canvas = h('div', { className: 'obs-map-canvas' });
  const notice = h('div', { className: 'obs-map-notice', role: 'status' });
  let choices: MapChoice[] = [];
  const map = new MapView(host, canvas, onSelect, (error, usable) =>
    notice.replaceChildren(
      h(
        'p',
        { className: 'error' },
        usable ? `Map: ${error}` : `Map rendering unavailable: ${error}. Use the node list.`,
      ),
    ),
  );
  const show = (pkg?: MapChoice) => {
    notice.replaceChildren(
      ...(pkg
        ? []
        : [
            h('strong', {}, 'No offline map package installed.'),
            h(
              'p',
              {},
              'Import a PMTiles map package you are licensed to use under "Privacy & maps" (for example a regional extract made with the pmtiles tool on another computer). MeshBridge renders maps only from packages stored on this computer and never loads an online map. The node list works without a map.',
            ),
          ]),
    );
    // Always visible, independent of the map's own control; plain text (never HTML).
    attribution.textContent = pkg ? `Map data: ${pkg.attribution || 'attribution not provided by package'}` : '';
    map.show(pkg);
  };
  container.append(h('div', { className: 'toolbar' }, h('label', {}, 'Map package ', pkgSelect)), notice, canvas);
  pkgSelect.addEventListener('change', () => show(choices.find((p) => p.id === pkgSelect.value)));
  const setPackages = (pkgs: MapPackage[]) => {
    const current = pkgSelect.value;
    choices = mapChoices(pkgs);
    pkgSelect.replaceChildren(...choices.map((p) => h('option', { value: p.id }, p.name)));
    pkgSelect.disabled = !pkgs.length;
    const keep = choices.find((p) => p.id === current) ?? choices[0];
    if (keep) pkgSelect.value = keep.id;
    show(keep);
  };
  return { map, setPackages };
}

function num(min: number, max: number) {
  return h('input', { type: 'number', min, max, step: 1, required: true });
}

function tracerouteView(r: TracerouteResult, name: (id: string) => string): HTMLElement[] {
  const fmt = (hops: Hop[] | null | undefined) =>
    (hops ?? []).map((x) => `${name(x.node)}${x.snr !== undefined ? ` (${x.snr} dB)` : ''}`).join(' → ') ||
    'no hops reported';
  const hashed = [...(r.route ?? []), ...(r.back ?? [])].some((x) => x.node.startsWith('hash:'));
  return [
    h('p', {}, `Towards: ${fmt(r.route)}`),
    h('p', {}, `Back: ${r.back?.length ? fmt(r.back) : 'not reported'}`),
    h(
      'p',
      { className: 'muted' },
      `${(r.durationMs / 1000).toFixed(1)} s. A traceroute is a route at the time of the request; hops without an SNR are unconfirmed.${hashed ? ' Hops shown as a repeater hash are identified only by a hash prefix, which can match more than one repeater.' : ''}`,
    ),
  ];
}

/** Every sample, oldest first; a row marks each gap between runs (the same breaks the chart draws). */
function seriesTable(sr: Series, runs: { t: number; v: number }[][]): HTMLElement {
  const count = runs.reduce((a, r) => a + r.length, 0),
    iso = (t: number) => new Date(t * 1000).toISOString();
  const rows = runs.flatMap((run, i) => [
    ...(i
      ? [
          h(
            'tr',
            { className: 'obs-gap' },
            h('td', {}, `${iso(runs[i - 1][runs[i - 1].length - 1].t)} – ${iso(run[0].t)}`),
            h('td', {}, 'gap: no samples'),
          ),
        ]
      : []),
    ...run.map((p) => h('tr', {}, h('td', {}, iso(p.t)), h('td', {}, String(p.v)))),
  ]);
  return h(
    'details',
    {},
    h('summary', {}, `Show ${count} samples as a table`),
    h(
      'table',
      {},
      h('caption', {}, `${sr.metric} (${sr.unit})`),
      h(
        'thead',
        {},
        h('tr', {}, h('th', { scope: 'col' }, 'Time (UTC)'), h('th', { scope: 'col' }, `Value (${sr.unit})`)),
      ),
      h('tbody', {}, ...rows),
    ),
  );
}
