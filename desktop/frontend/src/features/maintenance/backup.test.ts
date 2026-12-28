import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { backupProblems, passphraseProblem, plainBackup } from './backup.ts';

test('a passphrase needs 16 to 1024 bytes', () => {
  assert.match(passphraseProblem('x'.repeat(15))!, /at least 16/);
  assert.equal(passphraseProblem('x'.repeat(16)), undefined);
  assert.equal(passphraseProblem('é'.repeat(8)), undefined, 'bytes are counted, as the server does');
  assert.match(passphraseProblem('x'.repeat(1025))!, /too long/);
});

test('every explained backup problem is a text the backend has', () => {
  const go = [
    'internal/vault/settings.go',
    'internal/radios/settings_backup.go',
    'internal/radios/meshtastic_backup.go',
    'desktop/native.go',
  ]
    .map((f) => readFileSync(new URL('../../../../../' + f, import.meta.url), 'utf8'))
    .join('\n');
  for (const [fragment] of backupProblems) assert.ok(go.includes(fragment), fragment);
});

test('backup problems read as sentences, and unknown texts are kept without the wrapper', () => {
  assert.match(plainBackup('settings backup authentication failed'), /passphrase is wrong/);
  assert.equal(
    plainBackup('restore not verified; read live settings before retrying: MeshCore client is busy'),
    'MeshCore client is busy',
  );
});
