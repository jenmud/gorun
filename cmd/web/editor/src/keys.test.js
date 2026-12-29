import { test } from 'node:test';
import assert from 'node:assert/strict';
import { headerAt, splitPath, tableFor, keyComplete, keyAt } from './keys.js';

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

const servers = [...schema,
  { path: 'servers.hosts.*', keys: [{ name: 'groups', type: 'list', help: '' }, { name: 'tags', type: 'list', help: '' }, { name: 'tasks', type: 'tasks', help: '' }, { name: 'ssh', type: 'table', help: '' }] },
  { path: 'servers.hosts.*.ssh', keys: [{ name: 'username', type: 'string', help: 'who' }, { name: 'port', type: 'int', help: '' }] },
];

test('names come from the text, even while it doesn\'t parse', () => {
  const file = '[tasks.a]\n[tasks.a.debian]\n[tasks."b c"]\n[bundles.all]\n[server_groups.web]\ntags = ["prod", "eu"]\n[servers.hosts.x]\n';
  assert.deepEqual(labels(keyComplete(...at(file + 'tasks = ["'), servers, null)), ['"a"', '"b c"', '"@all"']);
  assert.deepEqual(labels(keyComplete(...at(file + 'groups = ['), servers, null)), ['"web"']);
  assert.deepEqual(labels(keyComplete(...at(file + 'tags = ["prod", "'), servers, null)), ['"eu"']);
  assert.deepEqual(labels(keyComplete(...at(file + 'tasks = [\n  "a",\n  "'), servers, null)), ['"b c"', '"@all"']);
});

test('a login on one line', () => {
  assert.deepEqual(labels(keyComplete(...at('[servers.hosts.x]\nssh = { '), servers, null)), ['username', 'port']);
  assert.deepEqual(labels(keyComplete(...at('[servers.hosts.x]\nssh = { username = "u", p'), servers, null)), ['port']);
  assert.ok(labels(keyComplete(...at('[servers.hosts.x]\ns'), servers, null)).includes('ssh'));
});

test('nothing in a script', () => {
  assert.equal(keyComplete(...at('[tasks.web]\ncmd = """\nsu'), schema, null), null);
  assert.deepEqual(labels(keyComplete(...at('[tasks.web]\ncmd = """\nsu\n"""\nsu'), schema, null)), ['sudo', 'depends_on']);
});

test('the key under the pointer', () => {
  const text = '[servers.hosts.x]\nssh = { username = "u" }\n';
  assert.equal(keyAt(text, text.indexOf('ername'), servers).key.help, 'who');
  assert.equal(keyAt(text, text.indexOf('ssh ') + 1, servers).key.name, 'ssh');
  assert.equal(keyAt(text, text.indexOf('"u"') + 1, servers), null);
});
