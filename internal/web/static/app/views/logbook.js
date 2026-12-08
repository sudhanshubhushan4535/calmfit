// The logbook behind the Progress tab (D65): personal records and workout history, each opened from
// a tile under the strength dashboard. History is one card per workout, newest first; swipe left for
// older ones. Tapping an exercise opens its own history (chart and sessions).
import { api } from '../api.js';
import { el, sheet, thumb, empty, skeleton } from '../ui.js';
import { shortDate, shiftDate, volume, duration, dayName, setLabel, weekday } from '../format.js';
import { icon } from '../icons.js';
import { historySheet } from './sheets.js';

function localDate() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

// recordsSheet lists each exercise's personal record (D66): its best set by estimated 1-rep max,
// shown as the real set. Most recently set first; NEW for one set in the last 7 days.
export function recordsSheet() {
  const weekAgo = shiftDate(localDate(), -6);
  return sheet('Personal records', async body => {
    body.append(skeleton(5));
    let list = [];
    try { list = (await api('GET', '/records')).records; } catch { /* the empty state says it */ }
    body.replaceChildren(list.length ? el('ul', { class: 'pr-list' }, list.map(r => el('li', {},
      el('button', { type: 'button', class: 'pr-row', onclick: () => historySheet({ id: r.exercise_id, name: r.name }) },
        thumb({ id: r.exercise_id, name: r.name, muscle_group: r.muscle_group }, 40),
        el('div', { class: 'pr-main' }, el('div', { class: 'pr-name' }, r.name),
          el('div', { class: 'muted tiny' }, r.date >= weekAgo ? el('span', { class: 'pr-new' }, 'NEW') : null, shortDate(r.date))),
        el('div', { class: 'pr-val' }, setLabel(r))))))
      : empty('trophy', 'No records yet', 'Records come from sets you actually log.'));
  }, { tall: true });
}

function workoutCard(w) {
  return el('article', { class: 'wk-card' },
    el('div', { class: 'wk-date' }, `${weekday(w.date)} · ${shortDate(w.date)}, ${w.date.slice(0, 4)}`),
    el('h3', { class: 'wk-day' }, dayName(w.day)),
    el('div', { class: 'muted tiny' }, `${duration(w.duration_s)} · ${w.sets} sets · ${volume(w.volume_g)}`),
    el('ul', { class: 'wk-ex' }, w.exercises.map(x => el('li', {},
      el('button', { type: 'button', class: 'wk-ex-row', onclick: () => historySheet({ id: x.id, name: x.name }) },
        el('span', { class: 'wk-ex-name' }, x.name),
        el('span', { class: 'wk-sets' }, x.sets.map(setLabel).join(' · ')))))));
}

// workoutsSheet shows the last 20 workouts as cards to swipe through.
export function workoutsSheet() {
  return sheet('Workout history', async body => {
    body.append(skeleton(4));
    let ws = [];
    try { ws = (await api('GET', '/workouts/recent?limit=20')).workouts; } catch { /* empty state */ }
    if (!ws.length) return body.replaceChildren(empty('calendar', 'No workouts yet', 'Your finished workouts show up here.'));
    const pos = el('span', {}, `1 of ${ws.length}`);
    const track = el('div', { class: 'wk-track' }, ws.map(workoutCard));
    track.addEventListener('scroll', () => {
      const i = Math.round(track.scrollLeft / (track.firstElementChild.offsetWidth + 12));
      pos.textContent = `${Math.min(ws.length, i + 1)} of ${ws.length}`;
    }, { passive: true });
    body.replaceChildren(track,
      el('div', { class: 'wk-foot muted small' }, pos, ws.length > 1 ? el('span', {}, 'Swipe for older', icon('next', 14)) : null));
  }, { tall: true });
}
