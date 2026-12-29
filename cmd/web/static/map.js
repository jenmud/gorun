// The Map page: the wires from gorun to each group, each server's colour from /map/data, and the card
// that opens for a server.
(function () {
	var box = document.getElementById('map');
	if (!box) { return; }
	var world = box.querySelector('.gm-world'), wires = box.querySelector('.gm-wires'), hub = box.querySelector('.gm-hub');
	var card = box.querySelector('.gm-card'), counts = box.querySelector('[data-counts]'), find = box.querySelector('[data-find]');
	var areas = Array.from(box.querySelectorAll('.gm-area')), servers = Array.from(box.querySelectorAll('.gm-server'));
	var NAMES = { passed: 'Passed', failed: 'Failed', check: 'Dry run', running: 'Running now', stopped: 'Stopped', never: 'Not run yet' };
	var data = {}, open = null, raw = '';

	function el(tag, cls, text) {
		var e = document.createElement(tag);
		if (cls) { e.className = cls; }
		if (text !== undefined) { e.textContent = text; }
		return e;
	}
	function groupsOf(s) { return s.dataset.groups ? s.dataset.groups.split('\n') : ['']; }
	function stateOf(s) { return data[s.dataset.server] && data[s.dataset.server].state || 'never'; }

	// The wires run behind the cards, from gorun to the top of each group.
	function wire() {
		var w = world.getBoundingClientRect(), h = hub.getBoundingClientRect();
		var x = h.left + h.width / 2 - w.left, y = h.bottom - w.top - 4;
		wires.setAttribute('viewBox', '0 0 ' + w.width + ' ' + w.height);
		areas.forEach(function (a, i) {
			var r = a.getBoundingClientRect(), ax = r.left + r.width / 2 - w.left, ay = r.top - w.top + 4, bend = Math.min(70, (ay - y) / 2);
			var p = wires.children[i] || wires.appendChild(document.createElementNS('http://www.w3.org/2000/svg', 'path'));
			p.setAttribute('d', 'M' + x + ' ' + y + 'C' + x + ' ' + (y + bend) + ' ' + ax + ' ' + (ay - bend) + ' ' + ax + ' ' + ay);
			p.toggleAttribute('data-lit', a.hasAttribute('data-running'));
		});
	}

	function paint() {
		var n = {};
		servers.forEach(function (s) {
			var state = stateOf(s);
			n[state] = (n[state] || 0) + 1;
			s.dataset.state = state;
			s.setAttribute('aria-label', s.dataset.server + ', ' + NAMES[state].toLowerCase());
		});
		box.querySelectorAll('.gm-also').forEach(function (b) { b.dataset.state = data[b.dataset.goto] && data[b.dataset.goto].state || 'never'; });
		areas.forEach(function (a) {
			a.toggleAttribute('data-running', servers.some(function (s) { return s.dataset.state === 'running' && groupsOf(s).indexOf(a.dataset.area) !== -1; }));
		});
		hub.toggleAttribute('data-running', !!n.running);
		counts.replaceChildren.apply(counts, ['running', 'failed', 'stopped', 'passed', 'never'].filter(function (k) { return n[k]; }).map(function (k) {
			var c = el('span', '', n[k] + ' ' + NAMES[k].toLowerCase());
			c.dataset.state = k;
			return c;
		}));
		wire();
		if (open) { fill(); }
	}

	// The card floats over the map, so the server and its groups stay in sight.
	function fill() {
		var s = open, d = s.dataset, m = data[d.server] || { runs: [] };
		var top = el('div', 'gm-card-top'), names = el('div', 'min-w-0 flex-1');
		names.append(el('h2', 'gm-card-name', d.server), el('p', 'gm-card-sub', 'local' in d ? 'This machine' : d.address));
		var badge = el('span', 'gt-badge', NAMES[stateOf(s)]);
		badge.dataset.state = stateOf(s);
		var shut = el('button', 'gm-close', '×');
		shut.type = 'button';
		shut.setAttribute('aria-label', 'Close');
		shut.addEventListener('click', close);
		top.append(names, badge, shut);

		var facts = el('p', 'gm-card-facts');
		(d.groups ? d.groups.split('\n') : []).forEach(function (g) { facts.appendChild(el('span', 'tag tag-accent', g)); });
		(d.tags ? d.tags.split(', ') : []).concat(d.distro || []).forEach(function (t) { facts.appendChild(el('span', 'tag', t)); });

		var list = el('ul', 'gm-runs');
		m.runs.forEach(function (r) {
			var li = el('li'), a = el('a'), when = el('time');
			a.href = '/history/' + encodeURIComponent(r.id);
			a.dataset.state = r.state;
			when.setAttribute('data-utc', new Date(r.at).toISOString());
			when.setAttribute('data-fmt', 'short');
			when.textContent = window.gorunFormatTime(new Date(r.at), 'short');
			a.append(el('span', 'gm-run-title', r.title), when);
			a.setAttribute('aria-label', r.title + ', ' + NAMES[r.state].toLowerCase() + ', ' + when.textContent);
			li.appendChild(a);
			list.appendChild(li);
		});
		var acts = el('div', 'gm-acts');
		[['Run on it', d.run, 'btn-primary'], ['Edit', d.edit, 'btn-soft']].forEach(function (b) {
			var a = el('a', 'btn btn-sm ' + b[2], b[0]);
			a.href = b[1];
			acts.appendChild(a);
		});
		card.setAttribute('aria-label', d.server);
		card.replaceChildren(top, facts, m.runs.length ? list : el('p', 'gm-card-none', 'No runs on it yet.'), acts);
	}
	function show(s) {
		open = s;
		var mine = groupsOf(s);
		box.setAttribute('data-picking', '');
		servers.forEach(function (o) { o.setAttribute('aria-pressed', o === s ? 'true' : 'false'); });
		areas.forEach(function (a) { a.toggleAttribute('data-mine', mine.indexOf(a.dataset.area) !== -1); });
		fill();
		card.hidden = false;
		card.focus({ preventScroll: true });
		// a phone's card covers the bottom of the page: keep the server above it
		var gone = s.getBoundingClientRect().bottom - card.getBoundingClientRect().top;
		if (gone > -12 && card.offsetWidth > innerWidth * 0.8) { window.scrollBy({ top: gone + 24, behavior: 'smooth' }); }
	}
	function close() {
		if (!open) { return; }
		var s = open;
		open = null;
		card.hidden = true;
		box.removeAttribute('data-picking');
		servers.forEach(function (o) { o.setAttribute('aria-pressed', 'false'); });
		areas.forEach(function (a) { a.removeAttribute('data-mine'); });
		s.focus({ preventScroll: true });
	}
	document.addEventListener('click', function (ev) {
		if (card.contains(ev.target)) { return; }
		var b = ev.target.closest('.gm-server, .gm-also');
		var s = b && (b.dataset.goto ? servers.find(function (o) { return o.dataset.server === b.dataset.goto; }) : b);
		if (s && s !== open) { show(s); } else { close(); }
	});
	document.addEventListener('keydown', function (ev) { if (ev.key === 'Escape') { close(); } });

	if (find) {
		find.addEventListener('input', function () {
			var words = find.value.toLowerCase().split(/\s+/).filter(Boolean);
			box.toggleAttribute('data-finding', !!words.length);
			servers.forEach(function (s) { s.toggleAttribute('data-found', words.every(function (w) { return s.dataset.findIn.indexOf(w) !== -1; })); });
		});
	}

	function load() {
		if (document.hidden) { return; }
		fetch('/map/data', { credentials: 'same-origin' }).then(function (r) { return r.ok ? r.text() : ''; }).then(function (text) {
			if (!text || text === raw) { return; }
			raw = text;
			data = JSON.parse(text);
			paint();
		}, function () {});
	}
	paint();
	load();
	setInterval(load, 30000);
	document.addEventListener('visibilitychange', load);
	var going = 0;
	// while a run is going, follow it; and once more when the last one ends
	window.addEventListener('gorun:active', function (ev) { if (ev.detail.runs || going) { load(); } going = ev.detail.runs; });
	new ResizeObserver(wire).observe(world);
})();
