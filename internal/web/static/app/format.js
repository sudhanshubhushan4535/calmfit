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
  no_sets_logged: 'Log at least one set before finishing.',
  unauthorized: 'Please sign in again.',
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

// doneMessage is the one-line message on the completion screen.
export function doneMessage(stats, records) {
  if (records && records.length) return records.length === 1 ? 'New personal record. That is real progress.' : `${records.length} new personal records. Strong session.`;
  if (stats.completion_pct >= 100) return 'Every set done. Your next workout is already waiting.';
  if (stats.completion_pct >= 60) return 'Solid session. Showing up is what builds the habit.';
  return 'Every workout counts. You showed up, and that is the hard part.';
}

// recordLine describes one new record: "Heaviest ever: 27.5 kg × 6 (was 25 kg)".
export function recordLine(r) {
  return r.kind === 'heaviest'
    ? `Heaviest ever: ${kg(r.weight_g)} kg × ${r.reps} (was ${kg(r.prev_best.weight_g)} kg)`
    : `${r.weight_g ? kg(r.weight_g) + ' kg' : 'Bodyweight'}: ${r.reps} reps (best was ${r.prev_best.reps})`;
}

// shortDate turns "2026-11-26" into "Nov 26" (UTC arithmetic, no zone shift).
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
export function shortDate(date) {
  const [, m, d] = date.split('-').map(Number);
  return `${MONTHS[m - 1]} ${d}`;
}

// setLabel formats one logged or target set; 0 kg reads as bodyweight.
export function setLabel(s) {
  return s.weight_g ? `${kg(s.weight_g)} kg × ${s.reps}` : `${s.reps} reps`;
}
