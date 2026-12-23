// Home: greeting, the next workout (the one obvious action), the weekly target with its forgiving
// streak, the last workout (opens the history cards) and today's plate. D65 dropped the quick-action
// row: every shortcut repeated a tab or the routine button on the workout card.
import { api } from '../api.js';
import { el, screen, ring, toast, showError, busy } from '../ui.js';
import { dayName, minutesFor, comeback, plannedSets, weekLine, streakLine, shortDate, volume, count } from '../format.js';
import { icon } from '../icons.js';
import { openSwitcher } from './switcher.js';

function greeting(me, back) {
  const h = new Date().getHours();
  const part = h < 5 ? 'Up late' : h < 12 ? 'Good morning' : h < 17 ? 'Good afternoon' : 'Good evening';
  const first = (me.name || '').split(' ')[0];
  if (back) return first ? `Welcome back, ${first}` : 'Welcome back';
  return first ? `${part}, ${first}` : part;
}

function today() {
  return new Date().toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' });
}

function header(app, next, back) {
  const initial = ((app.me.name || app.me.email || '?')[0] || '?').toUpperCase();
  const day = dayName(next.day);
  return el('header', { class: 'home-head' },
    el('div', {}, el('div', { class: 'eyebrow muted-eyebrow' }, today()), el('h1', { class: 'hello' }, greeting(app.me, back)),
      el('p', { class: 'today-line' }, el('span', { class: 'today-dot', 'aria-hidden': 'true' }),
        next.in_progress_workout_id ? ['Today: finish your ', el('b', {}, day), ' workout'] : ['Today\'s step: ', el('b', {}, day)])),
    el('a', { class: 'avatar', href: '#/account', 'aria-label': 'Profile and settings' }, initial));
}

// comebackCard explains a lighter start before it surprises anyone (R21, D81), with a way out.
function comebackCard(app, next, cb) {
  if (next.in_progress_workout_id) return null;
  const flip = (on, text) => el('button', { type: 'button', class: 'cb-flip', onclick: () => { app.usualWeights = on; app.render(); } }, text);
  if (app.usualWeights) return el('p', { class: 'cb-off' }, 'Using your usual weights. ', flip(false, 'Start lighter instead'));
  if (!cb) return null;
  return el('div', { class: 'cb-card' },
    el('strong', { class: 'cb-title' }, cb.title),
    el('ul', { class: 'cb-rows' }, cb.rows.map(r => el('li', {},
      el('span', {}, el('b', {}, r.name), `, ${r.note}`), el('b', { class: 'cb-to' }, r.to)))),
    el('div', { class: 'cb-foot' }, el('span', {}, 'You build back up from here.'), flip(true, 'Use my old weights')));
}

function hero(app, next, cb) {
  const resuming = !!next.in_progress_workout_id;
  const n = next.exercises.length;
  const groups = [...new Set(next.exercises.map(e => e.muscle_group).filter(Boolean))].slice(0, 4);
  return el('section', { class: 'hero-card' },
    el('div', { class: 'hero-top' },
      resuming ? el('span', { class: 'pill' }, icon('layers', 14), next.routine_name || 'Your routine')
        : el('button', { type: 'button', class: 'pill pill-btn', 'aria-label': `Routine: ${next.routine_name || 'Your routine'}. Switch routine`, onclick: () => openSwitcher(app) },
          icon('layers', 14), next.routine_name || 'Your routine', el('span', { class: 'pill-change' }, 'Change', icon('down', 14))),
      el('span', { class: 'hero-label' }, resuming ? 'In progress' : next.day_count > 1 ? `Day ${next.day_index + 1} of ${next.day_count}` : 'Today')),
    // Only when resuming: "Your next workout" read as not-today, and the line above says it's today's.
    resuming ? el('div', { class: 'hero-kicker' }, 'Pick up where you left off') : null,
    el('h2', { class: 'hero-title' }, dayName(next.day)),
    el('div', { class: 'hero-meta' },
      el('span', {}, icon('clock', 16), `~${minutesFor(next)} min`),
      el('span', {}, icon('dumbbell', 16), `${n} exercise${n === 1 ? '' : 's'}`),
      el('span', {}, icon('layers', 16), count(plannedSets(next.exercises), 'set'))),
    groups.length ? el('div', { class: 'hero-groups' }, groups.map(g => el('span', {}, g.replace('_', ' ')))) : null,
    comebackCard(app, next, cb),
    el('div', { class: 'hero-actions' },
      el('button', { type: 'button', class: 'btn-lime', onclick: () => (resuming ? app.go('workout') : app.go('overview')) },
        icon('play', 18), resuming ? 'Resume workout' : 'Start workout'),
      resuming ? null : el('button', { type: 'button', class: 'btn-ghost-light', onclick: () => app.go('overview') }, 'Preview')),
    el('p', { class: 'hero-note' }, 'Missed a day? Nothing breaks. This workout waits for you.'),
    skipButton(app, next));
}

// skipButton moves the routine past this day without logging anything (D64). Two taps, like Finish.
function skipButton(app, next) {
  if (next.day_count < 2) return null;
  let armed = false;
  const day = dayName(next.day);
  const btn = el('button', { type: 'button', class: 'hero-skip', onclick: ev => busy(ev.currentTarget, async () => {
    if (!armed) { armed = true; btn.textContent = `Skip ${day}? Tap again`; return; }
    try {
      const p = await api('POST', '/workouts/skip');
      toast(`Skipped ${day}. Next up: ${dayName(p.day)}.`);
      app.render();
    } catch (e) {
      armed = false;
      btn.textContent = `Skip ${day} day`;
      if (e.code === 'workout_in_progress') toast('You have sets logged today. Finish this workout instead.');
      else showError(e);
    }
  }) }, `Skip ${day} day`);
  return btn;
}

function weekCard(w) {
  if (!w) return null;
  const frac = w.target ? Math.min(1, w.done / w.target) : 0;
  return el('section', { class: 'card week-card p-mint' },
    ring(frac, 84, el('div', { class: 'ring-num' }, `${w.done}`), el('div', { class: 'ring-of' }, `of ${w.target}`)),
    el('div', { class: 'week-text' },
      el('div', { class: 'label' }, 'This week'),
      el('p', { class: 'week-line' }, weekLine(w)),
      el('div', { class: 'streak' + (w.streak ? ' on' : '') }, icon('flame', 16), streakLine(w.streak))));
}

function lastCard(app, last) {
  if (!last) {
    return el('div', { class: 'card tile-card p-peach' }, el('div', { class: 'label' }, 'Last workout'),
      el('div', { class: 'tile-big' }, 'None yet'), el('div', { class: 'muted tiny' }, 'Your first one is ready'));
  }
  // Tapping opens the workout history cards (D65), newest first: this workout is the first card.
  return el('a', { class: 'card tile-card p-peach', href: '#/progress', onclick: () => { app.progressFocus = 'history'; } },
    el('div', { class: 'label' }, 'Last workout'),
    el('div', { class: 'tile-big' }, dayName(last.day)),
    el('div', { class: 'muted tiny' }, `${shortDate(last.date)} · ${last.sets} sets · ${volume(last.volume_g)}`));
}

function plateCard(plate) {
  const t = plate && plate.today;
  return el('a', { class: 'card tile-card p-butter', href: '#/plate' },
    el('div', { class: 'label' }, 'Plate check'),
    el('div', { class: 'tile-big' }, t && t.logged ? `${t.percent}%` : 'Tap after meals'),
    el('div', { class: 'muted tiny' }, plate && plate.streak ? `${plate.streak} good day${plate.streak === 1 ? '' : 's'} in a row` : 'Protein + fiber, no counting'));
}

export default async function home(app) {
  const [next, week, plate, recent] = await Promise.all([
    api('GET', '/workouts/next' + (app.usualWeights ? '?weights=usual' : '')),
    api('GET', '/week').catch(() => null),
    api('GET', '/plate').catch(() => null),
    api('GET', '/workouts/recent?limit=1').catch(() => ({ workouts: [] })),
  ]);
  const cb = comeback(next.exercises);
  screen(
    header(app, next, !!cb && cb.many),
    hero(app, next, cb),
    weekCard(week),
    el('div', { class: 'tile-grid' }, lastCard(app, recent.workouts[0]), plateCard(plate)));
}
