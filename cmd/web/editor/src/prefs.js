// The editors' choices, kept in this browser: gorun's web UI and the website's playground share them.
const prefKey = 'gorun.editor';
const defaults = { mode: 'normal', format: 'toml', lines: true, edit: 'form' };

export function loadPrefs() {
  try {
    return { ...defaults, ...JSON.parse(localStorage.getItem(prefKey) || '{}') };
  } catch (e) {
    return { ...defaults }; // no storage
  }
}

export function savePrefs(prefs) {
  try { localStorage.setItem(prefKey, JSON.stringify(prefs)); } catch (e) { /* not kept */ }
}
