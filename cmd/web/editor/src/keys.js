// Gorunfile key completion for the TOML editors: which table the cursor is in, the keys it
// takes, the values a key may have, and the table headers there are. Pure functions over the
// schema the page carries (GorunfileKeys in cmd/web/ui), so node --test can check them.

const families = ['debian', 'redhat', 'alpine', 'arch'];

// headerAt is the header of the table the cursor at offset is in, and the line it is on, or
// null at the top level. Inline comments and the [[ ]] of an array of tables are dropped.
export function headerAt(text, offset) {
  const lines = text.slice(0, offset).split('\n');
  lines.pop(); // the cursor's own line
  for (let i = lines.length - 1; i >= 0; i--) {
    const m = /^\s*\[(\[?)\s*([^\]#]*?)\s*\]\]?\s*(#.*)?$/.exec(lines[i]);
    if (m) {
      return { path: splitPath(m[2]), array: m[1] === '[', line: i };
    }
  }
  return null;
}

// splitPath splits a dotted TOML key into its parts, keeping quoted ones whole.
export function splitPath(s) {
  const parts = s.match(/"(?:[^"\\]|\\.)*"|'[^']*'|[^.\s]+/g) || [];
  return parts.map((p) => p.replace(/^["']|["']$/g, ''));
}

// tableFor is the schema table a header names, with the names it uses ({task, ...}), or null for
// a table of free keys, such as vars or envvars.
export function tableFor(schema, path) {
  const byPath = (p) => schema.find((t) => t.path === p) || null;
  if (!path || path.length === 0) {
    return { table: byPath(''), names: {} };
  }
  const [head, name, sub, sub2] = path;
  switch (head) {
    case 'ssh':
      return path.length === 1 ? { table: byPath('ssh'), names: {} } : null;
    case 'tasks':
      if (path.length === 2) {
        return { table: byPath('tasks.*'), names: { task: name } };
      }
      if (path.length === 3 && ['copy', 'copies', 'upload', 'files'].includes(sub)) {
        return { table: byPath('tasks.*.copy'), names: { task: name } };
      }
      if (path.length === 3 && families.includes(sub)) {
        return { table: byPath('tasks.*.debian'), names: { task: name, family: sub } };
      }
      if (path.length === 4 && families.includes(sub) && ['copy', 'copies', 'upload', 'files'].includes(sub2)) {
        return { table: byPath('tasks.*.copy'), names: { task: name } };
      }
      return null;
    case 'bundles':
      return path.length === 2 ? { table: byPath('bundles.*'), names: { bundle: name } } : null;
    case 'server_groups':
      if (path.length === 2) {
        return { table: byPath('server_groups.*'), names: { group: name } };
      }
      return path.length === 3 && sub === 'ssh' ? { table: byPath('servers.hosts.*.ssh'), names: {} } : null;
    case 'servers':
      if (path.length === 1) {
        return { table: byPath('servers'), names: {} };
      }
      if (name === 'hosts' && path.length === 3) {
        return { table: byPath('servers.hosts.*'), names: { server: sub } };
      }
      if (name === 'hosts' && path.length === 4 && sub2 === 'ssh') {
        return { table: byPath('servers.hosts.*.ssh'), names: {} };
      }
      return null;
    case 'schedule':
      return path.length === 1 ? { table: byPath('schedule'), names: {} } : null;
    default:
      return null;
  }
}

// keysSet are the keys already written in the table that starts after line `from` (or at the
// top of the file) and runs to the next header.
function keysSet(text, from) {
  const lines = text.split('\n');
  const set = new Set();
  for (let i = from + 1; i < lines.length; i++) {
    if (/^\s*\[/.test(lines[i])) {
      break;
    }
    const m = /^\s*([A-Za-z0-9_-]+)\s*=/.exec(lines[i]);
    if (m) {
      set.add(m[1]);
    }
  }
  return set;
}

// names are what a list can refer to: the tasks, bundles and server groups that have a table in
// text or in doc, the last text that parsed, the tags in use, and the page's own list (extra).
function names(text, doc, extra) {
  const found = { tasks: new Set(), bundles: new Set(), server_groups: new Set(), tags: new Set() };
  for (const kind of ['tasks', 'bundles', 'server_groups']) {
    Object.keys((doc && doc[kind]) || {}).forEach((n) => found[kind].add(n));
  }
  for (const m of text.matchAll(/^[ \t]*\[\[?[ \t]*(tasks|bundles|server_groups)[ \t]*\.[ \t]*("[^"\n]+"|'[^'\n]+'|[A-Za-z0-9_-]+)/gm)) {
    found[m[1]].add(splitPath(m[2])[0]);
  }
  for (const m of text.matchAll(/^[ \t]*tags[ \t]*=[ \t]*\[([^\]]*)\]/gm)) {
    for (const t of m[1].matchAll(/"([^"\n]+)"|'([^'\n]+)'/g)) {
      found.tags.add(t[1] || t[2]);
    }
  }
  for (const n of extra || []) {
    if (n.startsWith('@')) {
      found.bundles.add(n.slice(1));
    } else if (n) {
      found.tasks.add(n);
    }
  }
  return Object.fromEntries(Object.entries(found).map(([k, v]) => [k, [...v].sort()]));
}

// inString reports whether the end of text is inside a multi-line string, such as a script.
function inString(text) {
  let open = '';
  for (const [q] of text.matchAll(/"""|'''/g)) {
    if (!open) {
      open = q;
    } else if (open === q) {
      open = '';
    }
  }
  return open !== '';
}

// headers are the tables to offer after [ at the start of a line: the kinds, each table this
// document has already, and the cursor's task's own subtables.
function headers(here, array) {
  if (array) {
    const out = [{ label: 'schedule', info: 'A schedule: name, target, and cron or at' }];
    if (here && here.task) {
      out.push({ label: `tasks.${quote(here.task)}.copy`, info: 'A file copy for this task' });
    }
    return out;
  }
  const out = [
    { label: 'tasks.', info: 'A task: [tasks.<name>]' },
    { label: 'bundles.', info: 'A bundle: [bundles.<name>]' },
    { label: 'server_groups.', info: 'A server group: [server_groups.<name>]' },
    { label: 'servers', info: 'The servers, and the tasks every one runs' },
    { label: 'servers.hosts.', info: 'A server: [servers.hosts.<name>]' },
    { label: 'ssh', info: 'The global SSH config file' },
  ];
  if (here && here.task) {
    const t = quote(here.task);
    for (const f of families) {
      out.push({ label: `tasks.${t}.${f}`, info: `This task's part for ${f} servers` });
    }
    out.push({ label: `tasks.${t}.vars`, info: 'Template data for this task' }, { label: `tasks.${t}.envvars`, info: 'Env vars for this task' });
  }
  if (here && here.server) {
    out.push({ label: `servers.hosts.${quote(here.server)}.ssh`, info: "This server's login" });
  }
  if (here && here.group) {
    out.push({ label: `server_groups.${quote(here.group)}.ssh`, info: "This group's login" });
  }
  return out;
}

function quote(name) {
  return /^[A-Za-z0-9_-]+$/.test(name) ? name : JSON.stringify(name);
}

// inlineTables are the keys worth offering that hold a table, which can be written on one line.
const inlineTables = ['ssh', 'vars', 'envvars'];

// keyComplete is what to offer at offset in text, a Gorunfile or one item of it: options and
// how many characters back they replace, or null. doc is the parsed text, for the names of its
// tasks and bundles; extra is the page's list of them (bundles with an @).
export function keyComplete(text, offset, schema, doc, extra) {
  if (inString(text.slice(0, offset))) {
    return null;
  }
  const lineStart = text.lastIndexOf('\n', offset - 1) + 1;
  const line = text.slice(lineStart, offset);
  const at = headerAt(text, offset);
  const found = tableFor(schema, at ? at.path : []);
  const here = found ? found.names : null;

  // a list that began on this line or an earlier one; a header can't be inside it
  const body = text.slice(0, offset).split('\n').slice(at ? at.line + 1 : 0).join('\n');
  const list = /(?:^|\n)[ \t]*([A-Za-z0-9_-]+)[ \t]*=[ \t]*(\[[^\]]*)$/.exec(body);

  // a header: [ or [[ at the start of the line
  const h = /^\s*\[(\[?)([^\]]*)$/.exec(line);
  if (h && !list) {
    const typed = h[2];
    return { back: typed.length, options: headers(here, h[1] === '[').map((o) => ({ ...o, type: 'type' })) };
  }
  if (!found || !found.table) {
    return null;
  }
  const table = found.table;
  const offer = (keys, set, back) => ({
    back,
    options: keys
      .filter((key) => !set.has(key.name) && (key.type !== 'table' || inlineTables.includes(key.name)))
      .map((key) => ({ label: key.name, type: 'property', detail: key.type, info: key.help, key })),
  });
  const value = (keys, name, typed) => {
    const key = keys.find((x) => x.name === name);
    return key ? values(key, typed, { text, doc, extra, here }) : null;
  };
  if (list) {
    return value(table.keys, list[1], list[2]);
  }

  // a key: a bare word at the start of the line
  const k = /^\s*([A-Za-z0-9_-]*)$/.exec(line);
  if (k) {
    return offer(table.keys, keysSet(text, at ? at.line : -1), k[1].length);
  }

  // a login on one line: ssh = { username = "deploy" }
  const ssh = /^\s*ssh\s*=\s*\{([^}]*)$/.exec(line);
  if (ssh && table.keys.some((x) => x.name === 'ssh')) {
    const login = schema.find((t) => t.path === 'servers.hosts.*.ssh');
    const last = ssh[1].split(',').pop();
    const word = /^\s*([A-Za-z0-9_-]*)$/.exec(last);
    if (!login) {
      return null;
    }
    if (word) {
      return offer(login.keys, new Set([...ssh[1].matchAll(/([A-Za-z0-9_-]+)\s*=/g)].map((m) => m[1])), word[1].length);
    }
    const v = /^\s*([A-Za-z0-9_-]+)\s*=\s*(.*)$/.exec(last);
    return v ? value(login.keys, v[1], v[2]) : null;
  }

  // a value: after key =
  const v = /^\s*([A-Za-z0-9_-]+)\s*=\s*(.*)$/.exec(line);
  return v ? value(table.keys, v[1], v[2]) : null;
}

// values is what key may be, given what is typed after its =.
function values(key, typed, { text, doc, extra, here }) {
  const token = /"?[\w@.:-]*$/.exec(typed)[0];
  if (key.type === 'bool') {
    return { back: token.length, options: ['true', 'false'].map((b) => ({ label: b, type: 'constant' })) };
  }
  if (key.values) {
    return { back: token.length, options: key.values.map((x) => ({ label: JSON.stringify(x), type: 'enum' })) };
  }
  const { tasks, bundles, server_groups: groups, tags } = names(text, doc, extra);
  const option = (detail, prefix = '') => (n) => ({ label: JSON.stringify(prefix + n), type: 'variable', detail });
  let options;
  if (key.type === 'tasks') {
    options = [
      ...tasks.filter((t) => key.name !== 'depends_on' || t !== (here && here.task)).map(option('task')),
      ...(key.name === 'depends_on' ? [] : bundles.filter((b) => b !== (here && here.bundle)).map(option('bundle', '@'))),
    ];
  } else if (key.name === 'groups') {
    options = groups.map(option('server group'));
  } else if (key.name === 'tags') {
    options = tags.map(option('tag'));
  } else {
    return null;
  }
  // a list's items: after [ or a comma; target is one string
  if (key.name !== 'target') {
    if (!/\[[^\]]*$/.test(typed)) {
      return { back: 0, options: [{ label: '[]', type: 'text', info: key.type === 'tasks' ? 'a list of tasks and @bundles' : 'a list of names' }] };
    }
    const listed = new Set(typed.slice(0, typed.length - token.length).match(/"[^"\n]*"/g) || []);
    options = options.filter((o) => !listed.has(o.label));
  }
  return { back: token.length, options };
}

// keyAt is the key written at offset in text, as { from, to, key }, or null: what its help is about.
export function keyAt(text, offset, schema) {
  const lineStart = text.lastIndexOf('\n', offset - 1) + 1;
  const line = text.slice(lineStart).split('\n', 1)[0];
  if (inString(text.slice(0, lineStart))) {
    return null;
  }
  const at = headerAt(text, offset);
  const found = tableFor(schema, at ? at.path : []);
  if (!found || !found.table) {
    return null;
  }
  const first = /^(\s*)([A-Za-z0-9_-]+)\s*=/.exec(line);
  if (!first) {
    return null;
  }
  const spot = (from, name, keys) => {
    const key = keys.find((x) => x.name === name);
    return key && offset >= from && offset <= from + name.length ? { from, to: from + name.length, key } : null;
  };
  const own = spot(lineStart + first[1].length, first[2], found.table.keys);
  if (own || first[2] !== 'ssh') {
    return own;
  }
  const login = schema.find((t) => t.path === 'servers.hosts.*.ssh');
  for (const m of line.matchAll(/([{,]\s*)([A-Za-z0-9_-]+)\s*=/g)) {
    const inner = login && spot(lineStart + m.index + m[1].length, m[2], login.keys);
    if (inner) {
      return inner;
    }
  }
  return null;
}
