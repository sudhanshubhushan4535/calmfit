// Workout complete (spec step 4, the aha; D56): volume, sets, reps, duration, completion, new
// records and the week's target, then "next time" for every exercise with its one-line why, then
// the reminder offer (spec step 5).
import { track } from '../api.js';
import { el, screen, ring } from '../ui.js';
import { dayName, sets, volume, duration, doneMessage, recordLine, weekLine, streakLine, setLabel } from '../format.js';
import { icon } from '../icons.js';
import { offerCard } from '../reminders.js';

function stat(label, value, sub) {
  return el('div', { class: 'done-stat' }, el('div', { class: 'label light' }, label), el('div', { class: 'done-num' }, value), sub ? el('div', { class: 'tiny dim' }, sub) : null);
}

function row(ex, day) {
  if (ex.skipped) {
    return el('li', { class: 'nt-row' }, el('div', { class: 'nt-name' }, ex.name),
      el('p', { class: 'muted small' }, `Skipped today. It's back on your next ${day} day.`));
  }
  return el('li', { class: 'nt-row' },
    el('div', { class: 'nt-name' }, ex.name),
    el('div', { class: 'cmp' },
      el('span', { class: 'muted' }, 'Today'), el('span', {}, sets(ex.this_session.done)),
      el('span', { class: 'muted' }, 'Next time'), el('strong', { class: 'next-sets' }, ex.next ? ex.next.sets.map(setLabel).join(' · ') : '–')),
    ex.next ? el('p', { class: 'why small' }, ex.next.summary) : null);
}

export default async function next(app) {
  const sum = app.summary;
  if (!sum) return app.go('today'); // a reload lands here without a summary; Home shows the next workout
  track('next_target_viewed');
  const s = sum.stats || {};
  const w = sum.week;
  const when = new Date(sum.completed_at).toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' });
  const main = screen(
    el('section', { class: 'done-hero' },
      el('div', { class: 'done-top' }, el('span', { class: 'pill light' }, icon('check', 14), 'Workout complete'), el('span', { class: 'tiny dim' }, when)),
      el('div', { class: 'tiny dim' }, sum.routine_name || ''),
      el('h1', { class: 'done-title' }, dayName(sum.day)),
      el('div', { class: 'done-volume' }, volume(s.volume_g || 0), el('span', { class: 'done-vol-label' }, 'total volume')),
      el('p', { class: 'done-msg' }, doneMessage(s, sum.records)),
      el('div', { class: 'done-grid' },
        stat('Duration', duration(s.duration_s || 0)),
        stat('Sets', `${s.sets_done} of ${s.sets_planned}`),
        stat('Reps', String(s.total_reps || 0)),
        stat('Completed', `${s.completion_pct || 0}%`))),
    w ? el('section', { class: 'card week-card' },
      ring(w.target ? Math.min(1, w.done / w.target) : 0, 76, el('div', { class: 'ring-num' }, String(w.done)), el('div', { class: 'ring-of' }, `of ${w.target}`)),
      el('div', { class: 'week-text' }, el('div', { class: 'label' }, 'This week'), el('p', { class: 'week-line' }, weekLine(w)),
        el('div', { class: 'streak' + (w.streak ? ' on' : '') }, icon('flame', 16), streakLine(w.streak)))) : null,
    sum.records && sum.records.length ? el('section', { class: 'card' },
      el('div', { class: 'label section-label' }, icon('trophy', 14), 'New records'),
      el('ul', { class: 'records' }, sum.records.map(r => el('li', { class: 'record' },
        el('span', { class: 'record-ico' }, icon('trophy', 18)),
        el('div', {}, el('div', { class: 'rec-name' }, r.name), el('div', { class: 'muted small' }, recordLine(r))))))) : null,
    el('section', { class: 'card' },
      el('div', { class: 'label section-label' }, icon('bolt', 14), 'Next time'),
      el('p', { class: 'muted small' }, "What to lift next time, and why. You don't have to remember it."),
      el('ul', { class: 'nt-list' }, sum.exercises.map(ex => row(ex, dayName(sum.day))))));
  const offer = await offerCard().catch(() => null);
  if (offer) main.append(offer);
  main.append(el('div', { class: 'sticky-cta' }, el('button', { type: 'button', class: 'btn-primary wide', onclick: () => { app.summary = null; app.go('today'); } }, 'Done')));
}
