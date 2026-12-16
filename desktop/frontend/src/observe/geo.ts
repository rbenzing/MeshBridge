// Coordinate validation, great-circle distance and dateline-safe trails. Pure functions (unit tested).

const R = 6371008.8; // mean Earth radius, metres (IUGG)

/** A drawable coordinate: finite, in range, and not the 0,0 "no fix" placeholder radios report. */
export function validCoordinate(lat: unknown, lon: unknown): boolean {
  return (
    typeof lat === 'number' &&
    typeof lon === 'number' &&
    Number.isFinite(lat) &&
    Number.isFinite(lon) &&
    lat >= -90 &&
    lat <= 90 &&
    lon >= -180 &&
    lon <= 180 &&
    !(lat === 0 && lon === 0)
  );
}

/** Great-circle (haversine) distance in metres; correct across the antimeridian and near the poles. */
export function distanceMetres(aLat: number, aLon: number, bLat: number, bLon: number): number {
  const rad = Math.PI / 180,
    dLat = (bLat - aLat) * rad;
  let dLon = (bLon - aLon) * rad;
  // Normalise to (-π, π] so 179.9° → -179.9° is a short hop, not most of the globe.
  dLon = Math.atan2(Math.sin(dLon), Math.cos(dLon));
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(aLat * rad) * Math.cos(bLat * rad) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

export function formatDistance(m: number): string {
  return m < 1000 ? `${Math.round(m)} m` : `${(m / 1000).toFixed(m < 10000 ? 2 : 1)} km`;
}

/**
 * Longitudes for a polyline that crosses the antimeridian are unwrapped (each step taken the short way, so a
 * value may leave [-180,180]); the map renders world copies, so the line stays continuous instead of spanning the
 * globe. Invalid points split the trail rather than being drawn.
 */
export function trailSegments(points: { lat: number; lon: number }[]): [number, number][][] {
  const out: [number, number][][] = [];
  let seg: [number, number][] = [];
  for (const p of points) {
    if (!validCoordinate(p.lat, p.lon)) {
      if (seg.length) out.push(seg);
      seg = [];
      continue;
    }
    let lon = p.lon;
    if (seg.length) {
      const prev = seg[seg.length - 1][0];
      while (lon - prev > 180) lon -= 360;
      while (prev - lon > 180) lon += 360;
    }
    seg.push([lon, p.lat]);
  }
  if (seg.length) out.push(seg);
  return out;
}

/** Splits a series into runs at missing values or time gaps larger than `factor`× the median step. */
export function seriesRuns(points: { t: number; v: number | null }[], factor = 3): { t: number; v: number }[][] {
  const pts = points.filter((p) => Number.isFinite(p.t)).sort((a, b) => a.t - b.t);
  const steps = pts
    .slice(1)
    .map((p, i) => p.t - pts[i].t)
    .filter((d) => d > 0)
    .sort((a, b) => a - b);
  const median = steps.length ? steps[Math.floor(steps.length / 2)] : Infinity;
  const runs: { t: number; v: number }[][] = [];
  let run: { t: number; v: number }[] = [];
  for (const p of pts) {
    const prev = run[run.length - 1];
    if (p.v === null || !Number.isFinite(p.v)) {
      if (run.length) runs.push(run);
      run = [];
      continue;
    }
    if (prev && p.t - prev.t > factor * median) {
      runs.push(run);
      run = [];
    }
    run.push({ t: p.t, v: p.v });
  }
  if (run.length) runs.push(run);
  return runs;
}

/**
 * Uncertainty radius in metres of a Meshtastic position truncated to `bits` of precision (channel position
 * precision): the coordinate keeps the top `bits` of its 1e-7° integer, so the point lies within half a grid
 * cell of 2^(32-bits)·1e-7°. Undefined for full precision (32 bits) or when not reported.
 */
export function precisionRadiusMetres(bits?: number): number | undefined {
  if (bits === undefined || bits >= 32 || bits < 1) return undefined;
  return 2 ** (31 - bits) * 1e-7 * (Math.PI / 180) * R;
}

/** Closed polygon ring approximating a circle of `radius` metres around a point, for drawing uncertainty. */
export function circleRing(lat: number, lon: number, radius: number, steps = 48): [number, number][] {
  const ring: [number, number][] = [],
    dLat = ((radius / R) * 180) / Math.PI,
    dLon = dLat / Math.max(0.01, Math.cos((lat * Math.PI) / 180));
  for (let i = 0; i < steps; i++) {
    const a = (2 * Math.PI * i) / steps;
    ring.push([lon + dLon * Math.cos(a), Math.max(-90, Math.min(90, lat + dLat * Math.sin(a)))]);
  }
  ring.push(ring[0]);
  return ring;
}
