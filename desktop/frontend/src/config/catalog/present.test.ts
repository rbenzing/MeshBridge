// Labels and plain values for the review and rows, from the field catalog and the backend metadata.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { describeField, catalogEntry } from './present.ts';
import type { MtSectionInfo } from '../../bridge/types.ts';

const sections = JSON.parse(
  readFileSync(new URL('./meshtastic-sections.json', import.meta.url), 'utf8'),
) as MtSectionInfo[];
const fields = (id: string) => sections.find((s) => s.id === id)!.fields!;

test('catalog entries are found per section, channel slots sharing one entry', () => {
  assert.equal(catalogEntry('config.lora', 'hop_limit')?.label, 'Hop limit');
  assert.equal(catalogEntry('channel.5', 'settings.name')?.label, 'Name');
  assert.equal(catalogEntry('config.lora', 'no_such_field'), undefined);
});

test('labels come from the catalog; unknown fields fall back to the raw path', () => {
  const d = describeField('config.lora', fields('config.lora'));
  assert.equal(d('modem_preset').label, 'Modem preset');
  assert.equal(d('fem_lna_mode').label, 'fem_lna_mode');
});

test('values: enum labels, units, firmware default, booleans, lists, empty and missing values', () => {
  const lora = describeField('config.lora', fields('config.lora'));
  assert.equal(lora('modem_preset').format('LONG_FAST'), 'Long Fast');
  assert.equal(
    lora('modem_preset').format('SOMETHING_NEW'),
    'SOMETHING_NEW',
    'an option the catalog does not know keeps its name',
  );
  assert.equal(lora('tx_power').format(17), '17 dBm');
  assert.equal(lora('tx_enabled').format(true), 'On');
  assert.equal(lora('tx_enabled').format(false), 'Off');
  assert.equal(lora('ignore_incoming').format([12, 34]), '12, 34');
  assert.equal(lora('ignore_incoming').format([]), 'None');
  const pos = describeField('config.position', fields('config.position'));
  assert.equal(pos('position_broadcast_secs').format(0), 'Firmware default');
  assert.equal(pos('position_broadcast_secs').format(900), '900 s');
  const owner = describeField('owner', fields('owner'));
  assert.equal(owner('long_name').format(''), 'Empty');
  assert.equal(owner('long_name').format(null), 'Not set');
});

test('bit flags list the labels of the set bits', () => {
  const pos = describeField('config.position', fields('config.position'));
  const flags = catalogEntry('config.position', 'position_flags')!.flags!;
  assert.equal(pos('position_flags').format(0), 'None');
  assert.equal(pos('position_flags').format(flags[0].bit | flags[1].bit), `${flags[0].label}, ${flags[1].label}`);
});
