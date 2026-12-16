import test from 'node:test';
import assert from 'node:assert/strict';
import { nodeID, parseNode, sameTarget, targetText } from './identity.ts';
import type { Target } from './types.ts';

test('nodeID formats Meshtastic node numbers as !xxxxxxxx', () => {
  assert.equal(nodeID(0x12345678), '!12345678');
  assert.equal(nodeID(0xffffffff), '!ffffffff');
  assert.equal(nodeID(1), '!00000001');
});

test('parseNode accepts !, 0x and bare hex and refuses anything else', () => {
  assert.equal(parseNode('!87654321'), 0x87654321);
  assert.equal(parseNode(' 0x0d15ea5e '), 0x0d15ea5e);
  assert.equal(parseNode('FFFFFFFF'), 0xffffffff);
  for (const bad of ['', '!', '123456789', 'xyz', '!-1'])
    assert.throws(() => parseNode(bad), /Invalid hexadecimal node ID/, bad);
});

const base: Target = {
  protocol: 'meshtastic',
  identity: '!12345678',
  kind: 'simulator',
  address: 'demo',
  network: 'abc',
};
test('sameTarget requires identity, network and the same endpoint', () => {
  assert.equal(sameTarget(base, { ...base }), true);
  assert.equal(sameTarget(base, { ...base, address: 'other' }), false);
  assert.equal(sameTarget(base, { ...base, network: 'def' }), false);
  assert.equal(sameTarget({ ...base, network: '' }, { ...base, network: '' }), false);
  assert.equal(sameTarget({ ...base, identity: '' }, { ...base, identity: '' }), false);
});

test('targetText describes the recorded identity', () => {
  assert.equal(targetText(base), 'meshtastic · !12345678 · simulator / demo · network fingerprint recorded');
  assert.equal(
    targetText({ ...base, address: '', network: '' }),
    'meshtastic · !12345678 · simulator · network unverified',
  );
  assert.equal(targetText(undefined), 'No verified identity');
  assert.equal(targetText({}), 'No verified identity');
});
