/** The value after an Up/Down key: ±step (×10 with Shift), within the bounds; empty or invalid text starts at min/0. */
export function stepValue(
  text: string,
  dir: 1 | -1,
  { min, max, step = 1, big = false }: { min?: number; max?: number; step?: number; big?: boolean },
): string {
  const n = Number(text.trim() === '' ? NaN : text);
  const base = Number.isFinite(n) ? n : (min ?? 0);
  let next = Number.isFinite(n) ? base + dir * step * (big ? 10 : 1) : base;
  if (min !== undefined) next = Math.max(min, next);
  if (max !== undefined) next = Math.min(max, next);
  const decimals = (String(step).split('.')[1] ?? '').length;
  return decimals ? next.toFixed(decimals) : String(Math.round(next));
}
