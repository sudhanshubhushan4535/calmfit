// Pure formatting and stepper math (no DOM), shared by the views and tested with node --test.

// kg formats grams as kilograms without trailing zeros: 12500 → "12.5", 1250 → "1.25".
export function kg(g) {
  return String(Math.round(g) / 1000);
}

// target formats one set target: "20 kg × 12".
export function target(t) {
  return `${kg(t.weight_g)} kg × ${t.reps}`;
}

// sets formats several sets compactly: "20×12 · 22.5×10 · 25×8".
export function sets(list) {
  return list.map(s => `${kg(s.weight_g)}×${s.reps}`).join(' · ');
}

// dayName capitalises a template day: "pull" → "Pull".
export function dayName(day) {
  return day ? day[0].toUpperCase() + day.slice(1) : '';
}

// stepWeight moves a weight by n steps and never goes below one step (no 0 kg sets).
export function stepWeight(g, stepG, n) {
  return Math.max(stepG, g + n * stepG);
}

// stepReps moves reps by n within the API's accepted range 1–50.
export function stepReps(r, n) {
  return Math.min(50, Math.max(1, r + n));
}

// friendly maps API error codes to plain English for the user.
const MESSAGES = {
  network: "No connection. Your sets are kept on this phone and saved when you're back online.",
  onboarding_required: 'Pick your gym days first.',
  workout_completed: 'This workout is already finished.',
  workout_in_progress: 'Finish or end this workout first.',
  no_sets_logged: 'Log at least one set before finishing.',
  unauthorized: 'Please sign in again.',
  photo_unavailable: "Plate photos aren't switched on yet.",
  unsupported_image: 'Use a JPEG, PNG or WebP photo.',
  image_too_large: 'That photo is over 5 MB. Try another.',
  photo_daily_limit: "You've used today's plate photos. More tomorrow.",
  photo_global_limit: 'Daily limit reached, try tomorrow.',
  photo_cooldown: 'One photo every 15 seconds. Try again in a moment.',
  not_food: "This doesn't look like food.",
  photo_unreadable: "Couldn't read that photo (it didn't count). Try again with the whole plate in good light.",
  photo_analysis_failed: "Couldn't analyse the photo right now (it didn't count). Please try again.",
  meal_not_found: 'That meal can no longer be saved.',
  quick_limit: "That's the most for one day.",
};
export function friendly(err) {
  if (err && MESSAGES[err.code]) return MESSAGES[err.code];
  if (err && err.status >= 500) return 'Something went wrong on our side. Please try again.';
  return (err && err.message) || 'Something went wrong.';
}

// weekday names a YYYY-MM-DD date ("2026-11-12" → "Thu") without timezone shifts.
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
export function weekday(date) {
  const [y, m, d] = date.split('-').map(Number);
  return WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()];
}

// change formats a lift that went up (D14): "Lat Pulldown: 40 → 45 kg" or, at the same weight,
// "Hammer Curl: 10 kg, 8 → 12 reps".
export function change(c) {
  return c.to.weight_g > c.from.weight_g
    ? `${c.name}: ${kg(c.from.weight_g)} → ${kg(c.to.weight_g)} kg`
    : `${c.name}: ${kg(c.to.weight_g)} kg, ${c.from.reps} → ${c.to.reps} reps`;
}

// shiftDate moves a YYYY-MM-DD date by n days (UTC arithmetic, so no DST or zone surprises).
export function shiftDate(date, n) {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10);
}

// scale maps v in [lo, hi] onto [top, bottom] (SVG y grows downwards); a flat series sits mid-way.
export function scale(v, lo, hi, top, bottom) {
  if (hi === lo) return (top + bottom) / 2;
  return bottom - (v - lo) / (hi - lo) * (bottom - top);
}

// estimateMinutes is the workout overview's duration (D56): per set ~40 s of work plus the slot's
// rest (none after an exercise's last set), plus ~1 min to set up each exercise. Rounded to 5 min.
export const WORK_S = 40, SETUP_S = 60;
export function estimateMinutes(exercises) {
  let s = 0;
  for (const ex of exercises) {
    const sets = ex.planned_sets || 3;
    s += SETUP_S + sets * WORK_S + Math.max(0, sets - 1) * (ex.rest_s ?? 180);
  }
  return Math.max(5, Math.round(s / 300) * 5);
}

// count is "1 exercise", "3 exercises": n with the word made plural (plain "s") unless n is 1.
export function count(n, word) {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

// autoTargets is CalmFit auto's rep targets for n sets (D77, progression.TargetsFor): the three
// ranges spread over 2–6 sets, so 4 sets are 12/10/8/8.
const AUTO_RANGES = { 2: [0, 1], 3: [0, 1, 2], 4: [0, 1, 2, 2], 5: [0, 1, 1, 2, 2], 6: [0, 0, 1, 1, 2, 2] };
export function autoTargets(n, highRep = false) {
  const tops = highRep ? [18, 15, 12] : [12, 10, 8];
  return (AUTO_RANGES[n] || AUTO_RANGES[3]).map(c => tops[c]);
}

// buildupLine is a routine's build-up stage (D79) in words, or '' when build-up is off.
export function buildupLine(b) {
  if (!b) return '';
  if (b.done) return 'Build-up done: full sets';
  return `Build-up: round ${b.round} of ${b.rounds} · up to ${b.max_sets} sets`;
}

// Direct sets (D80): each slot's sets count for its primary muscle group only; shrugs count as traps,
// not back. A slot's sets are its own (custom) or CalmFit auto's count (2–6, default 3).
export const MUSCLE_ORDER = ['chest', 'back', 'traps', 'shoulders', 'biceps', 'triceps', 'forearms',
  'quads', 'hamstrings', 'glutes', 'calves', 'core', 'full_body'];
export function slotSets(s) {
  return s.sets ?? s.auto_sets ?? 3;
}
export function directMuscle(s) {
  if (/shrug/i.test(`${s.exercise_id || ''} ${s.name || ''}`)) return 'traps';
  return s.muscle_group || 'other';
}
export function daySets(day) {
  return day.exercises.reduce((a, s) => a + slotSets(s), 0);
}
// weeklyDirectSets scales one pass through the routine to perWeek workouts (≈): a 3-day routine at
// 3 days a week counts once, at 6 twice. Returns {total, muscles: [[muscle, sets]]} in body order.
export function weeklyDirectSets(days, perWeek) {
  const scale = days.length ? (perWeek || days.length) / days.length : 0;
  const per = {};
  let total = 0;
  for (const d of days) for (const s of d.exercises) {
    const m = directMuscle(s);
    per[m] = (per[m] || 0) + slotSets(s);
    total += slotSets(s);
  }
  const rank = m => { const i = MUSCLE_ORDER.indexOf(m); return i < 0 ? MUSCLE_ORDER.length : i; };
  const muscles = Object.keys(per).sort((a, b) => rank(a) - rank(b) || a.localeCompare(b))
    .map(m => [m, Math.round(per[m] * scale)]);
  return { total: Math.round(total * scale), muscles };
}

// plannedSets totals the planned sets of a workout or preview.
export function plannedSets(exercises) {
  return exercises.reduce((a, ex) => a + (ex.planned_sets || 3), 0);
}

// duration formats seconds as "48 min" or "1 h 05 min".
export function duration(s) {
  const m = Math.max(0, Math.round(s / 60));
  return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')} min`;
}

// tonnes formats a volume in grams·reps as "6,996 kg" (whole kilograms).
export function volume(g) {
  return Math.round(g / 1000).toLocaleString('en-US') + ' kg';
}

// weekLine is the forgiving weekly-target copy: progress, never blame.
export function weekLine(w) {
  if (!w || !w.target) return '';
  const left = w.target - w.done;
  if (w.done === 0) return `Your week starts with one workout. Target: ${w.target}.`;
  if (left > 1) return `${w.done} of ${w.target} workouts this week. ${left} more to hit your target.`;
  if (left === 1) return `${w.done} of ${w.target} workouts this week. Just 1 more to hit your target.`;
  return `Target hit: ${w.done} of ${w.target} this week.` + (w.done > w.target ? ' Bonus work counts too.' : '');
}

// streakLine names the streak of weeks that met the target.
export function streakLine(n) {
  if (!n) return 'Hit your weekly target to start a streak.';
  return `${n} ${n === 1 ? 'week' : 'weeks'} in a row on target`;
}

// recordLine describes one new personal record (D66): "10 kg × 12 (was 12.5 kg × 2)".
export function recordLine(r) {
  return `${setLabel(r)} (was ${setLabel(r.prev_best)})`;
}

// shortDate turns "2026-11-26" into "Nov 26" (UTC arithmetic, no zone shift).
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
export function shortDate(date) {
  const [, m, d] = date.split('-').map(Number);
  return `${MONTHS[m - 1]} ${d}`;
}

// ---- Holds and carries (R19, D74): a set is a duration or a distance instead of reps. ----
// secs formats a hold: "45 s", "1:30 min".
export function secs(n) {
  return n < 60 ? `${n} s` : `${Math.floor(n / 60)}:${String(n % 60).padStart(2, '0')} min`;
}
// metres formats a distance: "30 m", "1.2 km".
export function metres(n) {
  return n < 1000 ? `${n} m` : `${Math.round(n / 100) / 10} km`;
}
// isTimed reports whether a set (or target) is a duration or a distance, not reps.
export function isTimed(s) {
  return !!(s && (s.duration_s > 0 || s.distance_m > 0));
}
// stepSecs moves a hold by 5 s under a minute and 15 s above it; stepMetres by 5 m, then 10 m from 50 m.
export function stepSecs(n, d) {
  const step = (d > 0 ? n : n - 1) >= 60 ? 15 : 5;
  return Math.min(3600, Math.max(5, n + d * step));
}
export function stepMetres(n, d) {
  const step = (d > 0 ? n : n - 1) >= 50 ? 10 : 5;
  return Math.min(10000, Math.max(5, n + d * step));
}

// setLabel formats one logged or target set; 0 kg reads as bodyweight. Holds and carries read as
// "45 s" or "24 kg · 30 m".
export function setLabel(s) {
  if (isTimed(s)) {
    const v = s.duration_s > 0 ? secs(s.duration_s) : metres(s.distance_m);
    return s.weight_g ? `${kg(s.weight_g)} kg · ${v}` : v;
  }
  return s.weight_g ? `${kg(s.weight_g)} kg × ${s.reps}` : `${s.reps} reps`;
}

// ---- Strength vs last time (D58, D75). Mirrors records.Compare in Go; both run the shared cases in
// internal/records/testdata/compare_cases.json. Today's logged sets against last time's logged sets,
// never against the plan. Both are ranked lightest first (fewest reps first within a weight), as
// the engine reads them, and matched pair by pair; leftover sets are "extra" or "not done" and
// count neither way. A pair where neither weight nor reps fell and one rose is better (the reverse
// worse); a trade-off (weight up, reps down or the reverse) goes by the estimated one-rep max
// (Epley, weight × (1 + reps/30)) within ±2.5% even; across bodyweight and added weight, the
// weight decides. Verdict: up, down, same or mixed (with "higher/lower overall" beyond ±1.5%). ----
export const SAME_BAND = 1.5;
export const TRADE_OFF_BAND = 2.5;
export function score(s) {
  return s.weight_g > 0 ? s.weight_g / 1000 * (1 + s.reps / 30) : s.reps;
}
export function bestSet(sets) {
  return sets.reduce((a, b) => (!a || score(b) > score(a) ? b : a), null);
}
// beyond: 1 if b is more than band% above a, -1 if more than band% below, else 0 (symmetric).
function beyond(a, b, band) {
  const r = 1 + band / 100;
  return b > a * r ? 1 : b * r < a ? -1 : 0;
}
const sgn = n => (n > 0 ? 1 : n < 0 ? -1 : 0);
export function classifySet(p, c) {
  const dw = sgn(c.weight_g - p.weight_g), dr = sgn(c.reps - p.reps);
  if (!dw && !dr) return 'even';
  if (dw >= 0 && dr >= 0) return 'better';
  if (dw <= 0 && dr <= 0) return 'worse';
  if (!p.weight_g || !c.weight_g) return dw > 0 ? 'better' : 'worse'; // no body weight on record
  const b = beyond(score(p), score(c), TRADE_OFF_BAND);
  return b > 0 ? 'better' : b < 0 ? 'worse' : 'even';
}
function lightestFirst(sets) {
  return sets.map((_, i) => i).sort((a, b) => sets[a].weight_g - sets[b].weight_g || sets[a].reps - sets[b].reps || a - b);
}
// matchCost: any weight difference outweighs every rep difference (integers, so ties are exact).
const matchCost = (a, b) => Math.abs(a.weight_g - b.weight_g) * 1024 + Math.abs(a.reps - b.reps);
// align pairs two lightest-first lists in order; with unequal counts the leftovers are the sets
// that fit worst (least total cost; ties go to matching the lighter sets). [{p, c}], -1 for none.
function align(prev, cur) {
  const flip = cur.length > prev.length;
  const long = flip ? cur : prev, short = flip ? prev : cur, nL = long.length, nS = short.length;
  const f = Array.from({ length: nL + 1 }, () => Array.from({ length: nS + 1 }, (_, j) => (j === nS ? 0 : Infinity)));
  for (let i = nL - 1; i >= 0; i--) for (let j = nS - 1; j >= 0; j--) {
    let best = f[i + 1][j];
    const m = f[i + 1][j + 1] + matchCost(long[i], short[j]);
    if (m <= best) best = m;
    f[i][j] = best;
  }
  const out = [];
  for (let i = 0, j = 0; i < nL; i++) {
    let c = -1;
    if (j < nS && f[i + 1][j + 1] + matchCost(long[i], short[j]) === f[i][j]) c = j++;
    out.push(flip ? { p: c, c: i } : { p: i, c });
  }
  return out;
}
// compareSets returns {prev_best, cur_best, strength_pct, trend, overall, sets} or null (the same
// shape as the server's vs_last). sets: [{number, prev, cur, change}], number = today's set number.
export function compareSets(prev, cur) {
  if (!prev || !prev.length || !cur || !cur.length) return null;
  if (prev.some(isTimed) || cur.some(isTimed)) return null; // a hold has no strength score (R19)
  const pi = lightestFirst(prev), ci = lightestFirst(cur);
  const ps = pi.map(i => prev[i]), cs = ci.map(i => cur[i]);
  let sp = 0, sc = 0, better = 0, worse = 0;
  const sets = align(ps, cs).map(({ p, c }) => {
    if (c < 0) return { number: 0, prev: ps[p], change: 'not_done' };
    if (p < 0) return { number: ci[c] + 1, cur: cs[c], change: 'extra' };
    const change = classifySet(ps[p], cs[c]);
    if ((ps[p].weight_g > 0) === (cs[c].weight_g > 0)) { sp += score(ps[p]); sc += score(cs[c]); }
    if (change === 'better') better++;
    if (change === 'worse') worse++;
    return { number: ci[c] + 1, prev: ps[p], cur: cs[c], change };
  });
  const pct = sp > 0 ? Math.round((sc - sp) / sp * 1000) / 10 : 0;
  let trend = 'same', overall = '';
  if (better && worse) {
    trend = 'mixed';
    const b = beyond(sp, sc, SAME_BAND);
    overall = b > 0 ? 'higher' : b < 0 ? 'lower' : '';
  } else if (better) trend = 'up';
  else if (worse) trend = 'down';
  return { prev_best: bestSet(prev), cur_best: bestSet(cur), strength_pct: pct, trend, overall, sets };
}

// trendChip is the short vs-last-time label: facts carry the detail, so no percentages.
// After a break the plan itself was lighter (R21), so lighter isn't marked as a drop.
export function trendChip(c, plan) {
  if (!c) return null;
  if (c.trend === 'down' && plan && plan.comeback) return { trend: 'same', text: 'Lighter, as planned' };
  if (c.trend === 'up') return { trend: 'up', text: '↑ Better' };
  if (c.trend === 'down') return { trend: 'down', text: '↓ Lighter' };
  if (c.trend === 'mixed') return { trend: 'mixed', text: '↕ Mixed' + (c.overall ? ` · ${c.overall} overall` : '') };
  return { trend: 'same', text: '= Same as last time' };
}

// factLine says what changed, in weights and reps: "+1 rep on sets 1 and 2",
// "Set 1: 7.5 kg × 8 (was 10 kg × 6)", "+2.5 kg on every set · 1 set not done".
const plural = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;
function pairText(p, c) {
  const dw = c.weight_g - p.weight_g, dr = c.reps - p.reps;
  if (!dw && !dr) return null;
  if (!dw) return dr > 0 ? `+${plural(dr, 'rep')}` : `${-dr} fewer rep${dr === -1 ? '' : 's'}`;
  if (p.weight_g && c.weight_g && !dr) return dw > 0 ? `+${kg(dw)} kg` : `−${kg(-dw)} kg`;
  if (p.weight_g && dw > 0 && dr > 0) return `+${kg(dw)} kg and +${plural(dr, 'rep')}`;
  return `${setLabel(c)} (was ${setLabel(p)})`;
}
function setsWord(nums) {
  if (nums.length === 1) return `set ${nums[0]}`;
  return `sets ${nums.slice(0, -1).join(', ')} and ${nums.at(-1)}`;
}
export function factLine(c) {
  if (!c || !c.sets) return null;
  const pairs = c.sets.filter(x => x.prev && x.cur).sort((a, b) => a.number - b.number);
  const groups = new Map(); // text -> set numbers, in set order
  for (const x of pairs) {
    let t = pairText(x.prev, x.cur);
    if (!t) continue;
    if (x.change === 'even') t += ', about even';
    if (!groups.has(t)) groups.set(t, []);
    groups.get(t).push(x.number);
  }
  const parts = [...groups].map(([t, nums]) => nums.length === pairs.length && nums.length > 1 ? `${t} on every set`
    : t.includes('(was') && nums.length === 1 ? `Set ${nums[0]}: ${t}` : `${t} on ${setsWord(nums)}`);
  const extra = c.sets.filter(x => x.change === 'extra').length, missed = c.sets.filter(x => x.change === 'not_done').length;
  if (extra) parts.push(`+${plural(extra, 'extra set')}`);
  if (missed) parts.push(`${plural(missed, 'set')} not done`);
  return parts.length ? parts.join(' · ') : 'Same weights and reps as last time';
}

// headline is the completion screen's one strength result, from each exercise's vs_last:
// {title, sub}. Strength leads; volume stays a small stat. The sub says what changed, not a percent.
export function headline(exercises) {
  const cmp = exercises.filter(e => e.vs_last);
  if (!cmp.length) return { title: 'Baseline set', sub: 'First time on these lifts. Next time you will see how you compare.' };
  const up = cmp.filter(e => e.vs_last.trend === 'up');
  const down = cmp.filter(e => e.vs_last.trend === 'down');
  const best = up.reduce((a, b) => (!a || b.vs_last.strength_pct > a.vs_last.strength_pct ? b : a), null);
  const lifts = n => `${n} lift${n === 1 ? '' : 's'}`;
  const sub = best && `${best.name}: ${factLine(best.vs_last)}`;
  if (up.length && !down.length) return { title: `${lifts(up.length)} stronger`, sub };
  if (up.length) return { title: `${up.length} stronger · ${down.length} lower`, sub };
  if (!down.length) return cmp.some(e => e.vs_last.trend === 'mixed')
    ? { title: 'Strength held', sub: 'Some sets up, some down. Next time adjusts.' }
    : { title: 'Strength held', sub: 'Same as last time. Consistency builds the next step.' };
  return { title: 'A lighter day', sub: 'Off days happen. Next time adjusts.' };
}

// changeLine is the one line the workout card shows about the plan (D65): the engine summary's first
// clause, only when the weight changed (or a stall / top-of-range note the numbers can't say). Hold,
// "add a rep", first-time and own-exercise plans show nothing: the filled-in target already says it.
export function changeLine(summary) {
  const first = (summary || '').split(';')[0].trim();
  return /^([+\-−]\d|Stalled|Top of the range)/.test(first) ? first : null;
}

// Strength index by body part (D71) plus an Overall line (D72). topParts picks the lines to draw when
// the user hasn't chosen: Overall when there is any data, then the body parts with the most sessions
// in [from, to] (ties in display order), max lines in all; if no part has a session in range, the
// most-trained parts overall, so the chips never start empty.
export const BODY_PARTS = [['overall', 'Overall'], ['chest', 'Chest'], ['back', 'Back'], ['shoulders', 'Shoulders'], ['arms', 'Arms'], ['legs', 'Legs']];
export function topParts(series, from, to, max = 3) {
  const overall = (series.overall || []).length > 0;
  const room = max - (overall ? 1 : 0);
  const count = inRange => BODY_PARTS.slice(1).map(([p], i) => ({ p, i, n: (series[p] || []).filter(inRange).length }))
    .filter(x => x.n > 0).sort((a, b) => b.n - a.n || a.i - b.i).slice(0, room).map(x => x.p);
  const inRange = count(q => q.date >= from && q.date <= to);
  const parts = inRange.length ? inRange : count(() => true);
  return overall ? ['overall', ...parts] : parts;
}

// togglePart turns one chip on or off: at least one line stays, at most max; adding past max drops
// the earliest chosen. The list stays in the order chosen; draw in BODY_PARTS order.
export function togglePart(chosen, part, max = 3) {
  let next = chosen.includes(part) ? (chosen.length > 1 ? chosen.filter(p => p !== part) : chosen) : [...chosen, part];
  if (next.length > max) next = next.slice(next.length - max);
  return next;
}

// comeback is Home's "today starts lighter" card (R21, D81), from the preview's exercises: null when no
// plan was eased. Exercises that get lighter are listed one by one; those that only repeat last time's
// weights share one row. Someone who trains often but skipped a lift isn't "coming back".
export function comeback(exercises) {
  const eased = exercises.filter(e => e.plan && e.plan.comeback);
  if (!eased.length) return null;
  const lighter = eased.filter(e => e.plan.comeback.ease_pct > 0);
  const same = eased.filter(e => !e.plan.comeback.ease_pct);
  const many = eased.length * 2 > exercises.length;
  const rows = lighter.map(e => {
    const c = e.plan.comeback, w = e.plan.sets[0].weight_g;
    const to = !w ? 'fewer reps' : w < c.from_g ? `${kg(c.from_g)} → ${kg(w)} kg` : `${kg(w)} kg, fewer reps`;
    return { name: e.name, note: `${c.days} days off`, to: c.fewer_sets ? `${to}, 1 set less` : to };
  });
  if (same.length) {
    rows.push({ name: same.length === 1 ? same[0].name : `${lighter.length ? 'Other ' : ''}${same.length} lifts`,
      note: `${Math.max(...same.map(e => e.plan.comeback.days))} days off`, to: 'Same weights' });
  }
  const title = many ? `You're coming back, so ${lighter.length ? 'today starts lighter' : 'no extra weight today'}`
    : eased.length === 1 ? `Easing back into ${eased[0].name}` : `Easing back into ${eased.length} exercises`;
  return { title, rows, many };
}

// nextCard is the "Next time" box on a finished exercise (D83), from next time's plan. When set 1 waits
// for more reps before a big jump (R22) it says so and gives the ladder to draw; otherwise it lists the sets.
export function nextCard(next) {
  const s = next.sets[0];
  if (s.earn_reps && s.earn_reps > s.reps && next.sets.every(x => x.earn_reps)) {
    const pct = Math.round((s.next_g - s.weight_g) * 100 / s.weight_g);
    return {
      title: `Stay at ${kg(s.weight_g)} kg, aim for ${s.reps} reps`,
      why: `The next weight is ${kg(s.next_g)} kg. That is ${pct}% heavier, a big jump, so earn it with more reps first.`,
      ladder: { now: s.reps - 1, goal: s.earn_reps, next: `${kg(s.next_g)} kg at ${s.earn_reps} reps` },
    };
  }
  return { title: next.sets.map(s => setLabel(s).replaceAll(' ', '\u00a0')).join(' · '), why: next.summary, ladder: null };
}

// minutesFor is a workout's expected length: what this day usually takes you (D83), else the estimate.
export function minutesFor(next) {
  return next.usual_min || estimateMinutes(next.exercises);
}
