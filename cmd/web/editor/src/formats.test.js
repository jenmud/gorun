import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseAs, errorText, errorPlace, placeIn, plainSpaces } from './formats.js';

function failure(text, format) {
  try { parseAs(text, format); } catch (e) { return { place: errorPlace(e), text: errorText(e, text) }; }
  throw new Error('it parsed');
}

test('an error says its line in every format', () => {
  assert.equal(failure('a = 1\nb\n', 'toml').place.line, 2);
  assert.equal(failure('a: 1\nb: [\n', 'yaml').place.line >= 2, true);
  assert.equal(failure('{\n  "a": x\n}', 'json').place.line, 2);
});

test('a line number in the server\'s words is found', () => {
  assert.deepEqual(placeIn('unknown keys: tasks.a.cmdd on line 3 (did you mean "cmd"?)'), { line: 3, col: 1 });
  assert.equal(placeIn('task a needs a command'), null);
});

test('an invisible space is named, and pasted as an ordinary one', () => {
  const text = 'a = 1\n\u00a0\n[b]\n';
  const f = failure(text, 'toml');
  assert.equal(f.place.line, 2);
  assert.match(f.text, /invisible character/);
  assert.equal(parseAs(plainSpaces(text), 'toml').a, 1);
  assert.equal(plainSpaces('a\u200b\ufeffb'), 'ab');
});
