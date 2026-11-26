// Onboarding (spec step 2): pick gym days per week → routine assigned → the rotation explainer.
import { api } from '../api.js';
import { el, screen, showError, busy } from '../ui.js';

export function explainer() {
  return el('p', { class: 'explainer' },
    'Your workouts follow Push → Pull → Legs. Your next workout is whatever comes after your last one.');
}

// Step 1: gym days per week (the weekly target). Step 2: the first workout (default Push).
export default async function onboarding(app) {
  const pick = days => () => chooseStart(app, days);
  screen(el('section', { class: 'card center onboard' },
    el('div', { class: 'label' }, 'Step 1 of 2'),
    el('h1', {}, 'How many days a week do you go to the gym?'),
    el('div', { class: 'choices' },
      [2, 3, 4, 5, 6].map(d => el('button', { type: 'button', class: 'choice', onclick: pick(d) }, String(d)))),
    el('p', { class: 'muted small' }, 'This is your weekly target. You can change it later.')));
}

function chooseStart(app, days) {
  const start = day => async ev => busy(ev.currentTarget, async () => {
    try {
      await api('POST', '/onboarding', { days_per_week: days, start_day: day });
    } catch (e) { return showError(e); }
    screen(el('section', { class: 'card center' },
      el('h1', {}, "You're set"),
      explainer(),
      el('p', { class: 'muted' }, 'Missed a day? Nothing breaks. The next workout just waits for you.'),
      el('button', { type: 'button', class: 'primary', onclick: () => app.go('today') }, 'See your first workout')));
  });

  screen(el('section', { class: 'card center onboard' },
    el('div', { class: 'label' }, 'Step 2 of 2'),
    el('h1', {}, 'Which workout do you want to start with?'),
    el('div', { class: 'choices' },
      [['push', 'Push'], ['pull', 'Pull'], ['legs', 'Legs']].map(([d, t], i) =>
        el('button', { type: 'button', class: 'choice wide-choice' + (i === 0 ? ' on' : ''), onclick: start(d) }, t))),
    el('p', { class: 'muted small' }, 'Push is a good default. After that the routine rotates in order.')));
}
