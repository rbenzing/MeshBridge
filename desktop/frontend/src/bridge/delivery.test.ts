// Characterisation of deliveryClass with the backend labels (internal/session/meshtastic_delivery.go,
// internal/protocol/meshcore/acks.go and client.go, internal/chat/store.go).
import test from 'node:test';
import assert from 'node:assert/strict';
import { deliveryClass, deliveryText, needsRecipientKey } from './delivery.ts';

test('confirmed deliveries', () => {
  for (const s of ['acknowledged by destination', 'mesh acknowledged', 'mesh acknowledged after ACK timeout'])
    assert.equal(deliveryClass(s), 'status-delivered', s);
});

test('unconfirmed outcomes never look delivered', () => {
  for (const s of [
    'relayed (implicit acknowledgment; delivery unconfirmed)',
    'radio accepted; awaiting ACK',
    'ACK timeout; delivery unconfirmed',
    'radio accepted; ACK not tracked',
    'radio accepted; delivery unconfirmed',
    'submitted; delivery unconfirmed',
  ])
    assert.equal(deliveryClass(s), 'status-unconfirmed', s);
});

test('failures look like errors', () => {
  for (const s of [
    'routing failed: MAX_RETRANSMIT',
    'routing failed: NO_ROUTE',
    'failed',
    'send failed: link closed',
    'rejected',
  ])
    assert.equal(deliveryClass(s), 'status-failed', s);
});

test('other labels are neutral', () => {
  for (const s of ['submitted to transport', 'queued', 'received', 'dispatching', ''])
    assert.equal(deliveryClass(s), 'status-neutral', s);
});

test('only a confirmed delivery reads as delivered', () => {
  const delivered = ['acknowledged by destination', 'mesh acknowledged', 'mesh acknowledged after ACK timeout'];
  for (const s of delivered) assert.match(deliveryText(s), /^Delivered/, s);
  for (const s of [
    'relayed (implicit acknowledgment; delivery unconfirmed)',
    'radio accepted; awaiting ACK',
    'ACK timeout; delivery unconfirmed',
    'ACK received; ambiguous message match',
    'radio accepted; ACK not tracked',
    'radio accepted; delivery unconfirmed',
    'submitted; delivery unconfirmed',
    'submitted to transport',
    'send outcome uncertain',
    'send outcome uncertain after restart',
    'send failed or uncertain',
    'send failed or uncertain; review before resending',
    'radio rejected',
    'routing failed: MAX_RETRANSMIT',
  ]) {
    assert.doesNotMatch(deliveryText(s), /^Delivered/, s);
    assert.notEqual(deliveryText(s), s, `${s} has no words`);
  }
});

test('only a missing key of the recipient can be asked for', () => {
  assert.ok(needsRecipientKey('routing failed: PKI_SEND_FAIL_PUBLIC_KEY'));
  for (const s of ['routing failed: PKI_UNKNOWN_PUBKEY', 'routing failed: PKI_FAILED', 'acknowledged by destination'])
    assert.ok(!needsRecipientKey(s), s);
});

test('a routing failure says why; an unknown code or state is kept', () => {
  assert.equal(deliveryText('routing failed: NO_CHANNEL'), 'Not delivered: the recipient does not have this channel');
  assert.equal(deliveryText('routing failed: unknown error code 77'), 'Not delivered: unknown error code 77');
  assert.equal(deliveryText('something new'), 'something new');
  assert.equal(deliveryText('received'), '');
});
