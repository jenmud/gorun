// The Stats page: loads /stats/data for the picked range and filters and draws its panels as SVG
// and HTML, with a shared crosshair, hover tooltips, legend toggles and drag to zoom.
(function () {
	'use strict';
	var root = document.getElementById('gs');
	if (!root) { return; }
	var tip = document.querySelector('[data-tooltip]');
	var FILTERS = ['server', 'task', 'who', 'trigger', 'title'];
	var COLORS = { passed: 'var(--s-pass)', failed: 'var(--s-fail)', check: 'var(--s-check)', running: 'var(--s-run)', stopped: 'var(--s-stop)' };
	var CAT = ['var(--c1)', 'var(--c2)', 'var(--c3)', 'var(--c4)', 'var(--c5)', 'var(--c6)', 'var(--c7)', 'var(--c8)'];

	var params = new URLSearchParams(location.search);
	var state = { range: params.get('range') || '7d', from: params.get('from'), to: params.get('to'), filters: {}, hidden: {}, sort: {} };
	FILTERS.forEach(function (k) { state.filters[k] = params.get(k) || ''; });
	var data = null, timer = null, charts = [];

	// ---- formatting

	function esc(s) {
		return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]; });
	}
	function dur(ms) {
		if (ms == null) { return '–'; }
		if (ms < 1000) { return Math.round(ms) + 'ms'; }
		var s = ms / 1000;
		if (s < 60) { return (s < 10 ? s.toFixed(1) : Math.round(s)) + 's'; }
		var m = Math.floor(s / 60), r = Math.round(s % 60);
		if (m < 60) { return m + 'm' + (r ? ' ' + r + 's' : ''); }
		var h = Math.floor(m / 60);
		return h + 'h' + (m % 60 ? ' ' + (m % 60) + 'm' : '');
	}
	function num(n) { return n == null ? '–' : n >= 10000 ? (n / 1000).toFixed(n >= 100000 ? 0 : 1) + 'k' : String(Math.round(n * 10) / 10); }
	function pct(n) { return n == null ? '–' : (n >= 99.95 || n === 0 ? Math.round(n) : n.toFixed(1)) + '%'; }
	// zone is the time zone picked in the header (the browser's by default); every time shows in it.
	function zone() {
		try { return window.gorunZone ? window.gorunZone() : undefined; } catch (e) { return undefined; }
	}
	// offset is the zone's minutes east of UTC now, for a server that can't read the zone's name.
	function offset(z) {
		var now = new Date();
		now.setSeconds(0, 0); // the parts below have no seconds
		try {
			var p = {};
			new Intl.DateTimeFormat('en-US', { timeZone: z, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric' })
				.formatToParts(now).forEach(function (x) { p[x.type] = +x.value; });
			return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute) - now.getTime()) / 60000);
		} catch (e) { return -now.getTimezoneOffset(); }
	}
	function when(ms, step) {
		var d = new Date(ms), z = zone();
		if (step >= 86400000) { return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: z }); }
		var hm = d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', timeZone: z });
		if (data && data.to - data.from > 86400000) { return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: z }) + ' ' + hm; }
		return hm;
	}
	function ago(ms) {
		if (!ms) { return '–'; }
		var s = (Date.now() - ms) / 1000;
		if (s < 60) { return 'just now'; }
		if (s < 3600) { return Math.round(s / 60) + 'm ago'; }
		if (s < 86400) { return Math.round(s / 3600) + 'h ago'; }
		return Math.round(s / 86400) + 'd ago';
	}
	// niceDur rounds a duration in ms up to a step that divides into four readable ticks.
	function niceDur(max) {
		var steps = [250, 500, 1e3, 2e3, 5e3, 1e4, 15e3, 3e4, 6e4, 12e4, 3e5, 6e5, 9e5, 18e5, 36e5, 72e5, 216e5, 432e5, 864e5];
		for (var i = 0; i < steps.length; i++) { if (steps[i] * 4 >= max) { return steps[i] * 4; } }
		return nice(max);
	}
	function nice(max) {
		if (max <= 0) { return 1; }
		var p = Math.pow(10, Math.floor(Math.log10(max))), f = max / p;
		return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p;
	}

	// ---- tooltip

	function showTip(html, ev) {
		tip.innerHTML = html;
		tip.hidden = false;
		var w = tip.offsetWidth, h = tip.offsetHeight;
		var x = ev.clientX + 14, y = ev.clientY + 14;
		if (x + w > innerWidth - 8) { x = ev.clientX - w - 14; }
		if (y + h > innerHeight - 8) { y = ev.clientY - h - 14; }
		tip.style.left = Math.max(8, x) + 'px';
		tip.style.top = Math.max(8, y) + 'px';
	}
	function hideTip() { tip.hidden = true; }
	// On a phone a tap shows a chart's numbers (the browser sends it as a mouse move), but there is
	// no mouse to leave the chart, so a tap outside a chart or a scroll hides them again.
	function dismiss(ev) {
		if (tip.hidden || (ev.type === 'touchstart' && ev.target.closest && ev.target.closest('#gs svg, #gs [data-tip]'))) { return; }
		charts.forEach(function (o) { o.cross(null); });
		hideTip();
	}
	document.addEventListener('touchstart', dismiss, { passive: true });
	window.addEventListener('scroll', dismiss, { passive: true });
	function hover(el, html) {
		el.setAttribute('data-tip', '');
		el.addEventListener('mousemove', function (ev) { showTip(typeof html === 'function' ? html() : html, ev); });
		el.addEventListener('mouseleave', hideTip);
	}
	function row(color, label, value) {
		return '<div class="row"><span>' + (color ? '<i class="gs-sw" style="background:' + color + '"></i> ' : '') + esc(label) + '</span><span>' + esc(value) + '</span></div>';
	}

	// ---- loading

	function query() {
		var q = new URLSearchParams();
		if (state.from && state.to) { q.set('from', state.from); q.set('to', state.to); } else { q.set('range', state.range); }
		FILTERS.forEach(function (k) { if (state.filters[k]) { q.set(k, state.filters[k]); } });
		return q;
	}
	function load() {
		var q = query();
		history.replaceState(null, '', location.pathname + '?' + q.toString());
		var z = zone();
		q.set('tz', String(z ? offset(z) : -new Date().getTimezoneOffset()));
		if (z) { q.set('zone', z); }
		fetch('/stats/data?' + q.toString(), { credentials: 'same-origin', cache: 'no-store' })
			.then(function (r) { if (!r.ok) { throw new Error(r.status + ''); } return r.json(); })
			.then(function (d) { data = d; draw(); })
			.catch(function () { root.querySelector('[data-updated]').textContent = 'could not load'; });
	}
	function schedule() {
		clearInterval(timer);
		var s = +root.querySelector('[data-refresh]').value;
		if (s > 0) { timer = setInterval(function () { if (!document.hidden) { load(); } }, s * 1000); }
	}

	// ---- toolbar

	root.querySelectorAll('[data-range]').forEach(function (b) {
		b.addEventListener('click', function () { state.range = b.dataset.range; state.from = state.to = null; load(); });
	});
	root.querySelector('[data-zoom-out]').addEventListener('click', function () { state.from = state.to = null; load(); });
	root.querySelectorAll('[data-filter-key]').forEach(function (sel) {
		sel.addEventListener('change', function () { state.filters[sel.dataset.filterKey] = sel.value; load(); });
	});
	root.querySelector('[data-clear-filters]').addEventListener('click', function () {
		FILTERS.forEach(function (k) { state.filters[k] = ''; });
		load();
	});
	root.querySelector('[data-refresh]').addEventListener('change', schedule);
	root.querySelector('[data-reload]').addEventListener('click', load);
	// a new time zone in the header moves the day buckets and the heatmap, so fetch again
	window.addEventListener('gorun:timezone', load);
	function setFilter(k, v) { state.filters[k] = state.filters[k] === v ? '' : v; load(); }

	function drawToolbar() {
		var zoomed = !!(state.from && state.to);
		root.querySelectorAll('[data-range]').forEach(function (b) { b.setAttribute('aria-pressed', String(!zoomed && b.dataset.range === state.range)); });
		var z = root.querySelector('[data-zoom]');
		z.classList.toggle('hidden', !zoomed);
		z.classList.toggle('flex', zoomed);
		if (zoomed) { root.querySelector('[data-zoom-text]').textContent = when(+state.from, 0) + ' → ' + when(+state.to, 0); }
		var any = false;
		root.querySelectorAll('[data-filter-key]').forEach(function (sel) {
			var k = sel.dataset.filterKey, opts = (data.options[k === 'who' ? 'who' : k + 's'] || []).slice();
			if (state.filters[k] && opts.indexOf(state.filters[k]) === -1) { opts.unshift(state.filters[k]); }
			sel.replaceChildren(new Option('all', ''));
			opts.forEach(function (o) { sel.appendChild(new Option(o, o, false, o === state.filters[k])); });
			sel.value = state.filters[k];
			if (state.filters[k]) { any = true; }
		});
		var c = root.querySelector('[data-clear-filters]');
		c.classList.toggle('hidden', !any);
		root.querySelector('[data-updated]').textContent = 'updated ' + new Date().toLocaleTimeString(undefined, { timeZone: zone() });
	}

	// ---- panels

	function panel(id) { return root.querySelector('[data-panel="' + id + '"]'); }
	function body(id) { return panel(id).querySelector('[data-body]'); }
	function note(id, text) { panel(id).querySelector('[data-panel-note]').textContent = text || ''; }
	function empty(el, text) { el.innerHTML = '<p class="gs-empty">' + esc(text || 'No runs in this range.') + '</p>'; }

	function kpis() {
		var k = data.kpi, p = data.prev, el = root.querySelector('[data-kpis]');
		function delta(cur, prev, good, fmt) {
			if (cur == null || prev == null || (prev === 0 && cur === 0)) { return '<span title="Nothing to compare with in the period before">– vs before</span>'; }
			var diff = cur - prev;
			if (Math.abs(diff) < 1e-9) { return 'same as before'; }
			var cls = (diff > 0) === good ? 'up' : 'down';
			return '<span title="Compared with the same length of time just before: ' + esc(fmt(prev)) + '"><span class="' + cls + '">' + (diff > 0 ? '▲ ' : '▼ ') + fmt(Math.abs(diff)) + '</span> vs before</span>';
		}
		var s = data.series;
		var tiles = [
			['Runs', num(k.runs), delta(k.runs, p.runs, true, num), s.passed.map(function (v, i) { return v + s.failed[i] + s.check[i] + s.running[i] + s.stopped[i]; }), 'var(--c1)'],
			['Success', pct(k.successRate), delta(k.successRate, p.successRate, true, function (v) { return v.toFixed(1) + ' pts'; }), s.successRate, 'var(--s-pass)'],
			['Failed runs', num(k.failed), delta(k.failed, p.failed, false, num), s.failed, 'var(--s-fail)'],
			['Median run', dur(k.p50), delta(k.p50, p.p50, false, dur), s.p50, 'var(--c7)'],
			['Slowest 5%', dur(k.p95), delta(k.p95, p.p95, false, dur), s.p95, 'var(--c2)'],
			['Tasks run', num(k.tasks), (k.tasks ? pct(k.tasksFailed * 100 / k.tasks) + ' failed · ' + num(k.changed) + ' changed' : 'none'), s.taskDone.map(function (v, i) { return v + s.taskSame[i] + s.taskFailed[i] + s.taskSkipped[i]; }), 'var(--c3)'],
			['Servers', num(k.servers), dur(k.taskTime) + ' of task time', null, null],
			['People', num(k.people), k.running ? k.running + ' running now' : (k.stopped ? k.stopped + ' stopped reporting' : 'who started runs'), null, null],
		];
		el.innerHTML = tiles.map(function (t, i) {
			return '<div class="gs-kpi" data-kpi="' + i + '"><div class="l">' + t[0] + '</div><div class="v">' + t[1] + '</div><div class="d">' + t[2] + '</div>' +
				(t[3] ? spark(t[3], t[4], 28) : '<div style="height:28px"></div>') + '</div>';
		}).join('');
	}

	// spark is a tiny line of values, gaps where a value is null.
	function spark(vals, color, h) {
		var w = 120, max = 0;
		vals.forEach(function (v) { if (v != null && v > max) { max = v; } });
		if (!max) { return '<svg viewBox="0 0 120 ' + h + '" preserveAspectRatio="none" style="height:' + h + 'px;margin-top:4px"><line x1="0" x2="120" y1="' + (h - 1) + '" y2="' + (h - 1) + '" stroke="var(--grid)"/></svg>'; }
		var d = '', pen = false;
		vals.forEach(function (v, i) {
			if (v == null) { pen = false; return; }
			var x = vals.length > 1 ? i * w / (vals.length - 1) : w / 2, y = h - 2 - (v / max) * (h - 4);
			d += (pen ? 'L' : 'M') + x.toFixed(1) + ' ' + y.toFixed(1);
			pen = true;
		});
		return '<svg viewBox="0 0 120 ' + h + '" preserveAspectRatio="none" style="height:' + h + 'px;margin-top:4px"><path d="' + d + '" fill="none" stroke="' + color + '" stroke-width="1.5" vector-effect="non-scaling-stroke" stroke-linejoin="round"/></svg>';
	}

	// timeChart draws bars (stacked) or lines over the buckets, with a legend, crosshair and zoom.
	function timeChart(id, series, opt) {
		var el = body(id), s = data.series, n = s.t.length;
		var hidden = state.hidden[id] || (state.hidden[id] = {});
		var shown = series.filter(function (x) { return !hidden[x.key]; });
		var total = 0;
		series.forEach(function (x) { x.values.forEach(function (v) { if (v) { total += v; } }); });
		if (!total) { empty(el, opt.empty); charts = charts.filter(function (c) { return c.id !== id; }); return; }

		var W = Math.max(el.clientWidth, 200), H = 190, L = 44, R = 8, T = 8, B = 22, pw = W - L - R, ph = H - T - B;
		var max = 0;
		for (var i = 0; i < n; i++) {
			var stack = 0;
			shown.forEach(function (x) {
				var v = x.values[i] || 0;
				if (x.kind === 'bar') { stack += v; } else if (v > max) { max = v; }
			});
			if (stack > max) { max = stack; }
		}
		max = opt.max || (opt.dur ? niceDur(max * 1.05) : nice(max * 1.05));
		var bw = pw / n;
		function X(i) { return L + i * bw; }
		function Y(v) { return T + ph - (v / max) * ph; }

		var svg = '<svg viewBox="0 0 ' + W + ' ' + H + '" style="height:' + H + 'px" role="img" aria-label="' + esc(opt.label) + '">';
		for (var g = 0; g <= 4; g++) {
			var gv = max * g / 4, gy = Y(gv);
			svg += '<line x1="' + L + '" x2="' + (W - R) + '" y1="' + gy + '" y2="' + gy + '" stroke="var(--grid)"/>';
			svg += '<text x="' + (L - 6) + '" y="' + (gy + 3) + '" text-anchor="end">' + esc(opt.fmt(gv)) + '</text>';
		}
		var every = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(pw / 90))));
		for (var t = 0; t < n; t += every) {
			svg += '<text x="' + (X(t) + bw / 2) + '" y="' + (H - 6) + '" text-anchor="middle">' + esc(when(s.t[t], data.step)) + '</text>';
		}
		// bars stack from the baseline; a 2px gap keeps neighbours apart
		var base = new Array(n).fill(0);
		shown.filter(function (x) { return x.kind === 'bar'; }).forEach(function (x) {
			for (var i = 0; i < n; i++) {
				var v = x.values[i] || 0;
				if (!v) { continue; }
				var y0 = Y(base[i]), y1 = Y(base[i] + v), h = Math.max(1, y0 - y1 - (base[i] ? 1 : 0));
				svg += '<rect x="' + (X(i) + 1).toFixed(1) + '" y="' + y1.toFixed(1) + '" width="' + Math.max(1, bw - 2).toFixed(1) + '" height="' + h.toFixed(1) + '" rx="' + Math.min(2, bw / 4) + '" fill="' + x.color + '"/>';
				base[i] += v;
			}
		});
		shown.filter(function (x) { return x.kind === 'line'; }).forEach(function (x) {
			var d = '', pen = false, dots = '';
			for (var i = 0; i < n; i++) {
				var v = x.values[i];
				if (v == null) { pen = false; continue; }
				var px = X(i) + bw / 2, py = Y(v);
				d += (pen ? 'L' : 'M') + px.toFixed(1) + ' ' + py.toFixed(1);
				// a lone point between gaps still shows
				if (!pen && (i + 1 >= n || x.values[i + 1] == null)) { dots += '<circle cx="' + px + '" cy="' + py + '" r="2.5" fill="' + x.color + '"/>'; }
				pen = true;
			}
			svg += '<path d="' + d + '" fill="none" stroke="' + x.color + '" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"' + (x.dash ? ' stroke-dasharray="4 3"' : '') + '/>' + dots;
		});
		svg += '<line data-cross x1="0" x2="0" y1="' + T + '" y2="' + (T + ph) + '" stroke="var(--axis)" stroke-dasharray="3 3" visibility="hidden"/>';
		svg += '<rect data-sel class="gs-sel" x="0" y="' + T + '" width="0" height="' + ph + '" visibility="hidden"/>';
		svg += '<rect data-hit x="' + L + '" y="' + T + '" width="' + pw + '" height="' + ph + '" fill="transparent" style="cursor:crosshair"/>';
		svg += '</svg>';

		var legend = series.length > 1 ? '<div class="gs-legend">' + series.map(function (x) {
			return '<button type="button" data-key="' + x.key + '" aria-pressed="' + !hidden[x.key] + '"><i class="gs-sw" style="background:' + x.color + '"></i>' + esc(x.name) + '</button>';
		}).join('') + '</div>' : '';
		el.innerHTML = '<div class="gs-chart">' + svg + '</div>' + legend;
		el.querySelectorAll('.gs-legend button').forEach(function (b) {
			b.addEventListener('click', function () { hidden[b.dataset.key] = !hidden[b.dataset.key]; draw(); });
		});

		var svgEl = el.querySelector('svg'), hit = el.querySelector('[data-hit]'), sel = el.querySelector('[data-sel]');
		function idx(ev) {
			var r = svgEl.getBoundingClientRect(), x = (ev.clientX - r.left) * W / r.width;
			return Math.min(n - 1, Math.max(0, Math.floor((x - L) / bw)));
		}
		var c = { id: id, cross: function (i) {
			var line = el.querySelector('[data-cross]');
			if (i == null) { line.setAttribute('visibility', 'hidden'); return; }
			var x = X(i) + bw / 2;
			line.setAttribute('x1', x); line.setAttribute('x2', x); line.setAttribute('visibility', 'visible');
		} };
		charts = charts.filter(function (o) { return o.id !== id; }).concat([c]);
		var drag = null;
		hit.addEventListener('mousedown', function (ev) { drag = idx(ev); ev.preventDefault(); });
		hit.addEventListener('mousemove', function (ev) {
			var i = idx(ev);
			charts.forEach(function (o) { o.cross(i); }); // a shared crosshair, as in Grafana
			if (drag != null) {
				var a = Math.min(drag, i), b = Math.max(drag, i);
				sel.setAttribute('x', X(a)); sel.setAttribute('width', (b - a + 1) * bw); sel.setAttribute('visibility', 'visible');
			}
			var html = '<b>' + esc(when(s.t[i], data.step)) + (data.step < 86400000 ? ' – ' + esc(when(s.t[i] + data.step, data.step)) : '') + '</b>';
			series.forEach(function (x) { if (!hidden[x.key]) { html += row(x.color, x.name, opt.fmt(x.values[i] == null ? null : x.values[i], true)); } });
			if (opt.extra) { html += opt.extra(i); }
			showTip(html, ev);
		});
		hit.addEventListener('mouseleave', function () { charts.forEach(function (o) { o.cross(null); }); hideTip(); });
		function finish(ev) {
			if (drag == null) { return; }
			var a = Math.min(drag, idx(ev)), b = Math.max(drag, idx(ev));
			drag = null;
			sel.setAttribute('visibility', 'hidden');
			if (b > a) { // a drag, not a click
				state.from = String(s.t[a]);
				state.to = String(Math.min(s.t[b] + data.step, data.to));
				hideTip();
				load();
			}
		}
		hit.addEventListener('mouseup', finish);
		hit.addEventListener('mouseleave', function () { drag = null; sel.setAttribute('visibility', 'hidden'); });
	}

	// bars draws a ranked list, each bar split into coloured parts.
	function bars(id, items, opt) {
		var el = body(id);
		if (!items.length) { empty(el, opt.empty); return; }
		var max = Math.max.apply(null, items.map(function (x) { return x.total; })) || 1;
		el.innerHTML = '<div class="gs-bars">' + items.map(function (x, i) {
			return '<div class="gs-bar" data-i="' + i + '"><span class="n">' + esc(x.name) + '</span><span class="gs-track" style="width:' + Math.max(2, x.total * 100 / max) + '%">' +
				x.parts.filter(function (p) { return p[0] > 0; }).map(function (p) { return '<span style="flex:' + p[0] + ';background:' + p[1] + '"></span>'; }).join('') +
				'</span><span class="c">' + esc(x.label) + '</span></div>';
		}).join('') + '</div>' + (opt.legend ? '<div class="gs-legend">' + opt.legend.map(function (l) { return '<span class="flex items-center gap-1"><i class="gs-sw" style="background:' + l[1] + '"></i>' + esc(l[0]) + '</span>'; }).join('') + '</div>' : '');
		el.querySelectorAll('.gs-bar').forEach(function (b) {
			var x = items[+b.dataset.i];
			hover(b, x.tip);
			if (x.click) { b.addEventListener('click', function () { hideTip(); x.click(); }); }
		});
	}

	function groupBars(id, groups, key, emptyText) {
		bars(id, groups.map(function (g) {
			var ok = g.runs - g.failed;
			return {
				name: g.name, total: g.runs, label: g.runs + (g.failed ? ' · ' + g.failed + ' failed' : ''),
				parts: [[ok, 'var(--c1)'], [g.failed, 'var(--s-fail)']],
				tip: '<b>' + esc(g.name) + '</b>' + row('', 'Runs', g.runs) + row('var(--s-fail)', 'Failed', g.failed + ' (' + pct(g.failed * 100 / g.runs) + ')') +
					row('', 'Average run', dur(g.avg)) + row('', 'Last run', ago(g.last)) + (key ? '<div class="gs-dim" style="margin-top:4px">Click to filter</div>' : ''),
				click: key ? function () { setFilter(key, g.name); } : null,
			};
		}), { empty: emptyText, legend: [['ok', 'var(--c1)'], ['failed', 'var(--s-fail)']] });
	}

	function heatmap() {
		var el = body('heatmap'), h = data.heatmap, max = 0;
		h.forEach(function (r) { r.forEach(function (v) { if (v > max) { max = v; } }); });
		if (!max) { empty(el); return; }
		var days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'], order = [1, 2, 3, 4, 5, 6, 0];
		var W = Math.max(el.clientWidth, 200), L = 30, cw = (W - L) / 24, ch = 18, H = ch * 7 + 16;
		var svg = '<svg viewBox="0 0 ' + W + ' ' + H + '" style="height:' + H + 'px" role="img" aria-label="Runs by weekday and hour">';
		order.forEach(function (d, r) {
			svg += '<text x="0" y="' + (r * ch + 13) + '">' + days[d] + '</text>';
			for (var hr = 0; hr < 24; hr++) {
				var v = h[d][hr], a = v ? 0.25 + 0.75 * v / max : 0;
				svg += '<rect data-d="' + d + '" data-h="' + hr + '" x="' + (L + hr * cw + 1).toFixed(1) + '" y="' + (r * ch + 1) + '" width="' + (cw - 2).toFixed(1) + '" height="' + (ch - 2) + '" rx="2" fill="' + (v ? 'rgba(51,140,237,' + a.toFixed(2) + ')' : 'var(--grid)') + '"/>';
			}
		});
		[0, 6, 12, 18].forEach(function (hr) { svg += '<text x="' + (L + hr * cw) + '" y="' + (H - 2) + '">' + String(hr).padStart(2, '0') + ':00</text>'; });
		el.innerHTML = svg + '</svg>';
		el.querySelectorAll('rect[data-d]').forEach(function (r) {
			var d = +r.dataset.d, hr = +r.dataset.h;
			hover(r, '<b>' + days[d] + ' ' + String(hr).padStart(2, '0') + ':00–' + String(hr + 1).padStart(2, '0') + ':00</b>' + row('', 'Runs', h[d][hr]));
		});
	}

	// table draws sortable rows; cols are [key, label, cell(row) html, sort value(row), class].
	function table(id, rows, cols, opt) {
		var el = body(id);
		if (!rows.length) { empty(el, opt.empty); return; }
		var st = state.sort[id] || (state.sort[id] = { col: opt.sort || null, desc: true });
		var sorted = rows.slice();
		var col = cols.filter(function (c) { return c[0] === st.col; })[0];
		if (col) {
			sorted.sort(function (a, b) {
				var x = col[3](a), y = col[3](b);
				if (x == null) { x = -Infinity; } if (y == null) { y = -Infinity; }
				var r = typeof x === 'string' ? x.localeCompare(y) : x - y;
				return st.desc ? -r : r;
			});
		}
		var limit = opt.limit || 50;
		var html = '<div style="overflow-x:auto"><table class="gs-table"><thead><tr>' + cols.map(function (c) {
			return '<th data-col="' + c[0] + '" class="' + (c[4] || '') + '"' + (c[0] === st.col ? ' aria-sort="' + (st.desc ? 'descending' : 'ascending') + '"' : '') + '>' + esc(c[1]) + (c[0] === st.col ? (st.desc ? ' ↓' : ' ↑') : '') + '</th>';
		}).join('') + '</tr></thead><tbody>' + sorted.slice(0, limit).map(function (r, i) {
			return '<tr data-i="' + i + '">' + cols.map(function (c) { return '<td class="' + (c[4] || '') + '">' + c[2](r) + '</td>'; }).join('') + '</tr>';
		}).join('') + '</tbody></table></div>';
		if (sorted.length > limit) { html += '<p class="gs-dim" style="font-size:.75rem;margin-top:.5rem">Showing ' + limit + ' of ' + sorted.length + '. Filter to see the rest.</p>'; }
		el.innerHTML = html;
		el.querySelectorAll('th').forEach(function (th) {
			th.addEventListener('click', function () {
				if (st.col === th.dataset.col) { st.desc = !st.desc; } else { st.col = th.dataset.col; st.desc = true; }
				draw();
			});
		});
		el.querySelectorAll('tbody tr').forEach(function (tr) {
			tr.addEventListener('click', function (ev) {
				if (ev.target.closest('a')) { return; }
				opt.click(sorted[+tr.dataset.i]);
			});
		});
	}

	function servers() {
		note('servers', data.servers.length ? data.servers.length + ' servers' : '');
		table('servers', data.servers, [
			['name', 'Server', function (r) { return '<span class="name">' + esc(r.name) + '</span>' + (r.address ? ' <span class="gs-dim">' + esc(r.address) + '</span>' : ''); }, function (r) { return r.name; }],
			['runs', 'Runs', function (r) { return r.runs; }, function (r) { return r.runs; }, 'num'],
			['tasks', 'Tasks', function (r) { return r.tasks; }, function (r) { return r.tasks; }, 'num'],
			['failed', 'Failed', function (r) { return '<span class="' + (r.failed ? 'gs-bad' : 'gs-dim') + '">' + r.failed + (r.tasks ? ' (' + pct(r.failed * 100 / r.tasks) + ')' : '') + '</span>'; }, function (r) { return r.failed; }, 'num'],
			['unreachable', 'Could not run', function (r) { return '<span class="' + (r.unreachable ? 'gs-bad' : 'gs-dim') + '">' + r.unreachable + '</span>'; }, function (r) { return r.unreachable; }, 'num'],
			['avg', 'Avg task', function (r) { return dur(r.avg); }, function (r) { return r.avg; }, 'num'],
			['p95', 'p95 task', function (r) { return dur(r.p95); }, function (r) { return r.p95; }, 'num'],
			['busy', 'Task time', function (r) { return dur(r.busy); }, function (r) { return r.busy; }, 'num'],
			['last', 'Last run', function (r) { return ago(r.last); }, function (r) { return r.last; }, 'num'],
			['spark', 'Failures', function (r) { return '<div style="width:110px">' + spark(r.spark, 'var(--s-fail)', 20) + '</div>'; }, function (r) { return r.failed; }],
		], { empty: 'No servers ran tasks in this range.', click: function (r) { setFilter('server', r.name); } });
	}

	function tasks() {
		note('tasklist', data.tasks.length ? data.tasks.length + ' tasks' : '');
		table('tasklist', data.tasks, [
			['name', 'Task', function (r) { return '<span class="name">' + (r.link ? '<a href="/tasks#task-' + encodeURIComponent(r.name) + '" title="Open its card">' + esc(r.name) + '</a>' : esc(r.name)) + '</span>'; }, function (r) { return r.name; }],
			['runs', 'Ran', function (r) { return r.runs; }, function (r) { return r.runs; }, 'num'],
			['servers', 'Servers', function (r) { return r.servers; }, function (r) { return r.servers; }, 'num'],
			['failed', 'Failed', function (r) { return '<span class="' + (r.failed ? 'gs-bad' : 'gs-dim') + '">' + r.failed + (r.runs ? ' (' + pct(r.failed * 100 / r.runs) + ')' : '') + '</span>'; }, function (r) { return r.failed; }, 'num'],
			['exit', 'Usual exit', function (r) { return r.exit ? '<span class="gs-bad">' + esc(r.exit) + '</span>' : '<span class="gs-dim">–</span>'; }, function (r) { return r.exit ? +r.exit : null; }, 'num'],
			['done', 'Changed', function (r) { return r.done; }, function (r) { return r.done; }, 'num'],
			['unchanged', 'In place', function (r) { return r.unchanged; }, function (r) { return r.unchanged; }, 'num'],
			['avg', 'Avg', function (r) { return dur(r.avg); }, function (r) { return r.avg; }, 'num'],
			['p95', 'p95', function (r) { return dur(r.p95); }, function (r) { return r.p95; }, 'num'],
			['max', 'Max', function (r) { return dur(r.max); }, function (r) { return r.max; }, 'num'],
			['spark', 'Trend', function (r) { return '<div style="width:110px">' + spark(r.spark, 'var(--c7)', 20) + '</div>'; }, function (r) { return r.avg; }],
		], { empty: 'No tasks ran in this range.', click: function (r) { setFilter('task', r.name); } });
	}

	function failures() {
		var el = body('failures');
		if (!data.failures.length) { empty(el, 'Nothing failed in this range.'); return; }
		el.innerHTML = '<div class="gs-list">' + data.failures.map(function (f) {
			var what = f.task ? esc(f.task) + ' <span class="gs-dim">on</span> ' + esc(f.server) : esc(f.server) + ' <span class="gs-dim">could not run</span>';
			return '<a href="/history/' + encodeURIComponent(f.run) + '" title="' + esc(f.reason || ('exit ' + f.exit)) + '"><span class="gs-bad">✗</span><span class="t"><span class="name" style="font-family:ui-monospace,monospace">' + what + '</span> <span class="m">' + esc(f.title) + ' · ' + esc(f.who) + '</span></span><span class="m">' + (f.task ? 'exit ' + f.exit + ' · ' : '') + ago(f.at) + '</span></a>';
		}).join('') + '</div>';
	}

	function slowest() {
		var el = body('slowest');
		if (!data.slowest.length) { empty(el, 'No finished runs in this range.'); return; }
		var max = data.slowest[0].duration || 1;
		el.innerHTML = '<div class="gs-bars">' + data.slowest.map(function (r, i) {
			return '<a class="gs-bar" data-i="' + i + '" href="/history/' + encodeURIComponent(r.id) + '"><span class="n">' + esc(r.title || r.id) + '</span><span class="gs-track" style="width:' + Math.max(2, r.duration * 100 / max) + '%"><span style="flex:1;background:' + (COLORS[r.state] || 'var(--c1)') + '"></span></span><span class="c">' + dur(r.duration) + '</span></a>';
		}).join('') + '</div>';
		el.querySelectorAll('.gs-bar').forEach(function (b) {
			var r = data.slowest[+b.dataset.i];
			hover(b, '<b>' + esc(r.title) + '</b>' + row(COLORS[r.state], 'State', r.state) + row('', 'Took', dur(r.duration)) + row('', 'Started', new Date(r.at).toLocaleString(undefined, { timeZone: zone() })) + row('', 'By', r.who) + '<div class="gs-dim" style="margin-top:4px">Click to open the run</div>');
		});
	}

	function draw() {
		if (!data) { return; }
		drawToolbar();
		kpis();
		var s = data.series;
		var count = function (v, tipMode) { return v == null ? '–' : tipMode ? String(v) : num(v); };
		timeChart('runs', [
			{ key: 'passed', name: 'passed', color: COLORS.passed, values: s.passed, kind: 'bar' },
			{ key: 'failed', name: 'failed', color: COLORS.failed, values: s.failed, kind: 'bar' },
			{ key: 'check', name: 'check only', color: COLORS.check, values: s.check, kind: 'bar' },
			{ key: 'running', name: 'running', color: COLORS.running, values: s.running, kind: 'bar' },
			{ key: 'stopped', name: 'stopped reporting', color: COLORS.stopped, values: s.stopped, kind: 'bar' },
		], { label: 'Runs over time', fmt: count, empty: 'No runs in this range.' });
		timeChart('duration', [
			{ key: 'p50', name: 'median', color: 'var(--c7)', values: s.p50, kind: 'line' },
			{ key: 'p95', name: 'slowest 5%', color: 'var(--c2)', values: s.p95, kind: 'line', dash: true },
		], { label: 'Run duration over time', dur: true, fmt: function (v) { return dur(v); }, empty: 'No finished runs in this range.' });
		timeChart('success', [
			{ key: 'rate', name: 'success rate', color: 'var(--s-pass)', values: s.successRate, kind: 'line' },
		], { label: 'Success rate over time', max: 100, fmt: function (v) { return pct(v); }, empty: 'No finished runs in this range.',
			extra: function (i) { var d = s.passed[i] + s.failed[i] + s.check[i]; return d ? row('', 'Finished runs', d) : ''; } });
		timeChart('tasks', [
			{ key: 'done', name: 'changed', color: 'var(--c1)', values: s.taskDone, kind: 'bar' },
			{ key: 'same', name: 'already in place', color: 'var(--c3)', values: s.taskSame, kind: 'bar' },
			{ key: 'failed', name: 'failed', color: COLORS.failed, values: s.taskFailed, kind: 'bar' },
			{ key: 'skipped', name: 'skipped', color: 'var(--s-warn)', values: s.taskSkipped, kind: 'bar' },
		], { label: 'Task outcomes over time', fmt: count, empty: 'No tasks ran in this range.' });
		groupBars('who', data.who, 'who', 'Nobody ran anything in this range.');
		groupBars('triggers', data.triggers, 'trigger', 'No runs in this range.');
		heatmap();
		servers();
		tasks();
		failures();
		slowest();
		groupBars('titles', data.titles, 'title', 'No runs in this range.');
		groupBars('schedules', data.schedules, null, 'No scheduled runs in this range.');
		note('failures', data.failures.length ? data.failures.length + (data.failures.length === 25 ? '+' : '') : '');
	}

	var resize;
	new ResizeObserver(function () { clearTimeout(resize); resize = setTimeout(draw, 100); }).observe(root);
	root.querySelector('[data-refresh]').value = params.get('refresh') || '30';
	load();
	schedule();
})();
