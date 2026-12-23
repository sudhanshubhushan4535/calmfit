// Workout tab (D55): the active routine and its next day, every routine with a one-tap switch
// (positions are kept per routine), create/edit, and the exercise library.
import { api } from '../api.js';
import { el, screen, showError, busy, toast, thumb } from '../ui.js';
import { dayName, count, buildupLine } from '../format.js';
import { icon } from '../icons.js';
import { openPicker } from './picker.js';
import { openSwitcher } from './switcher.js';

function exerciseCount(r) {
  return r.days.reduce((a, d) => a + d.exercises.length, 0);
}

function activeCard(app, r) {
  const nd = r.days[r.next_day_index] || r.days[0];
  return el('section', { class: 'hero-card compact' },
    el('div', { class: 'hero-top' },
      el('span', { class: 'pill' }, icon('check', 14), 'Active routine'),
      r.builtin ? el('span', { class: 'hero-label' }, 'Built-in') : null),
    el('h2', { class: 'hero-title sm' }, r.name),
    el('div', { class: 'day-strip' }, r.days.map((d, i) => el('span', { class: 'day-chip' + (i === r.next_day_index ? ' next' : '') },
      i === r.next_day_index ? icon('play', 12) : null, dayName(d.name)))),
    el('p', { class: 'hero-note' }, `Next: ${dayName(nd.name)} · ${count(nd.exercises.length, 'exercise')}. It waits for you; missed days never reset it.`),
    r.buildup ? el('p', { class: 'hero-note' }, buildupLine(r.buildup)) : null,
    el('div', { class: 'hero-actions' },
      el('button', { type: 'button', class: 'btn-lime', onclick: () => app.go('overview') }, icon('play', 18), 'Start next workout'),
      el('button', { type: 'button', class: 'btn-ghost-light', onclick: () => openSwitcher(app) }, icon('swap', 16), 'Switch')));
}

function routineCard(app, r, reload) {
  const open = el('div', { class: 'r-days', hidden: true }, r.days.map(d => el('div', { class: 'r-day' },
    el('div', { class: 'r-day-name' }, dayName(d.name)),
    el('div', { class: 'r-day-ex' }, d.exercises.map(x => el('span', { class: 'mini-ex' }, thumb({ ...x, id: x.exercise_id }, 22), x.name))))));
  return el('section', { class: 'card r-card' + (r.active ? ' active' : '') },
    el('div', { class: 'r-head' },
      el('div', {},
        el('div', { class: 'r-name' }, r.name, r.builtin ? el('span', { class: 'tag' }, 'Built-in') : null, r.active ? el('span', { class: 'tag on' }, 'Active') : null),
        el('div', { class: 'muted small' }, `${r.days.length} day${r.days.length === 1 ? '' : 's'} · ${count(exerciseCount(r), 'exercise')} · next: ${dayName((r.days[r.next_day_index] || {}).name)}`),
        r.buildup ? el('div', { class: 'muted small' }, buildupLine(r.buildup)) : null),
      el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Show days', onclick: ev => {
        open.hidden = !open.hidden;
        ev.currentTarget.replaceChildren(icon(open.hidden ? 'down' : 'up', 20));
      } }, icon('down', 20))),
    open,
    el('div', { class: 'row' },
      r.active ? null : el('button', { type: 'button', class: 'btn-secondary', onclick: ev => busy(ev.currentTarget, async () => {
        try { await api('POST', `/routines/${r.id}/activate`); toast(`${r.name} is active. It picks up where you left it.`); reload(); }
        catch (e) { showError(e); }
      }) }, 'Use this routine'),
      // The built-in routine stays as it is; "Customise" starts a copy you own (sets, reps, exercises).
      r.builtin ? el('button', { type: 'button', class: 'btn-ghost', onclick: () => app.go('routine', 'copy') }, icon('edit', 16), 'Customise a copy')
        : el('button', { type: 'button', class: 'btn-ghost', onclick: () => app.go('routine', r.id) }, icon('edit', 16), 'Edit')));
}

export default async function routines(app) {
  const render = async () => {
    const { routines: all } = await api('GET', '/routines');
    const active = all.find(r => r.active) || all[0];
    screen(
      el('header', { class: 'page-head' }, el('h1', {}, 'Workout'), el('p', { class: 'muted' }, 'Your routines rotate in order. No calendar, no guilt.')),
      activeCard(app, active),
      // Pilot feedback (D74): people never found this below the list, so it sits right under the active routine.
      el('button', { type: 'button', class: 'create-card', onclick: () => app.go('routine', 'new') },
        el('span', { class: 'quick-ico' }, icon('plus', 22)),
        el('div', {}, el('strong', {}, 'Build your own routine'), el('div', { class: 'muted small' }, 'Name your days (Push A, Pull A, Legs…), pick exercises, and choose 1–10 sets for each.'))),
      el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Your routines'),
        el('button', { type: 'button', class: 'link', onclick: () => app.go('routine', 'new') }, icon('plus', 16), 'New routine')),
      all.map(r => routineCard(app, r, () => render().catch(showError))),
      el('button', { type: 'button', class: 'card lib-card', onclick: () => openPicker() },
        el('span', { class: 'quick-ico' }, icon('search', 20)),
        el('div', {}, el('strong', {}, 'Exercise library'), el('div', { class: 'muted small' }, '130 exercises, including planks and carries, with how-to and your history')),
        icon('next', 20)));
  };
  await render();
}
