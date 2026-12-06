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

// names are the tasks and bundles a reply can refer to: the parsed document's, and the page's.
function names(doc, extra) {
  const tasks = new Set(Object.keys((doc && doc.tasks) || {}));
  const bundles = new Set(Object.keys((doc && doc.bundles) || {}));
  for (const n of extra || []) {
    if (n.startsWith('@')) {
      bundles.add(n.slice(1));
    } else if (n) {
      tasks.add(n);
    }
  }
  return { tasks: [...tasks].sort(), bundles: [...bundles].sort() };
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

// keyComplete is what to offer at offset in text, a Gorunfile or one item of it: options and
// how many characters back they replace, or null. doc is the parsed text, for the names of its
// tasks and bundles; extra is the page's list of them (bundles with an @).
export function keyComplete(text, offset, schema, doc, extra) {
  const lineStart = text.lastIndexOf('\n', offset - 1) + 1;
  const line = text.slice(lineStart, offset);
  const at = headerAt(text, offset);
  const found = tableFor(schema, at ? at.path : []);
  const here = found ? found.names : null;

  // a header: [ or [[ at the start of the line
  const h = /^\s*\[(\[?)([^\]]*)$/.exec(line);
  if (h) {
    const typed = h[2];
    return { back: typed.length, options: headers(here, h[1] === '[').map((o) => ({ ...o, type: 'type' })) };
  }
  if (!found || !found.table) {
    return null;
  }
  const table = found.table;

  // a key: a bare word at the start of the line
  const k = /^\s*([A-Za-z0-9_-]*)$/.exec(line);
  if (k) {
    const set = keysSet(text, at ? at.line : -1);
    const options = table.keys
      .filter((key) => !set.has(key.name) && key.type !== 'table')
      .map((key) => ({ label: key.name, type: 'property', detail: key.type, info: key.help, key }));
    return { back: k[1].length, options };
  }

  // a value: after key =
  const v = /^\s*([A-Za-z0-9_-]+)\s*=\s*(.*)$/.exec(line);
  if (!v) {
    return null;
  }
  const key = table.keys.find((x) => x.name === v[1]);
  if (!key) {
    return null;
  }
  const value = v[2];
  const token = /"?[\w@.:-]*$/.exec(value)[0];
  if (key.type === 'bool') {
    return { back: token.length, options: ['true', 'false'].map((b) => ({ label: b, type: 'constant' })) };
  }
  if (key.values) {
    return { back: token.length, options: key.values.map((x) => ({ label: JSON.stringify(x), type: 'enum' })) };
  }
  if (key.type === 'tasks') {
    const { tasks, bundles } = names(doc, extra);
    const mine = here && here.task;
    const list = [
      ...tasks.filter((t) => t !== mine).map((t) => ({ label: JSON.stringify(t), type: 'variable', detail: 'task' })),
      ...(key.name === 'depends_on' ? [] : bundles.map((b) => ({ label: JSON.stringify('@' + b), type: 'variable', detail: 'bundle' }))),
    ];
    // a list's items: after [ or a comma; target is one string
    if (key.name !== 'target' && !/\[[^\]]*$/.test(value)) {
      return { back: 0, options: [{ label: '[]', type: 'text', info: 'a list of tasks and @bundles' }] };
    }
    return { back: token.length, options: list };
  }
  return null;
}
