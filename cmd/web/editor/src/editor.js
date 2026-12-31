// The web UI's code editor. Every <textarea data-editor="toml|shell|text"> becomes a CodeMirror
// editor with colours, normal or vim keys and line numbers; data-formats lets TOML be edited as
// YAML or JSON, and data-template adds Go template completion. The textarea stays in the form,
// hidden, and always holds what the form posts: the text, as TOML for data-formats.
import {
  EditorView, keymap, lineNumbers, highlightActiveLineGutter, highlightSpecialChars, drawSelection,
  dropCursor, rectangularSelection, crosshairCursor, highlightActiveLine, placeholder, Decoration, WidgetType,
} from '@codemirror/view';
import { EditorState, Compartment, StateEffect, StateField } from '@codemirror/state';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { StreamLanguage, HighlightStyle, syntaxHighlighting, bracketMatching, indentOnInput, foldGutter, foldKeymap } from '@codemirror/language';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { yaml } from '@codemirror/legacy-modes/mode/yaml';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { json } from '@codemirror/lang-json';
import { completionKeymap, closeBrackets, closeBracketsKeymap, startCompletion } from '@codemirror/autocomplete';
import { searchKeymap, highlightSelectionMatches } from '@codemirror/search';
import { tags as t } from '@lezer/highlight';
import { vim, Vim, getCM } from '@replit/codemirror-vim';
import { rootData, varsAt } from './template.js';
import { suggest } from './suggest.js';
import { loadPrefs, savePrefs } from './prefs.js';
import { parseAs, stringifyAs, convert, errorText, errorPlace, placeIn, plainSpaces, formats } from './formats.js';

// prefs are the viewer's choices, the same in every editor and kept in this browser.
const prefs = loadPrefs();
if (!formats.includes(prefs.format)) {
  prefs.format = 'toml';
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
const accent = (alpha) => hue('accent-500', alpha);

const theme = EditorView.theme({
  '&': { backgroundColor: 'rgb(120 120 128 / 0.12)', color: hue('zinc-200'), fontSize: '13px', border: '1px solid transparent', borderRadius: '0.75rem' },
  '&.cm-focused': { outline: 'none', borderColor: accent(1), boxShadow: `0 0 0 4px ${accent(0.22)}` },
  '.cm-scroller': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', lineHeight: '1.5' },
  '.cm-content': { padding: '6px 0', caretColor: hue('zinc-100') },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: hue('zinc-100') },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': { backgroundColor: accent(0.3) },
  '.cm-selectionMatch': { backgroundColor: accent(0.15) },
  '&.cm-focused .cm-matchingBracket': { backgroundColor: accent(0.3) },
  '.cm-gutters': { backgroundColor: 'transparent', borderRight: `1px solid ${hue('zinc-800')}`, color: hue('zinc-500') },
  '.cm-activeLine, .cm-activeLineGutter': { backgroundColor: 'transparent' },
  '&.cm-focused .cm-activeLine': { backgroundColor: accent(0.07) },
  '&.cm-focused .cm-activeLineGutter': { backgroundColor: accent(0.14), color: hue('zinc-300') },
  '.cm-foldPlaceholder': { backgroundColor: 'transparent', border: 'none', color: hue('zinc-400') },
  '.cm-error-line, &.cm-focused .cm-error-line.cm-activeLine': { backgroundColor: hue('red-500', 0.18), boxShadow: `inset 3px 0 0 ${hue('red-500')}` },
  '.cm-error-note': { padding: '2px 8px 4px', backgroundColor: hue('red-500', 0.1), boxShadow: `inset 3px 0 0 ${hue('red-500')}`, color: hue('red-300'), fontFamily: 'Inter, system-ui, sans-serif', whiteSpace: 'normal' },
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
});

// templateTheme colours the {{ }} actions, and a key's help.
const templateTheme = EditorView.theme({
  '.cm-tmpl': { backgroundColor: accent(0.16), borderRadius: '3px' },
  '.cm-tmpl-delim, .cm-tmpl-kw': { color: hue('accent-400'), fontWeight: '600' },
  '.cm-tmpl-fn': { color: hue('indigo-400') },
  '.cm-tmpl-var': { color: hue('amber-400') },
  '.cm-tmpl-field': { color: hue('emerald-400') },
  '.cm-tmpl-str': { color: hue('red-300') },
  '.cm-tmpl-num': { color: hue('orange-400') },
  '.cm-tmpl-comment': { color: hue('zinc-500'), fontStyle: 'italic' },
  '.cm-key-help': { padding: '6px 10px', maxWidth: 'min(420px, 80vw)', lineHeight: '1.45' },
});

const colours = syntaxHighlighting(HighlightStyle.define([
  { tag: [t.keyword, t.operatorKeyword, t.heading], color: hue('accent-400') },
  { tag: [t.propertyName, t.definition(t.variableName), t.standard(t.name)], color: hue('indigo-400') },
  { tag: [t.string, t.special(t.string)], color: hue('emerald-400') },
  { tag: [t.number, t.bool, t.atom, t.null], color: hue('orange-400') },
  { tag: [t.variableName, t.attributeName], color: hue('amber-400') },
  { tag: [t.comment, t.meta], color: hue('zinc-500'), fontStyle: 'italic' },
  { tag: t.invalid, color: hue('red-400') },
]));

// ErrorNote says what is wrong right under the line it is about.
class ErrorNote extends WidgetType {
  constructor(text) { super(); this.text = text; }
  eq(other) { return other.text === this.text; }
  toDOM() {
    const el = document.createElement('div');
    el.className = 'cm-error-note';
    el.textContent = this.text;
    return el;
  }
}

// errorMark is the line that stopped a save, marked until the text is right: { pos, text } or null.
const setErrorMark = StateEffect.define();
const errorMark = StateField.define({
  create: () => Decoration.none,
  update(marks, tr) {
    marks = marks.map(tr.changes);
    for (const e of tr.effects) {
      if (e.is(setErrorMark)) {
        const line = e.value && tr.state.doc.lineAt(e.value.pos);
        marks = !line ? Decoration.none : Decoration.set([
          Decoration.line({ class: 'cm-error-line' }).range(line.from),
          Decoration.widget({ widget: new ErrorNote(e.value.text), block: true, side: 1 }).range(line.to),
        ]);
      }
    }
    return marks;
  },
  provide: (f) => EditorView.decorations.from(f),
});

// gorunfileKeys is the Gorunfile's tables and keys, which the page carries, for keyCompletion.
let gorunfileKeys = null;
function schema() {
  if (gorunfileKeys === null) {
    const el = document.getElementById('gorunfile-keys');
    try { gorunfileKeys = el ? JSON.parse(el.textContent) : []; } catch (e) { gorunfileKeys = []; }
  }
  return gorunfileKeys;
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
          'template' in ta.dataset ? suggest({
            root: (pos) => this.templateRoot(pos),
            gorunfile: this.gorunfile && {
              schema,
              on: () => this.format === 'toml',
              parsed: () => this.parsed,
              extra: (ta.dataset.targets || '').split(',').filter(Boolean),
              whole: !('targets' in ta.dataset),
            },
          }) : [],
          keymap.of([
            { key: 'Mod-s', run: () => { this.save(); return true; } },
            ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab,
          ]),
          this.language.of(languages[this.hasFormats ? this.format : this.lang]),
          ta.placeholder ? placeholder(this.placeholderText()) : [],
          theme, templateTheme, colours, errorMark,
          EditorView.clipboardInputFilter.of(plainSpaces),
          EditorView.theme({ '&': { maxHeight: max }, '.cm-scroller': { minHeight: `min(${rows * 1.5 + 0.8}em, calc(${max} - 2.5rem))` } }),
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
      s.className = 'field field-sm';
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
    help.className = 'rounded-full bg-zinc-800 px-1.5 text-zinc-400 hover:text-zinc-50';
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

  // fail says that a save was stopped: in a toast, wherever the page is scrolled to, and at the
  // line it is about, when it names one.
  fail(title, text, place) {
    const label = this.hasFormats && place && !placeIn(text) ? 'Line ' + place.line + ': ' + text : text;
    if (place) {
      const doc = this.view.state.doc;
      const line = doc.line(Math.min(Math.max(place.line, 1), doc.lines));
      const pos = Math.min(line.from + place.col - 1, line.to);
      this.marked = true;
      this.view.dispatch({
        selection: { anchor: pos },
        effects: [setErrorMark.of({ pos, text }), EditorView.scrollIntoView(pos, { y: 'center' })],
      });
    }
    for (let d = this.host.closest('details'); d; d = d.parentElement.closest('details')) {
      d.open = true;
    }
    this.focus();
    if (window.gorunToast) {
      this.toast = window.gorunToast(title, label);
    }
    if (place) {
      requestAnimationFrame(() => this.showCursor());
    }
  }

  // showCursor scrolls the page when the line isn't clear of the toast above and the bar below.
  showCursor() {
    const at = this.view.coordsAtPos(this.view.state.selection.main.head);
    const toast = document.querySelector('.gorun-toast');
    const top = toast ? toast.offsetTop + toast.offsetHeight : 0;
    if (at && (at.top < top + 16 || at.bottom > window.innerHeight - 160)) {
      window.scrollBy({ top: at.top - Math.max(top + 32, window.innerHeight / 2 - 60), behavior: 'instant' });
    }
  }

  // clearFail takes the marks and the toast away once the text is right.
  clearFail() {
    if (this.marked) {
      this.marked = false;
      this.view.dispatch({ effects: setErrorMark.of(null) });
    }
    if (this.toast) {
      this.toast();
      this.toast = null;
    }
  }

  // sync puts what the form posts into the textarea: TOML for a field with formats, and says
  // when the text doesn't parse.
  sync() {
    const text = this.view.state.doc.toString();
    this.bad = '';
    this.badPlace = null;
    if (!this.hasFormats) {
      this.ta.value = text;
      this.clearFail();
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
      this.clearFail();
    } catch (e) {
      this.bad = errorText(e, text);
      this.badPlace = errorPlace(e);
      if (this.format === 'toml') {
        this.ta.value = text;
      }
      this.note(this.format.toUpperCase() + (this.badPlace ? ', line ' + this.badPlace.line : '') + ': ' + this.bad, true);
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
    savePrefs(prefs);
    for (const e of editors) {
      if (e !== from) {
        e.setFormat(value);
      }
    }
    return;
  }
  prefs[pref] = value;
  savePrefs(prefs);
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
  mode.className = 'field field-sm';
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
  box.addEventListener('change', () => setPref('lines', box.checked));
  lines.append(box, 'Line numbers');
  const hint = document.createElement('span');
  hint.className = 'text-zinc-600';
  const help = document.createElement('a');
  help.href = '/help#editor-keys';
  help.target = '_blank';
  help.title = "The editor's keys and template completion";
  help.className = 'rounded-full bg-zinc-800 px-1.5 text-zinc-400 hover:text-zinc-50';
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
      e.fail('Not saved', e.bad, e.badPlace);
      return;
    }
    if (e.required && !e.ta.value.trim()) {
      ev.preventDefault();
      ev.stopImmediatePropagation();
      e.note('Fill this in.', true);
      e.fail('Not saved', (e.ta.getAttribute('aria-label') || 'This') + ' is empty: fill it in.', null);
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
        savePrefs(prefs);
        show(b.dataset.mode);
      });
    }
    show(prefs.edit === 'raw' ? 'raw' : 'form');
  }
}

window.gorunEditor = { enhance, startCompletion, Vim, getCM, editors };
enhance();

// A Gorunfile sent back by the server names the line that is wrong, in TOML: go to it.
const told = document.querySelector('[data-page-error]');
const whole = told && editors.find((e) => e.gorunfile && !('targets' in e.ta.dataset));
if (whole) {
  const [, title, all] = /^(Not saved): (.*)$/s.exec(told.textContent) || [null, 'Something went wrong', told.textContent];
  const text = all.replace(/^.*?error with loading config: /s, ''); // the page's own note has it all
  whole.fail(title, text, whole.format === 'toml' ? placeIn(text) : null);
  told.dataset.pageError = 'told';
}
