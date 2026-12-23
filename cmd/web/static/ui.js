// The web UI's own script, on every page: the theme and time zone, the menu, filters, pickers, the
// Live page's clocks, the Run page's choices, and the rule that disables what the viewer may not do.
// It runs in the head, so the theme is set before anything is drawn; what needs the page's
// elements starts at the bottom, once they are there.

// Theme: light, dark, or as the device is set. The class on <html> picks the colours (app.css).
var gorunLight = window.matchMedia('(prefers-color-scheme: light)');
function gorunTheme() {
	var t = '';
	try { t = localStorage.getItem('gorunTheme') || ''; } catch (e) {}
	return t === 'light' || t === 'dark' ? t : 'auto';
}
function gorunApplyTheme() {
	var t = gorunTheme();
	document.documentElement.classList.toggle('light', t === 'light' || (t === 'auto' && gorunLight.matches));
	document.querySelectorAll('[data-theme]').forEach(function (b) { b.setAttribute('aria-pressed', b.dataset.theme === t ? 'true' : 'false'); });
}
gorunApplyTheme();
gorunLight.addEventListener('change', gorunApplyTheme);
window.addEventListener('storage', function (ev) { if (ev.key === 'gorunTheme') { gorunApplyTheme(); } });

// Times: every date and time shows in one zone, the one picked in the menu or else the browser's.
// They are <time data-utc data-fmt> elements (the when component).
(function () {
	var KEY = 'gorunTimeZone';
	var MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
	var formats = {};
	function browserZone() {
		try { return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'; } catch (e) { return 'UTC'; }
	}
	function formatter(zone) {
		if (!formats[zone]) {
			formats[zone] = new Intl.DateTimeFormat('en-US', {
				timeZone: zone, weekday: 'short', year: 'numeric', month: '2-digit', day: '2-digit',
				hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
			});
			// the zone's short name in the browser's language, which knows AEDT where en-US says GMT+11
			formats[zone].names = new Intl.DateTimeFormat(undefined, { timeZone: zone, timeZoneName: 'short' });
		}
		return formats[zone];
	}
	function valid(zone) {
		try { formatter(zone); return true; } catch (e) { return false; }
	}
	function saved() {
		var z = '';
		try { z = localStorage.getItem(KEY) || ''; } catch (e) {}
		return z && valid(z) ? z : '';
	}
	// gorunZone is the zone times show in: the one picked, or the browser's.
	window.gorunZone = function () { return saved() || browserZone(); };
	// gorunFormatTime writes a Date in a zone (the picked one when left out), in one of the
	// formats of timezone.go: short, datetime, seconds or zone.
	window.gorunFormatTime = function (d, fmt, zone) {
		var p = {};
		var f = formatter(zone || window.gorunZone());
		f.formatToParts(d).forEach(function (x) { p[x.type] = x.value; });
		if (fmt === 'zone') { f.names.formatToParts(d).forEach(function (x) { if (x.type === 'timeZoneName') { p.timeZoneName = x.value; } }); }
		var date = p.year + '-' + p.month + '-' + p.day, hm = p.hour + ':' + p.minute;
		switch (fmt) {
		case 'short': return p.weekday + ' ' + (+p.day) + ' ' + MONTHS[+p.month - 1] + ' ' + hm;
		case 'seconds': return date + ' ' + hm + ':' + p.second;
		case 'zone': return date + ' ' + hm + ' ' + p.timeZoneName;
		}
		return date + ' ' + hm;
	};
	function renderOne(el, zone) {
		var d = new Date(el.getAttribute('data-utc'));
		if (isNaN(d.getTime())) { return; }
		var text = window.gorunFormatTime(d, el.getAttribute('data-fmt'), zone);
		if (el.textContent !== text) { el.textContent = text; }
		var title = window.gorunFormatTime(d, 'seconds', zone) + ' ' + zone;
		if (el.title !== title) { el.title = title; }
	}
	// gorunRenderTimes rewrites the times in root (the whole page when left out).
	window.gorunRenderTimes = function (root, zone) {
		root = root || document;
		zone = zone || window.gorunZone();
		if (root.nodeType === 1 && root.matches('time[data-utc]')) { renderOne(root, zone); }
		if (root.querySelectorAll) { root.querySelectorAll('time[data-utc]').forEach(function (el) { renderOne(el, zone); }); }
	};
	function changed() {
		var zone = window.gorunZone();
		window.gorunRenderTimes(document, zone);
		document.querySelectorAll('select[data-tz-picker]').forEach(function (sel) { sel.value = saved(); });
		window.dispatchEvent(new CustomEvent('gorun:timezone', { detail: zone }));
	}
	function fill(sel) {
		var browser = browserZone(), cur = saved();
		var zones = (typeof Intl.supportedValuesOf === 'function') ? Intl.supportedValuesOf('timeZone').slice() : [];
		if (zones.indexOf('UTC') === -1) { zones.unshift('UTC'); }
		if (cur && zones.indexOf(cur) === -1) { zones.unshift(cur); }
		sel.replaceChildren(new Option('browser (' + browser + ')', ''));
		zones.forEach(function (z) { sel.appendChild(new Option(z, z)); });
		sel.value = cur;
		sel.addEventListener('change', function () {
			try {
				if (sel.value) { localStorage.setItem(KEY, sel.value); } else { localStorage.removeItem(KEY); }
			} catch (e) {}
			changed();
		});
	}
	// another tab picked a zone
	window.addEventListener('storage', function (ev) { if (ev.key === KEY) { changed(); } });
	document.addEventListener('DOMContentLoaded', function () {
		document.querySelectorAll('select[data-tz-picker]').forEach(fill);
		var zone = window.gorunZone();
		window.gorunRenderTimes(document, zone);
		new MutationObserver(function (muts) {
			var zone = window.gorunZone();
			muts.forEach(function (mu) {
				var t = mu.target.nodeType === 1 ? mu.target : mu.target.parentElement;
				var host = t && t.closest && t.closest('time[data-utc]');
				if (host) { renderOne(host, zone); }
				mu.addedNodes.forEach(function (n) { if (n.nodeType === 1) { window.gorunRenderTimes(n, zone); } });
			});
		}).observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['data-utc', 'data-fmt'] });
	});
})();

// A task picker shows its comma separated field as labels, with the tasks and bundles to pick
// from below them; the field stays the one the form posts.
function gorunTaskPicker(root) {
	var field = root.querySelector('[data-picker-value]');
	var chips = root.querySelector('[data-picker-chips]');
	var empty = root.querySelector('[data-picker-empty]');
	var search = root.querySelector('[data-picker-search]');
	var options = root.querySelectorAll('[data-picker-option]');
	var required = field.required;
	var picked = field.value.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
	field.required = false;
	field.hidden = true;
	root.querySelector('[data-picker-ui]').hidden = false;
	function render() {
		field.value = picked.join(', ');
		chips.querySelectorAll('[data-chip]').forEach(function (c) { c.remove(); });
		empty.hidden = picked.length > 0;
		picked.forEach(function (name, i) {
			var chip = document.createElement('span');
			chip.dataset.chip = name;
			var bundle = name.charAt(0) === '@';
			chip.className = 'inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-xs ' +
				(bundle ? 'bg-sky-500/15 text-sky-200 ring-1 ring-sky-500/30' : 'bg-accent/20 text-violet-100 ring-1 ring-accent/40');
			chip.appendChild(document.createTextNode(name));
			var x = document.createElement('button');
			x.type = 'button';
			x.className = 'text-zinc-400 hover:text-zinc-50';
			x.setAttribute('aria-label', 'Remove ' + name);
			x.textContent = '×';
			x.onclick = function () { picked.splice(i, 1); render(); };
			chip.appendChild(x);
			chips.insertBefore(chip, empty);
		});
		options.forEach(function (o) {
			var on = picked.indexOf(o.dataset.pickerOption) !== -1;
			o.disabled = on;
			o.classList.toggle('opacity-40', on);
		});
	}
	options.forEach(function (o) {
		o.onclick = function () {
			if (picked.indexOf(o.dataset.pickerOption) === -1) { picked.push(o.dataset.pickerOption); }
			chips.classList.remove('border-red-500');
			render();
		};
	});
	search.oninput = function () {
		var terms = search.value.toLowerCase().split(/\s+/).filter(Boolean);
		options.forEach(function (o) {
			var ok = terms.every(function (t) { return o.dataset.pickerOption.toLowerCase().indexOf(t) !== -1; });
			o.parentElement.style.display = ok ? '' : 'none';
		});
	};
	search.onkeydown = function (ev) {
		if (ev.key === 'Escape') { search.value = ''; search.oninput(); }
		if (ev.key === 'Enter') {
			ev.preventDefault(); // pick the first match instead of submitting the form
			var first = Array.prototype.find.call(options, function (o) { return o.parentElement.style.display !== 'none' && !o.disabled; });
			if (first) { first.click(); search.value = ''; search.oninput(); }
		}
	};
	root.closest('form').addEventListener('submit', function (ev) {
		if (required && picked.length === 0) {
			ev.preventDefault();
			chips.classList.add('border-red-500');
			empty.textContent = 'Pick at least one task or bundle.';
			search.focus();
		}
	});
	render();
}
// A chip select shows its comma separated field as chips, with a dropdown of the names not
// picked yet; the field stays the one the form posts.
function gorunChipSelect(root) {
	var field = root.querySelector('[data-chip-value]');
	var add = root.querySelector('[data-chip-add]');
	var prompt = add.options[0].textContent;
	var all = Array.prototype.slice.call(add.options, 1).map(function (o) { return o.value; });
	var picked = field.value.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
	field.hidden = true;
	add.hidden = false;
	function render() {
		field.value = picked.join(', ');
		root.querySelectorAll('[data-chip]').forEach(function (c) { c.remove(); });
		picked.forEach(function (name, i) {
			var chip = document.createElement('span');
			chip.dataset.chip = name;
			chip.className = 'inline-flex items-center gap-1 rounded-md bg-accent/20 py-0.5 pl-2 pr-1 font-mono text-xs text-violet-100 ring-1 ring-accent/40';
			chip.appendChild(document.createTextNode(name));
			var x = document.createElement('button');
			x.type = 'button';
			x.className = 'rounded px-1 text-zinc-400 hover:bg-white/10 hover:text-zinc-50';
			x.setAttribute('aria-label', 'Remove ' + name);
			x.textContent = '×';
			x.onclick = function () { picked.splice(i, 1); render(); add.focus(); };
			chip.appendChild(x);
			root.insertBefore(chip, add);
		});
		var left = all.filter(function (n) { return picked.indexOf(n) === -1; });
		add.replaceChildren();
		var first = new Option(left.length ? prompt : (all.length ? 'Every task is picked' : 'No other tasks'), '');
		add.appendChild(first);
		left.forEach(function (n) { add.appendChild(new Option(n, n)); });
		add.disabled = left.length === 0;
	}
	add.onchange = function () {
		if (add.value) { picked.push(add.value); }
		render();
		add.focus();
	};
	render();
}
document.addEventListener('DOMContentLoaded', function () {
	document.querySelectorAll('[data-task-picker]').forEach(gorunTaskPicker);
	document.querySelectorAll('[data-chip-select]').forEach(gorunChipSelect);
});
function gorunFilter(input, listId) {
	// every word typed must appear in a row, so "deploy sudo" finds sudo tasks about deploys
	var terms = input.value.toLowerCase().split(/\s+/).filter(Boolean);
	var rows = document.querySelectorAll('#' + listId + ' [data-filter]');
	var shown = 0;
	rows.forEach(function (row) {
		var ok = terms.every(function (t) { return row.dataset.filter.indexOf(t) !== -1; });
		row.style.display = ok ? '' : 'none';
		if (ok) shown++;
	});
	var count = document.getElementById(listId + '-count');
	if (count) count.textContent = terms.length ? shown + ' of ' + rows.length + ' shown' : '';
}
// esc in a filter box clears it and shows every row again
function gorunFilterKey(event, input, listId) {
	if (event.key === 'Escape') { input.value = ''; gorunFilter(input, listId); }
}
// Sections on the live page rebuild with every event. Remember which ones the person opened, or
// closed for one that starts open (data-open), and put them back after each update.
(function () {
	var open = new Set();
	try { JSON.parse(sessionStorage.getItem('gorunOpen') || '[]').forEach(function (k) { open.add(k); }); } catch (e) {}
	function save() { try { sessionStorage.setItem('gorunOpen', JSON.stringify(Array.from(open))); } catch (e) {} }
	document.addEventListener('click', function (ev) {
		var sum = ev.target.closest && ev.target.closest('summary');
		var d = sum && sum.parentElement;
		if (!d || !d.dataset.key) { return; }
		if (open.has(d.dataset.key)) { open.delete(d.dataset.key); } else { open.add(d.dataset.key); }
		save();
	});
	function restore() {
		document.querySelectorAll('details[data-key]:not([data-key=""])').forEach(function (d) {
			var want = open.has(d.dataset.key) !== ('open' in d.dataset);
			if (d.open !== want) { d.open = want; }
		});
	}
	document.addEventListener('DOMContentLoaded', restore);
	new MutationObserver(restore).observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ['open'] });
})();
// Opening a task or bundle link expands that item and scrolls to it.
function gorunOpenHash() {
	var id = decodeURIComponent(location.hash.slice(1));
	var el = id ? document.getElementById(id) : null;
	if (!el) { return; }
	var card = el.querySelector(':scope > details');
	if (card) {
		card.open = true;
		gorunFocusHash();
	}
	el.classList.add('ring-2', 'ring-accent', 'bg-accent/10');
	setTimeout(function () { el.classList.remove('ring-2', 'ring-accent', 'bg-accent/10'); }, 2000);
	el.scrollIntoView({ block: 'center' });
}
// gorunFocusHash puts the keyboard on the linked card's summary.
function gorunFocusHash() {
	var id = decodeURIComponent(location.hash.slice(1));
	var summary = id ? document.querySelector('#' + CSS.escape(id) + ' > details > summary') : null;
	if (summary) { summary.focus({ preventScroll: true }); }
}
document.addEventListener('DOMContentLoaded', gorunOpenHash);
window.addEventListener('hashchange', gorunOpenHash);
// A page opened by a click can lose focus after DOMContentLoaded, so focus again once loaded.
window.addEventListener('load', function () { if (document.activeElement === document.body) { gorunFocusHash(); } });
function gorunSelect(formId, on) {
	document.querySelectorAll('#' + formId + ' [data-filter]').forEach(function (row) {
		if (row.style.display === 'none') { return; }
		var box = row.querySelector('input[type=checkbox]');
		if (box) { box.checked = on; }
	});
	document.getElementById(formId).dispatchEvent(new Event('change', { bubbles: true }));
}

// The menu: the pages a phone's bar has no room for, the time zone, the theme and signing in. It
// hangs from the header's button, or on a phone opens as a sheet above the bar.
function gorunMenu() {
	var menu = document.getElementById('gorun-menu');
	var buttons = document.querySelectorAll('[data-menu-button]');
	function set(open) {
		menu.toggleAttribute('data-open', open);
		buttons.forEach(function (b) { b.setAttribute('aria-expanded', open ? 'true' : 'false'); });
	}
	document.addEventListener('click', function (ev) {
		if (ev.target.closest('[data-menu-button]')) { set(!menu.hasAttribute('data-open')); }
		else if (!menu.contains(ev.target)) { set(false); }
	});
	document.addEventListener('keydown', function (ev) {
		if (ev.key !== 'Escape' || !menu.hasAttribute('data-open')) { return; }
		set(false);
		buttons.forEach(function (b) { if (b.offsetParent) { b.focus(); } });
	});
	document.querySelectorAll('[data-theme]').forEach(function (b) {
		b.addEventListener('click', function () {
			try { localStorage.setItem('gorunTheme', b.dataset.theme); } catch (e) {}
			gorunApplyTheme();
		});
	});
	gorunApplyTheme();

	// the header sticks to the top: its height goes in --gorun-header, for what sticks below it
	var bar = document.querySelector('[data-topbar]');
	new ResizeObserver(function () { document.documentElement.style.setProperty('--gorun-header', bar.offsetHeight + 'px'); }).observe(bar);
	var tabs = document.querySelector('[data-section-tabs]');
	var on = tabs && tabs.querySelector('[aria-current]');
	if (on && tabs.scrollWidth > tabs.clientWidth) { tabs.scrollLeft += on.getBoundingClientRect().left - tabs.getBoundingClientRect().left - 16; }
}

// The run indicator: while runs are going, every page shows how many and their tasks done.
function gorunRunIndicator() {
	var el = document.getElementById('run-indicator');
	var count = el.querySelector('[data-run-count]');
	var tasks = el.querySelector('[data-run-tasks]');
	var bar = el.querySelector('[data-run-bar]');
	function update() {
		if (document.hidden) return;
		fetch('/runs/active', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (a) {
			// a class, not the hidden attribute, which Tailwind's display classes override
			el.classList.toggle('hidden', !a.runs);
			el.classList.toggle('flex', !!a.runs);
			if (!a.runs) return;
			// a phone shows "1 run · 2/4", a wider screen "1 run running · 2/4 tasks"
			count.textContent = a.runs === 1 ? '1 run' : a.runs + ' runs';
			tasks.textContent = ' · ' + a.done + '/' + a.total;
			bar.style.width = (a.total ? Math.round(a.done * 100 / a.total) : 0) + '%';
		}, function () {});
	}
	update();
	setInterval(update, 2000);
	document.addEventListener('visibilitychange', update);
}

// The lock: controls that post where the viewer may not are disabled and say why, on the page and
// on what live updates add to it. The server refuses them anyway.
function gorunLock() {
	var b = document.body, d = b.dataset;
	var can = d.canChange === 'true', run = d.canRun === 'true', admin = d.admin === 'true', login = d.login === 'true';
	if (can && run && admin) { return; }
	function list(s) { return (s || '').split(',').filter(Boolean); }
	var open = list(d.openPosts), runs = list(d.runPaths), admins = list(d.adminPaths);
	// why a path is off limits, or '' when the viewer may post to it
	function why(path) {
		if (open.indexOf(path) !== -1) { return ''; }
		if (runs.indexOf(path) !== -1) { return run ? '' : login ? 'Sign in to run tasks' : 'Add a user and sign in to run tasks'; }
		var adm = admins.some(function (p) { p = p.replace(/\/$/, ''); return path === p || path.indexOf(p + '/') === 0; });
		if (adm) { return admin ? '' : can ? 'Only an admin can do this' : 'Sign in as an admin to do this'; }
		return can ? '' : 'Sign in to do this';
	}
	function pathOf(u) { try { return new URL(u, location.href).pathname; } catch (e) { return ''; } }
	function lock(el, msg) {
		if (el.dataset.locked) { return; }
		el.dataset.locked = '1';
		if ('disabled' in el) { el.disabled = true; }
		el.setAttribute('aria-disabled', 'true');
		if (!el.title) { el.title = msg; }
	}
	var action = /@(post|put|patch|delete)\(\s*['"`]([^'"`]+)/;
	function gate(root) {
		if (root.nodeType !== 1) { return; }
		var els = [root].concat(Array.prototype.slice.call(root.querySelectorAll('*')));
		els.forEach(function (el) {
			if (el.tagName === 'FORM' && (el.getAttribute('method') || '').toLowerCase() === 'post') {
				var msg = why(pathOf(el.getAttribute('action') || location.href));
				if (!msg) { return; }
				Array.prototype.forEach.call(el.elements, function (c) { if (c.type !== 'hidden') { lock(c, msg); } });
				if (!el.dataset.lockedForm) {
					el.dataset.lockedForm = '1';
					el.addEventListener('submit', function (ev) { ev.preventDefault(); }, true);
				}
				return;
			}
			if (el.dataset.post) {
				var m0 = why(pathOf(el.dataset.post));
				if (m0) { lock(el, m0); }
				return;
			}
			for (var i = 0; i < el.attributes.length; i++) {
				var a = el.attributes[i];
				if (a.name.indexOf('data-on') !== 0) { continue; }
				var m = action.exec(a.value);
				if (!m) { continue; }
				var msg2 = why(pathOf(m[2]));
				if (msg2) { lock(el, msg2); }
			}
		});
	}
	gate(b);
	new MutationObserver(function (muts) {
		muts.forEach(function (mu) { mu.addedNodes.forEach(gate); });
	}).observe(b, { childList: true, subtree: true });
}

// The Live page: clocks that tick every second, and a filter kept through each update.
function gorunLive() {
	var box = document.querySelector('[data-live-filter]'), failed = document.querySelector('[data-live-failed]');
	try { box.value = sessionStorage.getItem('gorunLiveFilter') || ''; failed.checked = sessionStorage.getItem('gorunLiveFailed') === '1'; } catch (e) {}
	function dur(ms) {
		var s = Math.max(0, Math.floor(ms / 1000));
		if (s < 60) { return s + 's'; }
		var m = Math.floor(s / 60);
		if (m < 60) { return m + 'm ' + (s % 60) + 's'; }
		return Math.floor(m / 60) + 'h ' + (m % 60) + 'm';
	}
	// set changes text only when it differs: the observer below calls tick, and an unchanged
	// write would wake it again forever
	function set(el, text) { if (el.textContent !== text) { el.textContent = text; } }
	function tick() {
		var now = Date.now();
		document.querySelectorAll('[data-since]').forEach(function (el) {
			var since = +el.dataset.since;
			if (!since) { return; }
			var took = now - since, expect = +el.dataset.expect || 0;
			set(el, dur(took));
			// twice its usual time, and more than 5s over, is worth a look
			var slow = expect > 0 && took > expect * 2 && took - expect > 5000;
			el.classList.toggle('text-amber-300', slow);
			el.title = expect ? (slow ? 'Slower than usual: it usually takes ' : 'Usually takes ') + dur(expect) : '';
		});
		document.querySelectorAll('[data-eta]').forEach(function (el) {
			var left = +el.dataset.from + +el.dataset.eta - now;
			set(el, left > 0 ? 'usually ' + dur(+el.dataset.eta) + ' · about ' + dur(left) + ' left' : 'usually ' + dur(+el.dataset.eta) + ' · over by ' + dur(-left));
			el.classList.toggle('text-amber-300', left < 0);
		});
	}
	function filter() {
		var terms = box.value.toLowerCase().split(/\s+/).filter(Boolean), only = failed.checked, shown = 0, all = 0;
		document.querySelectorAll('[data-run]').forEach(function (el) {
			all++;
			var ok = (!only || el.dataset.failed === 'true') && terms.every(function (t) { return el.dataset.runFilter.indexOf(t) !== -1; });
			el.style.display = ok ? '' : 'none';
			if (ok) { shown++; }
		});
		var none = document.querySelector('[data-filter-none]');
		if (none) { none.classList.toggle('hidden', !(all && !shown)); }
		try { sessionStorage.setItem('gorunLiveFilter', box.value); sessionStorage.setItem('gorunLiveFailed', only ? '1' : ''); } catch (e) {}
	}
	box.addEventListener('input', filter);
	box.addEventListener('keydown', function (ev) { if (ev.key === 'Escape') { box.value = ''; filter(); } });
	failed.addEventListener('change', filter);
	new MutationObserver(function () { filter(); tick(); }).observe(document.getElementById('dashboard'), { childList: true, subtree: true });
	filter();
	tick();
	setInterval(tick, 1000);
}

// A run started from this browser that passes gets a small burst of confetti, once.
function gorunCelebrate() {
	var board = document.getElementById('dashboard'), key = 'gorunStarted', watching = new Set();
	try { if (!sessionStorage.getItem(key)) { return; } sessionStorage.removeItem(key); } catch (e) { return; }
	function look() {
		document.querySelectorAll('[data-run]').forEach(function (el) {
			var id = el.dataset.run, state = el.dataset.state;
			if (state === 'running') { watching.add(id); return; }
			if (watching.delete(id) && state === 'passed') { burst(); }
		});
	}
	function burst() {
		if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) { return; }
		var box = document.createElement('div');
		box.className = 'gorun-confetti';
		box.setAttribute('aria-hidden', 'true');
		var colours = ['#8b5cf6', '#2dd4bf', '#fbbf24', '#f472b6', '#60a5fa'];
		for (var i = 0; i < 70; i++) {
			var bit = document.createElement('i');
			bit.style.background = colours[i % colours.length];
			bit.style.left = '50%';
			bit.style.top = '30%';
			var x = (Math.random() - 0.5) * innerWidth * 0.9, up = -80 - Math.random() * 220;
			bit.animate([
				{ transform: 'translate(0, 0)', opacity: 1 },
				{ transform: 'translate(' + x * 0.6 + 'px, ' + up + 'px) rotate(' + Math.random() * 360 + 'deg)', opacity: 1, offset: 0.3, easing: 'ease-in' },
				{ transform: 'translate(' + x + 'px, ' + innerHeight * 0.7 + 'px) rotate(' + Math.random() * 1080 + 'deg)', opacity: 0 },
			], { duration: 1600 + Math.random() * 900, easing: 'ease-out', fill: 'forwards' });
			box.appendChild(bit);
		}
		document.body.appendChild(box);
		setTimeout(function () { box.remove(); }, 2600);
	}
	new MutationObserver(look).observe(board, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-state'] });
	look();
}

// The Run page: only the list for the choice made shows and counts, and the bar at the bottom says
// what pressing the button will do.
function gorunRunPicker(form) {
	var summary = form.querySelector('[data-run-summary]');
	function ticked(name) { return Array.prototype.map.call(form.querySelectorAll('input[type=checkbox][name=' + name + ']:checked'), function (b) { return b.value; }); }
	function names(list, noun) {
		if (list.length > 3) { return list.length + ' ' + noun; }
		return list.slice(0, -1).join(', ') + (list.length > 1 ? ' and ' : '') + list[list.length - 1];
	}
	function say() {
		var what = form.elements.what.value, how = form.elements.how.value;
		var servers = ticked('server'), items = what === 'usual' ? [] : ticked(what === 'bundle' ? 'bundle' : 'task');
		var verb = how === 'check' ? 'Checks ' : 'Runs ';
		var after = how === 'check' ? ', and changes nothing.' : how === 'force' ? ', even what is already done.' : '.';
		if (what !== 'usual' && !items.length) { summary.textContent = what === 'bundle' ? 'Pick a bundle to run.' : 'Pick at least one task.'; return; }
		if (!servers.length) {
			summary.textContent = what === 'usual' ? 'Pick at least one server.' : verb + names(items, 'tasks') + ' on this machine. Pick servers to run it there.';
			return;
		}
		summary.textContent = verb + (what === 'usual' ? 'the usual tasks' : names(items, what === 'bundle' ? 'bundles' : 'tasks')) + ' on ' + names(servers, 'servers') + after;
	}
	function show() {
		var what = form.elements.what.value;
		form.querySelectorAll('[data-what]').forEach(function (el) {
			var on = el.dataset.what === what;
			el.style.display = on ? '' : 'none';
			// what isn't shown isn't posted, and is still ticked on coming back to it
			el.querySelectorAll('input[type=checkbox]').forEach(function (b) { b.disabled = !on; });
		});
		say();
	}
	form.addEventListener('change', show);
	form.addEventListener('submit', function () { try { sessionStorage.setItem('gorunStarted', '1'); } catch (e) {} });
	show();
}

// The History page counts the ticked runs, and asks before it deletes any.
function gorunPicked(form) { return form.querySelectorAll('input[name=run]:checked').length; }
function gorunPickCount() {
	var form = document.getElementById('history-runs');
	var n = gorunPicked(form);
	form.querySelector('[data-picked-bar]').hidden = n === 0;
	form.querySelector('[data-picked-count]').textContent = n === 1 ? '1 run selected' : n + ' runs selected';
}
function gorunPickAll(box) {
	box.form.querySelectorAll('input[name=run]:not(:disabled)').forEach(function (b) { b.checked = box.checked; });
	gorunPickCount();
}
function gorunConfirmDelete(form) {
	var n = gorunPicked(form);
	return n > 0 && confirm('Delete ' + (n === 1 ? 'this run' : 'these ' + n + ' runs') + ' from the history? This cannot be undone.');
}
function gorunConfirmTrim(form) {
	var keep = parseInt(form.keep.value, 10), total = parseInt(form.dataset.total, 10);
	if (!(keep >= 0)) { return false; }
	var n = Math.max(total - keep, 0);
	if (n === 0) { alert('There are ' + total + ' runs, so keeping the newest ' + keep + ' deletes none.'); return false; }
	return confirm('Delete the ' + (n === 1 ? 'oldest run' : n + ' oldest runs') + ', keeping the newest ' + keep + '? This cannot be undone.');
}
document.addEventListener('change', function (ev) { if (ev.target.name === 'run') { gorunPickCount(); } });

document.addEventListener('DOMContentLoaded', function () {
	gorunMenu();
	gorunRunIndicator();
	var picker = document.querySelector('[data-run-picker]');
	if (picker) { gorunRunPicker(picker); }
	if (document.getElementById('dashboard')) { gorunLive(); gorunCelebrate(); }
	gorunLock();
});
