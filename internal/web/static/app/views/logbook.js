// The logbook behind the Progress tab (D65): personal records and workout history, each opened from
// a tile under the strength dashboard. History is one card per workout, newest first; swipe left for
// older ones. Tapping an exercise opens its own history (chart and sessions). The trash button on a
// card deletes that workout after a confirm (D70).
import { api } from '../api.js';
import { el, sheet, thumb, empty, skeleton, iconBtn, toast, showError } from '../ui.js';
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

function workoutCard(w, onDelete) {
  return el('article', { class: 'wk-card' },
    el('div', { class: 'wk-top' },
      el('div', { class: 'wk-date' }, `${weekday(w.date)} · ${shortDate(w.date)}, ${w.date.slice(0, 4)}`),
      iconBtn('trash', 'Delete workout', () => onDelete(w), 'wk-del')),
    el('h3', { class: 'wk-day' }, dayName(w.day)),
    el('div', { class: 'muted tiny' }, `${duration(w.duration_s)} · ${w.sets} sets · ${volume(w.volume_g)}`),
    el('ul', { class: 'wk-ex' }, w.exercises.map(x => el('li', {},
      el('button', { type: 'button', class: 'wk-ex-row', onclick: () => historySheet({ id: x.id, name: x.name }) },
        el('span', { class: 'wk-ex-name' }, x.name),
        el('span', { class: 'wk-sets' }, x.sets.map(setLabel).join(' · ')))))));
}

// workoutsSheet shows the last 20 workouts as cards to swipe through. onChange runs when the sheet
// closes after a workout was deleted, so the screen behind it can reload.
export function workoutsSheet(onChange) {
  let changed = false;
  return sheet('Workout history', async body => {
    body.append(skeleton(4));
    let ws = [];
    try { ws = (await api('GET', '/workouts/recent?limit=20')).workouts; } catch { /* empty state */ }
    const pos = el('span', {});
    const hint = el('span', {}, 'Swipe for older', icon('next', 14));
    const track = el('div', { class: 'wk-track' });
    const at = () => Math.min(ws.length, Math.round(track.scrollLeft / ((track.firstElementChild?.offsetWidth || 1) + 12)) + 1);
    const paint = () => {
      if (!ws.length) return body.replaceChildren(empty('calendar', 'No workouts yet', 'Your finished workouts show up here.'));
      pos.textContent = `${at()} of ${ws.length}`;
      hint.hidden = ws.length < 2;
    };
    const remove = async w => {
      const n = w.sets;
      if (!confirm(`Delete ${dayName(w.day)} · ${weekday(w.date)}, ${shortDate(w.date)}?\n\nIts ${n} set${n === 1 ? '' : 's'} are removed too. This can't be undone.`)) return;
      try { await api('DELETE', `/workouts/${w.id}`); } catch (err) {
        if (!(err && err.status === 404)) return showError(err); // 404: already gone, drop the card
      }
      changed = true;
      const i = ws.indexOf(w);
      ws.splice(i, 1);
      track.children[i]?.remove();
      toast('Workout deleted');
      paint();
    };
    track.append(...ws.map(w => workoutCard(w, remove)));
    track.addEventListener('scroll', () => { pos.textContent = `${at()} of ${ws.length}`; }, { passive: true });
    if (ws.length) body.replaceChildren(track, el('div', { class: 'wk-foot muted small' }, pos, hint));
    paint();
  }, { tall: true, onClose: () => { if (changed && onChange) onChange(); } });
}
