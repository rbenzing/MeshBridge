// Characterisation of deliveryClass with the backend labels (internal/session/meshtastic_delivery.go,
// internal/protocol/meshcore/acks.go and client.go, internal/chat/store.go).
import test from 'node:test';
import assert from 'node:assert/strict';
import { deliveryClass } from './delivery.ts';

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
