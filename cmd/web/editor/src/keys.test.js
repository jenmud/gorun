import { test } from 'node:test';
import assert from 'node:assert/strict';
import { headerAt, splitPath, tableFor, keyComplete } from './keys.js';

const schema = [
  { path: '', keys: [{ name: 'title', type: 'string', help: '' }, { name: 'log_level', type: 'string', values: ['debug', 'info'], help: '' }] },
  { path: 'tasks.*', keys: [{ name: 'cmd', type: 'template', help: '' }, { name: 'sudo', type: 'bool', help: '' }, { name: 'depends_on', type: 'tasks', help: '' }, { name: 'copy', type: 'table', help: '' }] },
  { path: 'tasks.*.debian', keys: [{ name: 'cmd', type: 'template', help: '' }] },
  { path: 'tasks.*.copy', keys: [{ name: 'src', type: 'string', help: '' }, { name: 'dst', type: 'template', help: '' }] },
  { path: 'bundles.*', keys: [{ name: 'tasks', type: 'tasks', help: '' }] },
  { path: 'schedule', keys: [{ name: 'target', type: 'tasks', help: '' }] },
];
const labels = (r) => r.options.map((o) => o.label);
const at = (text) => [text, text.length];

test('headers and paths', () => {
  assert.deepEqual(splitPath('tasks."my task".debian'), ['tasks', 'my task', 'debian']);
  const h = headerAt('title = "x"\n[tasks.web]\ncmd = "a"\n', 27);
  assert.deepEqual(h.path, ['tasks', 'web']);
  assert.equal(headerAt('title = "x"\n', 5), null);
  assert.equal(tableFor(schema, ['tasks', 'web', 'vars']), null);
  assert.equal(tableFor(schema, ['tasks', 'web', 'arch']).table.path, 'tasks.*.debian');
  assert.equal(tableFor(schema, ['tasks', 'web', 'copy']).table.path, 'tasks.*.copy');
});

test('a key offers the table\'s keys not set yet', () => {
  const r = keyComplete(...at('[tasks.web]\ncmd = "x"\ns'), schema, {});
  assert.equal(r.back, 1);
  assert.deepEqual(labels(r), ['sudo', 'depends_on']);
  assert.deepEqual(labels(keyComplete(...at('ti'), schema, {})), ['title', 'log_level']);
  assert.deepEqual(labels(keyComplete(...at('[[tasks.web.copy]]\n'), schema, {})), ['src', 'dst']);
  assert.equal(keyComplete(...at('[tasks.web.vars]\n'), schema, {}), null);
});

test('a value offers what the key takes', () => {
  assert.deepEqual(labels(keyComplete(...at('[tasks.web]\nsudo = '), schema, {})), ['true', 'false']);
  assert.deepEqual(labels(keyComplete(...at('log_level = "d'), schema, {})), ['"debug"', '"info"']);
  const doc = { tasks: { web: {}, db: {} }, bundles: { base: {} } };
  const dep = keyComplete(...at('[tasks.web]\ndepends_on = ["'), schema, doc);
  assert.deepEqual(labels(dep), ['"db"']);
  assert.deepEqual(labels(keyComplete(...at('[bundles.b]\ntasks = ['), schema, doc)), ['"db"', '"web"', '"@base"']);
  assert.deepEqual(labels(keyComplete(...at('[[schedule]]\ntarget = '), schema, doc, ['nightly'])), ['"db"', '"nightly"', '"web"', '"@base"']);
});

test('[ offers headers, with the task\'s own parts', () => {
  const r = keyComplete(...at('[tasks.web]\ncmd = "x"\n[tasks.web.d'), schema, {});
  assert.ok(labels(r).includes('tasks.web.debian'));
  assert.ok(labels(r).includes('bundles.'));
  assert.ok(labels(keyComplete(...at('[['), schema, {})).includes('schedule'));
});
