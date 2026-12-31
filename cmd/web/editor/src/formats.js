// The formats an editor of TOML can show it in. The form always posts TOML.
import { parse as parseTOML, stringify as stringifyTOML } from 'smol-toml';
import YAML from 'yaml';
import { jsonLanguage } from '@codemirror/lang-json';

export const formats = ['toml', 'yaml', 'json'];

// parseAs reads text written in format into a table. Empty text is an empty table.
export function parseAs(text, format) {
  if (!text.trim()) {
    return {};
  }
  let v;
  if (format === 'yaml') {
    v = YAML.parse(text);
  } else if (format === 'json') {
    try {
      v = JSON.parse(text);
    } catch (e) {
      throw jsonError(e, text);
    }
  } else {
    v = parseTOML(text);
  }
  if (v === null || typeof v !== 'object' || Array.isArray(v)) {
    throw new Error('it must be a table of name = value, not a single value or a list');
  }
  return v;
}

// jsonError is a JSON.parse error with its line, which browsers don't always say, and without the
// piece of the text they quote.
function jsonError(e, text) {
  const err = new Error(e.message.replace(/, (\.\.\.)?"[^]*$/, ''));
  let at = -1;
  jsonLanguage.parser.parse(text).iterate({ enter: (n) => { if (n.type.isError && at < 0) { at = n.from; } } });
  if (at >= 0) {
    const before = text.slice(0, at).split('\n');
    err.line = before.length;
    err.column = before[before.length - 1].length + 1;
  }
  return err;
}

// stringifyAs writes a table in format. An empty table is empty text.
export function stringifyAs(table, format) {
  if (Object.keys(table).length === 0) {
    return '';
  }
  if (format === 'yaml') {
    return YAML.stringify(table, { lineWidth: 0 });
  }
  if (format === 'json') {
    return JSON.stringify(table, null, 2) + '\n';
  }
  return stringifyTOML(table) + '\n';
}

// convert rewrites text from one format into another.
export function convert(text, from, to) {
  if (from === to) {
    return text;
  }
  return stringifyAs(parseAs(text, from), to);
}

// errorText is a parse error in a line of words: without the stack of lines some parsers add, and
// the commonest ones said as what to do.
export function errorText(err, text) {
  const msg = String(err && err.message ? err.message : err).split('\n')[0].replace(/^Invalid TOML document: /, '');
  const place = text === undefined ? null : errorPlace(err);
  const line = place ? text.split('\n')[place.line - 1] || '' : '';
  if (place && invisible.test(line)) {
    return 'this line has an invisible character, often from copying a web page: delete the line\'s spaces and type them again';
  }
  if (msg === 'illegal character in key') {
    return 'expected a name = value, a [heading] or a # comment here';
  }
  return msg;
}

// errorPlace is where a parse error is, as a line and column from 1, or null when it doesn't say.
export function errorPlace(err) {
  if (err && err.line > 0) {
    return { line: err.line, col: err.column || 1 };
  }
  if (err && err.linePos && err.linePos[0]) {
    return { line: err.linePos[0].line, col: err.linePos[0].col };
  }
  return placeIn(String(err && err.message ? err.message : err));
}

// placeIn finds the line, and the column if it is there, that a message names.
export function placeIn(msg) {
  const m = /\bline (\d+)(?:,? column (\d+))?/.exec(msg);
  return m ? { line: Number(m[1]), col: Number(m[2]) || 1 } : null;
}

const spaces = /[\u00a0\u2007\u202f]/g; // look like a space, and aren't one to a parser or a shell
const nothing = /[\u200b\u2060\ufeff]/g; // show nothing at all
const invisible = /[\u00a0\u2007\u202f\u200b\u2060\ufeff]/;

// plainSpaces is pasted text with ordinary spaces: pages often have others on blank lines.
export function plainSpaces(text) {
  return text.replace(spaces, ' ').replace(nothing, '');
}
