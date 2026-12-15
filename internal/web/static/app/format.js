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

// ---- Strength vs last time (D58). Mirrors internal/records: a set's score is its estimated
// one-rep max (Epley, weight × (1 + reps/30)); bodyweight sets score by reps. Sessions compare set
// by set (records.Compare): all compared sets ≥ and one > is up, the reverse down, a mix goes by
// the summed change with ±1.5% as "same". ----
export const SAME_BAND = 1.5;
export function score(s) {
  return s.weight_g > 0 ? s.weight_g / 1000 * (1 + s.reps / 30) : s.reps;
}
export function bestSet(sets) {
  return sets.reduce((a, b) => (!a || score(b) > score(a) ? b : a), null);
}
export function trendOf(pct) {
  return pct > SAME_BAND ? 'up' : pct < -SAME_BAND ? 'down' : 'same';
}
// compareSets returns {prev_best, cur_best, strength_pct, trend} or null. Set i is matched with
// set i over the sets done in both, so a set not logged yet today is not a drop.
export function compareSets(prev, cur) {
  if (!prev || !prev.length || !cur || !cur.length) return null;
  if (prev.some(isTimed) || cur.some(isTimed)) return null; // a hold has no strength score (R19)
  let ps = 0, cs = 0, better = 0, worse = 0;
  for (let i = 0; i < Math.min(prev.length, cur.length); i++) {
    const a = score(prev[i]), b = score(cur[i]);
    ps += a; cs += b;
    if (b > a + 1e-9) better++; else if (b < a - 1e-9) worse++;
  }
  const pct = ps > 0 ? Math.round((cs - ps) / ps * 1000) / 10 : 0;
  const trend = better && !worse ? 'up' : worse && !better ? 'down' : trendOf(pct);
  return { prev_best: bestSet(prev), cur_best: bestSet(cur), strength_pct: pct, trend };
}

// trendChip is the short vs-last-time label: "↑ +3.6%", "= Same as last time", "↓ 3% · off day".
export function trendChip(c) {
  if (!c) return null;
  if (c.trend === 'up') return { trend: 'up', text: `↑ +${c.strength_pct}%` };
  if (c.trend === 'same') return { trend: 'same', text: '= Same as last time' };
  return { trend: 'down', text: `↓ ${Math.abs(c.strength_pct)}% · off day` };
}

// headline is the completion screen's one strength result, from each exercise's vs_last:
// {title, sub}. Strength leads; volume stays a small stat.
export function headline(exercises) {
  const cmp = exercises.filter(e => e.vs_last);
  if (!cmp.length) return { title: 'Baseline set', sub: 'First time on these lifts. Next time you will see how you compare.' };
  const up = cmp.filter(e => e.vs_last.trend === 'up');
  const down = cmp.filter(e => e.vs_last.trend === 'down');
  const best = up.reduce((a, b) => (!a || b.vs_last.strength_pct > a.vs_last.strength_pct ? b : a), null);
  const lifts = n => `${n} lift${n === 1 ? '' : 's'}`;
  if (up.length && !down.length) return { title: `${lifts(up.length)} stronger`, sub: `${best.name} +${best.vs_last.strength_pct}%` };
  if (up.length) return { title: `${up.length} stronger · ${down.length} lower`, sub: `${best.name} +${best.vs_last.strength_pct}%` };
  if (!down.length) return { title: 'Strength held', sub: 'Same as last time. Consistency builds the next step.' };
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
