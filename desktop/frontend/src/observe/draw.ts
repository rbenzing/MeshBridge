// Drawings of the observation views as SVG, without words of their own beyond numbers and times: each front end passes
// how it names nodes, links and measurements.
import type { Link, ObservedNode } from './contract';
import { s } from './dom';

/** Deterministic ring layout by hop count (unknown hops on the outer ring); SVG, no external library. */
export function topologySvg(
  nodes: ObservedNode[],
  links: Link[],
  name: (id: string) => string,
  words: { title: (nodes: number, confirmed: number, others: number) => string; link: (l: Link) => string },
): SVGSVGElement {
  const W = 640,
    H = 420,
    cx = W / 2,
    cy = H / 2;
  const pos = new Map<string, { x: number; y: number }>();
  const ids = [...new Set([...nodes.map((n) => n.node), ...links.flatMap((l) => [l.a, l.b])])];
  const hops = (id: string) => nodes.find((n) => n.node === id)?.hops ?? 9;
  const rings = new Map<number, string[]>();
  for (const id of ids) {
    const r = hops(id);
    if (!rings.has(r)) rings.set(r, []);
    rings.get(r)!.push(id);
  }
  const order = [...rings.keys()].sort((a, b) => a - b);
  order.forEach((r, ri) => {
    const ring = rings.get(r)!;
    const radius = 50 + ri * ((cy - 16 - 50) / Math.max(1, order.length - 1)); // the outer ring stays in the picture
    ring.forEach((id, i) => {
      const a = (2 * Math.PI * i) / ring.length + ri * 0.4;
      pos.set(id, { x: cx + radius * Math.cos(a), y: cy + radius * Math.sin(a) });
    });
  });
  const confirmed = links.filter((l) => l.confirmed).length;
  const svg = s('svg', {
    viewBox: `0 0 ${W} ${H}`,
    role: 'img',
    'aria-label': words.title(ids.length, confirmed, links.length - confirmed),
    class: 'obs-topology',
  });
  // Both directions of a link, and what a route says about it, lie on one line: they share one label.
  const labels = new Map<string, { x: number; y: number; texts: Set<string> }>();
  for (const l of links) {
    const a = pos.get(l.a),
      b = pos.get(l.b);
    if (!a || !b) continue;
    svg.append(
      s('line', { x1: a.x, y1: a.y, x2: b.x, y2: b.y, class: l.confirmed ? 'obs-link-confirmed' : 'obs-link-path' }),
    );
    const pair = [l.a, l.b].sort().join(' '),
      label = labels.get(pair) ?? { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 - 4, texts: new Set<string>() };
    labels.set(pair, label);
    label.texts.add(words.link(l));
  }
  for (const { x, y, texts } of labels.values())
    svg.append(s('text', { x, y, class: 'obs-link-label' }, [...texts].filter(Boolean).join(' · ')));
  for (const id of ids) {
    const p = pos.get(id)!;
    const hp = hops(id);
    svg.append(
      s(
        'g',
        {},
        s('circle', { cx: p.x, cy: p.y, r: 9, class: 'obs-topo-node' }),
        s(
          'text',
          { x: p.x + 12, y: p.y + 4, class: 'obs-topo-label' },
          `${name(id)}${hp !== 9 ? ` (${hp} hop${hp === 1 ? '' : 's'})` : ''}`,
        ),
      ),
    );
  }
  return svg;
}

/** Samples over time (Unix seconds); a gap between runs stays a gap. `title` says what is measured. */
export function chartSvg(
  title: string,
  unit: string,
  runs: { t: number; v: number }[][],
  from: number,
  to: number,
): SVGSVGElement {
  const W = 640,
    H = 220,
    L = 56,
    B = 28,
    T = 10,
    R = 10;
  const all = runs.flat();
  const svg = s('svg', {
    viewBox: `0 0 ${W} ${H}`,
    role: 'img',
    'aria-label': `${title} from ${new Date(from * 1000).toLocaleString()} to ${new Date(to * 1000).toLocaleString()}: ${all.length} samples in ${runs.length} run(s). The table lists every sample.`,
    class: 'obs-chart-svg',
  });
  if (!all.length) {
    svg.append(
      s('text', { x: W / 2, y: H / 2, 'text-anchor': 'middle', class: 'obs-tick' }, 'No samples in this time range'),
    );
    return svg;
  }
  let lo = Math.min(...all.map((p) => p.v)),
    hi = Math.max(...all.map((p) => p.v));
  if (lo === hi) {
    lo -= 1;
    hi += 1;
  }
  const x = (t: number) => L + ((W - L - R) * (t - from)) / Math.max(1, to - from),
    y = (v: number) => T + (H - T - B) * (1 - (v - lo) / (hi - lo));
  svg.append(
    s('line', { x1: L, y1: H - B, x2: W - R, y2: H - B, class: 'obs-axis' }),
    s('line', { x1: L, y1: T, x2: L, y2: H - B, class: 'obs-axis' }),
    s('text', { x: L - 4, y: T + 8, 'text-anchor': 'end', class: 'obs-tick' }, hi.toFixed(2)),
    s('text', { x: L - 4, y: H - B, 'text-anchor': 'end', class: 'obs-tick' }, lo.toFixed(2)),
    s('text', { x: L, y: H - 8, class: 'obs-tick' }, new Date(from * 1000).toLocaleString()),
    s('text', { x: W - R, y: H - 8, 'text-anchor': 'end', class: 'obs-tick' }, new Date(to * 1000).toLocaleString()),
    s('text', { x: L + 4, y: T + 8, class: 'obs-tick' }, unit),
  );
  for (const run of runs) {
    if (run.length === 1) {
      svg.append(s('circle', { cx: x(run[0].t), cy: y(run[0].v), r: 3, class: 'obs-point' }));
      continue;
    }
    svg.append(
      s('polyline', {
        points: run.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' '),
        class: 'obs-series',
      }),
    );
  }
  return svg;
}
