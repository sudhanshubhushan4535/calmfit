// The workout (spec steps 3, 6, 9; D56): one card per exercise, one tap ✓ per set with +/− steppers,
// the usual-weight question on a first-ever exercise, "Do later", how-to and history sheets, last
// time's numbers, elapsed time and progress, and a small rest stopwatch between sets (D64).
// Every set goes through the pending queue and is flushed in order, because the server only accepts
// set n after set n-1 (D52). Nothing here can lose a logged set.
import { api } from '../api.js';
import { el, screen, stepper, toast, showError, busy } from '../ui.js';
import { kg, dayName, stepReps, friendly, setLabel, compareSets, trendChip, changeLine, nextCard, secs, metres, stepSecs, stepMetres, count } from '../format.js';
import { Queue, safeStorage, memoryStorage, flush } from '../pending.js';
import * as timer from '../timer.js';
import { starterWeight } from '../starter.js';
import { icon } from '../icons.js';
import { voicePanel } from './voice.js';
import { historySheet, loadHistory, lastTimeLine, forgetHistory, thumbLink } from './sheets.js';
import { openPicker } from './picker.js';

let st = null; // {app, wo, queue, drafts, flushing, finishArmed, lastLog, last}
let tick = null;

function storage() {
  try { return safeStorage(window.localStorage); } catch { return memoryStorage(); }
}

const sendSet = s => api('POST', `/workouts/${st.wo.id}/sets`, s);
const setsOf = ex => ex.planned_sets || 3;

function replaceExercise(ex) {
  st.wo.exercises = st.wo.exercises.map(e => (e.id === ex.id ? ex : e));
}

// sync flushes the queue in order and re-renders. Safe to call any time; runs one at a time.
async function sync() {
  if (st.flushing || !st.queue.list().length) return render();
  st.flushing = true;
  render();
  try {
    const r = await flush(st.queue, sendSet);
    r.saved.forEach(replaceExercise);
    for (const { set, err } of r.rejected) toast(`Set ${set.set_number} wasn't saved: ${friendly(err)}`);
    if (r.error) toast(friendly(r.error));
  } finally {
    st.flushing = false;
    render();
  }
}

window.addEventListener('online', () => { if (st && document.body.dataset.route === 'workout') sync(); });

// Weight stepping: the exercise's step; a user's own exercise steps 2.5 kg from 0; bodyweight has none.
function weightStep(ex) {
  if (ex.weight_step_g > 0) return ex.weight_step_g;
  return ex.mode === 'manual' ? 2500 : 0;
}
function nextWeight(ex, g, n) {
  const step = weightStep(ex);
  const floor = ex.mode === 'auto' ? step : 0; // the engine needs a real weight; others may log 0
  return Math.max(floor, g + n * step);
}

// targetFor is the target of set n: the plan for logged sets, the live remaining targets after them
// (the engine adjusts later sets in-session, R10).
function targetFor(ex, n) {
  const logged = ex.sets.length;
  return (n > logged && ex.remaining[n - 1 - logged]) || ex.plan.sets[n - 1];
}

// ---- Rest stopwatch (D64): counts up since the last logged set (shown in the next set's card). The start is kept
// in sessionStorage, so a reload keeps it. Logging the next set of the same exercise records the gap.
const LAST_KEY = () => 'calmfit.lastlog.' + st.wo.id;
function saveLast() {
  try { st.lastLog ? sessionStorage.setItem(LAST_KEY(), JSON.stringify(st.lastLog)) : sessionStorage.removeItem(LAST_KEY()); } catch {}
}

// paintClock fills the header clock: the workout's elapsed time, always (it never resets).
function paintClock() {
  const c = document.getElementById('wo-clock');
  if (c) c.lastElementChild.textContent = timer.clock(Math.floor((Date.now() - Date.parse(st.wo.started_at)) / 1000));
  paintRest();
  const h = document.getElementById('hold-now');
  if (h && st.hold) h.textContent = secs(holdSecs());
}

// ---- Holds (R19, D74): a plank can be timed in the app. Start counts up; Stop puts the time in the set.
const holdSecs = () => Math.max(1, Math.min(3600, Math.round((Date.now() - st.hold.at) / 1000)));

// restRow is the rest before set n (D65), inside that set's card: counting up from the last logged set
// of the same exercise, against the exercise's usual rest. It is the value logSet records, so what
// you see is what's saved. Absent for set 1, after another exercise, or past MAX_REST_S.
function restRow(ex, n) {
  if (timer.restFor(st.lastLog, ex.id, n, Date.now()) === null) return null;
  return el('div', { class: 'rest-row', id: 'rest-now', role: 'timer', 'aria-label': 'Rest since your last set' },
    el('div', { class: 'rest-line' }, icon('timer', 16), el('span', { class: 'rest-word' }, 'Rest'),
      el('span', { class: 'rest-time' }, '0:00'),
      ex.rest_s > 0 ? el('span', { class: 'rest-goal muted small' }, 'usual ' + timer.clock(ex.rest_s)) : null),
    ex.rest_s > 0 ? el('div', { class: 'rest-bar' }, el('i')) : null);
}

function paintRest() {
  const r = document.getElementById('rest-now');
  if (!r) return;
  const now = Date.now();
  if (!timer.running(st.lastLog, now)) { r.remove(); return; }
  const secs = timer.elapsed(st.lastLog.at, now);
  const ex = st.wo.exercises.find(e => e.id === st.lastLog.exerciseId);
  const goal = ex && ex.rest_s > 0 ? ex.rest_s : 0;
  const ready = goal > 0 && secs >= goal;
  r.classList.toggle('ready', ready);
  r.querySelector('.rest-word').textContent = ready ? 'Ready · rest' : 'Rest';
  r.querySelector('.rest-time').textContent = timer.clock(secs);
  const bar = r.querySelector('.rest-bar i');
  if (bar) bar.style.width = Math.min(100, (secs / goal) * 100) + '%';
}

function startTick() {
  clearInterval(tick);
  tick = setInterval(() => {
    if (!st || document.body.dataset.route !== 'workout') { clearInterval(tick); tick = null; return; }
    paintClock();
  }, 500);
}

// ---- Sets ----
function loggedCount() {
  return st.wo.exercises.reduce((a, ex) => a + ex.sets.length, 0) + st.queue.list().filter(q => !st.wo.exercises.some(e => e.id === q.exercise_id && e.sets.some(s => s.set_number === q.set_number))).length;
}

function logSet(ex, n) {
  const key = ex.id + ':' + n;
  const d = st.drafts[key];
  const editing = ex.sets.some(s => s.set_number === n) || st.queue.has(ex.id, n);
  const set = { exercise_id: ex.id, set_number: n, weight_g: d.weight_g, reps: d.reps };
  if (ex.measure === 'time') Object.assign(set, { reps: 0, duration_s: d.duration_s });
  if (ex.measure === 'distance') Object.assign(set, { reps: 0, distance_m: d.distance_m });
  if (st.hold && st.hold.key === key) st.hold = null;
  if (!editing) { // an edit keeps the rest measured the first time
    const now = Date.now();
    const rest = timer.restFor(st.lastLog, ex.id, n, now);
    if (rest !== null) set.rest_s = rest;
    st.lastLog = { exerciseId: ex.id, setNumber: n, at: now };
  }
  st.queue.add(set); // on the phone first
  delete st.drafts[key];
  for (let m = n + 1; m <= setsOf(ex); m++) delete st.drafts[ex.id + ':' + m]; // re-prefill from new targets
  const total = plannedTotal();
  if (loggedCount() >= total) st.lastLog = null; // the last set of the workout: nothing to rest for
  saveLast();
  sync();
}

// restGap is the rest taken before logged set n, drawn on the line between set n-1 and set n (D65):
// 3 sets show 2 rests. Nothing for set 1, a set not logged yet, or a rest that wasn't measured.
function restGap(ex, n) {
  const s = n > 1 && !st.drafts[ex.id + ':' + n] ? ex.sets.find(x => x.set_number === n) : null;
  if (!s || s.rest_s == null) return null;
  return el('div', { class: 'rest-gap', 'aria-label': `Rest between set ${n - 1} and ${n}: ${timer.clock(s.rest_s)}` },
    el('span', {}, icon('timer', 13), timer.clock(s.rest_s)));
}

function setRow(ex, n) {
  const key = ex.id + ':' + n;
  const logged = ex.sets.find(s => s.set_number === n);
  const pending = st.queue.get(ex.id, n);
  const t = targetFor(ex, n);
  const bodyweight = weightStep(ex) === 0;

  if (pending && !st.drafts[key]) {
    return el('div', { class: 'set pending' },
      el('span', { class: 'set-badge' }, String(n)),
      el('span', { class: 'set-val' }, setLabel(pending)),
      st.flushing ? el('span', { class: 'set-note small' }, 'Saving…')
        : el('button', { type: 'button', class: 'link set-note', onclick: () => sync() }, 'Not saved yet · Tap to retry'));
  }
  if (logged && !st.drafts[key]) {
    const hit = logged.weight_g >= t.weight_g && (ex.measure === 'time' ? logged.duration_s >= t.duration_s
      : ex.measure === 'distance' ? logged.distance_m >= t.distance_m : logged.reps >= t.reps);
    return el('div', { class: 'set done' },
      el('span', { class: 'set-badge ok' }, icon('check', 16)),
      el('span', { class: 'set-val' }, setLabel(logged),
        null),
      el('span', { class: 'set-tag' + (hit ? ' hit' : '') }, hit ? 'Target hit' : `Target ${setLabel(t)}`),
      el('button', { type: 'button', class: 'link small', onclick: () => {
        st.drafts[key] = { weight_g: logged.weight_g, reps: logged.reps, duration_s: logged.duration_s, distance_m: logged.distance_m };
        render();
      } }, 'Edit'));
  }
  // The current set: the first one neither logged nor waiting, or one being edited.
  const firstOpen = Array.from({ length: setsOf(ex) }, (_, i) => i + 1)
    .find(m => !ex.sets.some(s => s.set_number === m) && !st.queue.has(ex.id, m));
  if (!st.drafts[key] && n !== firstOpen) {
    return el('div', { class: 'set later' }, el('span', { class: 'set-badge dim' }, String(n)), el('span', { class: 'set-val muted' }, setLabel(t)));
  }
  const timed = ex.measure === 'time' || ex.measure === 'distance';
  // A carry with no weight yet starts on a common weight, not 0 kg.
  const startW = timed && !t.weight_g && weightStep(ex) > 0 ? starterWeight(ex) : t.weight_g;
  // A hold or a carry starts the next set from the one just done today (there is no in-session rule).
  const prev = timed && n > 1 && (st.queue.get(ex.id, n - 1) || ex.sets.find(s => s.set_number === n - 1));
  const d = (st.drafts[key] ||= prev ? { weight_g: prev.weight_g, reps: 0, duration_s: prev.duration_s, distance_m: prev.distance_m }
    : { weight_g: startW, reps: t.reps, duration_s: t.duration_s, distance_m: t.distance_m });
  const changed = d.weight_g !== t.weight_g || d.reps !== t.reps || d.duration_s !== t.duration_s || d.distance_m !== t.distance_m;
  return el('div', { class: 'set current' },
    el('div', { class: 'set-head' },
      el('span', { class: 'set-title' }, `Set ${n} of ${setsOf(ex)}`),
      el('span', { class: 'muted small' }, 'Target ' + setLabel(t))),
    restRow(ex, n), // D65: no per-set reason here; the target already says what to lift
    el('div', { class: 'set-controls' + (bodyweight ? ' one' : '') },
      bodyweight ? null : stepper('weight', kg(d.weight_g), s => { d.weight_g = nextWeight(ex, d.weight_g, s); render(); }, ex.equipment === 'dumbbell' && timed ? 'kg each' : 'kg'),
      ex.measure === 'time' ? stepper('time', secs(d.duration_s), s => { d.duration_s = stepSecs(d.duration_s, s); render(); })
        : ex.measure === 'distance' ? stepper('distance', metres(d.distance_m), s => { d.distance_m = stepMetres(d.distance_m, s); render(); })
          : stepper('reps', String(d.reps), s => { d.reps = stepReps(d.reps, s); render(); }, 'reps')),
    ex.measure === 'time' ? holdButton(key, d) : null,
    el('button', { type: 'button', class: 'btn-primary wide log', onclick: () => logSet(ex, n) },
      icon('check', 20), changed ? `Log ${setLabel(d)}` : 'Done as planned'));
}

// holdButton times a hold: Start, then Stop when you come down; the time goes into the set.
function holdButton(key, d) {
  const running = st.hold && st.hold.key === key;
  return el('button', { type: 'button', class: 'btn-secondary wide hold-btn' + (running ? ' running' : ''), onclick: () => {
    if (running) { d.duration_s = holdSecs(); st.hold = null; } else st.hold = { key, at: Date.now() };
    render();
  } }, icon('timer', 18), running ? el('span', {}, 'Stop · ', el('span', { id: 'hold-now' }, secs(holdSecs()))) : 'Time it with the stopwatch');
}

function coldStart(ex) {
  const key = ex.id + ':usual';
  st.drafts[key] ||= starterWeight(ex); // a common starting weight for this exercise (D67), not 2.5 kg
  const floor = ex.equipment === 'barbell' ? 20000 : ex.weight_step_g;
  const send = body => async ev => busy(ev.currentTarget, async () => {
    try {
      replaceExercise(await api('POST', `/workouts/${st.wo.id}/exercises/${ex.id}/cold-start`, body));
      delete st.drafts[key];
      render();
    } catch (e) { showError(e); }
  });
  return el('div', { class: 'cold' },
    el('p', { class: 'cold-q' }, 'First time on this exercise. What weight do you usually lift for 10–12 reps?'),
    stepper('usual weight', kg(st.drafts[key]), s => { st.drafts[key] = Math.max(floor, st.drafts[key] + s * ex.weight_step_g); render(); },
      ex.equipment === 'dumbbell' ? 'kg per hand' : 'kg'),
    el('p', { class: 'muted tiny' }, 'Filled in with a common starting weight. Change it to yours.'),
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn-primary', onclick: send({ usual_kg: st.drafts[key] / 1000 }) }, 'Use this weight'),
      el('button', { type: 'button', class: 'btn-secondary', onclick: send({ dont_know: true }) }, "I don't know")),
    el('p', { class: 'muted tiny' }, '"I don\'t know" starts you at the lightest weight.'));
}

// Only the unusual mode is labelled (D65): auto and custom say themselves in the header's sets × reps.
const MODE = { manual: 'Your exercise · no auto-progression' };
const MEASURE = { time: 'Timed · log seconds', distance: 'Distance · log metres' };

function lastLine(ex) {
  const span = el('span', { class: 'last-val' }, st.last.has(ex.id) ? st.last.get(ex.id) || 'First time' : '…');
  if (!st.last.has(ex.id)) {
    loadHistory(ex.id).then(h => {
      st.last.set(ex.id, lastTimeLine(h));
      st.lastSets.set(ex.id, h.sessions[0] ? h.sessions[0].sets : null);
      span.textContent = st.last.get(ex.id) || 'First time';
      if (ex.sets.length && st.lastSets.get(ex.id)) render(); // show "vs last time" once it's known
    })
      .catch(() => { span.textContent = '–'; });
  }
  // One row (D65): last time's sets, and once a set is logged, how today compares (D58). Tapping it
  // opens the full history (it replaced a separate History button).
  const chip = trendChip(compareSets(st.lastSets.get(ex.id), ex.sets), ex.plan);
  return el('button', { type: 'button', class: 'last-time', 'aria-label': 'History of ' + ex.name,
    onclick: () => historySheet(ex, ex.plan ? ex.plan.sets : null) },
    el('span', { class: 'last-top' }, icon('history', 15), span, icon('next', 15, 'last-go')), // the clock says "last time"
    chip ? el('span', { class: 'last-vs' }, el('span', { class: 'trend-chip t-' + chip.trend }, chip.text), el('span', { class: 'muted tiny' }, 'today vs last time')) : null);
}

// ---- Skip today (pilot feedback, D74): an explicit "not today" for an exercise with no sets. Nothing is
// sent: a skipped exercise is one with no logged sets, and the routine brings it back next time. The
// mark is kept on the phone so a reload keeps the card folded.
const SKIP_KEY = () => 'calmfit.skipped.' + st.wo.id;
function saveSkipped() {
  try { localStorage.setItem(SKIP_KEY(), JSON.stringify([...st.skipped])); } catch {}
}
// plannedTotal is the sets still meant for today: skipped exercises leave the progress bar.
const plannedTotal = () => st.wo.exercises.reduce((a, ex) => a + (isSkipped(ex) ? 0 : setsOf(ex)), 0);
const isSkipped = ex => st.skipped.has(ex.id) && ex.sets.length === 0 && !st.queue.list().some(q => q.exercise_id === ex.id);

// nextBox is next time's plan, shown as soon as the exercise's last planned set is in (D83).
function nextBox(ex) {
  if (!ex.next || !ex.next.sets.length) return null;
  const n = nextCard(ex.next);
  const from = n.ladder ? Math.min(n.ladder.now, n.ladder.goal - 6) : 0;
  return el('div', { class: 'next-box' },
    el('div', { class: 'next-kicker' }, 'Next time'),
    el('div', { class: 'next-title' }, n.title),
    el('p', { class: 'next-why' }, n.why),
    n.ladder ? el('div', { class: 'ladder', role: 'img', 'aria-label': `${n.ladder.now} reps so far, ${n.ladder.next}` },
      Array.from({ length: n.ladder.goal - from + 1 }, (_, i) => from + i).map(r => el('span', { class: r <= n.ladder.now ? 'on' : '' }, String(r)))) : null,
    n.ladder ? el('div', { class: 'ladder-goal' }, n.ladder.next) : null);
}

function skippedCard(ex) {
  return el('section', { class: 'card exercise skipped' },
    el('div', { class: 'ex-head' },
      thumbLink(ex, 40),
      el('div', { class: 'ex-title' }, el('h2', {}, ex.name),
        el('div', { class: 'muted tiny' }, 'Skipped today. It comes back next time.')),
      el('button', { type: 'button', class: 'act', onclick: () => { st.skipped.delete(ex.id); saveSkipped(); render(); } }, 'Undo')));
}

function exerciseCard(ex, i) {
  if (isSkipped(ex)) return skippedCard(ex);
  const n = setsOf(ex);
  const doneSets = Array.from({ length: n }, (_, k) => k + 1).filter(m => ex.sets.some(s => s.set_number === m) || st.queue.has(ex.id, m)).length;
  const allDone = doneSets === n;
  const card = el('section', { class: 'card exercise' + (allDone ? ' complete' : '') },
    el('div', { class: 'ex-head' },
      thumbLink(ex, 48),
      el('div', { class: 'ex-title' },
        el('h2', {}, ex.name),
        ex.swapped_from ? el('div', { class: 'muted tiny' }, 'Instead of ' + ex.swapped_from) : null,
        ex.mode === 'manual' ? el('span', { class: 'mode-chip m-manual' }, MODE.manual) : null,
        MEASURE[ex.measure] ? el('span', { class: 'mode-chip m-custom' }, MEASURE[ex.measure]) : null),
      el('div', { class: 'ex-count' + (allDone ? ' done' : '') }, allDone ? icon('check', 18) : `${doneSets}/${n}`)),
    el('div', { class: 'ex-acts' },
      doneSets === 0 ? el('button', { type: 'button', class: 'act', onclick: () => swapSheet(ex) }, icon('swap', 16), 'Swap') : null,
      doneSets === 0 ? el('button', { type: 'button', class: 'act', onclick: () => {
        st.skipped.add(ex.id); saveSkipped(); render(); toast(`${ex.name} skipped today. Your routine keeps it for next time.`);
      } }, icon('next', 16), 'Skip today') : null,
      allDone ? null : el('button', { type: 'button', class: 'act', onclick: ev => busy(ev.currentTarget, async () => {
        try { st.wo = await api('POST', `/workouts/${st.wo.id}/exercises/${ex.id}/later`); render(); toast(ex.name + ' moved to the end.'); }
        catch (e) { showError(e); }
      }) }, icon('later', 16), 'Do later')),
    lastLine(ex));
  if (ex.needs_usual_weight) {
    card.append(coldStart(ex));
    return card;
  }
  const change = changeLine(ex.plan.summary);
  if (change) card.append(el('div', { class: 'change-line' }, icon('bolt', 14), el('span', {}, change)));
  if (ex.plan.warmups && ex.plan.warmups.length) {
    card.append(el('div', { class: 'warmups muted small' }, 'Warm-up (not logged): ' +
      ex.plan.warmups.map(w => `${kg(w.weight_g)} kg × ${w.reps}`).join(' · ')));
  }
  for (let k = 1; k <= n; k++) card.append(...[restGap(ex, k), setRow(ex, k)].filter(Boolean)); // DOM append would print "null"
  const box = nextBox(ex);
  if (box) card.append(box);
  return card;
}

// swapSheet: the machine is busy, do another exercise in its place today (D64). Starts on the same
// muscle group; the routine isn't changed.
function swapSheet(ex) {
  openPicker({ title: 'Swap ' + ex.name, once: true, group: ex.muscle_group,
    isAdded: id => st.wo.exercises.some(e => e.id === id),
    onPick: async it => {
      try {
        st.wo = await api('POST', `/workouts/${st.wo.id}/exercises/${ex.id}/swap`, { exercise_id: it.id });
        render();
        toast(`Swapped: ${it.name} today. ${ex.swapped_from || ex.name} stays in your routine.`);
      } catch (e) { showError(e); }
    } });
}

function finishBar() {
  const logged = st.wo.exercises.reduce((a, ex) => a + ex.sets.length, 0);
  const waiting = st.queue.list().length;
  const skipped = st.wo.exercises.filter(ex => ex.sets.length === 0).length;
  const unsure = st.wo.exercises.filter(ex => ex.sets.length === 0 && !isSkipped(ex)).length; // not chosen as skipped
  const label = st.finishArmed ? `Finish with ${skipped} skipped? Tap again` : 'Finish workout';
  const btn = el('button', { type: 'button', class: 'btn-dark wide' + (st.finishArmed ? ' armed' : ''), disabled: logged === 0 || waiting > 0 || st.flushing,
    onclick: ev => busy(ev.currentTarget, async () => {
      if (unsure > 0 && !st.finishArmed) { st.finishArmed = true; return render(); }
      try {
        st.app.summary = await api('POST', `/workouts/${st.wo.id}/complete`);
        st.lastLog = null; saveLast();
        try { localStorage.removeItem(SKIP_KEY()); } catch {}
        forgetHistory();
        st.app.go('next');
      } catch (e) { st.finishArmed = false; showError(e); render(); }
    }) }, icon('check', 20), label);
  const note = waiting > 0 ? `${waiting} set${waiting > 1 ? 's' : ''} not saved yet. They'll save when you're online.`
    : logged === 0 ? 'Log at least one set to finish.' : skipped > 0 && !st.finishArmed ? 'You can finish now: skipped exercises come back next time.' : null;
  return el('section', { class: 'finish' }, btn, note ? el('p', { class: 'muted small center' }, note) : null);
}

function render() {
  if (!st || document.body.dataset.route !== 'workout') return;
  const total = plannedTotal();
  const logged = Math.min(total, loggedCount());
  const exDone = st.wo.exercises.filter(ex => ex.sets.length >= setsOf(ex) || isSkipped(ex)).length;
  const pct = total ? Math.round(logged * 100 / total) : 0;
  const y = window.scrollY;
  screen(
    el('header', { class: 'wo-head' },
      el('div', { class: 'wo-bar' },
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Back to Home', onclick: () => st.app.go('today') }, icon('back', 20)),
        el('div', { class: 'wo-titles' },
          el('div', { class: 'muted tiny' }, st.wo.routine_name || ''),
          el('h1', {}, dayName(st.wo.day))),
        el('div', { class: 'wo-clock', id: 'wo-clock', role: 'timer', 'aria-label': 'Workout time', 'aria-live': 'off' }, icon('timer', 16), el('span', {}, '0:00'))),
      el('div', { class: 'progress-bar', role: 'progressbar', 'aria-valuemin': '0', 'aria-valuemax': String(total), 'aria-valuenow': String(logged) },
        el('div', { class: 'progress-fill', style: `width:${pct}%` })),
      el('div', { class: 'wo-stats muted small' },
        el('span', {}, `${logged} of ${count(total, 'set')}`), el('span', {}, `${exDone} of ${count(st.wo.exercises.length, 'exercise')}`))),
    st.app.me.voice_enabled ? voicePanel(st, sync, replaceExercise, render) : null,
    st.wo.exercises.map(exerciseCard),
    finishBar());
  paintClock();
  window.scrollTo(0, y); // re-rendering must not jump the page while logging
}

export default async function workout(app) {
  const wo = await api('POST', '/workouts/start' + (app.usualWeights ? '?weights=usual' : '')); // resumes the in-progress workout if there is one
  app.usualWeights = false; // for one workout only (D81)
  st = { app, wo, queue: new Queue(storage(), wo.id), drafts: {}, flushing: false, finishArmed: false, lastLog: null, last: new Map(), lastSets: new Map(), hold: null, skipped: new Set() };
  try { st.skipped = new Set(JSON.parse(localStorage.getItem(SKIP_KEY()) || '[]')); } catch {}
  try { st.lastLog = JSON.parse(sessionStorage.getItem(LAST_KEY()) || 'null'); } catch {}
  startTick();
  await sync(); // sets left unsaved before a refresh or crash go first
}
