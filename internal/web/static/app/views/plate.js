// Plate check (spec "Plate check"): after each of 3 meals, tap Protein ✓ and Fiber ✓. Shown as a
// daily score %, with the streak of good plate days. No grams, no calories, no guilt.
import { api } from '../api.js';
import { el, screen, showError, ring } from '../ui.js';
import { icon } from '../icons.js';
import { weekday } from '../format.js';

const MEALS = [['breakfast', 'Breakfast', 'sun'], ['lunch', 'Lunch', 'bowl'], ['dinner', 'Dinner', 'moon']];

let st = null; // {summary}

function toggle(meal, field) {
  const today = st.summary.today;
  const before = today.meals[meal] || { protein: false, fiber: false };
  const after = { ...before, [field]: !before[field] };
  today.meals[meal] = after; // show the tap at once
  render();
  api('PUT', `/plate/${today.date}/${meal}`, after)
    .then(async () => { st.summary = await api('GET', '/plate'); render(); }) // score + streak from the server
    .catch(e => { today.meals[meal] = before; render(); showError(e); });
}

function mealRow([meal, label, ic]) {
  const m = st.summary.today.meals[meal] || { protein: false, fiber: false };
  const btn = (field, text) => el('button', { type: 'button', class: `check ${field}` + (m[field] ? ' on' : ''),
    'aria-pressed': String(!!m[field]), 'aria-label': `${text} at ${label.toLowerCase()}`, onclick: () => toggle(meal, field) }, m[field] ? icon('check', 16) : null, text);
  return el('div', { class: 'meal m-' + meal }, el('span', { class: 'meal-name' }, el('span', { class: 'meal-ico', 'aria-hidden': 'true' }, icon(ic, 18)), label),
    el('div', { class: 'meal-checks' }, btn('protein', 'Protein'), btn('fiber', 'Fiber')));
}

function render() {
  if (!st || document.body.dataset.route !== 'plate') return;
  const { today, streak, days, good_day_min } = st.summary;
  screen(
    el('header', { class: 'page-head' }, el('h1', {}, 'Nutrition'), el('p', { class: 'muted' }, 'One question after each meal: protein and fiber on the plate?')),
    el('div', { class: 'rule', 'aria-label': 'The food rule: protein plus fiber, no calories, no grams' },
      el('span', { class: 'rule-chip' }, el('span', { class: 'chk' }, icon('check', 14)), 'Protein'),
      el('span', { class: 'rule-chip f' }, el('span', { class: 'chk' }, icon('check', 14)), 'Fiber'),
      el('s', {}, 'Calories'), el('s', {}, 'Grams')),
    el('section', { class: 'card plate-card' },
      el('div', { class: 'plate-top' },
        ring(today.logged ? today.percent / 100 : 0, 96, el('div', { class: 'ring-num' }, today.logged ? today.percent + '%' : '–'), el('div', { class: 'ring-of' }, 'today')),
        el('div', {},
          el('div', { class: 'label' }, 'Plate check'),
          el('div', { class: 'plate-state' }, today.good ? 'Good plate day ✓' : today.logged ? 'Keep going' : 'Tap after each meal'),
          el('div', { class: 'muted tiny' }, `Protein matters most: ${good_day_min} of ${today.max} points makes a good plate day.`))),
      MEALS.map(mealRow)),
    el('section', { class: 'card' },
      el('div', { class: 'section-row' }, el('div', { class: 'label' }, 'Your week'),
        streak > 0 ? el('div', { class: 'streak on' }, icon('flame', 16), `${streak} good ${streak === 1 ? 'day' : 'days'} in a row`) : null),
      el('div', { class: 'dots' }, days.map(d => el('div', { class: 'dot' + (d.good ? ' good' : d.logged ? ' logged' : '') },
        el('span', { class: 'dot-day' }, weekday(d.date)),
        el('span', { class: 'dot-val' }, d.logged ? d.percent + '%' : '·')))),
      el('p', { class: 'muted small' }, 'A day you skip doesn\'t break your streak.')),
    el('a', { class: 'card lib-card p-lav', href: '/guide/protein' },
      el('span', { class: 'quick-ico' }, icon('book', 20)),
      el('div', {}, el('strong', {}, 'Veg protein guide'), el('div', { class: 'muted small' }, 'What counts as protein? Paneer, soya, dal, curd and whey: practical portions.')),
      icon('next', 20)));
}

export default async function plate() {
  st = { summary: await api('GET', '/plate') };
  render();
}
