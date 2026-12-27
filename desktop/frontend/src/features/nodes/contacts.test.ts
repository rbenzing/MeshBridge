import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cardRoute, contactName, hopCount, roleName } from './contacts.ts';

test('contacts have a name, a type in words and the hops of their last advert', () => {
  assert.equal(contactName({ name: '' }), 'Unnamed');
  assert.deepEqual([1, 2, 3, 4, 9].map(roleName), ['Person', 'Repeater', 'Room server', 'Sensor', 'Role 9']);
  // internal/protocol/meshcore/local_admin.go pathBytes: 0x42 is two hops with 2-byte IDs, not 66 hops.
  assert.deepEqual([0, 3, 0x42].map(hopCount), [0, 3, 2]);
  assert.equal(cardRoute('aa'), 'meshcore/contact/export?identity=aa&key=');
});
