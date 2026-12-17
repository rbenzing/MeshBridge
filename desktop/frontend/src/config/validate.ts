import type { SettingField } from './section.ts';

// Client-side value checks, moved unchanged from src/api.ts (docs/ux/05-modes-onboarding-config.md §3.4).
const utf8Len = (s: string) => new TextEncoder().encode(s).length;
function base64Len(s: string) {
  if (!/^[A-Za-z0-9+/]*={0,2}$/.test(s) || s.length % 4 !== 0) return -1;
  try {
    return atob(s).length;
  } catch {
    return -1;
  }
}
/** Login passwords are limited to 15 UTF-8 bytes by the companion protocol. */
export const maxRemotePasswordBytes = 15;
export const utf8Bytes = (s: string) => new TextEncoder().encode(s).length;
/** Integer ranges of the wire types; the server enforces the narrower MeshBridge policy bounds. */
export const intRanges: Record<string, [number, number]> = {
  uint32: [0, 4294967295],
  fixed32: [0, 4294967295],
  int32: [-2147483648, 2147483647],
  sint32: [-2147483648, 2147483647],
  sfixed32: [-2147483648, 2147483647],
};
/** Human description of a field's bounds from its metadata. */
export function boundsText(f: SettingField) {
  const parts: string[] = [];
  if (f.values?.length) parts.push(`one of ${f.values.join(', ')}`);
  else if (f.min !== undefined || f.max !== undefined) parts.push(`${f.min ?? '…'}–${f.max ?? '…'}`);
  if (f.zeroDefault) parts.push('0 = firmware default');
  if (f.extra?.length)
    parts.push(`also ${f.extra.map((v) => (v === 4294967295 ? `${v} (always on)` : String(v))).join(', ')}`);
  if (f.lengths?.length) parts.push(`exactly ${f.lengths.join(', ')} bytes`);
  else if (f.maxBytes) parts.push(`${f.minBytes ? f.minBytes + '–' : 'up to '}${f.maxBytes} bytes`);
  if (f.maxItems) parts.push(`up to ${f.maxItems} items`);
  if (f.unique) parts.push('no duplicates');
  if (f.printableAscii) parts.push('printable ASCII');
  if (f.notBlank) parts.push('not blank');
  return parts.join('; ');
}
/** A validation message without the raw field path in front of it ("hop_limit must be 1–7" -> "must be 1–7"). */
export const withoutPath = (message: string, path: string) =>
  message.startsWith(path) ? message.slice(path.length).replace(/^[:\s]+/, '') : message;
export const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** A key typed as hexadecimal digits: the exact length, and not the all-zero key, which means "no key". */
function hexKeyError(f: SettingField, v: string): string {
  const digits = 2 * (f.lengths?.[0] ?? 0);
  if (!/^[0-9a-f]*$/i.test(v) || v.length !== digits) return `${f.path}: enter ${digits} characters, 0–9 and a–f`;
  return /^0*$/.test(v) ? `${f.path}: a key of only zeros means no key` : '';
}

/**
 * Client-side check of one edited value against its metadata, for immediate feedback only; the server stays
 * authoritative (and enforces cross-field rules on write). Returns an error message or ''.
 */
export function validateField(f: SettingField, v: unknown): string {
  if (Array.isArray(v)) {
    // A repeated field is replaced as a whole list; each element meets the element bounds.
    if (f.maxItems && v.length > f.maxItems) return `${f.path}: at most ${f.maxItems} items`;
    if (f.unique && new Set(v.map((x) => JSON.stringify(x))).size < v.length) return `${f.path}: no duplicates`;
    const element: SettingField = {
      ...f,
      type: f.type.replace(/^repeated /, ''),
      maxItems: undefined,
      unique: undefined,
    };
    for (const x of v) {
      const e = validateField(element, x);
      if (e) return e;
    }
    return '';
  }
  const t = f.type.replace(/^optional /, '');
  if (f.options) {
    const o = f.options.find((x) => x.name === v);
    return o && o.allowed ? '' : o ? `${f.path}: ${o.name} is not allowed` : `${f.path}: unknown value`;
  }
  if (typeof v === 'number') {
    if (!Number.isFinite(v)) return `${f.path}: enter a number`;
    if (intRanges[t] && !Number.isInteger(v)) return `${f.path}: whole numbers only`;
    if ((f.zeroDefault && v === 0) || f.extra?.includes(v)) return '';
    if (f.values?.length) return f.values.includes(v) ? '' : `${f.path} must be ${boundsText(f)}`;
    if ((f.min !== undefined && v < f.min) || (f.max !== undefined && v > f.max))
      return `${f.path} must be ${boundsText(f)}`;
    if (f.step && Math.abs(v / f.step - Math.round(v / f.step)) > 1e-4) return `${f.path}: use steps of ${f.step}`;
    return '';
  }
  if (typeof v === 'string') {
    if (t === 'hex') return hexKeyError(f, v);
    const n = t === 'bytes' ? base64Len(v) : utf8Len(v);
    if (t === 'bytes' && n < 0) return `${f.path}: enter base64`;
    if (f.lengths?.length && !f.lengths.includes(n))
      return `${f.path} must be exactly ${f.lengths.join(', ')} bytes (got ${n})`;
    if ((f.maxBytes && n > f.maxBytes) || (f.minBytes && n < f.minBytes))
      return `${f.path} must be ${boundsText(f)} (got ${n})`;
    if (f.printableAscii && !/^[\x20-\x7e]*$/.test(v)) return `${f.path}: printable ASCII only`;
    if (f.excludes && [...f.excludes].some((c) => v.includes(c)))
      return `${f.path} must not contain ${[...f.excludes].join(' or ')}`;
    if (f.notBlank && !v.trim()) return `${f.path} must not be blank`;
  }
  return '';
}
