// Isla de gráficos en SVG (sin dependencias).
// Props: type=bar|line, values="1,2,3", labels="Ene,Feb,Mar", max, title.
export function mount(el, props) {
	var host = el.querySelector('[data-chart]') || el;
	var values = (props.values || '')
		.split(',')
		.map(function (s) { return Number(s.trim()); })
		.filter(function (n) { return isFinite(n); });
	if (!values.length) {
		host.textContent = 'Sin datos';
		return;
	}

	var type = (props.type || 'bar').toLowerCase() === 'line' ? 'line' : 'bar';
	var labels = (props.labels || '').split(',').map(function (s) { return s.trim(); });
	var W = 640, H = 260, PAD = 34;
	var max = Number(props.max) || Math.max.apply(null, values);
	var min = Math.min(0, Math.min.apply(null, values));
	var span = (max - min) || 1;
	var innerW = W - PAD * 2;
	var innerH = H - PAD * 2;

	function x(i) {
		if (values.length === 1) return PAD + innerW / 2;
		return PAD + innerW * i / (values.length - 1);
	}
	function band(i) {
		return PAD + (innerW / values.length) * (i + 0.5);
	}
	function y(v) {
		return PAD + innerH * (1 - (v - min) / span);
	}

	var parts = [];
	parts.push('<line class="chart-axis" x1="' + PAD + '" y1="' + (PAD + innerH) +
		'" x2="' + (W - PAD) + '" y2="' + (PAD + innerH) + '"/>');

	if (type === 'line') {
		var pts = values.map(function (v, i) { return x(i) + ',' + y(v); }).join(' ');
		parts.push('<polyline class="chart-line" points="' + pts + '"/>');
		values.forEach(function (v, i) {
			parts.push('<circle class="chart-dot" cx="' + x(i) + '" cy="' + y(v) + '" r="4"/>');
		});
	} else {
		var bw = (innerW / values.length) * 0.6;
		values.forEach(function (v, i) {
			var cx = band(i);
			parts.push('<rect class="chart-bar" x="' + (cx - bw / 2) + '" y="' + y(v) +
				'" width="' + bw + '" height="' + ((PAD + innerH) - y(v)) + '" rx="3"/>');
		});
	}

	values.forEach(function (v, i) {
		var cx = type === 'line' ? x(i) : band(i);
		parts.push('<text class="chart-value" x="' + cx + '" y="' + (y(v) - 7) +
			'" text-anchor="middle">' + v + '</text>');
	});
	labels.forEach(function (label, i) {
		if (i >= values.length) return;
		var cx = type === 'line' ? x(i) : band(i);
		parts.push('<text class="chart-label" x="' + cx + '" y="' + (H - PAD + 18) +
			'" text-anchor="middle">' + escapeHTML(label) + '</text>');
	});

	var title = props.title
		? '<figcaption class="chart-title">' + escapeHTML(props.title) + '</figcaption>'
		: '';
	host.innerHTML = '<figure class="chart-figure"><svg viewBox="0 0 ' + W + ' ' + H +
		'" role="img" preserveAspectRatio="xMidYMid meet">' + parts.join('') + '</svg>' + title + '</figure>';
}

function escapeHTML(s) {
	return String(s).replace(/[&<>"]/g, function (c) {
		return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c];
	});
}
