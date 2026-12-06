// Go text/template support for the editor: what a template can read, what is in scope at the
// cursor, what to offer there, and which blocks still need an {{ end }}. Pure functions, so
// node --test can check them.

// keywords are the template actions, with what each does.
export const keywords = [
  { label: 'if', info: 'Runs the block when the value is set and not empty: {{ if .vars.debug }} … {{ end }}', block: true },
  { label: 'else', info: 'The other branch of an if, with or range' },
  { label: 'else if', info: 'Another condition, inside an if' },
  { label: 'end', info: 'Closes an if, range, with, define or block' },
  { label: 'range', info: 'Repeats the block for each item of a list or table; . is the item: {{ range $i, $b := .vars.backends }} … {{ end }}', block: true },
  { label: 'with', info: 'Runs the block with . set to the value, when it is set: {{ with .vars.db }}{{ .host }}{{ end }}', block: true },
  { label: 'define', info: 'Names a template to use with {{ template "name" . }}', block: true },
  { label: 'block', info: 'Defines a named template and runs it in place', block: true },
  { label: 'template', info: 'Runs a defined template: {{ template "name" . }}' },
  { label: 'break', info: 'Stops a range loop' },
  { label: 'continue', info: 'Goes on to the next item of a range loop' },
]

// functions are text/template's builtin functions; gorun adds none.
export const functions = [
  ['and', 'and x y: the first empty argument, or the last'],
  ['or', 'or x y: the first non-empty argument, or the last'],
  ['not', 'not x: true when x is empty'],
  ['len', 'len x: the length of a list, table or string'],
  ['index', 'index x 1 2: x[1][2], an item of a list or a key of a table'],
  ['slice', 'slice x 1 2: x[1:2]'],
  ['print', 'print x y: like fmt.Sprint'],
  ['printf', 'printf "%s:%d" .host .port: like fmt.Sprintf'],
  ['println', 'println x: like fmt.Sprintln'],
  ['eq', 'eq x y: x == y (eq x y z: x equals y or z)'],
  ['ne', 'ne x y: x != y'],
  ['lt', 'lt x y: x < y'],
  ['le', 'le x y: x <= y'],
  ['gt', 'gt x y: x > y'],
  ['ge', 'ge x y: x >= y'],
  ['html', 'html x: x escaped for HTML'],
  ['js', 'js x: x escaped for JavaScript'],
  ['urlquery', 'urlquery x: x escaped for a URL query'],
  ['call', 'call f x: calls the function f'],
].map(([label, info]) => ({ label, info }))

const openers = /^(if|range|with|define|block)\b/;

// serverData is what every template sees of the server it runs on.
function serverData() {
  return {
    Name: '', Hostname: '', Address: '', IsLocal: false, LogLevel: '', MaxTaskParallel: 0, Source: '',
    SSH: { User: '', Port: 22, Identityfile: '', ConfigFile: '', Config: '' },
    TaskNames: [''], Groups: [''], Tags: [''], EnvVars: {}, Raw: false, AddTasks: [''], SkipTasks: [''],
    Distro: '', OS: { ID: '', Version: '', Like: [''], Name: '', Family: '' },
  };
}

// rootData is what a task's templates read: the server's fields, the server as .Server, and the
// task's vars as .vars and .Vars.
export function rootData(vars) {
  const v = isTable(vars) ? vars : {};
  return { ...serverData(), Server: serverData(), vars: v, Vars: v };
}

function isTable(v) {
  return v !== null && typeof v === 'object' && !Array.isArray(v) && !(v instanceof Date);
}

// actions lists the {{ }} actions in text: where each starts and ends and its body.
export function actions(text) {
  const out = [];
  const re = /\{\{(-?)([\s\S]*?)(-?)\}\}/g;
  let m;
  while ((m = re.exec(text)) !== null) {
    out.push({ from: m.index, to: m.index + m[0].length, body: m[2].trim(), bodyFrom: m.index + 2 + m[1].length });
  }
  return out;
}

// openAction returns where the action the end of text is in starts, or -1 outside one.
export function openAction(text) {
  const open = text.lastIndexOf('{{');
  if (open < 0 || text.indexOf('}}', open) >= 0) {
    return -1;
  }
  return open;
}

// elemOf is what ranging over v gives: a list's items or a table's values, with the keys of
// every item merged, so completion offers all of them.
export function elemOf(v) {
  const items = Array.isArray(v) ? v : isTable(v) ? Object.values(v) : [];
  if (items.length === 0) {
    return undefined;
  }
  if (items.every(isTable)) {
    return Object.assign({}, ...items);
  }
  return items[0];
}

// lookup finds a variable in the scope stack, innermost first.
function lookup(stack, name) {
  for (let i = stack.length - 1; i >= 0; i--) {
    if (name in stack[i].vars) {
      return stack[i].vars[name];
    }
  }
  return undefined;
}

// walk follows keys from v, or gives undefined when one isn't there.
function walk(v, keys) {
  for (const k of keys) {
    if (k === '') {
      continue;
    }
    if (!isTable(v) || !(k in v)) {
      return undefined;
    }
    v = v[k];
  }
  return v;
}

// resolve is the value a path names: ., .a.b, $, $x.a or $x.
export function resolve(path, stack) {
  const top = stack[stack.length - 1];
  if (path === '.') {
    return top.dot;
  }
  if (path.startsWith('.')) {
    return walk(top.dot, path.slice(1).split('.'));
  }
  const m = /^\$\w*/.exec(path);
  if (!m) {
    return undefined;
  }
  const rest = path.slice(m[0].length);
  return walk(lookup(stack, m[0]), rest.replace(/^\./, '').split('.'));
}

// evalExpr is the value of a pipeline, as far as can be told without running it: a path, or
// index into one, or slice of one. Anything else is undefined.
export function evalExpr(expr, stack) {
  let e = expr.trim();
  while (e.startsWith('(') && e.endsWith(')')) {
    e = e.slice(1, -1).trim();
  }
  if (e.includes('|')) {
    return undefined;
  }
  const words = e.match(/"(?:[^"\\]|\\.)*"|`[^`]*`|\([^)]*\)|\S+/g) || [];
  if (words[0] === 'index' && words.length >= 2) {
    let v = evalExpr(words[1], stack);
    for (const k of words.slice(2)) {
      v = /^["`]/.test(k) ? walk(v, [k.slice(1, -1)]) : elemOf(v);
    }
    return v;
  }
  if (words[0] === 'slice' && words.length >= 2) {
    return evalExpr(words[1], stack);
  }
  if (words.length === 1 && /^[.$]/.test(words[0])) {
    return resolve(words[0], stack);
  }
  return undefined;
}

// declaration splits "$i, $v := x" into its variables and expression.
function declaration(rest) {
  const m = /^(\$\w+)\s*(?:,\s*(\$\w+))?\s*:?=\s*([\s\S]*)$/.exec(rest);
  if (!m) {
    return { names: [], expr: rest };
  }
  return { names: [m[1], m[2]].filter(Boolean), expr: m[3] };
}

// scopes runs through the actions in text and returns the scope stack at its end: each open
// block with what . is in it and the variables it declares. The bottom one is the template's
// root, where . and $ are root.
export function scopes(text, root) {
  const stack = [{ kind: 'root', dot: root, vars: { $: root } }];
  for (const a of actions(text)) {
    const body = a.body;
    if (body.startsWith('/*')) {
      continue;
    }
    const top = stack[stack.length - 1];
    const m = /^(if|with|range|define|block|else|end)\b\s*([\s\S]*)$/.exec(body);
    if (!m) {
      const d = declaration(body);
      if (d.names.length === 1) {
        top.vars[d.names[0]] = evalExpr(d.expr, stack);
      }
      continue;
    }
    const [, kw, rest] = m;
    if (kw === 'end') {
      if (stack.length > 1) {
        stack.pop();
      }
    } else if (kw === 'if') {
      stack.push({ kind: 'if', dot: top.dot, outer: top.dot, vars: {} });
    } else if (kw === 'with') {
      const d = declaration(rest);
      const v = evalExpr(d.expr, stack);
      stack.push({ kind: 'with', dot: v, outer: top.dot, vars: d.names.length ? { [d.names[0]]: v } : {} });
    } else if (kw === 'range') {
      const d = declaration(rest);
      const coll = evalExpr(d.expr, stack);
      const el = elemOf(coll);
      const vars = {};
      if (d.names.length === 2) {
        vars[d.names[0]] = Array.isArray(coll) ? 0 : '';
        vars[d.names[1]] = el;
      } else if (d.names.length === 1) {
        vars[d.names[0]] = el;
      }
      stack.push({ kind: 'range', dot: el, outer: top.dot, vars });
    } else if (kw === 'define' || kw === 'block') {
      // a defined template gets whatever it is called with
      const arg = kw === 'block' ? evalExpr(rest.replace(/^"[^"]*"\s*/, ''), stack) : undefined;
      stack.push({ kind: kw, dot: arg, outer: top.dot, vars: { $: arg } });
    } else if (kw === 'else' && stack.length > 1) {
      // else runs with the dot outside the block, or a new one for "else with"
      const w = /^with\s+([\s\S]*)$/.exec(rest);
      top.dot = top.outer;
      if (w) {
        top.dot = evalExpr(declaration(w[1]).expr, stack);
      }
    }
  }
  return stack;
}

// typeName is how completion describes a value.
export function typeName(v) {
  if (Array.isArray(v)) {
    return 'list';
  }
  if (isTable(v)) {
    return 'table';
  }
  if (v === undefined || v === null) {
    return '';
  }
  return typeof v === 'number' ? 'number' : typeof v === 'boolean' ? 'bool' : 'string';
}

function fields(v, prefix) {
  if (!isTable(v)) {
    return [];
  }
  return Object.keys(v).map((k) => ({ label: prefix + k, type: 'property', detail: typeName(v[k]) }));
}

function variables(stack) {
  const seen = new Map();
  for (const s of stack) {
    for (const [k, v] of Object.entries(s.vars)) {
      seen.set(k, v);
    }
  }
  return [...seen].map(([k, v]) => ({ label: k, type: 'variable', detail: typeName(v) || (k === '$' ? 'the data' : '') }));
}

// complete is what to offer at the end of before, the text up to the cursor: the options and
// how many characters back they replace, or null outside an action. root is what the template
// reads at its top.
export function complete(before, root) {
  const open = openAction(before);
  if (open < 0) {
    return null;
  }
  const stack = scopes(before.slice(0, open), root);
  const inner = before.slice(open + 2).replace(/^-/, '');
  // (index .vars.list 0).field: the keys of what the parentheses give
  const paren = /\(([^()]*)\)((?:\.\w+)*)\.(\w*)$/.exec(inner);
  if (paren) {
    const base = evalExpr(paren[1], stack);
    return { back: paren[3].length, options: fields(walk(base, paren[2].slice(1).split('.')), '') };
  }
  const token = /[$\w.]*$/.exec(inner)[0];
  if (token.includes('.')) {
    const cut = token.lastIndexOf('.');
    const base = token.slice(0, cut);
    const partial = token.slice(cut + 1);
    const v = base === '' ? stack[stack.length - 1].dot : resolve(base, stack);
    return { back: partial.length, options: fields(v, '') };
  }
  if (token.startsWith('$')) {
    return { back: token.length, options: variables(stack) };
  }
  const first = inner.slice(0, inner.length - token.length).trim() === '';
  const dot = stack[stack.length - 1].dot;
  const opts = [
    ...(first ? keywords.map((k) => ({ label: k.label, type: 'keyword', info: k.info })) : []),
    ...functions.map((f) => ({ label: f.label, type: 'function', info: f.info })),
    ...fields(dot, '.'),
    ...variables(stack),
  ];
  return { back: token.length, options: opts };
}

// needsEnd reports whether typing the second } of }} at the end of before closes an action
// that opens a block nothing ends yet, so {{ end }} should follow it. after is the rest of the
// text.
export function needsEnd(before, after) {
  if (!before.endsWith('}')) {
    return false;
  }
  const open = openAction(before.slice(0, -1));
  if (open < 0) {
    return false;
  }
  const body = before.slice(open + 2, -1).replace(/^-/, '').trim();
  if (!openers.test(body)) {
    return false;
  }
  let depth = 0;
  for (const a of actions(before + '}' + after)) {
    if (openers.test(a.body)) {
      depth++;
    } else if (/^end\b/.test(a.body)) {
      depth--;
    }
  }
  return depth > 0;
}

const tokenPattern = /("(?:[^"\\]|\\.)*"|`[^`]*`)|(\$\w*)|(\.[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)*|\.(?![\w]))|\b(if|else|end|range|with|define|block|template|break|continue|nil|true|false)\b|\b(and|or|not|len|index|slice|print|printf|println|html|js|urlquery|eq|ne|lt|le|gt|ge|call)\b|(\d+(?:\.\d+)?)|(\/\*[\s\S]*?\*\/)/g;
const tokenClasses = [null, 'str', 'var', 'field', 'kw', 'fn', 'num', 'comment'];

// highlights lists the parts of text's actions to colour: each action, its delimiters, and the
// keywords, functions, variables, fields, strings and numbers in it, as [from, to, class].
export function highlights(text) {
  const out = [];
  for (const a of actions(text)) {
    out.push([a.from, a.to, 'tmpl']);
    out.push([a.from, a.bodyFrom, 'tmpl-delim']);
    const raw = text.slice(a.bodyFrom, a.to - 2);
    let m;
    tokenPattern.lastIndex = 0;
    while ((m = tokenPattern.exec(raw)) !== null) {
      const g = m.findIndex((x, i) => i > 0 && x !== undefined);
      if (g > 0 && m[0].length > 0) {
        out.push([a.bodyFrom + m.index, a.bodyFrom + m.index + m[0].length, 'tmpl-' + tokenClasses[g]]);
      }
      if (m[0].length === 0) {
        tokenPattern.lastIndex++;
      }
    }
    out.push([a.to - 2 - (text[a.to - 3] === '-' ? 1 : 0), a.to, 'tmpl-delim']);
  }
  return out;
}

// varsAt is the vars of the task a Gorunfile's text sets at offset: the [tasks.<name>] (or a
// table under it) the offset is in, looked up in the parsed file.
export function varsAt(text, offset, parsed) {
  const lines = text.slice(0, offset).split('\n');
  for (let i = lines.length - 1; i >= 0; i--) {
    const m = /^\s*\[\[?\s*tasks\.("[^"]+"|[A-Za-z0-9_-]+)/.exec(lines[i]);
    if (m) {
      const name = m[1].replace(/^"|"$/g, '');
      return parsed && parsed.tasks && parsed.tasks[name] ? parsed.tasks[name].vars || {} : {};
    }
    if (/^\s*\[/.test(lines[i])) {
      return {};
    }
  }
  return {};
}
