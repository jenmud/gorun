// The web UI's code editor. Every <textarea data-editor="toml|shell|text"> becomes a CodeMirror
// editor with colours, normal or vim keys and line numbers; data-formats lets TOML be edited as
// YAML or JSON, and data-template adds Go template completion. The textarea stays in the form,
// hidden, and always holds what the form posts: the text, as TOML for data-formats.
import {
  EditorView, keymap, lineNumbers, highlightActiveLineGutter, highlightSpecialChars, drawSelection,
  dropCursor, rectangularSelection, crosshairCursor, highlightActiveLine, placeholder, ViewPlugin, Decoration,
} from '@codemirror/view';
import { EditorState, Compartment } from '@codemirror/state';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { StreamLanguage, HighlightStyle, syntaxHighlighting, bracketMatching, indentOnInput, foldGutter, foldKeymap } from '@codemirror/language';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { yaml } from '@codemirror/legacy-modes/mode/yaml';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { json } from '@codemirror/lang-json';
import { autocompletion, completionKeymap, closeBrackets, closeBracketsKeymap, startCompletion, snippet } from '@codemirror/autocomplete';
import { searchKeymap, highlightSelectionMatches } from '@codemirror/search';
import { tags as t } from '@lezer/highlight';
import { vim, Vim, getCM } from '@replit/codemirror-vim';
import { complete, needsEnd, rootData, highlights, varsAt, openAction } from './template.js';
import { keyComplete } from './keys.js';
import { parseAs, stringifyAs, convert, errorText, formats } from './formats.js';

// prefs are the viewer's choices, the same in every editor and kept in this browser.
const prefKey = 'gorun.editor';
const defaults = { mode: 'normal', format: 'toml', lines: true, edit: 'form' };
let prefs = { ...defaults };
try {
  prefs = { ...defaults, ...JSON.parse(localStorage.getItem(prefKey) || '{}') };
} catch (e) { /* no storage: the defaults */ }
if (!formats.includes(prefs.format)) {
  prefs.format = 'toml';
}
function savePrefs() {
  try { localStorage.setItem(prefKey, JSON.stringify(prefs)); } catch (e) { /* not kept */ }
}

const languages = {
  toml: StreamLanguage.define(toml),
  yaml: StreamLanguage.define(yaml),
  json: json(),
  shell: StreamLanguage.define(shell),
  text: [],
};

// hue is one of the page's own colours (tailwind.config.cjs), so the editor follows light and dark.
const hue = (name, alpha = 1) => `rgb(var(--${name}) / ${alpha})`;
const accent = (alpha) => `rgb(124 58 237 / ${alpha})`;

const theme = EditorView.theme({
  '&': { backgroundColor: hue('zinc-950'), color: hue('zinc-200'), fontSize: '13px', border: `1px solid ${hue('zinc-700')}`, borderRadius: '0.75rem' },
  '&.cm-focused': { outline: 'none', borderColor: accent(1), boxShadow: `0 0 0 3px ${accent(0.2)}` },
  '.cm-scroller': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', lineHeight: '1.5' },
  '.cm-content': { padding: '6px 0', caretColor: hue('zinc-100') },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: hue('zinc-100') },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': { backgroundColor: accent(0.3) },
  '.cm-selectionMatch': { backgroundColor: accent(0.15) },
  '&.cm-focused .cm-matchingBracket': { backgroundColor: accent(0.3) },
  '.cm-gutters': { backgroundColor: 'transparent', borderRight: `1px solid ${hue('zinc-800')}`, color: hue('zinc-500') },
  '.cm-activeLine': { backgroundColor: accent(0.07) },
  '.cm-activeLineGutter': { backgroundColor: accent(0.14), color: hue('zinc-300') },
  '.cm-foldPlaceholder': { backgroundColor: 'transparent', border: 'none', color: hue('zinc-400') },
  '.cm-placeholder': { color: hue('zinc-500') },
  '.cm-panels, .cm-tooltip': { backgroundColor: hue('zinc-900'), color: hue('zinc-200') },
  '.cm-panels': { borderRadius: '0 0 0.75rem 0.75rem' },
  '.cm-tooltip': { border: `1px solid ${hue('zinc-700')}`, borderRadius: '0.5rem', overflow: 'hidden' },
  '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: accent(1), color: '#fff' },
  '.cm-textfield, .cm-button': { backgroundColor: hue('zinc-950'), backgroundImage: 'none', color: hue('zinc-200'), borderColor: hue('zinc-700') },
  // vim's mode line only while typing in that editor, so a form of editors stays quiet; its
  // : prompt takes the focus from the text, so focus anywhere inside keeps it
  '&:not(.cm-focused):not(:focus-within) .cm-vim-panel': { display: 'none' },
  '&:not(.cm-focused):not(:focus-within) .cm-fat-cursor': { display: 'none' },
  '.cm-tmpl': { backgroundColor: accent(0.16), borderRadius: '3px' },
  '.cm-tmpl-delim, .cm-tmpl-kw': { color: hue('violet-400'), fontWeight: '600' },
  '.cm-tmpl-fn': { color: hue('sky-400') },
  '.cm-tmpl-var': { color: hue('amber-400') },
  '.cm-tmpl-field': { color: hue('emerald-400') },
  '.cm-tmpl-str': { color: hue('red-300') },
  '.cm-tmpl-num': { color: hue('orange-400') },
  '.cm-tmpl-comment': { color: hue('zinc-500'), fontStyle: 'italic' },
});

const colours = syntaxHighlighting(HighlightStyle.define([
  { tag: [t.keyword, t.operatorKeyword, t.heading], color: hue('violet-400') },
  { tag: [t.propertyName, t.definition(t.variableName), t.standard(t.name)], color: hue('sky-400') },
  { tag: [t.string, t.special(t.string)], color: hue('emerald-400') },
  { tag: [t.number, t.bool, t.atom, t.null], color: hue('orange-400') },
  { tag: [t.variableName, t.attributeName], color: hue('amber-400') },
  { tag: [t.comment, t.meta], color: hue('zinc-500'), fontStyle: 'italic' },
  { tag: t.invalid, color: hue('red-400') },
]));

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
function templateCompletion(ed) {
  return (ctx) => {
    const before = ctx.state.doc.sliceString(0, ctx.pos);
    const r = complete(before, ed.templateRoot(ctx.pos));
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

// gorunfileKeys is the Gorunfile's tables and keys, which the page carries, for keyCompletion.
let gorunfileKeys = null;
function schema() {
  if (gorunfileKeys === null) {
    const el = document.getElementById('gorunfile-keys');
    try { gorunfileKeys = el ? JSON.parse(el.textContent) : []; } catch (e) { gorunfileKeys = []; }
  }
  return gorunfileKeys;
}

// keyApply writes a key with room for its value, the cursor in it, and offers the values it
// may take.
function keyApply(key) {
  const body = {
    string: '${} = "${}"', template: '${} = "${}"', duration: '${} = "${}"', list: '${} = [${}]', tasks: '${} = [${}]',
  }[key.type] || '${} = ${}';
  return (view, completion, from, to) => {
    snippet(body.replace('${}', key.name))(view, completion, from, to);
    if (key.type === 'bool' || key.values || key.type === 'tasks') {
      setTimeout(() => startCompletion(view), 0);
    }
  };
}

// keyCompletion offers a Gorunfile's table headers, the keys of the table the cursor is in, and
// the values a key takes, outside templates.
function keyCompletion(ed) {
  return (ctx) => {
    if (ed.format !== 'toml') {
      return null;
    }
    const text = ctx.state.doc.toString();
    const before = text.slice(0, ctx.pos);
    if (openAction(before) >= 0) {
      return null;
    }
    const extra = (ed.ta.dataset.targets || '').split(',').filter(Boolean);
    const r = keyComplete(text, ctx.pos, schema(), ed.parsed, extra);
    if (!r || r.options.length === 0) {
      return null;
    }
    const line = before.slice(before.lastIndexOf('\n') + 1);
    const header = /^\s*\[/.test(line);
    if (!ctx.explicit && r.back === 0 && !header && !/=\s*\[?$|,\s*$/.test(line)) {
      return null;
    }
    const closer = /^\s*\[\[/.test(line) ? ']]' : ']';
    const closed = /^\s*\]/.test(ctx.state.doc.sliceString(ctx.pos, ctx.pos + 3));
    return {
      from: ctx.pos - r.back,
      validFor: /^["\w@.:-]*$/,
      options: r.options.map((o) => {
        if (o.key) {
          return { label: o.label, type: o.type, detail: o.detail, info: o.info, apply: keyApply(o.key) };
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
      }),
    };
  };
}

const byView = new WeakMap();
const editors = [];

// Editor is one textarea's editor.
class Editor {
  constructor(ta) {
    this.ta = ta;
    this.form = ta.form;
    this.lang = ta.dataset.editor in languages ? ta.dataset.editor : 'text';
    this.hasFormats = 'formats' in ta.dataset;
    this.gorunfile = 'gorunfile' in ta.dataset;
    this.required = ta.required;
    this.original = ta.value;
    this.format = 'toml';
    this.shown = null; // the text as first shown in this format, while it is unchanged
    this.parsed = null; // the last TOML that parsed, for completion
    ta.required = false;
    ta.hidden = true;

    this.mode = new Compartment();
    this.gutter = new Compartment();
    this.language = new Compartment();
    this.build();

    let doc = this.original;
    if (this.hasFormats && prefs.format !== 'toml') {
      try {
        doc = convert(this.original, 'toml', prefs.format);
        this.format = prefs.format;
        this.shown = doc;
        this.formatSelect.value = this.format;
      } catch (e) {
        this.note('Shown as TOML, as it doesn\'t parse: ' + errorText(e), true);
      }
    }
    this.initial = doc;
    const rows = Number(ta.getAttribute('rows')) || 3;
    const max = ta.dataset.max || '60vh';
    this.view = new EditorView({
      parent: this.host,
      state: EditorState.create({
        doc,
        extensions: [
          this.mode.of(prefs.mode === 'vim' ? vim({ status: true }) : []),
          this.gutter.of(this.gutters()),
          highlightSpecialChars(), history(), drawSelection(), dropCursor(),
          EditorState.allowMultipleSelections.of(true), indentOnInput(), bracketMatching(),
          closeBrackets(), rectangularSelection(), crosshairCursor(), highlightActiveLine(), highlightSelectionMatches(),
          // in templates { isn't paired, so typing }} is what closes an action, and adds {{ end }}
          'template' in ta.dataset ? [
            templates, closeBlocks, autocompletion({ override: [templateCompletion(this), ...(this.gorunfile ? [keyCompletion(this)] : [])], icons: true }),
            EditorState.languageData.of(() => [{ closeBrackets: { brackets: ['(', '[', "'", '"'] } }]),
          ] : [],
          keymap.of([
            { key: 'Mod-s', run: () => { this.save(); return true; } },
            ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab,
          ]),
          this.language.of(languages[this.hasFormats ? this.format : this.lang]),
          ta.placeholder ? placeholder(this.placeholderText()) : [],
          theme, colours,
          EditorView.theme({ '&': { maxHeight: max }, '.cm-scroller': { minHeight: (rows * 1.5 + 0.8) + 'em' } }),
          EditorView.updateListener.of((u) => { if (u.docChanged) { this.sync(); } }),
          EditorView.contentAttributes.of({ 'aria-label': ta.getAttribute('aria-label') || ta.name }),
        ],
      }),
    });
    byView.set(this.view, this);
    this.sync();
  }

  // build puts the toolbar, the editor and its status line where the textarea is. A form with a
  // [data-editor-bar] holds the keys and line numbers there, once, and each editor shows only
  // its format.
  build() {
    const wrap = document.createElement('div');
    wrap.className = 'gorun-editor mt-1';
    const bar = document.createElement('div');
    bar.className = 'mb-1 flex flex-wrap items-center gap-3 text-[11px] text-zinc-500';
    const shared = this.form && this.form.querySelector('[data-editor-bar]');
    const select = (pref, label, options) => {
      const l = document.createElement('span');
      l.className = 'flex items-center gap-1';
      l.append(label);
      const s = document.createElement('select');
      s.dataset.pref = pref;
      s.className = 'rounded border border-zinc-800 bg-zinc-900 px-1 py-0.5 text-[11px] text-zinc-300';
      for (const [value, text] of options) {
        const o = document.createElement('option');
        o.value = value;
        o.textContent = text;
        s.appendChild(o);
      }
      s.value = pref === 'format' ? this.format : prefs[pref];
      s.addEventListener('change', () => setPref(pref, s.value, this));
      l.appendChild(s);
      bar.appendChild(l);
      return s;
    };
    if (shared) {
      if (this.hasFormats) {
        bar.className = 'mb-1 flex justify-end text-[11px] text-zinc-500';
        this.formatSelect = select('format', 'Format', [['toml', 'TOML'], ['yaml', 'YAML'], ['json', 'JSON']]);
      }
      sharedBar(shared);
      this.host = document.createElement('div');
      this.status = document.createElement('p');
      this.status.className = 'mt-1 hidden text-[11px]';
      wrap.append(...(this.hasFormats ? [bar] : []), this.host, this.status);
      this.ta.after(wrap);
      return;
    }
    this.modeSelect = select('mode', 'Keys', [['normal', 'Normal'], ['vim', 'Vim']]);
    if (this.hasFormats) {
      this.formatSelect = select('format', 'Format', [['toml', 'TOML'], ['yaml', 'YAML'], ['json', 'JSON']]);
    }
    const lines = document.createElement('label');
    lines.className = 'flex items-center gap-1';
    this.linesBox = document.createElement('input');
    this.linesBox.type = 'checkbox';
    this.linesBox.className = 'accent-violet-600';
    this.linesBox.checked = prefs.lines;
    this.linesBox.addEventListener('change', () => setPref('lines', this.linesBox.checked, this));
    lines.append(this.linesBox, 'Line numbers');
    bar.appendChild(lines);
    this.hint = document.createElement('span');
    this.hint.className = 'text-zinc-600';
    bar.appendChild(this.hint);
    const help = document.createElement('a');
    help.href = '/help#editor-keys';
    help.target = '_blank';
    help.title = "The editor's keys and template completion";
    help.className = 'rounded-full border border-zinc-700 px-1.5 text-zinc-400 hover:border-accent hover:text-white';
    help.textContent = '?';
    bar.appendChild(help);
    this.host = document.createElement('div');
    this.status = document.createElement('p');
    this.status.className = 'mt-1 hidden text-[11px]';
    wrap.append(bar, this.host, this.status);
    this.ta.after(wrap);
    this.showHint();
  }

  gutters() {
    return prefs.lines ? [lineNumbers(), highlightActiveLineGutter(), foldGutter()] : [];
  }

  showHint() {
    if (this.hint) {
      this.hint.textContent = saveHint();
    }
  }

  placeholderText() {
    const p = this.ta.placeholder;
    if (!this.hasFormats || this.format === 'toml') {
      return p;
    }
    try { return convert(p, 'toml', this.format); } catch (e) { return p; }
  }

  // note shows a line under the editor: an error in red, or a note.
  note(text, bad) {
    this.status.textContent = text;
    this.status.classList.toggle('hidden', !text);
    this.status.classList.toggle('text-red-300', !!bad);
    this.status.classList.toggle('text-zinc-500', !bad);
  }

  // sync puts what the form posts into the textarea: TOML for a field with formats, and says
  // when the text doesn't parse.
  sync() {
    const text = this.view.state.doc.toString();
    this.bad = '';
    if (!this.hasFormats) {
      this.ta.value = text;
      return;
    }
    if (this.shown !== null && text === this.shown) {
      // unchanged since it was converted, so the TOML posts as it was, comments and all
      this.ta.value = this.original;
      try { this.parsed = parseAs(this.original, 'toml'); } catch (e) { /* the server says */ }
      this.note(this.format === 'toml' ? '' : 'Saved as TOML. Comments aren\'t kept once you edit it as ' + this.format.toUpperCase() + '.');
      return;
    }
    try {
      const table = parseAs(text, this.format);
      this.parsed = table;
      this.ta.value = this.format === 'toml' ? text : stringifyAs(table, 'toml');
      this.note(this.format === 'toml' ? '' : 'Saved as TOML.');
    } catch (e) {
      this.bad = errorText(e);
      if (this.format === 'toml') {
        this.ta.value = text;
      }
      this.note(this.format.toUpperCase() + ': ' + this.bad, true);
    }
  }

  // setFormat shows the text in another format, and reports whether it could.
  setFormat(to) {
    if (!this.hasFormats || to === this.format) {
      return true;
    }
    const text = this.view.state.doc.toString();
    let next;
    try {
      if (this.shown !== null && text === this.shown) {
        next = convert(this.original, 'toml', to);
        this.shown = to === 'toml' ? null : next;
        if (to === 'toml') {
          next = this.original;
        }
      } else {
        next = convert(text, this.format, to);
        this.shown = null;
      }
    } catch (e) {
      this.note('Fix the ' + this.format.toUpperCase() + ' to switch: ' + errorText(e), true);
      this.formatSelect.value = this.format;
      return false;
    }
    this.format = to;
    this.formatSelect.value = to;
    this.view.dispatch({
      changes: { from: 0, to: this.view.state.doc.length, insert: next },
      effects: this.language.reconfigure(languages[to]),
    });
    this.sync();
    return true;
  }

  applyPrefs() {
    if (this.modeSelect) {
      this.modeSelect.value = prefs.mode;
      this.linesBox.checked = prefs.lines;
    }
    this.view.dispatch({ effects: [
      this.mode.reconfigure(prefs.mode === 'vim' ? vim({ status: true }) : []),
      this.gutter.reconfigure(this.gutters()),
    ] });
    this.showHint();
  }

  // table is the task's vars as far as they parse, for completion in its other fields.
  table() {
    try { return parseAs(this.ta.value, 'toml'); } catch (e) { return this.parsed || {}; }
  }

  // templateRoot is what a template at pos reads.
  templateRoot(pos) {
    if (this.gorunfile) {
      if (this.format !== 'toml') {
        return rootData({});
      }
      return rootData(varsAt(this.view.state.doc.toString(), pos, this.parsed));
    }
    const vars = editors.find((e) => e.form === this.form && e.ta.name === 'vars' && e !== this);
    return rootData(vars ? vars.table() : {});
  }

  // save submits the form the editor is in.
  save() {
    if (!this.form) {
      return;
    }
    const submit = this.form.querySelector('button[type=submit], button:not([type])');
    this.form.requestSubmit(submit || undefined);
  }

  // cancel leaves the edit: the form's Cancel link, or, in a form without one, its fields put
  // back as they were.
  cancel() {
    const link = this.form && this.form.querySelector('[data-cancel]');
    if (link) {
      window.location.href = link.href;
      return;
    }
    for (const e of editors.filter((x) => x.form === this.form)) {
      e.reset();
    }
    const details = this.ta.closest('details');
    if (details) {
      details.open = false;
    }
    this.view.contentDOM.blur();
  }

  reset() {
    this.view.dispatch({ changes: { from: 0, to: this.view.state.doc.length, insert: this.initial } });
    this.sync();
  }

  focus() {
    this.view.focus();
  }
}

// setPref changes a choice in every editor, from the one where it was made.
function setPref(pref, value, from) {
  if (pref === 'format') {
    if (!from.setFormat(value)) {
      return;
    }
    prefs.format = value;
    savePrefs();
    for (const e of editors) {
      if (e !== from) {
        e.setFormat(value);
      }
    }
    return;
  }
  prefs[pref] = value;
  savePrefs();
  for (const e of editors) {
    e.applyPrefs();
  }
  for (const b of bars) {
    b.update();
  }
}

const saveHint = () => (prefs.mode === 'vim' ? ':w saves, :q cancels' : 'Ctrl+S saves');

// bars are the forms' shared editor settings.
const bars = [];

// sharedBar fills a form's [data-editor-bar] with the settings of every editor in it, once.
function sharedBar(el) {
  if (el.dataset.ready) {
    return;
  }
  el.dataset.ready = '1';
  const mode = document.createElement('select');
  mode.className = 'rounded border border-zinc-800 bg-zinc-900 px-1 py-0.5 text-xs text-zinc-300';
  mode.setAttribute('aria-label', 'Editor keys');
  for (const [value, text] of [['normal', 'Normal keys'], ['vim', 'Vim keys']]) {
    const o = document.createElement('option');
    o.value = value;
    o.textContent = text;
    mode.appendChild(o);
  }
  mode.addEventListener('change', () => setPref('mode', mode.value));
  const lines = document.createElement('label');
  lines.className = 'flex items-center gap-1';
  const box = document.createElement('input');
  box.type = 'checkbox';
  box.className = 'accent-violet-600';
  box.addEventListener('change', () => setPref('lines', box.checked));
  lines.append(box, 'Line numbers');
  const hint = document.createElement('span');
  hint.className = 'text-zinc-600';
  const help = document.createElement('a');
  help.href = '/help#editor-keys';
  help.target = '_blank';
  help.title = "The editor's keys and template completion";
  help.className = 'rounded-full border border-zinc-700 px-1.5 text-zinc-400 hover:border-accent hover:text-white';
  help.textContent = '?';
  el.append(mode, lines, hint, help);
  const bar = {
    update() {
      mode.value = prefs.mode;
      box.checked = prefs.lines;
      hint.textContent = saveHint();
    },
  };
  bar.update();
  bars.push(bar);
}

// a form with editors posts only once each holds what it should
document.addEventListener('submit', (ev) => {
  const mine = editors.filter((e) => e.form === ev.target);
  for (const e of mine) {
    const box = e.ta.closest('[data-form-fields],[data-raw-fields]');
    if (box && box.hidden) {
      continue;
    }
    e.sync();
    if (e.bad) {
      ev.preventDefault();
      ev.stopImmediatePropagation();
      e.focus();
      return;
    }
    if (e.required && !e.ta.value.trim()) {
      ev.preventDefault();
      ev.stopImmediatePropagation();
      e.note('Fill this in.', true);
      e.focus();
      return;
    }
  }
}, true);

const vimSave = (cm) => { const e = byView.get(cm.cm6); if (e) { e.save(); } };
const vimQuit = (cm) => { const e = byView.get(cm.cm6); if (e) { e.cancel(); } };
Vim.defineEx('write', 'w', vimSave);
Vim.defineEx('wq', 'wq', vimSave);
Vim.defineEx('xit', 'x', vimSave);
Vim.defineEx('quit', 'q', vimQuit);

// enhance turns the textareas under root into editors; pages call it again for forms they add.
export function enhance(root = document) {
  rawSwitches(root);
  for (const ta of root.querySelectorAll('textarea[data-editor]')) {
    if (!byTextarea.has(ta)) {
      const e = new Editor(ta);
      byTextarea.set(ta, e);
      editors.push(e);
    }
  }
}
const byTextarea = new WeakMap();

// rawSwitches let an edit form show its fields, or the whole item as TOML, which it then posts
// instead. The choice is kept like the editors' others.
function rawSwitches(root) {
  for (const sw of root.querySelectorAll('[data-raw-switch]')) {
    const form = sw.closest('form');
    const input = sw.querySelector('input[name=edit_mode]');
    const fields = form && form.querySelector('[data-form-fields]');
    const raw = form && form.querySelector('[data-raw-fields]');
    if (sw.dataset.ready || !input || !fields || !raw) {
      continue;
    }
    sw.dataset.ready = '1';
    const note = sw.querySelector('[data-raw-note]');
    const show = (mode) => {
      input.value = mode;
      fields.hidden = mode === 'raw';
      raw.hidden = mode !== 'raw';
      for (const b of sw.querySelectorAll('[data-mode]')) {
        const on = b.dataset.mode === mode;
        b.classList.toggle('bg-accent', on);
        b.classList.toggle('border-accent', on);
        b.classList.toggle('text-white', on);
        b.setAttribute('aria-pressed', String(on));
      }
      if (note) {
        note.textContent = mode === 'raw' ? 'Saves the TOML below; changes typed in the form aren\'t carried over.' : '';
      }
      for (const e of editors) {
        if (form.contains(e.ta)) {
          e.view.requestMeasure();
        }
      }
    };
    for (const b of sw.querySelectorAll('[data-mode]')) {
      b.addEventListener('click', () => {
        prefs.edit = b.dataset.mode;
        savePrefs();
        show(b.dataset.mode);
      });
    }
    show(prefs.edit === 'raw' ? 'raw' : 'form');
  }
}

window.gorunEditor = { enhance, startCompletion, Vim, getCM, editors };
enhance();
