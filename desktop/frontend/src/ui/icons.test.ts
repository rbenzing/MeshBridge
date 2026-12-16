import test from 'node:test';
import assert from 'node:assert/strict';
import { icons } from './icons.ts';

// The required set of docs/ux/04-design-system.md §3 (plus chevron-up, the ascending sort indicator of §5.15).
const required = [
  'layout-grid',
  'message-square',
  'map',
  'sliders-horizontal',
  'wrench',
  'radio-tower',
  'activity',
  'radio',
  'history',
  'settings',
  'circle-help',
  'chevrons-up-down',
  'chevron-right',
  'chevron-down',
  'chevron-left',
  'chevron-up',
  'search',
  'x',
  'check',
  'circle-check',
  'triangle-alert',
  'octagon-alert',
  'circle-x',
  'info',
  'clock',
  'inbox',
  'plus',
  'trash-2',
  'download',
  'upload',
  'copy',
  'refresh-cw',
  'ellipsis',
  'bluetooth',
  'usb',
  'network',
  'cpu',
  'lock',
  'eye',
  'eye-off',
  'power',
  'rotate-ccw',
  'hard-drive-download',
  'shield',
  'key-round',
  'map-pin',
  'route',
  'signal',
  'battery',
  'thermometer',
  'send',
  'panel-left',
  'command',
  'keyboard',
  'file-text',
  'sun',
  'moon',
  'monitor',
  'filter',
];

test('the vendored icon set is exactly the required set', () => {
  assert.deepEqual(Object.keys(icons).sort(), [...required].sort());
});

test('every icon is a non-empty list of SVG path data on the 24-unit grid', () => {
  for (const [name, paths] of Object.entries(icons)) {
    assert.ok(paths.length > 0, name);
    for (const d of paths) {
      assert.match(d, /^[Mm][\d.\s,eE+\-MmLlHhVvCcSsQqTtAaZz]*$/, `${name}: ${d}`);
      const numbers = (d.match(/-?\d*\.?\d+(?:e[+-]?\d+)?/gi) ?? []).map(Number);
      assert.ok(
        numbers.every((n) => Number.isFinite(n) && Math.abs(n) <= 24),
        `${name}: coordinate outside the grid in ${d}`,
      );
    }
  }
});
