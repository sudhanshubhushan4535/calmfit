// node --test (make test): the app's pure modules, without a browser.
import test from 'node:test';
import assert from 'node:assert/strict';
import { kg, target, sets, dayName, stepWeight, stepReps, friendly, count, autoTargets, buildupLine, daySets, weeklyDirectSets } from './static/app/format.js';
import { parse } from './static/app/router.js';
import { plateScore, scaleItem, totals, fitSize } from './static/app/photo.js';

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
test('rest stopwatch: counts up, records only set n-1 → n of the same exercise, stops at 10 min', () => {
  const t0 = 1_000_000;
  const last = { exerciseId: 'Barbell_Squat', setNumber: 1, at: t0 };
  assert.equal(timer.elapsed(t0, t0 + 95_900), 95);
  assert.equal(timer.restFor(last, 'Barbell_Squat', 2, t0 + 95_000), 95);
  assert.equal(timer.restFor(last, 'Barbell_Squat', 3, t0 + 95_000), null, 'set 2 was skipped');
  assert.equal(timer.restFor(last, 'Leg_Extensions', 2, t0 + 95_000), null, 'another exercise');
  assert.equal(timer.restFor(last, 'Barbell_Squat', 1, t0 + 95_000), null, 'nothing before set 1');
  assert.equal(timer.restFor(null, 'Barbell_Squat', 2, t0), null);
  assert.equal(timer.restFor(last, 'Barbell_Squat', 2, t0 + 600_000), 600);
  assert.equal(timer.restFor(last, 'Barbell_Squat', 2, t0 + 601_000), null, 'over 10 min is a break');
  assert.equal(timer.running(last, t0 + 600_000), true);
  assert.equal(timer.running(last, t0 + 601_000), false, 'never logged again: the pill stops');
  assert.equal(timer.running(null, t0), false);
  assert.equal(timer.clock(75), '1:15');
  assert.equal(timer.clock(5), '0:05');
});

import { estimateMinutes, plannedSets, duration, volume, weekLine, streakLine, recordLine, shortDate, setLabel } from './static/app/format.js';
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
  assert.equal(recordLine({ kind: 'best', weight_g: 10000, reps: 12, prev_best: { weight_g: 12500, reps: 2 } }), '10 kg × 12 (was 12.5 kg × 2)');
  assert.equal(recordLine({ kind: 'best', weight_g: 0, reps: 18, prev_best: { weight_g: 0, reps: 15 } }), '18 reps (was 15 reps)');
  assert.equal(shortDate('2026-11-26'), 'Nov 26');
  assert.equal(setLabel({ weight_g: 60000, reps: 12 }), '60 kg × 12');
  assert.equal(setLabel({ weight_g: 0, reps: 15 }), '15 reps');
});

import { readFileSync } from 'node:fs';
import { score, compareSets, classifySet, trendChip, factLine, headline } from './static/app/format.js';
const sw = (w, r) => ({ weight_g: w, reps: r });
const asSets = raw => raw.map(([w, r]) => sw(w, r));

// The same cases run in internal/records (Go): the server's vs_last and the live chip must agree.
test('vs last time: the shared Go/JS cases', () => {
  const { cases } = JSON.parse(readFileSync(new URL('../records/testdata/compare_cases.json', import.meta.url)));
  assert.ok(cases.length >= 30, `only ${cases.length} cases`);
  for (const k of cases) {
    const c = compareSets(asSets(k.prev), asSets(k.cur));
    assert.deepEqual(c.sets.map(x => x.change), k.changes, k.name);
    assert.equal(c.trend, k.trend, k.name);
    assert.equal(c.overall, k.overall || '', k.name);
    if (k.numbers) assert.deepEqual(c.sets.map(x => x.number), k.numbers, k.name);
  }
  assert.equal(compareSets(null, [sw(10000, 6)]), null); // first time: no chip
  assert.equal(compareSets([sw(10000, 6)], []), null);
});

test('vs last time reads as facts and a plain verdict, never a percentage', () => {
  const fact = (prev, cur) => factLine(compareSets(asSets(prev), asSets(cur)));
  const chip = (prev, cur) => trendChip(compareSets(asSets(prev), asSets(cur))).text;
  const hammer = [[17500, 10], [20000, 8], [22500, 6]];
  assert.equal(fact(hammer, [[17500, 11], [20000, 9], [22500, 6]]), '+1 rep on sets 1 and 2');
  assert.equal(chip(hammer, [[17500, 11], [20000, 9], [22500, 6]]), '↑ Better');
  assert.equal(fact([[10000, 6]], [[7500, 8]]), 'Set 1: 7.5 kg × 8 (was 10 kg × 6)');
  assert.equal(chip([[10000, 6]], [[7500, 8]]), '↓ Lighter');
  assert.equal(fact([[10000, 6]], [[12500, 6]]), '+2.5 kg on set 1');
  assert.equal(fact([[10000, 6]], [[12500, 7]]), '+2.5 kg and +1 rep on set 1');
  assert.equal(fact([[10000, 6]], [[10000, 4]]), '2 fewer reps on set 1');
  assert.equal(fact([[60000, 10]], [[62500, 8]]), 'Set 1: 62.5 kg × 8 (was 60 kg × 10), about even');
  assert.equal(chip([[60000, 10]], [[62500, 8]]), '= Same as last time');
  assert.equal(fact([[20000, 10], [20000, 10], [20000, 10]], [[22500, 8], [22500, 8], [22500, 8]]), '22.5 kg × 8 (was 20 kg × 10) on every set');
  assert.equal(fact(hammer, [[17500, 11], [20000, 11], [22500, 7]]), '+1 rep on sets 1 and 3 · +3 reps on set 2');
  assert.equal(fact(hammer, [[17500, 10], [20000, 8], [22500, 6], [15000, 12]]), '+1 extra set');
  assert.equal(fact(hammer, [[17500, 11]]), '+1 rep on set 1 · 2 sets not done');
  assert.equal(fact(hammer, hammer), 'Same weights and reps as last time');
  assert.equal(fact([[0, 12]], [[5000, 8]]), 'Set 1: 5 kg × 8 (was 12 reps)');
  assert.equal(chip([[0, 12]], [[5000, 8]]), '↑ Better'); // was "↓ 47%": bodyweight scored as reps
  const mixed = compareSets(asSets([[10000, 6], [10000, 6], [10000, 5]]), asSets([[7500, 8], [10000, 6], [10000, 7]]));
  assert.equal(trendChip(mixed).text, '↕ Mixed · lower overall');
  assert.equal(factLine(mixed), 'Set 1: 7.5 kg × 8 (was 10 kg × 5) · +1 rep on set 3');
  for (const t of ['up', 'same', 'down', 'mixed']) assert.doesNotMatch(trendChip({ trend: t, overall: 'lower' }).text, /%|fail|bad|weak|off day/i);
  assert.ok(score(sw(27500, 10)) > score(sw(25000, 12)));
});

// The same properties as TestCompareProperties in Go, over a seeded generator.
test('vs last time: properties hold over random sessions', () => {
  let x = 5875;
  const rnd = n => { x = (x * 1103515245 + 12345) % 2147483648; return x % n; };
  const session = () => Array.from({ length: 1 + rnd(6) }, () => sw(2500 * rnd(25), 1 + rnd(20)));
  const flip = { better: 'worse', worse: 'better', even: 'even', extra: 'not_done', not_done: 'extra', up: 'down', down: 'up', same: 'same', mixed: 'mixed', higher: 'lower', lower: 'higher', '': '' };
  const rank = (sets, k) => sets.map((s, i) => [s, i]).sort((a, b) => a[0].weight_g - b[0].weight_g || a[0].reps - b[0].reps || a[1] - b[1]).findIndex(([, i]) => i === k);
  for (let n = 0; n < 3000; n++) {
    const a = session(), b = session();
    const self = compareSets(a, a);
    assert.ok(self.trend === 'same' && self.sets.every(s => s.change === 'even'));
    const ab = compareSets(a, b), ba = compareSets(b, a);
    assert.equal(ba.trend, flip[ab.trend]);
    assert.equal(ba.overall, flip[ab.overall]);
    assert.equal(ab.sets.filter(s => s.prev).length, a.length);
    assert.equal(ab.sets.filter(s => s.cur).length, b.length);
    const cur = a.map(s => ({ ...s })), k = rnd(cur.length);
    if (rnd(2)) cur[k].reps++; else cur[k].weight_g += 2500;
    if (rank(a, k) === rank(cur, k)) assert.equal(compareSets(a, cur).trend, 'up', JSON.stringify([a, cur]));
  }
  assert.equal(classifySet(sw(5000, 8), sw(0, 15)), 'worse');
});

test('completion headline: strength first, one line, facts not percentages', () => {
  const vs = (trend, strength_pct, sets) => ({ trend, strength_pct, sets: sets || [] });
  const ex = (name, v) => ({ name, vs_last: v });
  const plusRep = vs('up', 1.7, compareSets(asSets([[17500, 10]]), asSets([[17500, 11]])).sets);
  assert.deepEqual(headline([ex('Hammer Curl', plusRep), ex('Fly', vs('up', 0.9)), ex('Press', vs('same', 0))]), { title: '2 lifts stronger', sub: 'Hammer Curl: +1 rep on set 1' });
  assert.equal(headline([ex('Incline', plusRep), ex('Fly', vs('down', -4))]).title, '1 stronger · 1 lower');
  assert.equal(headline([ex('Incline', vs('same', 0))]).sub, 'Same as last time. Consistency builds the next step.');
  assert.deepEqual(headline([ex('Incline', vs('mixed', -0.1))]), { title: 'Strength held', sub: 'Some sets up, some down. Next time adjusts.' });
  assert.equal(headline([ex('Incline', vs('down', -3))]).title, 'A lighter day');
  assert.equal(headline([{ name: 'New' }]).title, 'Baseline set');
});

test('changeLine shows only weight changes from the engine summary', async () => {
  const { changeLine } = await import('./static/app/format.js');
  assert.equal(changeLine('+5 kg on sets 1 and 2: you hit the top of the range; same weight, one more rep on the rest'), '+5 kg on sets 1 and 2: you hit the top of the range');
  assert.equal(changeLine('-2.5 kg: under 8 reps two sessions in a row'), '-2.5 kg: under 8 reps two sessions in a row');
  assert.equal(changeLine('Stalled 3 sessions: -5 kg on every set, then build back up'), 'Stalled 3 sessions: -5 kg on every set, then build back up');
  for (const s of ['Same weights: add a rep on each set', 'Hold: set 1 got 7, aim for 8', 'Start at 20 kg: the lightest option', 'First time: aim for 8–12 reps', '', undefined]) assert.equal(changeLine(s), null, s);
});

test('the pending queue keeps a set\'s measured rest', async () => {
  const { Queue, memoryStorage } = await import('./static/app/pending.js');
  const q = new Queue(memoryStorage(), 'w1');
  q.add({ exercise_id: 'Squat', set_number: 2, weight_g: 60000, reps: 8, rest_s: 104 });
  q.add({ exercise_id: 'Squat', set_number: 1, weight_g: 55000, reps: 10 });
  assert.equal(q.get('Squat', 2).rest_s, 104);
  assert.equal('rest_s' in q.get('Squat', 1), false); // an edit or set 1 sends none, so the saved rest stays
});

test('the cold-start prefill is a sensible weight per exercise, not one step', async () => {
  const { starterWeight } = await import('./static/app/starter.js');
  assert.equal(starterWeight({ id: 'Barbell_Squat', equipment: 'barbell', weight_step_g: 2500 }), 40000);
  assert.equal(starterWeight({ id: 'Side_Lateral_Raise', equipment: 'dumbbell', weight_step_g: 2500 }), 5000);
  assert.equal(starterWeight({ id: 'Leg_Press', equipment: 'machine', weight_step_g: 5000 }), 80000);
  assert.equal(starterWeight({ id: 'Landmine_Press', equipment: 'barbell', weight_step_g: 2500 }), 20000); // never under the bar
  assert.equal(starterWeight({ id: 'Kettlebell_Swing', equipment: 'kettlebell', weight_step_g: 4000 }), 12000);
  assert.equal(starterWeight({ id: 'New_Cable_Thing', equipment: 'cable', movement_type: 'isolation', weight_step_g: 5000 }), 15000);
  assert.equal(starterWeight({ id: 'Arnold_Press', equipment: 'dumbbell', weight_step_g: 5000 }), 10000); // rounded to the step
});

test('plate photo score mirrors platephoto.Score', () => {
  // the same cases as internal/platephoto TestScore
  for (const [p, f, want] of [[0, 0, 0], [30, 10, 100], [60, 25, 100], [30, 0, 65], [0, 10, 35], [15, 5, 50], [20, 4, 57], [-5, NaN, 0], [Infinity, 10, 35]]) {
    assert.equal(plateScore(p, f), want, `plateScore(${p}, ${f})`);
  }
});

test('editing a portion scales every macro', () => {
  const dal = { name: 'Dal', portion: '1 katori', grams: 150, calories: 180, protein_g: 9, carbs_g: 25, fat_g: 5, fiber_g: 4 };
  assert.deepEqual(scaleItem(dal, 150), { ...dal });
  assert.deepEqual(scaleItem(dal, 300, ' Moong dal '), { name: 'Moong dal', portion: '300 g', grams: 300, calories: 360, protein_g: 18, carbs_g: 50, fat_g: 10, fiber_g: 8 });
  assert.equal(scaleItem(dal, 50).protein_g, 3);
  assert.equal(scaleItem(dal, -10).grams, 0);
  assert.equal(scaleItem(dal, 99999).grams, 3000);
  const roti = { name: 'Roti', portion: '2 roti', grams: 80, calories: 240, protein_g: 8, carbs_g: 44, fat_g: 4, fiber_g: 6 };
  assert.deepEqual(totals([roti, dal]), { calories: 420, protein_g: 17, carbs_g: 69, fat_g: 9, fiber_g: 10, score: 72 });
});

test('photos are resized to 1024 px on the long edge, never up', () => {
  assert.deepEqual(fitSize(4032, 3024), { w: 1024, h: 768 });
  assert.deepEqual(fitSize(3024, 4032), { w: 768, h: 1024 });
  assert.deepEqual(fitSize(800, 600), { w: 800, h: 600 });
});

import { topParts, togglePart } from './static/app/format.js';

test('strength lines: Overall, then the most-trained body parts in range, then all time', () => {
  const pts = (...ds) => ds.map(date => ({ date, index: 100 }));
  const series = { chest: pts('2026-11-01', '2026-11-05'), back: pts('2026-11-02'), shoulders: [],
    arms: pts('2026-11-03', '2026-11-04', '2026-11-06'), legs: pts('2026-10-01', '2026-11-07') };
  assert.deepEqual(topParts(series, '2026-11-01', '2026-11-30'), ['arms', 'chest', 'back']); // tie broken by display order
  assert.deepEqual(topParts(series, '2026-12-01', '2026-12-31'), ['arms', 'chest', 'legs']); // nothing in range: all time
  assert.deepEqual(topParts({}, '2026-11-01', '2026-11-30'), []);
  // With an Overall line it comes first, and only 2 body parts fit beside it.
  assert.deepEqual(topParts({ ...series, overall: pts('2026-11-01') }, '2026-11-01', '2026-11-30'), ['overall', 'arms', 'chest']);
});

test('strength lines: toggling keeps 1 to 3, dropping the earliest chosen', () => {
  assert.deepEqual(togglePart(['chest', 'back'], 'legs'), ['chest', 'back', 'legs']);
  assert.deepEqual(togglePart(['chest', 'back', 'legs'], 'arms'), ['back', 'legs', 'arms']);
  assert.deepEqual(togglePart(['chest', 'back'], 'chest'), ['back']);
  assert.deepEqual(togglePart(['back'], 'back'), ['back']); // the last line stays
});

// Holds and carries (R19, D74)
test('the pending queue keeps a hold\'s seconds and a carry\'s metres', async () => {
  const { Queue, memoryStorage } = await import('./static/app/pending.js');
  const q = new Queue(memoryStorage(), 'w2');
  q.add({ exercise_id: 'Plank', set_number: 1, weight_g: 0, reps: 0, duration_s: 45 });
  q.add({ exercise_id: 'Farmers_Carry', set_number: 1, weight_g: 24000, reps: 0, distance_m: 30 });
  assert.equal(q.get('Plank', 1).duration_s, 45);
  assert.equal(q.get('Farmers_Carry', 1).distance_m, 30);
  assert.equal('distance_m' in q.get('Plank', 1), false);
});

test('holds and carries read as time and distance, never as reps or strength', async () => {
  const f = await import('./static/app/format.js');
  assert.equal(f.setLabel({ weight_g: 0, reps: 0, duration_s: 45 }), '45 s');
  assert.equal(f.setLabel({ weight_g: 0, reps: 0, duration_s: 90 }), '1:30 min');
  assert.equal(f.setLabel({ weight_g: 24000, reps: 0, distance_m: 30 }), '24 kg · 30 m');
  assert.equal(f.setLabel({ weight_g: 0, reps: 0, distance_m: 1500 }), '1.5 km');
  assert.equal(f.setLabel({ weight_g: 20000, reps: 10 }), '20 kg × 10');
  assert.equal(f.compareSets([{ weight_g: 0, reps: 0, duration_s: 30 }], [{ weight_g: 0, reps: 0, duration_s: 60 }]), null);
  assert.equal(f.stepSecs(55, 1), 60);
  assert.equal(f.stepSecs(60, 1), 75);
  assert.equal(f.stepSecs(60, -1), 55);
  assert.equal(f.stepSecs(5, -1), 5);
  assert.equal(f.stepMetres(45, 1), 50);
  assert.equal(f.stepMetres(50, 1), 60);
});

test('count says "1 exercise", not "1 exercises"', () => {
  assert.equal(count(1, 'exercise'), '1 exercise');
  assert.equal(count(0, 'exercise'), '0 exercises');
  assert.equal(count(4, 'set'), '4 sets');
});

test('auto rep targets for 2–6 sets match the engine (D77)', () => {
  assert.deepEqual(autoTargets(2), [12, 10]);
  assert.deepEqual(autoTargets(3), [12, 10, 8]);
  assert.deepEqual(autoTargets(4), [12, 10, 8, 8]);
  assert.deepEqual(autoTargets(5), [12, 10, 10, 8, 8]);
  assert.deepEqual(autoTargets(6, true), [18, 18, 15, 15, 12, 12]);
});

test('build-up stage reads "round 1 of 4" (D79)', () => {
  assert.equal(buildupLine(null), '');
  assert.equal(buildupLine({ round: 1, rounds: 4, max_sets: 2, done: false }), 'Build-up: round 1 of 4 · up to 2 sets');
  assert.equal(buildupLine({ round: 5, rounds: 4, max_sets: 0, done: true }), 'Build-up done: full sets');
});

// The user's "Upper Lower Upper" routine as saved (null sets = CalmFit auto, 3 sets).
const slotOf = (exercise_id, muscle_group, sets = null) => ({ exercise_id, muscle_group, sets, auto_sets: sets == null ? 3 : null });
const upperLowerUpper = [
  { name: 'Upper A', exercises: [slotOf('Incline_Dumbbell_Press', 'chest', 4), slotOf('Close-Grip_Front_Lat_Pulldown', 'back', 4),
    slotOf('Side_Lateral_Raise', 'shoulders'), slotOf('Overhead_Cable_Triceps_Extension', 'triceps'), slotOf('Hammer_Curls', 'biceps'),
    slotOf('Dumbbell_Shrug', 'back'), slotOf('Cable_Crunch', 'core')] },
  { name: 'Lower', exercises: [slotOf('Barbell_Squat', 'quads', 4), slotOf('Romanian_Deadlift', 'hamstrings'), slotOf('Leg_Extensions', 'quads', 4),
    slotOf('Seated_Leg_Curl', 'hamstrings', 4), slotOf('Standing_Calf_Raise', 'calves', 6), slotOf('Cable_Crunch', 'core')] },
  { name: 'Upper B', exercises: [slotOf('Barbell_Bench_Press', 'chest'), slotOf('Seated_Cable_Rows', 'back'), slotOf('Dumbbell_Shoulder_Press', 'shoulders'),
    slotOf('Close-Grip_Front_Lat_Pulldown', 'back'), slotOf('Butterfly', 'chest'), slotOf('Reverse_Machine_Flyes', 'shoulders', 4),
    slotOf('Side_Lateral_Raise', 'shoulders', 2), slotOf('Two-Arm_Dumbbell_Preacher_Curl', 'biceps', 2)] },
];

test('direct sets: Upper Lower Upper at 3 days a week (D80)', () => {
  assert.deepEqual(upperLowerUpper.map(daySets), [23, 24, 23]);
  const w = weeklyDirectSets(upperLowerUpper, 3);
  assert.equal(w.total, 70);
  assert.deepEqual(Object.fromEntries(w.muscles), {
    chest: 10, back: 10, traps: 3, shoulders: 12, biceps: 5, triceps: 3, quads: 8, hamstrings: 7, calves: 6, core: 6,
  });
  assert.deepEqual(w.muscles.map(m => m[0]).slice(0, 4), ['chest', 'back', 'traps', 'shoulders']); // body order
});

test('direct sets scale to days per week and count auto sets', () => {
  const twoDays = [{ exercises: [slotOf('Barbell_Squat', 'quads')] }, { exercises: [{ ...slotOf('Barbell_Bench_Press', 'chest'), auto_sets: 5 }] }];
  assert.deepEqual(weeklyDirectSets(twoDays, 4), { total: 16, muscles: [['chest', 10], ['quads', 6]] });
  assert.deepEqual(weeklyDirectSets(twoDays, 3), { total: 12, muscles: [['chest', 8], ['quads', 5]] }); // 7.5 and 4.5 round half up
  assert.deepEqual(weeklyDirectSets([], 3), { total: 0, muscles: [] });
});

// Comeback card and "Next time" box (D81–D83)
import { comeback, nextCard, minutesFor } from './static/app/format.js';

const eased = (name, days, pct, from, to, fewer = false) => ({ name, plan: { sets: [{ weight_g: to, reps: 12 }], comeback: { days, ease_pct: pct, from_g: from, fewer_sets: fewer } } });
const normal = name => ({ name, plan: { sets: [{ weight_g: 50000, reps: 10 }] } });

test('comeback card: nothing without a break', () => {
  assert.equal(comeback([normal('Squat'), { name: 'New', plan: null }]), null);
});

test('comeback card: lighter lifts one by one, the rest together', () => {
  const c = comeback([eased('Barbell Squat', 28, 10, 65000, 57500), eased('Hip Thrust', 19, 0, 60000, 60000), eased('Leg Extension', 18, 0, 70000, 70000)]);
  assert.equal(c.title, "You're coming back, so today starts lighter");
  assert.deepEqual(c.rows, [
    { name: 'Barbell Squat', note: '28 days off', to: '65 → 57.5 kg' },
    { name: 'Other 2 lifts', note: '19 days off', to: 'Same weights' }]);
  assert.equal(comeback([eased('Raise', 60, 20, 10000, 7500, true)]).rows[0].to, '10 → 7.5 kg, 1 set less');
  assert.equal(comeback([eased('Raise', 30, 10, 10000, 10000)]).rows[0].to, '10 kg, fewer reps');
});

test('lighter after a break is as planned, not a drop', () => {
  assert.equal(trendChip({ trend: 'down' }, { comeback: { days: 28 } }).text, 'Lighter, as planned');
  assert.equal(trendChip({ trend: 'down' }, {}).text, '↓ Lighter');
});

test('comeback card: one skipped lift is not a comeback', () => {
  const c = comeback([eased('Barbell Squat', 28, 10, 65000, 57500), normal('A'), normal('B')]);
  assert.equal(c.title, 'Easing back into Barbell Squat');
  assert.equal(c.many, false);
});

test('next box: earn a big jump, or list the sets', () => {
  const n = nextCard({ summary: 'x', sets: [13, 12, 10].map((reps, i) => ({ weight_g: 12500, reps, earn_reps: 18 - 2 * i, next_g: 15000 })) });
  assert.equal(n.title, 'Stay at 12.5 kg, aim for 13 reps');
  assert.match(n.why, /15 kg\. That is 20% heavier/);
  assert.deepEqual(n.ladder, { now: 12, goal: 18, next: '15 kg at 18 reps' });
  const up = nextCard({ summary: '+2.5 kg on set 1', sets: [{ weight_g: 62500, reps: 10 }, { weight_g: 60000, reps: 10 }] });
  assert.equal(up.ladder, null);
  assert.equal(up.title.replaceAll('\u00a0', ' '), '62.5 kg × 10 · 60 kg × 10');
});

test('expected minutes: yours when known', () => {
  assert.equal(minutesFor({ usual_min: 75, exercises: [] }), 75);
  assert.ok(minutesFor({ usual_min: 0, exercises: [{ planned_sets: 3, rest_s: 180 }] }) >= 5);
});
