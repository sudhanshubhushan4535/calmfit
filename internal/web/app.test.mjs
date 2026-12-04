// node --test (make test): the app's pure modules, without a browser.
import test from 'node:test';
import assert from 'node:assert/strict';
import { kg, target, sets, dayName, stepWeight, stepReps, friendly } from './static/app/format.js';
import { parse } from './static/app/router.js';

test('kg drops trailing zeros', () => {
  assert.equal(kg(20000), '20');
  assert.equal(kg(12500), '12.5');
  assert.equal(kg(1250), '1.25');
});

test('targets and set lists', () => {
  assert.equal(target({ weight_g: 22500, reps: 10 }), '22.5 kg × 10');
  assert.equal(sets([{ weight_g: 20000, reps: 12 }, { weight_g: 22500, reps: 10 }]), '20×12 · 22.5×10');
  assert.equal(dayName('pull'), 'Pull');
  assert.equal(dayName(''), '');
});

test('weight stepper never goes below one step', () => {
  assert.equal(stepWeight(10000, 2500, 1), 12500);
  assert.equal(stepWeight(2500, 2500, -1), 2500);
  assert.equal(stepWeight(5000, 2500, -1), 2500);
});

test('rep stepper stays within 1-50', () => {
  assert.equal(stepReps(1, -1), 1);
  assert.equal(stepReps(50, 1), 50);
  assert.equal(stepReps(12, -1), 11);
});

test('friendly error text', () => {
  assert.match(friendly({ code: 'network', status: 0 }), /kept on this phone/);
  assert.match(friendly({ code: 'x', status: 503 }), /our side/);
  assert.equal(friendly({ code: 'no_sets_logged', status: 409 }), 'Log at least one set before finishing.');
});

test('router parses hashes, defaulting to today', () => {
  assert.deepEqual(parse('#/workout'), { name: 'workout' });
  assert.deepEqual(parse('#/plate/'), { name: 'plate' });
  assert.deepEqual(parse(''), { name: 'today' });
  assert.deepEqual(parse('#/../x'), { name: 'today' });
  assert.deepEqual(parse('#/routine/new'), { name: 'routine', id: 'new' });
  assert.deepEqual(parse('#/routine/3f2a9c1e-1b2c-4d5e-8f90-123456789abc'), { name: 'routine', id: '3f2a9c1e-1b2c-4d5e-8f90-123456789abc' });
  assert.deepEqual(parse('#/routine/a b'), { name: 'today' });
});

import { Queue, memoryStorage, safeStorage, flush, retryable } from './static/app/pending.js';

const set = (n, reps = 12, ex = 'Squat') => ({ exercise_id: ex, set_number: n, weight_g: 40000, reps });
const err = status => Object.assign(new Error('x'), { status });

test('queue persists per workout and replaces the same set', () => {
  const s = memoryStorage();
  const q = new Queue(s, 'w1');
  q.add(set(1)); q.add(set(2)); q.add(set(1, 10));
  assert.deepEqual(q.list().map(x => [x.set_number, x.reps]), [[2, 12], [1, 10]]);
  assert.equal(new Queue(s, 'w1').list().length, 2, 'survives a reload (same storage)');
  assert.equal(new Queue(s, 'w2').list().length, 0, 'other workouts are separate');
  q.remove(set(2)); q.remove(set(1));
  assert.equal(s.getItem('calmfit.pending.w1'), null, 'empty queue leaves nothing behind');
});

test('flush sends in order and stops at the first retryable failure', async () => {
  const q = new Queue(memoryStorage(), 'w');
  [1, 2, 3].forEach(n => q.add(set(n)));
  const sent = [];
  const r = await flush(q, async s => { sent.push(s.set_number); if (s.set_number === 2) throw err(0); return { id: s.set_number }; });
  assert.deepEqual(sent, [1, 2], 'set 3 is never sent before set 2');
  assert.deepEqual(q.list().map(x => x.set_number), [2, 3]);
  assert.equal(r.saved.length, 1);
  assert.equal(r.error.status, 0);
});

test('flush drops a rejected set (4xx) and keeps going; 5xx is retryable', async () => {
  const q = new Queue(memoryStorage(), 'w');
  [1, 2].forEach(n => q.add(set(n)));
  const r = await flush(q, async s => { if (s.set_number === 1) throw err(400); return {}; });
  assert.equal(r.rejected.length, 1);
  assert.equal(r.saved.length, 1);
  assert.equal(q.list().length, 0);
  assert.equal(retryable(err(503)), true);
  assert.equal(retryable(err(409)), false);
});

test('safeStorage falls back to memory when storage throws', () => {
  const broken = { getItem() { throw new Error('denied'); }, setItem() { throw new Error('denied'); }, removeItem() { throw new Error('denied'); } };
  const q = new Queue(safeStorage(broken), 'w');
  q.add(set(1));
  assert.equal(q.list().length, 1);
});

import { weekday } from './static/app/format.js';
test('weekday names a local date without timezone shift', () => {
  assert.equal(weekday('2026-11-12'), 'Thu');
  assert.equal(weekday('2026-11-16'), 'Mon');
});

import { change, shiftDate, scale } from './static/app/format.js';
test('review lines, week shifting and chart scaling', () => {
  assert.equal(change({ name: 'Lat Pulldown', from: { weight_g: 40000, reps: 13 }, to: { weight_g: 45000, reps: 12 } }), 'Lat Pulldown: 40 → 45 kg');
  assert.equal(change({ name: 'Hammer Curl', from: { weight_g: 10000, reps: 8 }, to: { weight_g: 10000, reps: 12 } }), 'Hammer Curl: 10 kg, 8 → 12 reps');
  assert.equal(shiftDate('2026-11-09', -1), '2026-11-08');
  assert.equal(shiftDate('2026-12-31', 1), '2027-01-01');
  assert.equal(scale(10, 0, 10, 20, 120), 20, 'max at the top');
  assert.equal(scale(0, 0, 10, 20, 120), 120, 'min at the bottom');
  assert.equal(scale(5, 5, 5, 20, 120), 70, 'flat series in the middle');
});

import { gisOptions, isStandalone } from './static/app/views/signin.js';
test('installed app signs in with redirect mode; a browser tab keeps the popup', () => {
  const callback = () => {};
  const tab = gisOptions({ clientId: 'c', standalone: false, origin: 'https://x.test', callback });
  assert.equal(tab.ux_mode, undefined, 'browser tab: default popup');
  assert.equal(tab.login_uri, undefined);
  assert.equal(tab.callback, callback);
  const app = gisOptions({ clientId: 'c', standalone: true, origin: 'https://x.test', callback });
  assert.equal(app.ux_mode, 'redirect');
  assert.equal(app.login_uri, 'https://x.test/auth/google/redirect');
  assert.equal(app.callback, callback, 'One Tap still uses the callback');
  assert.equal(app.client_id, 'c');
});

test('standalone detection: display-mode on Android/desktop, navigator.standalone on iPhone', () => {
  const win = (mm, st) => ({ matchMedia: () => ({ matches: mm }), navigator: { standalone: st } });
  assert.equal(isStandalone(win(true, undefined)), true);
  assert.equal(isStandalone(win(false, true)), true);
  assert.equal(isStandalone(win(false, undefined)), false);
});

import * as timer from './static/app/timer.js';
test('rest timer is a deadline: counts down, adjusts, never negative', () => {
  const t = timer.start(90, 1_000_000);
  assert.equal(timer.remaining(t, 1_000_000), 90);
  assert.equal(timer.remaining(t, 1_000_000 + 30_500), 60); // rounds up: 59.5 s left shows 60
  assert.equal(timer.remaining(t, 1_000_000 + 200_000), 0);
  const longer = timer.adjust(t, 15, 1_000_000 + 30_000);
  assert.equal(timer.remaining(longer, 1_000_000 + 30_000), 75);
  const skipped = timer.adjust(t, -600, 1_000_000);
  assert.equal(timer.remaining(skipped, 1_000_000), 0);
  assert.equal(timer.progress(t, 1_000_000 + 45_000), 0.5);
  assert.equal(timer.clock(75), '1:15');
  assert.equal(timer.clock(5), '0:05');
});

import { estimateMinutes, plannedSets, duration, volume, weekLine, streakLine, recordLine, shortDate, monthYear, setLabel } from './static/app/format.js';
test('workout overview: planned sets and a simple duration estimate', () => {
  const exs = [{ planned_sets: 3, rest_s: 120 }, { planned_sets: 4, rest_s: 60 }];
  assert.equal(plannedSets(exs), 7);
  // 2×60 setup + 7×40 work + 2×120 + 3×60 rest = 820 s ≈ 15 min
  assert.equal(estimateMinutes(exs), 15);
  assert.equal(estimateMinutes([]), 5);
  assert.equal(duration(48 * 60), '48 min');
  assert.equal(duration(65 * 60), '1 h 05 min');
  assert.equal(volume(6_996_400), '6,996 kg');
});

test('weekly target copy is forgiving', () => {
  assert.equal(weekLine({ done: 2, target: 3 }), '2 of 3 workouts this week. Just 1 more to hit your target.');
  assert.equal(weekLine({ done: 1, target: 4 }), '1 of 4 workouts this week. 3 more to hit your target.');
  assert.match(weekLine({ done: 0, target: 3 }), /starts with one workout/);
  assert.match(weekLine({ done: 4, target: 3 }), /Target hit.*Bonus/);
  assert.equal(streakLine(0), 'Hit your weekly target to start a streak.');
  assert.equal(streakLine(3), '3 weeks in a row on target');
  for (const s of [weekLine({ done: 0, target: 3 }), streakLine(0)]) assert.doesNotMatch(s, /miss|fail|broke|lost/i);
});

test('completion copy, records and dates', () => {
  assert.equal(recordLine({ kind: 'heaviest', weight_g: 27500, reps: 6, prev_best: { weight_g: 25000, reps: 8 } }), 'Heaviest ever: 27.5 kg × 6 (was 25 kg)');
  assert.equal(recordLine({ kind: 'reps_at_weight', weight_g: 0, reps: 18, prev_best: { weight_g: 0, reps: 15 } }), 'Bodyweight: 18 reps (best was 15)');
  assert.equal(shortDate('2026-11-26'), 'Nov 26');
  assert.equal(shortDate('2026-11-26', 2026), 'Nov 26');
  assert.equal(shortDate('2025-11-22', 2026), 'Nov 22, 2025');
  assert.equal(monthYear('2025-11-22'), "Nov '25");
  assert.equal(setLabel({ weight_g: 60000, reps: 12 }), '60 kg × 12');
  assert.equal(setLabel({ weight_g: 0, reps: 15 }), '15 reps');
});

test('skipping the rest turns the timer off for that exercise only', () => {
  let off = [];
  assert.equal(timer.isOff(off, 'Barbell_Squat'), false);
  off = timer.turnOff(off, 'Barbell_Squat');
  off = timer.turnOff(off, 'Barbell_Squat'); // twice is the same as once
  assert.deepEqual(off, ['Barbell_Squat']);
  assert.equal(timer.isOff(off, 'Barbell_Squat'), true);
  assert.equal(timer.isOff(off, 'Leg_Extensions'), false, 'the next exercise keeps its timer');
});

import { score, compareSets, trendChip, headline, trendOf } from './static/app/format.js';
test('strength vs last time: fair across weights and reps, short and kind', () => {
  // The real incline sessions: best set 27.5×10 both times.
  const prev = [{ weight_g: 27500, reps: 10 }, { weight_g: 27500, reps: 7 }, { weight_g: 25000, reps: 10 }];
  const cur = [{ weight_g: 25000, reps: 12 }, { weight_g: 27500, reps: 10 }, { weight_g: 25000, reps: 5 }];
  const c = compareSets(prev, cur);
  assert.equal(c.trend, 'same');
  assert.deepEqual(trendChip(c), { trend: 'same', text: '= Same as last time' });
  assert.ok(score({ weight_g: 27500, reps: 10 }) > score({ weight_g: 25000, reps: 12 }));
  const up = compareSets([{ weight_g: 25000, reps: 12 }], [{ weight_g: 27500, reps: 10 }]);
  assert.equal(up.strength_pct, 4.8);
  assert.equal(trendChip(up).text, '↑ +4.8%');
  const down = compareSets([{ weight_g: 60000, reps: 10 }], [{ weight_g: 57500, reps: 8 }]);
  assert.match(trendChip(down).text, /^↓ \d/);
  assert.doesNotMatch(trendChip(down).text, /fail|bad|weak/i);
  assert.equal(compareSets([], cur), null);
  assert.equal(trendOf(1.4), 'same');
});

test('completion headline: strength first, one line', () => {
  const ex = (name, trend, strength_pct) => ({ name, vs_last: { trend, strength_pct } });
  assert.deepEqual(headline([ex('Incline', 'up', 3.6), ex('Fly', 'up', 1.9), ex('Press', 'same', 0)]), { title: '2 lifts stronger', sub: 'Incline +3.6%' });
  assert.equal(headline([ex('Incline', 'up', 3.6), ex('Fly', 'down', -4)]).title, '1 stronger · 1 lower');
  assert.equal(headline([ex('Incline', 'same', 0)]).title, 'Strength held');
  assert.equal(headline([ex('Incline', 'down', -3)]).title, 'A lighter day');
  assert.equal(headline([{ name: 'New' }]).title, 'Baseline set');
});
