// The spec's 1-2 strength charts as inline SVG (no chart library). Colours come from CSS classes.
import { kg, scale } from './format.js';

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

// ── Strength index (D62): Push, Pull and Legs lines on a real date axis, 100 = baseline ──────────
const SW = 340, SH = 210, SP = { l: 30, r: 10, t: 14, b: 26 };
const dayNum = d => Date.UTC(+d.slice(0, 4), +d.slice(5, 7) - 1, +d.slice(8, 10)) / 864e5;

// smoothPath: a monotone cubic through the points (Fritsch–Carlson), so a curve never overshoots
// a real value or invents a peak between two workouts.
function smoothPath(p) {
  const n = p.length;
  if (n < 2) return '';
  const m = [];
  for (let i = 0; i < n - 1; i++) m.push((p[i + 1][1] - p[i][1]) / (p[i + 1][0] - p[i][0]));
  const t = [m[0]];
  for (let i = 1; i < n - 1; i++) t.push(m[i - 1] * m[i] <= 0 ? 0 : (m[i - 1] + m[i]) / 2);
  t.push(m[n - 2]);
  for (let i = 0; i < n - 1; i++) {
    if (m[i] === 0) { t[i] = 0; t[i + 1] = 0; continue; }
    const a = t[i] / m[i], b = t[i + 1] / m[i], h = a * a + b * b;
    if (h > 9) { const k = 3 / Math.sqrt(h); t[i] = k * a * m[i]; t[i + 1] = k * b * m[i]; }
  }
  let d = `M${p[0][0].toFixed(1)},${p[0][1].toFixed(1)}`;
  for (let i = 0; i < n - 1; i++) {
    const dx = (p[i + 1][0] - p[i][0]) / 3;
    d += ` C${(p[i][0] + dx).toFixed(1)},${(p[i][1] + t[i] * dx).toFixed(1)} ${(p[i + 1][0] - dx).toFixed(1)},${(p[i + 1][1] - t[i + 1] * dx).toFixed(1)} ${p[i + 1][0].toFixed(1)},${p[i + 1][1].toFixed(1)}`;
  }
  return d;
}

// strengthChart: lines = {push: [{date, index}], ...} already cut to [from, to].
export function strengthChart(lines, from, to, fmt) {
  const svg = s('svg', { viewBox: `0 0 ${SW} ${SH}`, class: 'chart strength-chart', role: 'img',
    'aria-label': 'Strength index for Push, Pull and Legs, 100 is your baseline' });
  const all = Object.values(lines).flat().map(q => q.index);
  let lo = Math.min(100, ...all), hi = Math.max(100, ...all);
  const span = Math.max(10, hi - lo);
  lo -= span * 0.12; hi += span * 0.12;
  const step = [2, 5, 10, 20, 25, 50, 100].find(v => (hi - lo) / v <= 4) || 200;
  const x0 = dayNum(from), x1 = Math.max(dayNum(to), x0 + 1);
  const x = d => SP.l + (dayNum(d) - x0) / (x1 - x0) * (SW - SP.l - SP.r);
  const y = v => scale(v, lo, hi, SP.t, SH - SP.b);
  for (let v = Math.ceil(lo / step) * step; v <= hi; v += step) {
    if (v === 100) continue;
    svg.append(s('line', { x1: SP.l, y1: y(v), x2: SW - SP.r, y2: y(v), class: 'grid' }),
      s('text', { x: SP.l - 5, y: y(v) + 3.5, 'text-anchor': 'end', class: 'label' }, String(v)));
  }
  svg.append(s('line', { x1: SP.l, y1: y(100), x2: SW - SP.r, y2: y(100), class: 'base' }),
    s('text', { x: SP.l - 5, y: y(100) + 3.5, 'text-anchor': 'end', class: 'label base-label' }, '100'));
  svg.append(s('text', { x: SP.l, y: SH - 8, 'text-anchor': 'start', class: 'label' }, fmt(from)),
    s('text', { x: SW - SP.r, y: SH - 8, 'text-anchor': 'end', class: 'label' }, fmt(to)));
  for (const [g, pts] of Object.entries(lines)) {
    const p = pts.map(q => [x(q.date), y(q.index)]);
    if (p.length > 1) svg.append(s('path', { d: smoothPath(p), class: 'sline ' + g }));
    const dots = p.length <= 24 ? p : [p.at(-1)];
    for (const [cx, cy] of dots) svg.append(s('circle', { cx, cy, r: p.length <= 24 ? 2.6 : 3.4, class: 'sdot ' + g }));
  }
  return svg;
}
