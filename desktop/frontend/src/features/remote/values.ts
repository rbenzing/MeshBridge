// Editing one value of a remote node: the parts of the combined radio setting, and checks for immediate feedback.
// The backend stays authoritative (internal/protocol/meshcore/remote.go validValue).
import type { PasswordKind, RemoteSetting } from '../../bridge/types.ts';
import { maxRemotePasswordBytes, utf8Bytes } from '../../config/validate.ts';
import { remoteLabel } from './labels.ts';

const bandwidths = ['62.5', '125', '250', '500'];
const range = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => String(from + i));
/** The node reports and takes "frequency,bandwidth,spreading factor,coding rate" as one text. */
export const radioParts = [
  { label: 'Frequency', unit: 'MHz' },
  { label: 'Bandwidth', unit: 'kHz', options: bandwidths },
  { label: 'Spreading factor', options: range(7, 12) },
  { label: 'Coding rate', options: range(5, 8) },
] as const satisfies readonly { label: string; unit?: string; options?: readonly string[] }[];
/** The four parts of the text; the firmware's rounding noise ("910.525024") is cut off. */
export const splitRadio = (value: string) =>
  radioParts.map((_, i) => {
    const part = value.split(',')[i]?.trim() ?? '';
    return isNumber(part) ? String(Number(Number(part).toFixed(3))) : part;
  });

const isNumber = (v: string) => /^-?\d+(\.\d+)?$/.test(v);

/** A reported value as shown: option words, units, and the radio setting as its parts. */
export function remoteValue(name: string, value: string): string {
  if (name === 'radio' && value.split(',').length === radioParts.length) {
    const [frequency, bandwidth, sf, cr] = splitRadio(value);
    return `${frequency} MHz · ${bandwidth} kHz · SF ${sf} · CR ${cr}`;
  }
  const { options, unit } = remoteLabel(name);
  return options?.[value] ?? (unit && isNumber(value) ? `${value} ${unit}` : value || 'Empty');
}

/** Why a value cannot be sent as it is, or ''. */
export function valueProblem(spec: RemoteSetting, value: string): string {
  const max = spec.max ?? 0;
  switch (spec.kind) {
    case 'text':
      if (!value) return 'Enter a value.';
      if (value.trim() !== value) return 'Remove the spaces at the beginning and end.';
      if (spec.name === 'name' && /[[\]\\:,?*]/.test(value)) return 'These characters are not allowed: [ ] \\ : , ? *';
      return utf8Bytes(value) > max ? 'This text is too long.' : '';
    case 'radio':
      return splitRadio(value).every(isNumber) ? '' : 'Enter the frequency as a number.';
    case 'int':
    case 'decimal':
    case 'coordinate': {
      const n = Number(value),
        min = spec.kind === 'coordinate' ? -max : (spec.min ?? 0);
      if (!isNumber(value)) return 'Enter a number.';
      if (spec.zeroAllowed && n === 0) return '';
      if (spec.kind === 'int' && !Number.isInteger(n)) return 'Enter a whole number.';
      if (n < min || n > max) return `Enter a number from ${min} to ${max}${spec.zeroAllowed ? ', or 0' : ''}.`;
      return spec.kind === 'int' && spec.step && n % spec.step ? `Use a multiple of ${spec.step}.` : '';
    }
  }
  return '';
}

/** Why a new password cannot be set, or ''. Only the read-only password may be empty; that switches it off. */
export function passwordProblem(kind: PasswordKind, password: string): string {
  if (!password && kind !== 'read-only') return 'Enter the new password.';
  if (utf8Bytes(password) > maxRemotePasswordBytes) return 'This password is too long.';
  return password.trim() === password ? '' : 'Remove the spaces at the beginning and end.';
}
