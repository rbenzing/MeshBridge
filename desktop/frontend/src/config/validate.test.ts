import test from 'node:test';
import assert from 'node:assert/strict';
import {
  validateField,
  boundsText,
  intRanges,
  utf8Bytes,
  maxRemotePasswordBytes,
  withoutPath,
  sentence,
} from './validate.ts';
import type { SettingField } from './section.ts';

const field = (f: Partial<SettingField>): SettingField => ({
  path: 'x',
  type: 'uint32',
  access: 'editable',
  value: 0,
  ...f,
});

test('boundsText describes the metadata bounds', () => {
  assert.equal(boundsText(field({ min: 1, max: 7 })), '1–7');
  assert.equal(boundsText(field({ max: 7 })), '…–7');
  assert.equal(boundsText(field({ min: 60, zeroDefault: true })), '60–…; 0 = firmware default');
  assert.equal(boundsText(field({ extra: [4294967295] })), 'also 4294967295 (always on)');
  assert.equal(boundsText(field({ type: 'bytes', lengths: [0, 1, 16, 32] })), 'exactly 0, 1, 16, 32 bytes');
  assert.equal(
    boundsText(field({ type: 'string', minBytes: 1, maxBytes: 39, notBlank: true })),
    '1–39 bytes; not blank',
  );
  assert.equal(
    boundsText(field({ type: 'string', maxBytes: 4, printableAscii: true })),
    'up to 4 bytes; printable ASCII',
  );
  assert.equal(boundsText(field({})), '');
});

test('numbers: finite, whole for integer types, within bounds unless zeroDefault or extra', () => {
  const hop = field({ path: 'hop_limit', min: 1, max: 7 });
  assert.equal(validateField(hop, 3), '');
  assert.equal(validateField(hop, 9), 'hop_limit must be 1–7');
  assert.equal(validateField(hop, NaN), 'hop_limit: enter a number');
  assert.equal(validateField(hop, 2.5), 'hop_limit: whole numbers only');
  assert.equal(validateField(field({ min: 60, zeroDefault: true }), 0), '');
  assert.equal(validateField(field({ min: 60, max: 100, extra: [4294967295] }), 4294967295), '');
  assert.equal(validateField(field({ type: 'float', min: 0, max: 1 }), 0.5), '');
});

test('enums: only allowed options', () => {
  const f = field({
    path: 'modem_preset',
    type: 'enum Preset',
    options: [
      { name: 'LONG_FAST', number: 0, allowed: true },
      { name: 'LITE_FAST', number: 9, allowed: false },
    ],
  });
  assert.equal(validateField(f, 'LONG_FAST'), '');
  assert.equal(validateField(f, 'LITE_FAST'), 'modem_preset: LITE_FAST is not allowed');
  assert.equal(validateField(f, 'NOPE'), 'modem_preset: unknown value');
});

test('strings and bytes: UTF-8 and base64 lengths, ASCII and blank rules', () => {
  const name = field({ path: 'long_name', type: 'string', minBytes: 1, maxBytes: 4, notBlank: true });
  assert.equal(validateField(name, 'abcd'), '');
  assert.equal(validateField(name, 'ééé'), 'long_name must be 1–4 bytes; not blank (got 6)');
  assert.equal(validateField(name, '  '), 'long_name must not be blank');
  assert.equal(
    validateField(field({ path: 's', type: 'string', printableAscii: true }), 'tab\t'),
    's: printable ASCII only',
  );
  const psk = field({ path: 'settings.psk', type: 'bytes', lengths: [0, 1, 16, 32] });
  assert.equal(validateField(psk, 'AQ=='), '');
  assert.equal(validateField(psk, 'AAEC'), 'settings.psk must be exactly 0, 1, 16, 32 bytes (got 3)');
  assert.equal(validateField(psk, 'not base64!'), 'settings.psk: enter base64');
  assert.equal(validateField(field({ type: 'optional uint32', min: 1 }), 0), 'x must be 1–…');
});

test('wire ranges and byte counting', () => {
  assert.deepEqual(intRanges.uint32, [0, 4294967295]);
  assert.deepEqual(intRanges.sint32, [-2147483648, 2147483647]);
  assert.equal(utf8Bytes('é'.repeat(8)), 16);
  assert.equal(maxRemotePasswordBytes, 15);
});

test('values: only the listed integers (config.lora bandwidth)', () => {
  const bw = field({ path: 'bandwidth', min: 31, max: 500, values: [31, 62, 125, 250, 500] });
  assert.equal(boundsText(bw), 'one of 31, 62, 125, 250, 500');
  assert.equal(validateField(bw, 125), '');
  assert.equal(validateField(bw, 100), 'bandwidth must be one of 31, 62, 125, 250, 500');
  assert.equal(validateField(bw, 600), 'bandwidth must be one of 31, 62, 125, 250, 500');
});

test('repeated fields: whole list of at most maxItems unique elements within the element bounds (config.lora ignore_incoming)', () => {
  const ignore = field({
    path: 'ignore_incoming',
    type: 'repeated uint32',
    min: 1,
    max: 4294967294,
    maxItems: 3,
    unique: true,
    value: [],
  });
  assert.equal(boundsText(ignore), '1–4294967294; up to 3 items; no duplicates');
  assert.equal(validateField(ignore, []), '');
  assert.equal(validateField(ignore, [1, 2, 3]), '');
  assert.equal(validateField(ignore, [1, 2, 3, 4]), 'ignore_incoming: at most 3 items');
  assert.equal(validateField(ignore, [5, 5]), 'ignore_incoming: no duplicates');
  assert.equal(validateField(ignore, [1, 0]), 'ignore_incoming must be 1–4294967294');
  assert.equal(validateField(ignore, [1, 2.5]), 'ignore_incoming: whole numbers only');
});

test('withoutPath and sentence turn a raw validation message into one for a labelled row', () => {
  assert.equal(withoutPath('hop_limit must be 1–7', 'hop_limit'), 'must be 1–7');
  assert.equal(withoutPath('hop_limit: enter a number', 'hop_limit'), 'enter a number');
  assert.equal(withoutPath('another text', 'hop_limit'), 'another text');
  assert.equal(sentence('must be 1–7'), 'Must be 1–7');
  assert.equal(sentence(''), '');
});

test('steps: a number the radio cannot store exactly is refused', () => {
  const mhz = field({ path: 'frequency', type: 'double', min: 433.05, max: 928, step: 0.001 });
  for (const ok of [869.525, 910.525, 915, 433.05]) assert.equal(validateField(mhz, ok), '', String(ok));
  assert.equal(validateField(mhz, 869.5255), 'frequency: use steps of 0.001');
  const degrees = field({ path: 'lon', type: 'double', min: -180, max: 180, step: 1e-6 });
  for (const ok of [-179.999999, 4.899431, 0]) assert.equal(validateField(degrees, ok), '', String(ok));
  assert.equal(validateField(degrees, 4.8994312), 'lon: use steps of 0.000001');
});

test('hexadecimal keys: exact length, digits only, and not the all-zero key', () => {
  const key = field({ path: 'secret', type: 'hex', lengths: [16] });
  assert.equal(validateField(key, '00112233445566778899AABBccddeeff'), '');
  for (const bad of ['', '0011', 'g'.repeat(32), '0'.repeat(31) + ' '])
    assert.equal(validateField(key, bad), 'secret: enter 32 characters, 0–9 and a–f', bad);
  assert.equal(validateField(key, '0'.repeat(32)), 'secret: a key of only zeros means no key');
});

test('separator characters are refused', () => {
  const value = field({ path: 'gps', type: 'string', maxBytes: 64, excludes: ',:' });
  assert.equal(validateField(value, 'on'), '');
  assert.equal(validateField(value, '10:30'), 'gps must not contain , or :');
});
