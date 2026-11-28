// The formats an editor of TOML can show it in. The form always posts TOML.
import { parse as parseTOML, stringify as stringifyTOML } from 'smol-toml';
import YAML from 'yaml';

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
    v = JSON.parse(text);
  } else {
    v = parseTOML(text);
  }
  if (v === null || typeof v !== 'object' || Array.isArray(v)) {
    throw new Error('it must be a table of name = value, not a single value or a list');
  }
  return v;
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

// errorText is a parse error's message, without the stack of lines some parsers add.
export function errorText(err) {
  return String(err && err.message ? err.message : err).split('\n')[0];
}
