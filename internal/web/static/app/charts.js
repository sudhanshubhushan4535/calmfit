// The spec's 1-2 strength charts as inline SVG (no chart library). Colours come from CSS classes.
import { kg, monthYear, scale, shortDate } from './format.js';
import { el } from './ui.js';

const NS = 'http://www.w3.org/2000/svg';
const W = 340, H = 180, PAD = { l: 34, r: 12, t: 22, b: 26 };

function s(tag, attrs = {}, text) {
  const n = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
  if (text !== undefined) n.textContent = text;
  return n;
}

function frame(label) {
  const svg = s('svg', { viewBox: `0 0 ${W} ${H}`, class: 'chart', role: 'img', 'aria-label': label });
  svg.append(s('line', { x1: PAD.l, y1: H - PAD.b, x2: W - PAD.r, y2: H - PAD.b, class: 'axis' }));
  return svg;
}

// setOneChart: set-1 weight per session for one exercise; each point labelled with its reps.
export function setOneChart(p) {
  const svg = frame(`${p.name}: set 1 weight per session`);
  const pts = p.points.slice(-12); // the last 12 sessions stay readable on a phone
  if (!pts.length) {
    svg.append(s('text', { x: W / 2, y: H / 2, 'text-anchor': 'middle', class: 'label' }, 'No sessions yet'));
    return svg;
  }
  const ws = pts.map(q => q.weight_g);
  const lo = Math.min(...ws), hi = Math.max(...ws);
  const x = i => PAD.l + (pts.length === 1 ? (W - PAD.l - PAD.r) / 2 : i * (W - PAD.l - PAD.r) / (pts.length - 1));
  const y = g => scale(g, lo, hi, PAD.t, H - PAD.b);
  svg.append(s('text', { x: 2, y: y(hi) + 4, class: 'label' }, kg(hi)), s('text', { x: 2, y: y(lo) + 4, class: 'label' }, kg(lo)));
  svg.append(s('polyline', { points: pts.map((q, i) => `${x(i)},${y(q.weight_g)}`).join(' '), class: 'line' }));
  pts.forEach((q, i) => {
    svg.append(s('circle', { cx: x(i), cy: y(q.weight_g), r: 3.5, class: 'pt' }));
    svg.append(s('text', { x: x(i), y: y(q.weight_g) - 7, 'text-anchor': 'middle', class: 'label' }, '×' + q.reps));
  });
  svg.append(s('text', { x: x(0), y: H - 8, 'text-anchor': 'start', class: 'label' }, pts[0].date.slice(5)));
  if (pts.length > 1) svg.append(s('text', { x: x(pts.length - 1), y: H - 8, 'text-anchor': 'end', class: 'label' }, pts.at(-1).date.slice(5)));
  return svg;
}

// weeksChart: workouts done (green) vs planned (grey) per week.
export function weeksChart(weeks) {
  const svg = frame('Workouts per week, done vs planned');
  const hi = Math.max(1, ...weeks.map(w => Math.max(w.done, w.planned)));
  const slot = (W - PAD.l - PAD.r) / weeks.length, bw = Math.min(14, slot / 3);
  const y = v => scale(v, 0, hi, PAD.t, H - PAD.b);
  weeks.forEach((w, i) => {
    const cx = PAD.l + slot * i + slot / 2;
    svg.append(s('rect', { x: cx - bw - 1, y: y(w.planned), width: bw, height: H - PAD.b - y(w.planned), class: 'bar-planned' }));
    svg.append(s('rect', { x: cx + 1, y: y(w.done), width: bw, height: H - PAD.b - y(w.done), class: 'bar-done' }));
    svg.append(s('text', { x: cx, y: H - 8, 'text-anchor': 'middle', class: 'label' }, w.week_start.slice(8) + '/' + w.week_start.slice(5, 7)));
  });
  return svg;
}

// ---- Progress dashboard charts (D61): one series each, readable axes, tap/hover tooltips. ----

const CW = 340, CH = 200, CP = { l: 40, r: 14, t: 16, b: 28 };

// niceTicks returns ~4 round tick values covering [lo, hi].
export function niceTicks(lo, hi, n = 4) {
  if (hi === lo) { const pad = Math.abs(hi) * 0.1 || 1; lo -= pad; hi += pad; }
  const raw = (hi - lo) / (n - 1), mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map(m => m * mag).find(s => s >= raw);
  const start = Math.floor(lo / step) * step, out = [];
  for (let v = start; v <= hi + step * 0.5 && out.length < 8; v += step) out.push(Math.round(v * 1000) / 1000);
  return out;
}

// interactive wraps an SVG with a tooltip; pick(i) returns tooltip text for the nearest index.
function interactive(svg, xs, onPick) {
  const tip = el('div', { class: 'chart-tip', hidden: true, role: 'status', 'aria-live': 'polite' });
  const wrap = el('div', { class: 'chart-box' }, svg, tip);
  const nearest = ev => {
    const r = svg.getBoundingClientRect();
    const x = (ev.clientX - r.left) * CW / r.width;
    let best = 0;
    xs.forEach((v, i) => { if (Math.abs(v - x) < Math.abs(xs[best] - x)) best = i; });
    return best;
  };
  const show = ev => {
    const i = nearest(ev);
    const { text, x, y } = onPick(i);
    tip.replaceChildren(...text.map((t, k) => el(k ? 'div' : 'strong', {}, t)));
    tip.hidden = false;
    const r = svg.getBoundingClientRect();
    const px = x * r.width / CW, py = y * r.height / CH;
    tip.style.left = Math.min(Math.max(px, 70), r.width - 70) + 'px';
    tip.style.top = Math.max(py - 12, 0) + 'px';
  };
  svg.addEventListener('pointerdown', show);
  svg.addEventListener('pointermove', show);
  svg.addEventListener('pointerleave', ev => { if (ev.pointerType === 'mouse') { tip.hidden = true; onPick(-1); } });
  return wrap;
}

function yAxis(svg, ticks, y, fmt) {
  for (const v of ticks) {
    svg.append(s('line', { x1: CP.l, x2: CW - CP.r, y1: y(v), y2: y(v), class: 'grid' }));
    svg.append(s('text', { x: CP.l - 6, y: y(v) + 3.5, 'text-anchor': 'end', class: 'label' }, fmt(v)));
  }
}

function xLabels(svg, items, x) {
  const idx = items.length < 3 ? items.map((_, i) => i) : [0, Math.floor((items.length - 1) / 2), items.length - 1];
  for (const i of [...new Set(idx)]) {
    const anchor = items.length === 1 ? 'middle' : i === 0 ? 'start' : i === items.length - 1 ? 'end' : 'middle';
    svg.append(s('text', { x: x(i), y: CH - 8, 'text-anchor': anchor, class: 'label' }, items[i].xLabel));
  }
}

// lineChart: one value per session. points: [{date, value, tip: [title, ...lines], mark?}].
// fmt formats axis values. Points with a mark (e.g. a record) get a filled dot.
export function lineChart(points, { label, fmt = String }) {
  const svg = s('svg', { viewBox: `0 0 ${CW} ${CH}`, class: 'chart pchart', role: 'img', 'aria-label': label });
  if (!points.length) return svg;
  const vs = points.map(p => p.value);
  const ticks = niceTicks(Math.min(...vs), Math.max(...vs));
  const lo = ticks[0], hi = ticks.at(-1);
  const x = i => CP.l + 6 + (points.length === 1 ? (CW - CP.l - CP.r - 12) / 2 : i * (CW - CP.l - CP.r - 12) / (points.length - 1));
  const y = v => scale(v, lo, hi, CP.t, CH - CP.b);
  yAxis(svg, ticks, y, fmt);
  // Within one year, label days ("Nov 10"); across years, months with the year ("Nov '25").
  const crossesYear = points[0].date.slice(0, 4) !== points.at(-1).date.slice(0, 4);
  const items = points.map(p => ({ xLabel: crossesYear ? monthYear(p.date) : shortDate(p.date) }));
  xLabels(svg, items, x);
  if (points.length > 1) {
    const d = points.map((p, i) => `${x(i)},${y(p.value)}`).join(' ');
    svg.append(s('polygon', { points: `${x(0)},${CH - CP.b} ${d} ${x(points.length - 1)},${CH - CP.b}`, class: 'area' }));
    svg.append(s('polyline', { points: d, class: 'line' }));
  }
  const dots = points.map((p, i) => s('circle', { cx: x(i), cy: y(p.value), r: points.length > 24 ? 2.5 : 4, class: 'pt' + (p.mark ? ' pt-mark' : '') }));
  svg.append(...dots);
  const cross = s('line', { x1: 0, x2: 0, y1: CP.t, y2: CH - CP.b, class: 'cross', visibility: 'hidden' });
  const ring = s('circle', { r: 6.5, class: 'pt-on', visibility: 'hidden' });
  svg.append(cross, ring);
  return interactive(svg, points.map((_, i) => x(i)), i => {
    if (i < 0) { cross.setAttribute('visibility', 'hidden'); ring.setAttribute('visibility', 'hidden'); return {}; }
    const p = points[i];
    cross.setAttribute('x1', x(i)); cross.setAttribute('x2', x(i)); cross.setAttribute('visibility', 'visible');
    ring.setAttribute('cx', x(i)); ring.setAttribute('cy', y(p.value)); ring.setAttribute('visibility', 'visible');
    return { text: p.tip, x: x(i), y: y(p.value) };
  });
}

// barChart: one bar per week. bars: [{label, value, tip: [...]}]; ref draws a dashed target line.
export function barChart(bars, { label, fmt = String, ref, refLabel }) {
  const svg = s('svg', { viewBox: `0 0 ${CW} ${CH}`, class: 'chart pchart', role: 'img', 'aria-label': label });
  const hiV = Math.max(1, ...bars.map(b => b.value), ref || 0);
  const ticks = niceTicks(0, hiV);
  const hi = ticks.at(-1);
  const slot = (CW - CP.l - CP.r) / bars.length, bw = Math.max(4, Math.min(18, slot - 6));
  const x = i => CP.l + slot * i + slot / 2;
  const y = v => scale(v, 0, hi, CP.t, CH - CP.b);
  yAxis(svg, ticks, y, fmt);
  xLabels(svg, bars.map(b => ({ xLabel: b.label })), x);
  const rects = bars.map((b, i) => {
    const h = Math.max(0, CH - CP.b - y(b.value));
    // 4 px rounded top, square at the baseline
    const r = Math.min(4, h, bw / 2), x0 = x(i) - bw / 2, y0 = CH - CP.b - h;
    const d = h > 0 ? `M${x0},${CH - CP.b}V${y0 + r}Q${x0},${y0} ${x0 + r},${y0}H${x0 + bw - r}Q${x0 + bw},${y0} ${x0 + bw},${y0 + r}V${CH - CP.b}Z` : '';
    return s('path', { d, class: 'bar' });
  });
  svg.append(...rects);
  if (ref) {
    svg.append(s('line', { x1: CP.l, x2: CW - CP.r, y1: y(ref), y2: y(ref), class: 'ref' }));
    if (refLabel) svg.append(s('text', { x: CW - CP.r, y: y(ref) - 4, 'text-anchor': 'end', class: 'label ref-label' }, refLabel));
  }
  return interactive(svg, bars.map((_, i) => x(i)), i => {
    rects.forEach((r, k) => r.classList.toggle('on', k === i));
    if (i < 0) return {};
    return { text: bars[i].tip, x: x(i), y: y(bars[i].value) };
  });
}
