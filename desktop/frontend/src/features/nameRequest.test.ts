import assert from 'node:assert/strict';
import { test } from 'node:test';
import { nameAnswerText } from './nameRequest.ts';

test('the answer to a name request never promises more than was received', () => {
  const text = (answered: boolean, hasKey: boolean) => nameAnswerText('Ann', { answered, hasKey, durationMs: 2000 });
  assert.match(text(true, true), /^Ann sent its name and key\. You can write/);
  assert.match(text(true, false), /without a key/);
  assert.match(text(false, false), /did not send its own.*12 hours/);
  for (const t of [text(true, false), text(false, false)]) assert.doesNotMatch(t, /You can write/);
});
