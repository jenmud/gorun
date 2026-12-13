// Shows every <time datetime> on the page in the time zone picked in the header, kept in this
// browser; the browser's own zone until one is picked. Other scripts use window.gorunTime.
(function () {
	var KEY = 'gorunZone';
	var browser = 'UTC';
	try { browser = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'; } catch (e) {}

	function valid(z) {
		try { new Intl.DateTimeFormat(undefined, { timeZone: z }); return true; } catch (e) { return false; }
	}
	function picked() {
		var z = '';
		try { z = localStorage.getItem(KEY) || ''; } catch (e) {}
		return z && valid(z) ? z : '';
	}
	// zone is the IANA name dates show in.
	function zone() { return picked() || browser; }

	var OPTS = {
		'': { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
		date: { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
		sec: { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' },
		zone: { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZoneName: 'short' },
		time: { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' },
		hm: { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
		day: { month: 'short', day: 'numeric' },
		full: { dateStyle: 'full', timeStyle: 'long' }
	};
	// format writes a Date or Unix milliseconds in the picked zone.
	function format(d, fmt) {
		var o = Object.assign({ timeZone: zone() }, OPTS[fmt || ''] || OPTS['']);
		try { return new Intl.DateTimeFormat(undefined, o).format(new Date(d)); } catch (e) { return new Date(d).toLocaleString(); }
	}
	// offset is the picked zone's minutes east of UTC at d.
	function offset(d) {
		var t = new Date(d || Date.now());
		t.setUTCSeconds(0, 0);
		var p = {};
		try {
			new Intl.DateTimeFormat('en-US', { timeZone: zone(), hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric' })
				.formatToParts(t).forEach(function (x) { p[x.type] = +x.value; });
		} catch (e) { return -t.getTimezoneOffset(); }
		return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour % 24, p.minute) - t.getTime()) / 60000);
	}

	function draw(el, z) {
		var at = el.getAttribute('datetime');
		if (!at || (el._gz === z && el._gt === el.textContent)) { return; }
		var d = new Date(at);
		if (isNaN(d)) { return; }
		el.textContent = format(d, el.getAttribute('data-fmt'));
		el.title = format(d, 'full') + (z === browser ? '' : ' (' + z + ')');
		el._gz = z;
		el._gt = el.textContent;
	}
	function render(root) {
		var z = zone();
		if (root.nodeType !== 1) { return; }
		if (root.matches('time[datetime]')) { draw(root, z); }
		root.querySelectorAll('time[datetime]').forEach(function (el) { draw(el, z); });
	}

	function picker() {
		var sel = document.getElementById('zone-nav');
		if (!sel) { return; }
		sel.options[0].textContent = 'Browser (' + browser + ')';
		var zones = (typeof Intl.supportedValuesOf === 'function') ? Intl.supportedValuesOf('timeZone').slice() : [];
		if (zones.indexOf('UTC') === -1) { zones.unshift('UTC'); }
		var cur = picked();
		if (cur && zones.indexOf(cur) === -1) { zones.unshift(cur); }
		zones.forEach(function (z) {
			var o = document.createElement('option');
			o.value = z;
			o.textContent = z;
			sel.appendChild(o);
		});
		sel.value = cur;
		sel.addEventListener('change', function () {
			try { if (sel.value) { localStorage.setItem(KEY, sel.value); } else { localStorage.removeItem(KEY); } } catch (e) {}
			render(document.body);
			window.dispatchEvent(new CustomEvent('gorun:zone', { detail: zone() }));
		});
	}

	function start() {
		picker();
		render(document.body);
		// pages patched in place (Datastar, refreshes) bring new times, or put the server's text back
		new MutationObserver(function (ms) {
			ms.forEach(function (m) {
				var t = m.target.nodeType === 1 ? m.target : m.target.parentElement;
				if (t && t.closest) {
					var tm = t.closest('time[datetime]');
					if (tm) { draw(tm, zone()); }
				}
				m.addedNodes.forEach(function (n) { if (n.nodeType === 1) { render(n); } });
			});
		}).observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['datetime'] });
		// another tab changed the zone
		window.addEventListener('storage', function (e) {
			if (e.key !== KEY) { return; }
			var sel = document.getElementById('zone-nav');
			if (sel) { sel.value = picked(); }
			render(document.body);
			window.dispatchEvent(new CustomEvent('gorun:zone', { detail: zone() }));
		});
	}

	window.gorunTime = { zone: zone, browser: browser, format: format, offset: offset };
	if (document.readyState === 'loading') { document.addEventListener('DOMContentLoaded', start); } else { start(); }
})();
