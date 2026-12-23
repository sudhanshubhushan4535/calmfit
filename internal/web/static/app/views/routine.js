// Routine editor (D55): name the routine, add/rename/reorder/remove days, add exercises from the
// library (or your own), reorder them, and set each slot to CalmFit auto or your own sets × reps
// and rest. Saving never touches logged workouts.
import { api } from '../api.js';
import { el, screen, showError, busy, toast, stepper, iconBtn, choose } from '../ui.js';
import { dayName, count, autoTargets, buildupLine, daySets, weeklyDirectSets } from '../format.js';
import { icon } from '../icons.js';
import { openPicker } from './picker.js';
import { thumbLink } from './sheets.js';

let st = null; // {app, id, draft, builtin, dirty, open}

const clone = x => JSON.parse(JSON.stringify(x));

// slotFrom turns a library item or a routine slot into an editable slot with sensible defaults.
function slotFrom(it) {
  const auto = it.has_engine && it.sets == null;
  return {
    exercise_id: it.exercise_id || it.id, name: it.name, muscle_group: it.muscle_group, equipment: it.equipment,
    image: it.image || '', has_engine: !!it.has_engine, own: !!it.own, measure: it.measure || 'reps',
    auto_sets: auto ? it.auto_sets ?? 3 : null,
    sets: auto ? null : it.sets ?? 3, reps_low: auto ? null : it.reps_low ?? (it.equipment ? 8 : 10),
    reps_high: auto ? null : it.reps_high ?? (it.equipment ? 12 : 15), rest_s: it.rest_s ?? it.default_rest_s ?? 90,
  };
}

function fromRoutine(r) {
  return { name: r.name, buildup: !!r.buildup, days: r.days.map(d => ({ name: d.name, exercises: d.exercises.map(slotFrom) })) };
}

// buildupCard turns the optional build-up on or off (D79). The stage shown is the saved one.
function buildupCard(d) {
  const saved = st.id !== 'new' && (st.routines.find(x => x.id === st.id) || {}).buildup;
  const pick = on => () => { d.buildup = on; mark(); render(); };
  return el('section', { class: 'card' },
    el('div', { class: 'label' }, 'Build up gradually'),
    el('div', { class: 'seg', role: 'group', 'aria-label': 'Build-up' },
      el('button', { type: 'button', class: d.buildup ? '' : 'on', 'aria-pressed': String(!d.buildup), onclick: pick(false) }, 'Off'),
      el('button', { type: 'button', class: d.buildup ? 'on' : '', 'aria-pressed': String(!!d.buildup), onclick: pick(true) }, 'On')),
    el('p', { class: 'muted tiny' }, 'Rounds 1–2: 2 sets per exercise. Rounds 3–4: up to 3 sets. Then your full sets. ' +
      `A round is ${count(d.days.length, 'logged workout')} (one per day); skipped days don't count.`),
    d.buildup && saved ? el('p', { class: 'small' }, buildupLine(saved)) : null);
}

function presets() {
  if (!st.builtin) return null;
  const ppl = fromRoutine(st.builtin);
  ppl.days.forEach(d => { d.name = dayName(d.name); });
  const ab = { name: 'Push Pull Legs A/B', days: [] };
  for (const v of ['A', 'B']) for (const d of ppl.days) ab.days.push({ name: `${d.name} ${v}`, exercises: clone(d.exercises) });
  const use = (p, name) => () => { st.draft = clone(p); st.draft.name = name; st.dirty = true; render(); };
  return el('section', { class: 'card presets' },
    el('div', { class: 'label' }, 'Start from'),
    el('div', { class: 'row' },
      el('button', { type: 'button', class: 'chip', onclick: use({ name: '', days: [{ name: 'Day 1', exercises: [] }] }, 'My routine') }, 'Blank'),
      el('button', { type: 'button', class: 'chip', onclick: use(ppl, 'My Push Pull Legs') }, 'Copy Push Pull Legs'),
      el('button', { type: 'button', class: 'chip', onclick: use(ab, 'Push Pull Legs A/B') }, 'Push/Pull/Legs A + B')),
    el('p', { class: 'muted tiny' }, 'Copies keep CalmFit auto progression, and share history with the built-in routine.'));
}

function mark() { st.dirty = true; }

function rxEditor(slot) {
  const auto = slot.sets == null;
  const set = (k, v) => { slot[k] = v; mark(); render(); };
  return el('div', { class: 'rx' },
    slot.has_engine ? el('div', { class: 'seg', role: 'group', 'aria-label': 'Progression' },
      el('button', { type: 'button', class: auto ? 'on' : '', 'aria-pressed': String(auto),
        onclick: () => { Object.assign(slot, { sets: null, reps_low: null, reps_high: null, auto_sets: slot.auto_sets ?? 3 }); mark(); render(); } }, 'CalmFit auto'),
      el('button', { type: 'button', class: auto ? '' : 'on', 'aria-pressed': String(!auto),
        onclick: () => { Object.assign(slot, { sets: slot.sets ?? 3, reps_low: slot.reps_low ?? 8, reps_high: slot.reps_high ?? 12 }); mark(); render(); } }, 'My sets × reps')) : null,
    auto ? el('div', { class: 'rx-grid' },
        el('div', {}, el('div', { class: 'label' }, 'Sets'), stepper('sets', String(slot.auto_sets), d => set('auto_sets', Math.min(6, Math.max(2, slot.auto_sets + d))))),
        el('p', { class: 'muted tiny rx-note' }, `${autoTargets(slot.auto_sets).join('/')} reps (or ${autoTargets(slot.auto_sets, true).join('/')}), weights chosen by the progression engine.`))
      : slot.measure !== 'reps' ? el('div', { class: 'rx-grid' },
        el('div', {}, el('div', { class: 'label' }, 'Sets'), stepper('sets', String(slot.sets), d => set('sets', Math.min(10, Math.max(1, slot.sets + d))))),
        el('p', { class: 'muted tiny rx-note' }, slot.measure === 'time'
          ? 'Each set is a hold: you log seconds in the workout, starting from last time.'
          : 'Each set is a carry: you log metres (and weight) in the workout, starting from last time.'))
      : el('div', { class: 'rx-grid' },
      el('div', {}, el('div', { class: 'label' }, 'Sets'), stepper('sets', String(slot.sets), d => set('sets', Math.min(10, Math.max(1, slot.sets + d))))),
      el('div', {}, el('div', { class: 'label' }, 'Reps from'), stepper('lowest reps', String(slot.reps_low), d => {
        const v = Math.min(50, Math.max(1, slot.reps_low + d)); slot.reps_high = Math.max(slot.reps_high, v); set('reps_low', v);
      })),
      el('div', {}, el('div', { class: 'label' }, 'to'), stepper('highest reps', String(slot.reps_high), d => {
        const v = Math.min(50, Math.max(1, slot.reps_high + d)); slot.reps_low = Math.min(slot.reps_low, v); set('reps_high', v);
      }))),
    el('div', { class: 'rx-rest' }, el('div', { class: 'label' }, 'Rest between sets'),
      stepper('rest', `${Math.floor(slot.rest_s / 60)}:${String(slot.rest_s % 60).padStart(2, '0')}`, d => set('rest_s', Math.min(600, Math.max(0, slot.rest_s + d * 15))))));
}

function rxSummary(slot) {
  const rest = `${Math.floor(slot.rest_s / 60)}:${String(slot.rest_s % 60).padStart(2, '0')} rest`;
  if (slot.sets == null) return `Auto · ${count(slot.auto_sets, 'set')} · ${rest}`;
  if (slot.measure === 'time') return `${slot.sets} ${slot.sets === 1 ? 'hold' : 'holds'} · timed · ${rest}`;
  if (slot.measure === 'distance') return `${slot.sets} ${slot.sets === 1 ? 'carry' : 'carries'} · metres · ${rest}`;
  return `${slot.sets} × ${slot.reps_low === slot.reps_high ? slot.reps_low : `${slot.reps_low}–${slot.reps_high}`} · ${rest}`;
}

function move(list, i, d) {
  const j = i + d;
  if (j < 0 || j >= list.length) return;
  [list[i], list[j]] = [list[j], list[i]];
  mark();
  render();
}

function slotRow(day, slot, i) {
  const key = day.name + ':' + slot.exercise_id;
  const open = st.open === key;
  return el('li', { class: 'slot' + (open ? ' open' : '') },
    el('div', { class: 'slot-head' },
      thumbLink({ ...slot, id: slot.exercise_id }, 42),
      el('button', { type: 'button', class: 'slot-main', 'aria-expanded': String(open), onclick: () => { st.open = open ? null : key; render(); } },
        el('div', { class: 'slot-name' }, slot.name, slot.own ? el('span', { class: 'own-tag' }, 'Yours') : null),
        el('div', { class: 'muted tiny' }, rxSummary(slot))),
      el('div', { class: 'slot-acts' },
        iconBtn('up', 'Move up', () => move(day.exercises, i, -1), i === 0 ? 'ghosted' : ''),
        iconBtn('down', 'Move down', () => move(day.exercises, i, 1), i === day.exercises.length - 1 ? 'ghosted' : ''),
        iconBtn('close', 'Remove ' + slot.name, () => { day.exercises.splice(i, 1); mark(); render(); }))),
    open ? rxEditor(slot) : null);
}

function dayCard(day, di) {
  const name = el('input', { type: 'text', class: 'day-input', value: day.name, maxlength: '40', 'aria-label': `Day ${di + 1} name`, enterkeyhint: 'done' });
  name.addEventListener('input', () => { day.name = name.value; mark(); });
  const days = st.draft.days;
  return el('section', { class: 'card day-card' },
    el('div', { class: 'day-head' },
      el('span', { class: 'day-n' }, String(di + 1)), name,
      el('span', { class: 'muted small day-sets' }, count(daySets(day), 'set')),
      iconBtn('up', 'Move day up', () => move(days, di, -1), di === 0 ? 'ghosted' : ''),
      iconBtn('down', 'Move day down', () => move(days, di, 1), di === days.length - 1 ? 'ghosted' : ''),
      iconBtn('trash', 'Delete day', () => {
        if (days.length === 1) return toast('A routine needs at least one day.');
        if (day.exercises.length && !confirm(`Delete "${day.name}" and its ${count(day.exercises.length, 'exercise')}? Logged workouts are kept.`)) return;
        days.splice(di, 1); mark(); render();
      })),
    day.exercises.length ? el('ul', { class: 'slots' }, day.exercises.map((s, i) => slotRow(day, s, i)))
      : el('p', { class: 'muted small' }, 'No exercises yet.'),
    el('button', { type: 'button', class: 'btn-secondary wide', onclick: () => openPicker({
      title: `Add to ${day.name || 'day ' + (di + 1)}`,
      isAdded: id => day.exercises.some(s => s.exercise_id === id),
      onPick: it => { day.exercises.push(slotFrom(it)); mark(); render(); },
    }) }, icon('plus', 18), 'Add exercise'));
}

// weeklyCard shows the routine's direct sets per muscle in a week (D80): primary muscle only, one
// pass through the routine scaled to the user's workouts per week, so it is approximate.
function weeklyCard(d) {
  const per = st.perWeek || d.days.length;
  const w = weeklyDirectSets(d.days, per);
  if (!w.total) return null;
  const label = m => (m.charAt(0).toUpperCase() + m.slice(1)).replace('_', ' ');
  return el('section', { class: 'card weekly-sets' },
    el('div', { class: 'label' }, 'Weekly direct sets'),
    el('p', { class: 'muted tiny' }, `≈ ${w.total} sets at ${count(per, 'workout')} a week. Each exercise counts for its main muscle only.`),
    el('ul', { class: 'muscle-sets' }, w.muscles.map(([m, n]) => el('li', {}, el('span', {}, label(m)), el('strong', {}, `≈ ${n}`)))));
}

function validate(d) {
  if (!d.name.trim()) return 'Give the routine a name.';
  for (const [i, day] of d.days.entries()) {
    if (!day.name.trim()) return `Day ${i + 1} needs a name.`;
    if (!day.exercises.length) return `Add at least one exercise to ${day.name}.`;
  }
  return null;
}

async function save(ev) {
  return busy(ev.currentTarget, async () => {
    const d = st.draft;
    const problem = validate(d);
    if (problem) return toast(problem);
    const body = { name: d.name.trim(), buildup: !!d.buildup, days: d.days.map(day => ({ name: day.name.trim(), exercises: day.exercises.map(s => ({
      exercise_id: s.exercise_id, sets: s.sets, reps_low: s.reps_low, reps_high: s.reps_high,
      auto_sets: s.sets == null ? s.auto_sets : null, rest_s: s.rest_s })) })) };
    try {
      const r = st.id === 'new' ? await api('POST', '/routines', body) : await api('PUT', '/routines/' + st.id, body);
      st.dirty = false;
      if (st.id === 'new') {
        const current = (st.routines.find(x => x.active) || {}).name || 'your current routine';
        const use = await choose(`Use "${r.name}" now?`,
          `Your next workout can come from ${r.name}, or stay on ${current}. You can switch anytime from Home or the Workout tab.`,
          [{ label: 'Use now', value: true, primary: true }, { label: 'Keep current', value: false }], false);
        if (use) {
          await api('POST', `/routines/${r.id}/activate`).catch(() => null);
          toast(`${r.name} saved and active.`);
        } else toast(`${r.name} saved. Still using ${current}.`);
      } else toast('Routine saved.');
      st.app.go('routines');
    } catch (e) { showError(e); }
  });
}

function render() {
  if (!st || document.body.dataset.route !== 'routine') return;
  const y = window.scrollY;
  const d = st.draft;
  const name = el('input', { type: 'text', class: 'title-input', value: d.name, maxlength: '60', 'aria-label': 'Routine name', placeholder: 'Routine name', enterkeyhint: 'done' });
  name.addEventListener('input', () => { d.name = name.value; mark(); });
  screen(
    el('header', { class: 'editor-head' },
      el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Back', onclick: () => {
        if (st.dirty && !confirm('Leave without saving your changes?')) return;
        st.app.go('routines');
      } }, icon('back', 20)),
      el('div', { class: 'label' }, st.id === 'new' ? 'New routine' : 'Edit routine')),
    name,
    st.id === 'new' ? presets() : null,
    buildupCard(d),
    d.days.map(dayCard),
    weeklyCard(d),
    el('button', { type: 'button', class: 'create-card', onclick: () => { d.days.push({ name: `Day ${d.days.length + 1}`, exercises: [] }); mark(); render(); } },
      el('span', { class: 'quick-ico' }, icon('plus', 22)), el('strong', {}, 'Add a day')),
    st.id !== 'new' ? el('button', { type: 'button', class: 'btn-ghost danger wide', onclick: ev => busy(ev.currentTarget, async () => {
      if (!confirm(`Delete "${d.name}"? Your logged workouts and history are kept.`)) return;
      try { await api('DELETE', '/routines/' + st.id); toast('Routine deleted.'); st.dirty = false; st.app.go('routines'); }
      catch (e) { showError(e); }
    }) }, icon('trash', 16), 'Delete routine') : null,
    el('p', { class: 'muted tiny center' }, 'Editing a routine never changes workouts you already logged.'),
    el('div', { class: 'sticky-cta' }, el('button', { type: 'button', class: 'btn-primary wide', onclick: save }, icon('check', 18), 'Save routine')));
  window.scrollTo(0, y);
}

export default async function routine(app) {
  // 'copy' starts a new routine from the built-in Push Pull Legs with its sets in your hands.
  const copy = app.params.id === 'copy';
  const id = copy ? 'new' : app.params.id || 'new';
  const [{ routines }, perWeek] = await Promise.all([api('GET', '/routines'), api('GET', '/week').then(w => w.target, () => null)]);
  const builtin = routines.find(r => r.builtin);
  let draft;
  if (id === 'new') draft = { name: 'My routine', days: [{ name: 'Day 1', exercises: [] }] };
  else {
    const r = routines.find(x => x.id === id);
    if (!r || r.builtin) return app.go('routines');
    draft = fromRoutine(r);
  }
  st = { app, id, draft, builtin, routines, perWeek, dirty: false, open: null };
  if (copy && builtin) {
    st.draft = fromRoutine(builtin);
    st.draft.name = 'My Push Pull Legs';
    st.draft.days.forEach(d => { d.name = dayName(d.name); });
    st.dirty = true;
  }
  render();
}
