// Workout overview (before starting): name, routine, exercises, planned sets, an estimated duration,
// the equipment needed, and each exercise's target with its how-to and history one tap away.
import { api, track } from '../api.js';
import { el, screen, iconBtn } from '../ui.js';
import { dayName, minutesFor, plannedSets, setLabel, buildupLine } from '../format.js';
import { icon } from '../icons.js';
import { historySheet, howToSheet, thumbLink } from './sheets.js';

const EQUIP = { barbell: 'Barbell', dumbbell: 'Dumbbells', machine: 'Machine', cable: 'Cable', kettlebell: 'Kettlebell', ez_bar: 'EZ bar', bands: 'Band', '': 'Bodyweight' };

// rxLabel is the prescription in gym shorthand: "3 × 12/10/8" or "4 × 8–12".
export function rxLabel(ex) {
  if (ex.measure === 'time') return `${ex.planned_sets} ${ex.planned_sets === 1 ? 'hold' : 'holds'} · timed`;
  if (ex.measure === 'distance') return `${ex.planned_sets} ${ex.planned_sets === 1 ? 'carry' : 'carries'} · metres`;
  if (ex.prescription) {
    const p = ex.prescription;
    return `${p.sets} × ${p.reps_low === p.reps_high ? p.reps_low : `${p.reps_low}–${p.reps_high}`}`;
  }
  return `${ex.planned_sets || 3} × ${(ex.rep_targets || []).join('/')}`;
}

function row(ex, i) {
  const plan = ex.plan;
  const target = plan ? plan.sets.map(setLabel)[0] : null;
  return el('li', { class: 'ov-row' },
    el('span', { class: 'ov-n' }, String(i + 1)),
    thumbLink(ex, 52),
    el('div', { class: 'ov-main' },
      el('div', { class: 'ov-name' }, ex.name),
      el('div', { class: 'muted small' }, rxLabel(ex)),
      el('div', { class: 'ov-target' }, target ? 'Set 1: ' + target : 'First time: you pick a weight'),
      plan ? el('div', { class: 'why tiny' }, plan.summary) : null),
    el('div', { class: 'ov-acts' },
      iconBtn('info', 'How to do ' + ex.name, () => howToSheet(ex)),
      iconBtn('history', 'History of ' + ex.name, () => historySheet(ex, plan ? plan.sets : null))));
}

export default async function overview(app) {
  const next = await api('GET', '/workouts/next' + (app.usualWeights ? '?weights=usual' : ''));
  track('next_target_viewed'); // every exercise's next target is on screen (D48)
  const exs = next.exercises;
  const equipment = [...new Set(exs.map(e => e.equipment || ''))];
  const resuming = !!next.in_progress_workout_id;
  screen(
    el('header', { class: 'ov-hero' },
      el('div', { class: 'ov-bar' },
        el('button', { type: 'button', class: 'icon-btn light', 'aria-label': 'Back', onclick: () => history.length > 1 ? history.back() : app.go('today') }, icon('back', 20)),
        el('span', { class: 'pill light' }, next.routine_name)),
      el('div', { class: 'hero-kicker' }, next.day_count > 1 ? `Day ${next.day_index + 1} of ${next.day_count}` : 'Workout'),
      el('h1', { class: 'ov-title' }, dayName(next.day)),
      next.buildup ? el('div', { class: 'hero-kicker' }, buildupLine(next.buildup)) : null),
    el('div', { class: 'stat-tiles' },
      el('div', { class: 'stat-tile' }, el('div', { class: 'label' }, icon('clock', 14), 'Time'), el('div', { class: 'stat-num' }, `~${minutesFor(next)}`, el('small', {}, 'min'))),
      el('div', { class: 'stat-tile' }, el('div', { class: 'label' }, icon('dumbbell', 14), 'Exercises'), el('div', { class: 'stat-num' }, String(exs.length))),
      el('div', { class: 'stat-tile' }, el('div', { class: 'label' }, icon('layers', 14), 'Sets'), el('div', { class: 'stat-num' }, String(plannedSets(exs))))),
    el('section', { class: 'section' }, el('div', { class: 'label section-label' }, "You'll need"),
      el('div', { class: 'chips' }, equipment.map(e => el('span', { class: 'chip static' }, EQUIP[e] || e)))),
    el('section', { class: 'section' }, el('div', { class: 'label section-label' }, 'Exercises'),
      // Pilot feedback: people read the list as all-or-nothing and never found swap or their own
      // routine. Say it above the list, before they read it as compulsory (D64, D74).
      el('p', { class: 'small ov-hint' }, icon('swap', 14),
        el('span', {}, el('strong', {}, 'Not every exercise is compulsory. '),
          'You can swap or skip any exercise during your workout. Skipped exercises come back next time; your routine stays the same.')),
      el('ol', { class: 'ov-list' }, exs.map(row)),
      next.routine_id
        ? el('button', { type: 'button', class: 'link', onclick: () => app.go('routine', next.routine_id) }, icon('edit', 16), 'Edit this routine: exercises, sets and reps')
        : el('button', { type: 'button', class: 'link', onclick: () => app.go('routine', 'new') }, icon('plus', 16), 'Build your own routine: your exercises, sets and reps')),
    el('p', { class: 'muted small center' }, 'Each set is saved the moment you log it.'),
    el('div', { class: 'sticky-cta' },
      el('button', { type: 'button', class: 'btn-primary wide', onclick: () => app.startWorkout() }, icon('play', 18), resuming ? 'Resume workout' : 'Start workout')));
}
