// Workout complete (spec step 4, the aha; D56, D58): one strength headline, three small stats,
// records when there are any, the week, then "next time" for every exercise with its one-line why,
// then the reminder offer (spec step 5). Nothing else: the screen stays quiet.
import { track } from '../api.js';
import { el, screen, ring } from '../ui.js';
import { dayName, volume, duration, recordLine, weekLine, streakLine, setLabel, headline, trendChip, factLine, isTimed } from '../format.js';
import { icon } from '../icons.js';
import { offerCard } from '../reminders.js';

function stat(label, value) {
  return el('div', { class: 'done-stat' }, el('div', { class: 'label light' }, label), el('div', { class: 'done-num' }, value));
}

function row(ex, day) {
  if (ex.skipped) {
    return el('li', { class: 'nt-row' }, el('div', { class: 'nt-head' }, el('span', { class: 'nt-name' }, ex.name)),
      el('p', { class: 'muted small' }, `Skipped today. It's back on your next ${day} day.`));
  }
  const chip = trendChip(ex.vs_last, ex.this_session && ex.this_session.plan);
  const done = ex.this_session && ex.this_session.done;
  const timed = done && done.some(isTimed); // holds and carries: what you did, not a strength trend (R19)
  return el('li', { class: 'nt-row' },
    el('div', { class: 'nt-head' }, el('span', { class: 'nt-name' }, ex.name),
      timed ? el('span', { class: 'trend-chip t-same' }, 'Done')
        : chip ? el('span', { class: 'trend-chip t-' + chip.trend }, chip.text) : el('span', { class: 'trend-chip t-same' }, 'Baseline')),
    timed ? el('div', { class: 'next-sets muted' }, 'Today: ' + done.map(setLabel).join(' · ')) : null,
    !timed && chip ? el('p', { class: 'muted small' }, factLine(ex.vs_last)) : null, // what changed vs last time (D75)
    ex.next ? el('div', { class: 'next-sets' }, 'Next: ' + ex.next.sets.map(setLabel).join(' · ')) : null,
    ex.next ? el('p', { class: 'why small' }, ex.next.summary) : null);
}

export default async function next(app) {
  const sum = app.summary;
  if (!sum) return app.go('today'); // a reload lands here without a summary; Home shows the next workout
  track('next_target_viewed');
  const s = sum.stats || {};
  const w = sum.week;
  const h = headline(sum.exercises);
  const main = screen(
    el('section', { class: 'done-hero' },
      el('div', { class: 'done-top' }, el('span', { class: 'pill light' }, icon('check', 14), 'Workout complete'),
        el('span', { class: 'tiny dim' }, dayName(sum.day))),
      el('h1', { class: 'done-title' }, h.title),
      el('p', { class: 'done-msg' }, h.sub),
      el('div', { class: 'done-grid three' },
        stat('Duration', duration(s.duration_s || 0)),
        stat('Sets', `${s.sets_done}/${s.sets_planned}`),
        stat('Volume', volume(s.volume_g || 0)))),
    sum.records && sum.records.length ? el('section', { class: 'card' },
      el('div', { class: 'label section-label' }, icon('trophy', 14), sum.records.length === 1 ? 'New PR' : 'New PRs'),
      el('ul', { class: 'records' }, sum.records.map(r => el('li', { class: 'record' },
        el('span', { class: 'record-ico' }, icon('trophy', 18)),
        el('div', {}, el('div', { class: 'rec-name' }, r.name), el('div', { class: 'muted small' }, recordLine(r))))))) : null,
    w ? el('section', { class: 'card week-card' },
      ring(w.target ? Math.min(1, w.done / w.target) : 0, 76, el('div', { class: 'ring-num' }, String(w.done)), el('div', { class: 'ring-of' }, `of ${w.target}`)),
      el('div', { class: 'week-text' }, el('p', { class: 'week-line' }, weekLine(w)),
        el('div', { class: 'streak' + (w.streak ? ' on' : '') }, icon('flame', 16), streakLine(w.streak)))) : null,
    el('section', { class: 'card' },
      el('div', { class: 'label section-label' }, icon('bolt', 14), 'Next time'),
      el('ul', { class: 'nt-list' }, sum.exercises.map(ex => row(ex, dayName(sum.day))))));
  const offer = await offerCard().catch(() => null);
  if (offer) main.append(offer);
  main.append(el('div', { class: 'sticky-cta' }, el('button', { type: 'button', class: 'btn-primary wide', onclick: () => { app.summary = null; app.go('today'); } }, 'Done')));
}
