// Files can contain two languages with different timestamps. Keep each offset
// with its own episode and track, including the zero-based track.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const timing = () => import('../src/lib/player/timing.ts');

test('a language switch, Off and a web download never inherit the file track delay', async () => {
  const { delayFor, changeDelay, parseDelays } = await timing();
  const saved = changeDelay(changeDelay({}, 0, 1.5), 4, -0.5);
  const reopened = parseDelays(JSON.stringify(saved));
  const online = [{ id: 8, delay_s: 2 }];
  assert.equal(delayFor(0, reopened, online), 1.5);
  assert.equal(delayFor(4, reopened, online), -0.5);
  assert.equal(delayFor(8, reopened, online), 0);
  assert.equal(delayFor('o8', reopened, online), 2);
  assert.equal(delayFor('o9', reopened, online), 0);
  assert.equal(delayFor(null, reopened, online), 0);
  assert.deepEqual(changeDelay(reopened, 4, 0), { 0: 1.5 });
  assert.equal(reopened[4], -0.5);
});

test('older timing can be carried to the active file track only', async () => {
  const { initialDelays, parseDelays } = await timing();
  assert.deepEqual(initialDelays(null, 1, 3), { 3: 1 });
  assert.deepEqual(initialDelays(null, 1, 'o3'), {});
  assert.deepEqual(initialDelays(null, 1, null), {});
  assert.deepEqual(initialDelays('{"4":1}', 2, 3), { 4: 1 });
  assert.deepEqual(initialDelays('{}', 2, 3), {});
  assert.deepEqual(parseDelays('{"0":"1","4":false,"5":2,"-1":4}'), { 5: 2 });
  for (const raw of [null, '{}', 'true', '9', '[1]', 'null', 'broken']) assert.deepEqual(parseDelays(raw), {});
});

test('same track index in a different episode has its own timing', async () => {
  const { timingKey } = await timing();
  const key = (s, e) => timingKey('tv', 603, s, e);
  assert.notEqual(key(1, 2), key(1, 3));
  assert.notEqual(key(1, 2), key(2, 2));
  assert.notEqual(key(0, 2), key(null, null));
  assert.notEqual(key(0, 2), timingKey('movie', 603, null, null));
  assert.notEqual(timingKey('movie', 603, null, null), timingKey('movie', 604, null, null));
});
