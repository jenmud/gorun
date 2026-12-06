import { test } from 'node:test';
import assert from 'node:assert/strict';
import { complete, needsEnd, rootData, scopes, highlights, varsAt } from './template.js';

const vars = { port: 8080, db: { host: 'db1', user: 'app' }, backends: [{ host: 'a', port: 1 }, { host: 'b', weight: 2 }] };
const root = rootData(vars);
const labels = (r) => r.options.map((o) => o.label);

test('{{ offers the actions, functions and fields', () => {
  const r = complete('echo {{', root);
  assert.equal(r.back, 0);
  for (const want of ['if', 'range', 'with', 'end', 'index', 'printf', '.vars', '.Hostname', '$']) {
    assert.ok(labels(r).includes(want), want);
  }
  assert.equal(complete('echo {{ .vars.port }} ', root), null);
});

test('a path offers the keys under it', () => {
  assert.deepEqual(labels(complete('{{ .vars.', root)).sort(), ['backends', 'db', 'port']);
  const r = complete('{{ .vars.db.ho', root);
  assert.equal(r.back, 2);
  assert.deepEqual(labels(r), ['host', 'user']);
  assert.ok(labels(complete('{{ .SSH.', root)).includes('User'));
});

test('range sets . and its variables to the item', () => {
  const r = complete('{{ range .vars.backends }}{{ .', root);
  assert.deepEqual(labels(r).sort(), ['host', 'port', 'weight']);
  const v = complete('{{ range $i, $b := .vars.backends }}{{ $b.', root);
  assert.deepEqual(labels(v).sort(), ['host', 'port', 'weight']);
  assert.ok(labels(complete('{{ range $i, $b := .vars.backends }}{{ $', root)).includes('$b'));
  // after end, the loop's variables are gone and . is the root again
  const after = complete('{{ range $b := .vars.backends }}{{ end }}{{ $', root);
  assert.ok(!labels(after).includes('$b'));
  assert.ok(labels(complete('{{ range .vars.backends }}{{ end }}{{ .', root)).includes('vars'));
});

test('with and $x := follow the value', () => {
  assert.deepEqual(labels(complete('{{ with .vars.db }}{{ .', root)).sort(), ['host', 'user']);
  assert.deepEqual(labels(complete('{{ $d := .vars.db }}{{ $d.', root)).sort(), ['host', 'user']);
  assert.deepEqual(labels(complete('{{ with $d := .vars.db }}{{ $d.', root)).sort(), ['host', 'user']);
  assert.deepEqual(labels(complete('{{ $first := index .vars.backends 0 }}{{ $first.', root)).sort(), ['host', 'port', 'weight']);
  // else of a with runs with the outer dot
  assert.ok(labels(complete('{{ with .vars.db }}{{ else }}{{ .', root)).includes('vars'));
  // $ is always the root
  assert.ok(labels(complete('{{ range .vars.backends }}{{ $.vars.', root)).includes('db'));
});

test('parentheses and .OS', () => {
  assert.deepEqual(labels(complete('{{ (index .vars.backends 0).', root)).sort(), ['host', 'port', 'weight']);
  assert.equal(complete('{{ (index .vars.backends 0).ho', root).back, 2);
  assert.ok(labels(complete('{{ .OS.', root)).includes('Family'));
  assert.ok(labels(complete('{{ .Server.OS.', root)).includes('ID'));
});

test('scopes nest', () => {
  const s = scopes('{{ range .vars.backends }}{{ if .host }}', root);
  assert.deepEqual(s.map((x) => x.kind), ['root', 'range', 'if']);
});

test('}} on a block adds {{ end }} only when nothing ends it', () => {
  assert.equal(needsEnd('{{ range .vars.backends }', ''), true);
  assert.equal(needsEnd('{{- if .vars.port }', ''), true);
  assert.equal(needsEnd('{{ .vars.port }', ''), false);
  assert.equal(needsEnd('{{ end }', ''), false);
  assert.equal(needsEnd('{{ if .x }', 'a{{ end }}'), false);
  assert.equal(needsEnd('{{ range .a }}{{ if .x }', '{{ end }}'), true);
  assert.equal(needsEnd('x }', ''), false);
});

test('highlights mark the parts of an action', () => {
  const text = 'echo {{ range $i, $b := .vars.backends }}{{ printf "%s" $b.host }}{{ end }}';
  const classes = highlights(text).map(([f, t, c]) => c + ':' + text.slice(f, t));
  for (const want of ['tmpl-kw:range', 'tmpl-var:$i', 'tmpl-field:.vars.backends', 'tmpl-fn:printf', 'tmpl-str:"%s"', 'tmpl-kw:end', 'tmpl-delim:{{', 'tmpl-delim:}}']) {
    assert.ok(classes.includes(want), want + ' in ' + classes.join(' '));
  }
});

test('varsAt finds the task the cursor is in', () => {
  const text = '[tasks.web]\ncmd = "echo {{ .vars.port }}"\n[tasks.web.vars]\nport = 1\n[tasks.db]\ncmd = "x"\n';
  const parsed = { tasks: { web: { vars: { port: 1 } }, db: {} } };
  assert.deepEqual(varsAt(text, text.indexOf('{{'), parsed), { port: 1 });
  assert.deepEqual(varsAt(text, text.length, parsed), {});
});

test('formats convert both ways, and keep long commands on one line', async () => {
  const { convert, parseAs: parse } = await import('./formats.js');
  const parseAs = (t, f) => JSON.parse(JSON.stringify(parse(t, f)));
  const toml = 'cmd = "' + 'echo {{ .vars.port }} '.repeat(6) + '"\n[db]\nhost = "db1"\n';
  const yaml = convert(toml, 'toml', 'yaml');
  assert.equal(yaml.split('\n').filter(Boolean).length, 3, yaml);
  assert.deepEqual(parseAs(convert(yaml, 'yaml', 'json'), 'json'), parseAs(toml, 'toml'));
  assert.deepEqual(parseAs(convert(convert(toml, 'toml', 'json'), 'json', 'toml'), 'toml'), parseAs(toml, 'toml'));
  assert.throws(() => parse('[1, 2]', 'json'));
  assert.deepEqual(parseAs('', 'yaml'), {});
});
