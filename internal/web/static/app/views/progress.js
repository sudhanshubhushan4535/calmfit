// Progress (D64: trimmed to what's used): the strength dashboard (D62), this week's target and
// streak, personal records and recent workouts. Everything comes from logged data; empty states say so.
// Per-exercise history is one tap away from a record or a recent workout (the history sheet).
import { api } from '../api.js';
import { el, screen, ring, thumb, empty } from '../ui.js';
import { weekLine, streakLine, shortDate, volume, duration, dayName, setLabel } from '../format.js';
import { icon } from '../icons.js';
import { historySheet } from './sheets.js';

let st = null; // {week, records, recent, openWorkout, allRecords}

function weekCard() {
  const w = st.week;
  if (!w) return null;
  return el('section', { class: 'card week-card p-mint' },
    ring(w.target ? Math.min(1, w.done / w.target) : 0, 84, el('div', { class: 'ring-num' }, String(w.done)), el('div', { class: 'ring-of' }, `of ${w.target}`)),
    el('div', { class: 'week-text' },
      el('div', { class: 'label' }, 'Weekly target'),
      el('p', { class: 'week-line' }, weekLine(w)),
      el('div', { class: 'streak' + (w.streak ? ' on' : '') }, icon('flame', 16), streakLine(w.streak))));
}

function recordsSection() {
  const list = st.records;
  return el('section', { class: 'card', id: 'records' },
    el('div', { class: 'label section-label' }, icon('trophy', 14), 'Personal records'),
    list.length ? el('ul', { class: 'pr-list' }, list.slice(0, st.allRecords ? list.length : 6).map(r => el('li', {},
      el('button', { type: 'button', class: 'pr-row', onclick: () => historySheet({ id: r.exercise_id, name: r.name }) },
        thumb({ id: r.exercise_id, name: r.name, muscle_group: r.muscle_group }, 40),
        el('div', { class: 'pr-main' }, el('div', { class: 'pr-name' }, r.name),
          el('div', { class: 'muted tiny' }, `${r.sessions} session${r.sessions === 1 ? '' : 's'} · set ${shortDate(r.date)}`)),
        el('div', { class: 'pr-val' }, setLabel(r)))))) : empty('trophy', 'No records yet', 'Records come from sets you actually log. Your second session of an exercise can set the first one.'),
    list.length > 6 && !st.allRecords ? el('button', { type: 'button', class: 'link', onclick: () => { st.allRecords = true; render(); } }, `Show all ${list.length}`) : null);
}

function recentSection() {
  const ws = st.recent;
  return el('section', { class: 'card' },
    el('div', { class: 'label section-label' }, icon('history', 14), 'Recent workouts'),
    ws.length ? el('ul', { class: 'recent' }, ws.map(w => {
      const open = st.openWorkout === w.id;
      return el('li', { class: 'recent-item' + (open ? ' open' : '') },
        el('button', { type: 'button', class: 'recent-head', 'aria-expanded': String(open), onclick: () => { st.openWorkout = open ? null : w.id; render(); } },
          el('div', { class: 'recent-date' }, el('strong', {}, shortDate(w.date).split(' ')[1]), el('span', {}, shortDate(w.date).split(' ')[0])),
          el('div', { class: 'recent-main' }, el('div', { class: 'pr-name' }, dayName(w.day)),
            el('div', { class: 'muted tiny' }, `${w.routine_name} · ${duration(w.duration_s)} · ${w.sets} sets · ${volume(w.volume_g)}`)),
          icon(open ? 'up' : 'down', 18)),
        open ? el('ul', { class: 'recent-ex' }, w.exercises.map(x => el('li', {},
          el('button', { type: 'button', class: 'recent-ex-row', onclick: () => historySheet({ id: x.id, name: x.name }) },
            el('span', { class: 'pr-name' }, x.name), el('span', { class: 'muted small' }, x.sets.map(setLabel).join(' · ')), icon('next', 16))))) : null);
    })) : empty('calendar', 'No workouts yet', 'Your finished workouts show up here.'));
}

function render() {
  if (!st || document.body.dataset.route !== 'progress') return;
  const y = window.scrollY;
  screen(
    el('header', { class: 'page-head' }, el('h1', {}, 'Progress'), el('p', { class: 'muted' }, 'Every number here comes from sets you logged.')),
    el('a', { class: 'card dash-link', href: '#/dashboard' }, icon('chart', 20), el('div', {}, el('strong', {}, 'Strength dashboard'),
      el('div', { class: 'muted small' }, 'Push, Pull and Legs over time, screenshot-ready')), icon('next', 18)),
    weekCard(),
    recordsSection(),
    recentSection());
  window.scrollTo(0, y);
}

export default async function progress(app) {
  const [week, recs, recent] = await Promise.all([
    api('GET', '/week').catch(() => null),
    api('GET', '/records').catch(() => ({ records: [] })),
    api('GET', '/workouts/recent?limit=10').catch(() => ({ workouts: [] })),
  ]);
  st = { week, records: recs.records, recent: recent.workouts, openWorkout: null, allRecords: false };
  render();
  if (app.progressFocus === 'records') {
    app.progressFocus = null;
    document.getElementById('records')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
}
