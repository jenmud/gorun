// What the editors suggest while a Gorunfile or a template is typed. The web UI's editor uses it,
// and so does the one in the website's playground, which bundles this file from the gorun module.
import { EditorView, ViewPlugin, Decoration, keymap, hoverTooltip } from '@codemirror/view';
import { EditorState } from '@codemirror/state';
import { autocompletion, acceptCompletion, startCompletion, snippet } from '@codemirror/autocomplete';
import { complete, needsEnd, highlights, openAction } from './template.js';
import { keyComplete, keyAt } from './keys.js';

// templates colours the {{ }} actions in the text.
const templates = ViewPlugin.fromClass(class {
  constructor(view) { this.decorations = this.build(view); }
  update(u) { if (u.docChanged) { this.decorations = this.build(u.view); } }
  build(view) {
    const marks = highlights(view.state.doc.toString())
      .filter(([from, to]) => from < to)
      .map(([from, to, cls]) => Decoration.mark({ class: 'cm-' + cls }).range(from, to));
    return Decoration.set(marks, true);
  }
}, { decorations: (v) => v.decorations });

// closeBlocks adds {{ end }} after the }} that closes an if, range, with, define or block that
// nothing ends yet, with the cursor left inside the block.
const closeBlocks = EditorView.inputHandler.of((view, from, to, text) => {
  if (!text.endsWith('}') || from !== to) {
    return false;
  }
  const doc = view.state.doc;
  if (!needsEnd(doc.sliceString(0, from) + text.slice(0, -1), doc.sliceString(from))) {
    return false;
  }
  view.dispatch({ changes: { from, insert: text + '{{ end }}' }, selection: { anchor: from + text.length }, userEvent: 'input.type', scrollIntoView: true });
  return true;
});

const closing = new Set(['end', 'else', 'break', 'continue']);

// blocks are the actions that open a block, written whole with their {{ end }}: the cursor goes
// where the value goes, then Tab moves into the block.
const blocks = {
  if: 'if ${} }}${}{{ end }}',
  range: 'range ${} }}${}{{ end }}',
  with: 'with ${} }}${}{{ end }}',
};
const extraBlocks = [
  { label: 'range $i, $v :=', type: 'keyword', info: 'Repeats the block for each item, with its index or key in $i and the item in $v', body: 'range $i, $v := ${} }}${}{{ end }}' },
  { label: 'if else', type: 'keyword', info: 'One block when the value is set, another when it is not', body: 'if ${} }}${}{{ else }}${}{{ end }}' },
];

// blockApply writes a block whole, unless the text after the cursor already closes the action.
function blockApply(pad, body, word) {
  return (view, completion, from, to) => {
    const after = view.state.doc.sliceString(to, to + 4);
    if (/^\s*-?\}\}/.test(after)) {
      view.dispatch({ changes: { from, to, insert: pad + word + ' ' }, selection: { anchor: from + pad.length + word.length + 1 } });
      return;
    }
    snippet(pad + body)(view, completion, from, to);
  };
}

// templateCompletion offers what a template can say at the cursor.
function templateCompletion(root) {
  return (ctx) => {
    const before = ctx.state.doc.sliceString(0, ctx.pos);
    const r = complete(before, root(ctx.pos));
    if (!r) {
      return null;
    }
    const start = before.slice(0, before.length - r.back);
    if (!ctx.explicit && r.back === 0 && !/(\{\{-?\s?|\.|\$)$/.test(start)) {
      return null;
    }
    const pad = /\{\{-?$/.test(start) ? ' ' : '';
    const first = r.options.some((o) => o.type === 'keyword');
    return {
      from: ctx.pos - r.back,
      validFor: /^[\w$]*$/,
      options: [...r.options, ...(first ? extraBlocks : [])].map((o) => {
        let apply = o.label;
        if (o.body) {
          apply = blockApply(pad, o.body, o.label.split(' ')[0]);
        } else if (o.type === 'keyword' && blocks[o.label]) {
          apply = blockApply(pad, blocks[o.label], o.label);
        } else if (o.type === 'keyword') {
          apply = pad + o.label + (closing.has(o.label) ? ' }}' : ' ');
        } else if (o.type === 'function') {
          apply = pad + o.label + ' ';
        } else if (pad) {
          apply = pad + o.label;
        }
        return { ...o, apply };
      }),
    };
  };
}

// kinds are the schema's kinds of value, in plain words.
const kinds = { string: 'text', template: 'text', bool: 'true or false', int: 'number', tasks: 'list' };

// keyApply writes a key with room for its value, the cursor in it, and offers the values it
// may take.
function keyApply(key) {
  const body = {
    string: '${} = "${}"', template: '${} = "${}"', duration: '${} = "${}"', list: '${} = [${}]', tasks: '${} = [${}]',
    table: key.name === 'ssh' ? '${} = { username = "${}" }' : '${} = { ${} }',
  }[key.type] || '${} = ${}';
  return (view, completion, from, to) => {
    snippet(body.replace('${}', key.name))(view, completion, from, to);
    if (key.type === 'bool' || key.values || key.type === 'tasks') {
      setTimeout(() => startCompletion(view), 0);
    }
  };
}

// starters are whole tables to fill in, offered where a line starts.
const starters = [
  ['task', 'A new task', '[tasks.${name}]\ndescription = "${what it does}"\ncmd = "${command}"\n'],
  ['server', 'A new server', '[servers.hosts.${name}]\nhostname = "${address}"\ntasks = [${}]\nssh = { username = "${user}" }\n'],
  ['bundle', 'A new bundle: tasks that go together', '[bundles.${name}]\ndescription = "${what it is for}"\ntasks = [${}]\n'],
  ['group', 'A new server group: settings its servers share', '[server_groups.${name}]\ntasks = [${}]\nssh = { username = "${user}" }\n'],
  ['schedule', 'A new schedule: runs a task or bundle by itself', '[[schedule]]\nname = "${name}"\ntarget = ${}\ncron = "${0 2 * * *}"\n'],
].map(([name, info, body]) => ({ label: 'new ' + name, type: 'class', info, boost: -50, apply: snippet(body) }));

// keyCompletion offers a Gorunfile's table headers, the keys of the table the cursor is in, and
// the values a key takes, outside templates.
function keyCompletion({ schema, on, parsed, extra, whole }) {
  return (ctx) => {
    if (on && !on()) {
      return null;
    }
    const text = ctx.state.doc.toString();
    const before = text.slice(0, ctx.pos);
    if (openAction(before) >= 0) {
      return null;
    }
    const line = before.slice(before.lastIndexOf('\n') + 1);
    const after = text.slice(ctx.pos).split('\n', 1)[0];
    const word = /^(\s*)([A-Za-z0-9_-]*)$/.exec(line);
    // the key is there already: only its name is being changed
    if (word && /^[A-Za-z0-9_-]*\s*=/.test(after)) {
      return null;
    }
    const r = keyComplete(text, ctx.pos, schema(), parsed(), extra);
    const starts = whole && r && word && word[1] === '' && !after.trim() && (ctx.explicit || word[2]) ? starters : [];
    if (!r || r.options.length + starts.length === 0) {
      return null;
    }
    const header = /^\s*\[/.test(line) && r.options.some((o) => o.type === 'type');
    if (!ctx.explicit && r.back === 0 && !header && !/=\s*\[?$|[,{]\s*$/.test(line)) {
      return null;
    }
    const typed = before.slice(ctx.pos - r.back);
    // a value typed in full needs no list, so Enter starts the next line
    const done = (s) => r.options.some((o) => !o.key && o.label === s);
    if (!ctx.explicit && done(typed)) {
      return null;
    }
    const closer = /^\s*\[\[/.test(line) ? ']]' : ']';
    const closed = /^\s*\]/.exec(after);
    return {
      from: ctx.pos - r.back,
      validFor: (s) => /^["\w@.:-]*$/.test(s) && !done(s),
      options: [...r.options.map((o) => {
        if (o.key) {
          return { label: o.label, type: o.type, detail: kinds[o.detail] || o.detail, info: o.info, apply: keyApply(o.key) };
        }
        if (o.label === '[]') {
          return { ...o, apply: (view, c, from, to) => {
            view.dispatch({ changes: { from, to, insert: '[]' }, selection: { anchor: from + 1 } });
            setTimeout(() => startCompletion(view), 0);
          } };
        }
        if (header && !o.label.endsWith('.')) {
          return { ...o, apply: o.label + (closed ? '' : closer) };
        }
        if (o.label.startsWith('"')) {
          // a quoted value takes the place of the quote after the cursor, if there is one
          return { ...o, apply: (view, c, from, to) => {
            const end = view.state.doc.sliceString(to, to + 1) === '"' ? to + 1 : to;
            view.dispatch({ changes: { from, to: end, insert: o.label }, selection: { anchor: from + o.label.length } });
          } };
        }
        return o;
      }), ...starts],
    };
  };
}

// keyHelp explains the key under the pointer.
function keyHelp({ schema, on }) {
  return hoverTooltip((view, pos) => {
    const found = !on || on() ? keyAt(view.state.doc.toString(), pos, schema()) : null;
    if (!found) {
      return null;
    }
    return { pos: found.from, end: found.to, above: true, create: () => {
      const dom = document.createElement('div');
      dom.className = 'cm-key-help';
      const name = document.createElement('strong');
      name.textContent = found.key.name;
      dom.append(name, ' ' + (kinds[found.key.type] || found.key.type), document.createElement('br'), found.key.help);
      return { dom };
    } };
  });
}

// beside puts an option's explanation next to the list, or under it where there is no room.
function beside(view, list, option, info, space) {
  const room = space.right - list.right;
  if (room > 200) {
    return { style: `top: ${Math.max(0, option.top - list.top)}px; left: 100%; max-width: ${Math.min(room, 340)}px` };
  }
  const width = Math.min(340, space.right - space.left - 8), left = Math.min(0, space.right - 4 - width - list.left);
  const under = space.bottom - list.bottom > info.bottom - info.top;
  return { style: `${under ? 'top' : 'bottom'}: 100%; left: ${left}px; width: ${width}px; max-width: none` };
}

// suggest is completion for templates, whose data root(pos) gives, and for the Gorunfile around
// them when gorunfile is set: { schema(), parsed(), on(), extra, whole }, where parsed is the last
// text that parsed, on is false while the text isn't TOML, extra is more task and @bundle names,
// and whole is false when the text is one item of a Gorunfile.
export function suggest({ root, gorunfile }) {
  return [
    templates, closeBlocks,
    autocompletion({ override: [templateCompletion(root), ...(gorunfile ? [keyCompletion(gorunfile)] : [])], icons: true, positionInfo: beside }),
    keymap.of([{ key: 'Tab', run: acceptCompletion }]),
    gorunfile ? keyHelp(gorunfile) : [],
    // { isn't paired, so typing }} is what closes an action, and adds {{ end }}
    EditorState.languageData.of(() => [{ closeBrackets: { brackets: ['(', '[', "'", '"'] } }]),
  ];
}
