import { afterEach, test } from 'node:test';
import assert from 'node:assert/strict';
import { ask, confirmationStore, withdraw, type Question } from './confirmation.ts';

const question = (title: string): Question => ({ title, text: 'It is gone afterwards.', confirm: 'Delete' });
const open = () => confirmationStore.get();
afterEach(() => open()?.answer(false));

test('a question stays open until it is answered, and the answer is passed on', async () => {
  for (const answer of [true, false]) {
    const asked = ask(question('Delete it?'));
    assert.equal(open()?.question.title, 'Delete it?');
    open()?.answer(answer);
    assert.equal(await asked, answer);
    assert.equal(open(), undefined);
  }
});

test('a newer question ends the older one with No and stays open', async () => {
  const first = ask(question('First?')),
    second = ask(question('Second?'));
  assert.equal(await first, false);
  assert.equal(open()?.question.title, 'Second?');
  open()?.answer(true);
  assert.equal(await second, true);
});

test('a second answer changes nothing, also when another question is open by then', async () => {
  const first = ask(question('First?')),
    answered = open();
  answered?.answer(false);
  const second = ask(question('Second?'));
  answered?.answer(true);
  assert.equal(await first, false);
  assert.equal(open()?.question.title, 'Second?');
  open()?.answer(true);
  assert.equal(await second, true);
});

test('only the question that is open can be withdrawn', async () => {
  const mine = question('Mine?'),
    asked = ask(mine);
  withdraw(question('Mine?'));
  assert.equal(open()?.question, mine);
  withdraw(mine);
  assert.equal(await asked, false);
  withdraw(mine);
  assert.equal(open(), undefined);
});
