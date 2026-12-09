// Progress dashboard (D62; the Progress tab since D65): one screen to screenshot. Workouts in the chosen range, the Push / Pull /
// Legs strength index (estimated 1RM, 100 = each exercise's first session; computed on the server
// over all history, so the baseline never moves with the range) and where each line ends.
import { api } from '../api.js';
import { el, screen, toast } from '../ui.js';
import { shiftDate } from '../format.js';
import { strengthChart } from '../charts.js';
import { icon } from '../icons.js';
import { recordsSheet, workoutsSheet } from './logbook.js';

const RANGES = [['30d', '30 Days', 30], ['3m', '3 Months', 91], ['6m', '6 Months', 182], ['1y', '1 Year', 365], ['custom', 'Custom']];
const GROUPS = [['push', 'Push'], ['pull', 'Pull'], ['legs', 'Legs']];
const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

let st = null; // {data, range, from, to, today}

function localToday() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}
const fmt = d => `${MON[+d.slice(5, 7) - 1]} ${+d.slice(8, 10)}`;
const fmtY = d => `${fmt(d)}, ${d.slice(0, 4)}`;
const rangeLine = (a, b) => (a.slice(0, 4) === b.slice(0, 4) ? `${fmt(a)} – ${fmtY(b)}` : `${fmtY(a)} – ${fmtY(b)}`);
const pct = v => (v >= 0.05 ? '+' : v <= -0.05 ? '−' : '') + Math.abs(v).toFixed(Math.abs(v) < 10 ? 1 : 0) + '%';

function setRange(key) {
  st.range = key;
  const r = RANGES.find(x => x[0] === key);
  if (r[2]) { st.to = st.today; st.from = shiftDate(st.today, -(r[2] - 1)); }
  render();
}

function tile(g, name, all, pts) {
  let val, sub;
  if (all.length < 2) { val = '–'; sub = all.length ? 'Baseline set' : 'No data yet'; }
  else if (!pts.length) { val = '–'; sub = 'No sessions'; }
  else { val = pct(pts.at(-1).index - 100); sub = `${pts.length} session${pts.length === 1 ? '' : 's'}`; }
  return el('div', { class: 'ppl-tile' },
    el('div', { class: 'ppl-name' }, el('i', { class: 'ppl-dot ' + g }), name),
    el('div', { class: 'ppl-val' }, val),
    el('div', { class: 'muted tiny' }, sub));
}

function render() {
  if (!st || !['progress', 'dashboard'].includes(document.body.dataset.route)) return;
  const tab = document.body.dataset.route === 'progress';
  const { data, from, to } = st;
  const inRange = d => d >= from && d <= to;
  const workouts = data.workouts.filter(inRange).length;
  const lines = {};
  for (const [g] of GROUPS) lines[g] = (data.series[g] || []).filter(p => inRange(p.date));
  const anyPoints = Object.values(lines).some(p => p.length);

  const custom = st.range === 'custom' ? el('div', { class: 'dash-custom' },
    el('input', { type: 'date', value: from, max: to, 'aria-label': 'From', onchange: e => { if (e.target.value) { st.from = e.target.value; render(); } } }),
    el('span', { class: 'muted' }, '–'),
    el('input', { type: 'date', value: to, min: from, max: st.today, 'aria-label': 'To', onchange: e => { if (e.target.value) { st.to = e.target.value; render(); } } })) : null;

  screen(
    el('header', { class: 'dash-head' },
      tab ? el('span', { class: 'icon-btn dash-ctl dash-spacer', 'aria-hidden': 'true' })
        : el('button', { type: 'button', class: 'icon-btn dash-ctl', 'aria-label': 'back', onclick: () => history.length > 1 ? history.back() : location.hash = '#/progress' }, icon('back', 20)),
      el('div', { class: 'dash-title' }, el('div', { class: 'eyebrow' }, 'CalmFit · Progress'), el('h1', {}, 'Strength'), el('div', { class: 'muted small' }, rangeLine(from, to))),
      el('button', { type: 'button', class: 'icon-btn dash-ctl', 'aria-label': 'clean view for a screenshot', onclick: shotMode }, icon('layers', 20))),
    el('div', { class: 'chips dash-ctl' }, RANGES.map(([k, label]) => el('button', { type: 'button', class: 'chip' + (st.range === k ? ' on' : ''),
      'aria-pressed': String(st.range === k), onclick: () => setRange(k) }, label))),
    custom ? el('div', { class: 'dash-ctl' }, custom) : null,
    el('section', { class: 'card dash-chart' },
      el('div', { class: 'dash-count' }, el('span', { class: 'dash-num' }, String(workouts)), el('span', { class: 'muted' }, workouts === 1 ? 'workout' : 'workouts')),
      el('div', { class: 'label' }, 'Strength index'),
      anyPoints ? strengthChart(lines, from, to, fmt)
        : el('p', { class: 'muted small dash-empty' }, 'No Push, Pull or Legs sessions in this range yet.'),
      el('div', { class: 'ppl' }, GROUPS.map(([g, name]) => tile(g, name, data.series[g] || [], lines[g])))),
    el('p', { class: 'muted tiny dash-note' }, '100 = each exercise’s first session. Estimated 1-rep max: strength, not muscle size.'),
    el('div', { class: 'dash-tiles dash-ctl' },
      el('button', { type: 'button', class: 'card dash-tile', onclick: () => recordsSheet() }, icon('trophy', 20), el('span', {}, 'Personal records'), icon('next', 16)),
      el('button', { type: 'button', class: 'card dash-tile', onclick: () => workoutsSheet(reload) }, icon('history', 20), el('span', {}, 'Workout history'), icon('next', 16))));
}

// shotMode hides the controls for a clean screenshot; any tap brings them back.
function shotMode(ev) {
  ev.stopPropagation();
  document.body.classList.add('shot');
  toast('Clean view: tap anywhere to exit');
  setTimeout(() => {
    const t = document.getElementById('toast');
    if (t) t.hidden = true;
  }, 1500);
  const off = () => { document.body.classList.remove('shot'); window.removeEventListener('hashchange', off); };
  setTimeout(() => {
    document.addEventListener('click', off, { once: true });
    window.addEventListener('hashchange', off);
  }, 0);
}

// reload refetches after a workout was deleted from history (D70), keeping the chosen range.
async function reload() {
  try { st.data = await api('GET', '/progress/strength'); } catch { return; }
  render();
}

// The Progress tab (#/progress) and the full-screen #/dashboard are the same view (D65). Home's
// History and Records shortcuts land here and open their sheet.
export default async function dashboard(app) {
  const today = localToday();
  const data = await api('GET', '/progress/strength');
  st = { data, today, range: st ? st.range : '30d', from: st ? st.from : shiftDate(today, -29), to: st ? st.to : today };
  render();
  const focus = app && app.progressFocus;
  if (app) app.progressFocus = null;
  if (focus === 'records') recordsSheet();
  if (focus === 'history') workoutsSheet(reload);
}
