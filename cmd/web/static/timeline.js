// History's timeline: the line in the middle stays where it is and the runs slide under it. The run
// under the line is described below it. Time isn't drawn to scale: long quiet stretches are
// squeezed, and long runs too, so a night of nothing takes a finger's width.
(function () {
	var box = document.getElementById('timeline');
	if (!box) { return; }
	var roll = box.querySelector('.gt-roll'), track = box.querySelector('.gt-track');
	var clock = box.querySelector('.gt-clock'), about = box.querySelector('.gt-about');
	var LANE = 26, TOP = 30, LANES = 5, SMALLEST = 18, NAMED = 92, SEC = 1000, MIN = 60 * SEC, HOUR = 60 * MIN, DAY = 24 * HOUR;
	var NAMES = { passed: 'Passed', failed: 'Failed', check: 'Dry run', running: 'Going', stopped: 'Stopped', coming: 'Scheduled' };
	var items = [], points = [], marks = [], width = 0, picked = null, skew = 0, drawn = new Map(), raw = '';
	var still = window.matchMedia('(prefers-reduced-motion: reduce)');

	function now() { return Date.now() + skew; } // by the server's clock, as the runs' times are
	function el(tag, cls, text) {
		var e = document.createElement(tag);
		if (cls) { e.className = cls; }
		if (text !== undefined) { e.textContent = text; }
		return e;
	}
	function plural(n, word) { return n + ' ' + word + (n === 1 ? '' : 's'); }
	function took(ms) {
		var s = Math.round(ms / SEC);
		if (ms < 10 * SEC) { return (ms / SEC).toFixed(1) + 's'; }
		if (s < 60) { return s + 's'; }
		if (s < 3600) { return Math.floor(s / 60) + 'm ' + (s % 60) + 's'; }
		return Math.floor(s / 3600) + 'h ' + Math.floor(s % 3600 / 60) + 'm';
	}
	function dayOf(ms) { return window.gorunFormatTime(new Date(ms), 'datetime').slice(0, 10); }
	function dayName(ms) { return window.gorunFormatTime(new Date(ms), 'short').replace(/ \d\d:\d\d$/, ''); }

	// lay places every run. Walking through each start and end in order keeps the runs' order and
	// overlaps true, whatever each stretch between two of them is squeezed to.
	function lay() {
		var at = now(), stops = [];
		items.forEach(function (it) {
			it.end = it.state === 'running' ? Math.max(at, it.at) : it.at + (it.took || 0);
			stops.push({ t: it.at, it: it, order: 1 }, { t: it.end, it: it, order: it.end === it.at ? 2 : 0 });
		});
		stops.push({ t: at, now: true, order: 1.5 });
		stops.sort(function (a, b) { return a.t - b.t || a.order - b.order; });
		var x = 0, last = null, going = 0, day = '', named = -1e9, lanes = [], started = 0;
		points = [];
		marks = [];
		stops.forEach(function (s) {
			var gap = last === null ? 0 : s.t - last, from = x;
			if (going) { x += Math.min(420, 6 * Math.sqrt(gap / SEC)); }
			else if (last !== null) { x += Math.min(110, 8 + 5 * Math.sqrt(gap / MIN)); }
			if (!going && gap >= 2 * DAY && s.t <= at) {
				x = Math.max(x, from + 104);
				marks.push({ x: (from + x) / 2, text: Math.floor(gap / DAY) + ' days quiet', cls: 'gt-quiet' });
			}
			if (s.now) {
				x += 6;
				marks.push({ x: x, text: 'now', cls: 'gt-now' });
			} else if (s.order === 1) {
				if (dayOf(s.t) !== day) {
					day = dayOf(s.t);
					if (x < named + 84) { x = going ? x : named + 84; }
					if (x >= named + 84) { marks.push({ x: x, text: dayName(s.t), cls: 'gt-day' }); named = x; }
				}
				s.it.x = x;
				started++;
				going++;
			} else {
				// the shortest run can still be seen and tapped, and what is coming has room for its name
				x = Math.max(x, s.it.x + (s.it.state === 'coming' ? NAMED : SMALLEST));
				s.it.right = x;
				going--;
			}
			points.push([s.t, x]);
			last = s.t;
		});
		items.forEach(function (it) {
			var lane = 0;
			while (lane < LANES - 1 && lanes[lane] > it.x - 3) { lane++; }
			lanes[lane] = it.right;
			it.lane = lane;
		});
		width = x;
		box.style.setProperty('--gt-lanes', Math.max(2, lanes.length));
	}

	// timeAt is the time at a place on the track.
	function timeAt(x) {
		var lo = 0, hi = points.length - 1;
		if (hi < 0) { return now(); }
		while (lo < hi) { var mid = (lo + hi) >> 1; if (points[mid][1] < x) { lo = mid + 1; } else { hi = mid; } }
		var b = points[lo], a = points[Math.max(0, lo - 1)];
		if (b[1] <= a[1] || x >= b[1]) { return b[0]; }
		return a[0] + (b[0] - a[0]) * Math.max(0, x - a[1]) / (b[1] - a[1]);
	}

	// draw puts what is near the view on the page, and takes the rest off: a history can have
	// thousands of runs.
	function draw() {
		var half = roll.clientWidth / 2, from = roll.scrollLeft - half - 300, to = roll.scrollLeft + half + 300, seen = new Set();
		items.forEach(function (it) {
			if (it.right < from || it.x > to) { return; }
			seen.add(it.key);
			var b = drawn.get(it.key);
			if (!b) {
				b = el('a', 'gt-run');
				b.tabIndex = -1;
				b.draggable = false;
				b.appendChild(el('span', '', it.title));
				track.appendChild(b);
				drawn.set(it.key, b);
			}
			b.item = it;
			b.href = it.href;
			b.dataset.state = it.state;
			b.title = it.title + ' · ' + NAMES[it.state];
			b.style.transform = 'translate(' + it.x + 'px,' + (TOP + it.lane * LANE) + 'px)';
			b.style.width = it.right - it.x + 'px';
			b.toggleAttribute('data-short', it.right - it.x < 44);
			b.toggleAttribute('data-picked', it === picked);
		});
		marks.forEach(function (m, i) {
			if (m.x < from || m.x > to) { return; }
			var key = 'mark ' + i;
			seen.add(key);
			var e = drawn.get(key);
			if (!e) { e = el('span'); track.appendChild(e); drawn.set(key, e); }
			e.className = m.cls;
			if (e.textContent !== m.text) { e.textContent = m.text; }
			e.style.transform = 'translateX(' + m.x + 'px)';
		});
		drawn.forEach(function (e, key) { if (!seen.has(key)) { e.remove(); drawn.delete(key); } });
		clock.textContent = window.gorunFormatTime(new Date(timeAt(roll.scrollLeft)), 'short');
	}

	// The run under the line, or the closest one. Of several, the one that started last.
	function under() {
		var x = roll.scrollLeft, best = null, off = Infinity;
		items.forEach(function (it) {
			var d = Math.max(it.x - x, x - it.right, 0);
			if (d <= off) { off = d; best = it; }
		});
		return best;
	}

	function pick(it, force) {
		if (it === picked && !force) { return; }
		picked = it;
		if (!it) { return; }
		var row = el('div', 'gt-row'), words = el('div', 'gt-words');
		var badge = el('span', 'gt-badge', NAMES[it.state]);
		badge.dataset.state = it.state;
		words.appendChild(el('p', 'gt-title', it.title));
		var facts = el('p', 'gt-facts'), when = el('time');
		when.setAttribute('data-utc', new Date(it.at).toISOString());
		when.setAttribute('data-fmt', 'short');
		when.textContent = window.gorunFormatTime(new Date(it.at), 'short');
		facts.appendChild(when);
		var more = [];
		if (it.state === 'coming') { more.push('runs ' + it.target); }
		else {
			more.push(it.state === 'running' ? 'still going' : 'took ' + took(it.took));
			more.push(plural(it.servers, 'server'));
			if (it.tasks) { more.push(plural(it.tasks, 'task')); } // counted when a run ends
			if (it.failed) { more.push(it.failed + ' failed'); }
			if (it.who) { more.push('by ' + it.who); }
		}
		facts.appendChild(document.createTextNode(' · ' + more.join(' · ')));
		words.appendChild(facts);
		var open = el('a', 'btn btn-tint btn-sm', it.state === 'coming' ? 'Open schedule' : 'Open run');
		open.href = it.href;
		row.append(badge, words, open);
		about.replaceChildren(row);
	}

	function slideTo(x, jump) { roll.scrollTo({ left: x, behavior: jump || still.matches ? 'auto' : 'smooth' }); }
	function middle(it) { return (it.x + it.right) / 2; }
	function goTo(it, jump) {
		if (!it) { return; }
		aim = it;
		slideTo(middle(it), jump);
		pick(it);
		draw();
	}
	// aim is the run being slid to, so the ones passed on the way aren't read out
	var aim = null, rest = 0;
	roll.addEventListener('scroll', function () {
		if (!aim) { pick(under()); }
		draw();
		clearTimeout(rest);
		rest = setTimeout(function () { aim = null; }, 160);
	}, { passive: true });

	function step(by) {
		var i = items.indexOf(aim || picked);
		goTo(items[Math.max(0, Math.min(items.length - 1, i + by))]);
	}
	function newest() {
		for (var i = items.length - 1; i >= 0; i--) { if (items[i].state !== 'coming') { return items[i]; } }
		return items[0];
	}
	box.querySelectorAll('[data-step]').forEach(function (b) { b.addEventListener('click', function () { step(+b.dataset.step); }); });
	box.querySelector('[data-latest]').addEventListener('click', function () { goTo(newest()); });
	roll.addEventListener('keydown', function (ev) {
		if (ev.key === 'ArrowLeft') { step(-1); }
		else if (ev.key === 'ArrowRight') { step(1); }
		else if (ev.key === 'Home') { goTo(items[0]); }
		else if (ev.key === 'End') { goTo(newest()); }
		else if (ev.key === 'Enter' && picked) { location.href = picked.href; }
		else { return; }
		ev.preventDefault();
	});

	// A mouse drags the strip, and letting go throws it; a finger scrolls it as anything else.
	var held = null, moved = 0;
	roll.addEventListener('pointerdown', function (ev) {
		moved = 0;
		if (ev.pointerType !== 'mouse' || ev.button) { return; }
		held = { x: ev.clientX, left: roll.scrollLeft, at: ev.timeStamp, speed: 0, last: ev.clientX };
		aim = null;
	});
	window.addEventListener('pointermove', function (ev) {
		if (!held) { return; }
		moved = Math.max(moved, Math.abs(ev.clientX - held.x));
		if (moved < 4) { return; }
		roll.setAttribute('data-held', '');
		held.speed = (ev.clientX - held.last) / Math.max(1, ev.timeStamp - held.at);
		held.last = ev.clientX;
		held.at = ev.timeStamp;
		roll.scrollLeft = held.left - (ev.clientX - held.x);
	});
	function letGo(ev) {
		if (!held) { return; }
		var speed = ev.timeStamp - held.at < 60 ? held.speed : 0;
		held = null;
		roll.removeAttribute('data-held');
		if (Math.abs(speed) > 0.2) { slideTo(roll.scrollLeft - speed * 260); }
	}
	window.addEventListener('pointerup', letGo);
	window.addEventListener('pointercancel', letGo);
	// a tap brings a run under the line, and a tap on the one there opens it
	track.addEventListener('click', function (ev) {
		var b = ev.target.closest('.gt-run');
		if (!b || ev.metaKey || ev.ctrlKey || ev.shiftKey) { return; }
		if (moved >= 4) { ev.preventDefault(); return; }
		if (b.item !== picked) { ev.preventDefault(); goTo(b.item); }
	});

	function show(d) {
		skew = d.now - Date.now();
		var was = picked && picked.key, first = !items.length, end = was && newest() === picked;
		var off = picked && picked.x !== undefined ? roll.scrollLeft - picked.x : 0;
		items = d.runs.map(function (r) {
			r.key = 'run ' + r.id;
			r.href = '/history/' + encodeURIComponent(r.id);
			return r;
		}).concat(d.coming.map(function (c) {
			return { key: 'coming ' + c.schedule + ' ' + c.at, title: c.schedule, target: c.target, at: c.at, took: 0, state: 'coming', href: '/schedules#schedule-' + encodeURIComponent(c.schedule) };
		}));
		box.hidden = !items.length;
		if (!items.length) { return; }
		place();
		var same = items.find(function (it) { return it.key === was; });
		if (first || !same) { goTo(newest(), true); return; }
		pick(same, true);
		if (end && newest() !== same) { goTo(newest()); return; } // the newest was under the line: stay with the newest
		if (!held) { roll.scrollLeft = same.x + off; } // what was in view stays in view
		draw();
	}
	function place() {
		lay();
		track.style.width = width + 'px';
	}
	function load() {
		if (document.hidden || held) { return; }
		fetch('/history/timeline', { credentials: 'same-origin' }).then(function (r) { return r.ok ? r.text() : ''; }).then(function (text) {
			var body = text.replace(/^\{"now":\d+/, '');
			if (!text || body === raw) { return; }
			raw = body;
			show(JSON.parse(text));
		}, function () {}); // the list below works without it
	}
	load();
	setInterval(load, 30 * SEC);
	document.addEventListener('visibilitychange', load);
	var going = 0;
	window.addEventListener('gorun:active', function (ev) { if (ev.detail.runs !== going) { going = ev.detail.runs; load(); } });
	// a run still going grows
	setInterval(function () {
		if (document.hidden || held || !items.some(function (it) { return it.state === 'running'; })) { return; }
		var x = roll.scrollLeft;
		place();
		if (picked && picked.state === 'running' && !aim) { slideTo(middle(picked), true); } else { roll.scrollLeft = x; }
		draw();
	}, SEC);
	window.addEventListener('gorun:timezone', function () { if (items.length) { place(); pick(picked, true); draw(); } });
	new ResizeObserver(function () { if (picked && !box.hidden) { slideTo(middle(picked), true); draw(); } }).observe(roll);
})();
