// The workout (spec steps 3, 6, 9; D56): one card per exercise, one tap ✓ per set with +/− steppers,
// the usual-weight question on a first-ever exercise, "Do later", how-to and history sheets, last
// time's numbers, elapsed time and progress, and a rest timer after every set.
// Every set goes through the pending queue and is flushed in order, because the server only accepts
// set n after set n-1 (D52). Nothing here can lose a logged set.
import { api } from '../api.js';
import { el, screen, stepper, toast, showError, busy, ring } from '../ui.js';
import { kg, dayName, stepReps, friendly, setLabel, compareSets, trendChip } from '../format.js';
import { Queue, safeStorage, memoryStorage, flush } from '../pending.js';
import * as timer from '../timer.js';
import { icon } from '../icons.js';
import { voicePanel } from './voice.js';
import { historySheet, howToSheet, loadHistory, lastTimeLine, forgetHistory, thumbLink } from './sheets.js';
import { rxLabel } from './overview.js';
import { openPicker } from './picker.js';

let st = null; // {app, wo, queue, drafts, flushing, finishArmed, rest, last}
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

// ---- Rest timer: a deadline kept in sessionStorage, so a reload keeps it. ----
const REST_KEY = () => 'calmfit.rest.' + st.wo.id;
const REST_OFF_KEY = () => 'calmfit.restoff.' + st.wo.id; // exercises whose timer was skipped
function saveRest() {
  try {
    st.rest ? sessionStorage.setItem(REST_KEY(), JSON.stringify(st.rest)) : sessionStorage.removeItem(REST_KEY());
    sessionStorage.setItem(REST_OFF_KEY(), JSON.stringify(st.restOff));
  } catch {}
}
function startRest(ex, n) {
  const secs = ex.rest_s ?? 180;
  const total = st.wo.exercises.reduce((a, e) => a + setsOf(e), 0);
  if (secs <= 0 || loggedCount() >= total || timer.isOff(st.restOff, ex.id)) { st.rest = null; saveRest(); return; }
  const nextLabel = n < setsOf(ex) ? `Set ${n + 1} of ${ex.name}` : nextExerciseName(ex);
  st.rest = { ...timer.start(secs, Date.now()), exerciseId: ex.id, label: nextLabel, done: false };
  saveRest();
}
// skipRest ends this rest; skipping a running timer also turns it off for this exercise this session.
function skipRest() {
  const r = st.rest;
  if (r && r.exerciseId && timer.remaining(r, Date.now()) > 0) {
    st.restOff = timer.turnOff(st.restOff, r.exerciseId);
    const ex = st.wo.exercises.find(e => e.id === r.exerciseId);
    if (ex && ex.sets.length < setsOf(ex)) toast(`Rest timer off for ${ex.name} today.`);
  }
  st.rest = null;
  saveRest();
  paintDock();
}
function nextExerciseName(ex) {
  const i = st.wo.exercises.findIndex(e => e.id === ex.id);
  const nx = st.wo.exercises.slice(i + 1).find(e => e.sets.length < setsOf(e)) || st.wo.exercises.find(e => e.sets.length < setsOf(e) && e.id !== ex.id);
  return nx ? nx.name : 'Finish';
}

function restDock() {
  const r = st.rest;
  if (!r) return null;
  const now = Date.now();
  const left = timer.remaining(r, now);
  const set = delta => { st.rest = { ...st.rest, ...timer.adjust(st.rest, delta, Date.now()) }; saveRest(); paintDock(); };
  return el('div', { class: 'rest-dock' + (left === 0 ? ' over' : ''), role: 'timer', 'aria-live': 'off' },
    ring(timer.progress(r, now), 58, el('div', { class: 'rest-clock' }, timer.clock(left))),
    el('div', { class: 'rest-text' },
      el('div', { class: 'label light' }, left === 0 ? 'Rest over' : 'Rest'),
      el('div', { class: 'rest-next' }, left === 0 ? `Go: ${r.label}` : `Next: ${r.label}`)),
    el('div', { class: 'rest-acts' },
      left > 0 ? el('button', { type: 'button', class: 'rest-btn', 'aria-label': '15 seconds less', onclick: () => set(-15) }, '−15') : null,
      left > 0 ? el('button', { type: 'button', class: 'rest-btn', 'aria-label': '15 seconds more', onclick: () => set(15) }, '+15') : null,
      el('button', { type: 'button', class: 'rest-btn skip', onclick: skipRest }, left > 0 ? 'Skip' : 'Done')));
}

function paintDock() {
  const host = document.getElementById('rest-host');
  if (host) host.replaceChildren(...[restDock()].filter(Boolean));
}

function paintClock() {
  const c = document.getElementById('wo-elapsed');
  if (c) c.textContent = timer.clock(Math.floor((Date.now() - Date.parse(st.wo.started_at)) / 1000));
}

function startTick() {
  clearInterval(tick);
  tick = setInterval(() => {
    if (!st || document.body.dataset.route !== 'workout') { clearInterval(tick); tick = null; return; }
    paintClock();
    if (st.rest) {
      const left = timer.remaining(st.rest, Date.now());
      if (left === 0 && !st.rest.done) {
        st.rest.done = true;
        saveRest();
        if (navigator.vibrate) navigator.vibrate([180, 80, 180]);
      }
      paintDock();
    }
  }, 500);
}

// ---- Sets ----
function loggedCount() {
  return st.wo.exercises.reduce((a, ex) => a + ex.sets.length, 0) + st.queue.list().filter(q => !st.wo.exercises.some(e => e.id === q.exercise_id && e.sets.some(s => s.set_number === q.set_number))).length;
}

function logSet(ex, n) {
  const key = ex.id + ':' + n;
  const d = st.drafts[key];
  const editing = ex.sets.some(s => s.set_number === n);
  st.queue.add({ exercise_id: ex.id, set_number: n, weight_g: d.weight_g, reps: d.reps }); // on the phone first
  delete st.drafts[key];
  for (let m = n + 1; m <= setsOf(ex); m++) delete st.drafts[ex.id + ':' + m]; // re-prefill from new targets
  if (!editing) startRest(ex, n);
  sync();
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
    const hit = logged.reps >= t.reps && logged.weight_g >= t.weight_g;
    return el('div', { class: 'set done' },
      el('span', { class: 'set-badge ok' }, icon('check', 16)),
      el('span', { class: 'set-val' }, setLabel(logged)),
      el('span', { class: 'set-tag' + (hit ? ' hit' : '') }, hit ? 'Target hit' : `Target ${setLabel(t)}`),
      el('button', { type: 'button', class: 'link small', onclick: () => {
        st.drafts[key] = { weight_g: logged.weight_g, reps: logged.reps };
        render();
      } }, 'Edit'));
  }
  // The current set: the first one neither logged nor waiting, or one being edited.
  const firstOpen = Array.from({ length: setsOf(ex) }, (_, i) => i + 1)
    .find(m => !ex.sets.some(s => s.set_number === m) && !st.queue.has(ex.id, m));
  if (!st.drafts[key] && n !== firstOpen) {
    return el('div', { class: 'set later' }, el('span', { class: 'set-badge dim' }, String(n)), el('span', { class: 'set-val muted' }, setLabel(t)));
  }
  const d = (st.drafts[key] ||= { weight_g: t.weight_g, reps: t.reps });
  const changed = d.weight_g !== t.weight_g || d.reps !== t.reps;
  return el('div', { class: 'set current' },
    el('div', { class: 'set-head' },
      el('span', { class: 'set-title' }, `Set ${n} of ${setsOf(ex)}`),
      el('span', { class: 'muted small' }, 'Target ' + setLabel(t))),
    t.why && t.why !== ex.plan.summary ? el('div', { class: 'why small' }, t.why) : null,
    el('div', { class: 'set-controls' + (bodyweight ? ' one' : '') },
      bodyweight ? null : stepper('weight', kg(d.weight_g), s => { d.weight_g = nextWeight(ex, d.weight_g, s); render(); }, 'kg'),
      stepper('reps', String(d.reps), s => { d.reps = stepReps(d.reps, s); render(); }, 'reps')),
    el('button', { type: 'button', class: 'btn-primary wide log', onclick: () => logSet(ex, n) },
      icon('check', 20), changed ? `Log ${setLabel(d)}` : 'Done as planned'));
}

function coldStart(ex) {
  const key = ex.id + ':usual';
  st.drafts[key] ||= Math.max(ex.weight_step_g, 2500);
  const send = body => async ev => busy(ev.currentTarget, async () => {
    try {
      replaceExercise(await api('POST', `/workouts/${st.wo.id}/exercises/${ex.id}/cold-start`, body));
      delete st.drafts[key];
      render();
    } catch (e) { showError(e); }
  });
  return el('div', { class: 'cold' },
    el('p', { class: 'cold-q' }, 'First time on this exercise. What weight do you usually lift?'),
    stepper('usual weight', kg(st.drafts[key]), s => { st.drafts[key] = Math.max(ex.weight_step_g, st.drafts[key] + s * ex.weight_step_g); render(); }, 'kg'),
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'btn-primary', onclick: send({ usual_kg: st.drafts[key] / 1000 }) }, 'Use this weight'),
      el('button', { type: 'button', class: 'btn-secondary', onclick: send({ dont_know: true }) }, "I don't know")),
    el('p', { class: 'muted tiny' }, '"I don\'t know" starts you at the lightest weight.'));
}

const MODE = { auto: 'Auto progression', custom: 'Your sets × reps', manual: 'Your exercise' };

// swapExercise replaces an exercise not started yet with any library (or new own) exercise, for
// this workout only (D60): the routine keeps its exercise, and the sets go to the one performed.
function swapExercise(ex) {
  openPicker({
    title: 'Swap ' + ex.name,
    once: true,
    addedNote: 'is already in this workout.',
    isAdded: id => st.wo.exercises.some(e => e.id === id),
    onPick: async (it, close) => {
      try {
        st.wo = await api('POST', `/workouts/${st.wo.id}/exercises/${encodeURIComponent(ex.id)}/swap`, { exercise_id: it.id });
        close();
        render();
        toast(`Doing ${it.name} instead. Your routine is unchanged.`);
      } catch (e) { showError(e); }
    },
  });
}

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
  return el('div', { class: 'last-time' }, icon('history', 15), el('span', { class: 'muted' }, 'Last time'), span);
}

// vsLine compares the sets logged so far with last time's (D58); nothing until a set is logged.
function vsLine(ex) {
  const chip = trendChip(compareSets(st.lastSets.get(ex.id), ex.sets));
  return chip ? el('div', { class: 'trend-row' }, el('span', { class: 'trend-chip t-' + chip.trend }, chip.text), el('span', { class: 'muted tiny' }, 'vs last time')) : null;
}

function exerciseCard(ex, i) {
  const n = setsOf(ex);
  const doneSets = Array.from({ length: n }, (_, k) => k + 1).filter(m => ex.sets.some(s => s.set_number === m) || st.queue.has(ex.id, m)).length;
  const allDone = doneSets === n;
  const card = el('section', { class: 'card exercise' + (allDone ? ' complete' : '') },
    el('div', { class: 'ex-head' },
      thumbLink(ex, 48),
      el('div', { class: 'ex-title' },
        el('div', { class: 'ex-index' }, `Exercise ${i + 1} · ${rxLabel(ex)}`),
        el('h2', {}, ex.name),
        el('span', { class: 'mode-chip m-' + ex.mode }, MODE[ex.mode] || ''),
        ex.planned_name ? el('span', { class: 'swap-note' }, icon('swap', 12), 'Instead of ' + ex.planned_name) : null),
      el('div', { class: 'ex-count' + (allDone ? ' done' : '') }, allDone ? icon('check', 18) : `${doneSets}/${n}`)),
    el('div', { class: 'ex-acts' },
      el('button', { type: 'button', class: 'act', onclick: () => historySheet(ex, ex.plan ? ex.plan.sets : null) }, icon('history', 16), 'History'),
      el('button', { type: 'button', class: 'act', onclick: () => howToSheet(ex) }, icon('info', 16), 'How to'),
      doneSets === 0 ? el('button', { type: 'button', class: 'act', onclick: () => swapExercise(ex) }, icon('swap', 16), 'Swap') : null,
      allDone ? null : el('button', { type: 'button', class: 'act', onclick: ev => busy(ev.currentTarget, async () => {
        try { st.wo = await api('POST', `/workouts/${st.wo.id}/exercises/${ex.id}/later`); render(); toast(ex.name + ' moved to the end.'); }
        catch (e) { showError(e); }
      }) }, icon('later', 16), 'Do later')),
    lastLine(ex),
    vsLine(ex));
  if (ex.needs_usual_weight) {
    card.append(coldStart(ex));
    return card;
  }
  card.append(el('div', { class: 'why-box' }, icon('bolt', 16), el('span', {}, ex.plan.summary)));
  if (ex.plan.warmups && ex.plan.warmups.length) {
    card.append(el('div', { class: 'warmups muted small' }, 'Warm-up (not logged): ' +
      ex.plan.warmups.map(w => `${kg(w.weight_g)} kg × ${w.reps}`).join(' · ')));
  }
  for (let k = 1; k <= n; k++) card.append(setRow(ex, k));
  return card;
}

function finishBar() {
  const logged = st.wo.exercises.reduce((a, ex) => a + ex.sets.length, 0);
  const waiting = st.queue.list().length;
  const skipped = st.wo.exercises.filter(ex => ex.sets.length === 0).length;
  const label = st.finishArmed ? `Finish with ${skipped} skipped? Tap again` : 'Finish workout';
  const btn = el('button', { type: 'button', class: 'btn-dark wide' + (st.finishArmed ? ' armed' : ''), disabled: logged === 0 || waiting > 0 || st.flushing,
    onclick: ev => busy(ev.currentTarget, async () => {
      if (skipped > 0 && !st.finishArmed) { st.finishArmed = true; return render(); }
      try {
        st.app.summary = await api('POST', `/workouts/${st.wo.id}/complete`);
        st.rest = null; saveRest();
        forgetHistory();
        st.app.go('next');
      } catch (e) { st.finishArmed = false; showError(e); render(); }
    }) }, icon('check', 20), label);
  const note = waiting > 0 ? `${waiting} set${waiting > 1 ? 's' : ''} not saved yet. They'll save when you're online.`
    : logged === 0 ? 'Log at least one set to finish.' : skipped > 0 && !st.finishArmed ? 'You can finish early: skipped exercises come back next time.' : null;
  return el('section', { class: 'finish' }, btn, note ? el('p', { class: 'muted small center' }, note) : null);
}

function render() {
  if (!st || document.body.dataset.route !== 'workout') return;
  const total = st.wo.exercises.reduce((a, ex) => a + setsOf(ex), 0);
  const logged = Math.min(total, loggedCount());
  const exDone = st.wo.exercises.filter(ex => ex.sets.length >= setsOf(ex)).length;
  const pct = total ? Math.round(logged * 100 / total) : 0;
  const y = window.scrollY;
  screen(
    el('header', { class: 'wo-head' },
      el('div', { class: 'wo-bar' },
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Back to Home', onclick: () => st.app.go('today') }, icon('back', 20)),
        el('div', { class: 'wo-titles' },
          el('div', { class: 'muted tiny' }, st.wo.routine_name || ''),
          el('h1', {}, dayName(st.wo.day))),
        el('div', { class: 'wo-clock' }, icon('timer', 16), el('span', { id: 'wo-elapsed' }, '0:00'))),
      el('div', { class: 'progress-bar', role: 'progressbar', 'aria-valuemin': '0', 'aria-valuemax': String(total), 'aria-valuenow': String(logged) },
        el('div', { class: 'progress-fill', style: `width:${pct}%` })),
      el('div', { class: 'wo-stats muted small' },
        el('span', {}, `${logged} of ${total} sets`), el('span', {}, `${exDone} of ${st.wo.exercises.length} exercises`), el('strong', {}, `${pct}%`))),
    st.app.me.voice_enabled ? voicePanel(st, sync, replaceExercise, render) : null,
    st.wo.exercises.map(exerciseCard),
    finishBar(),
    el('div', { id: 'rest-host', class: 'rest-host' }, restDock()));
  paintClock();
  window.scrollTo(0, y); // re-rendering must not jump the page while logging
}

export default async function workout(app) {
  const wo = await api('POST', '/workouts/start'); // resumes the in-progress workout if there is one
  st = { app, wo, queue: new Queue(storage(), wo.id), drafts: {}, flushing: false, finishArmed: false, rest: null, restOff: [], last: new Map(), lastSets: new Map() };
  try {
    st.rest = JSON.parse(sessionStorage.getItem(REST_KEY()) || 'null');
    st.restOff = JSON.parse(sessionStorage.getItem(REST_OFF_KEY()) || '[]');
  } catch {}
  startTick();
  await sync(); // sets left unsaved before a refresh or crash go first
}
