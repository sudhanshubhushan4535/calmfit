// Edit a finished workout (D60): correct sets, reps and weights, replace an exercise with the one
// actually done, add one that was done but not logged, remove a wrong one, or delete the whole
// workout. Nothing is saved until "Save changes", which replaces the workout in one request; the
// date, routine and day never change, and routines are never touched.
import { api } from '../api.js';
import { el, screen, toast, showError, busy, thumb } from '../ui.js';
import { kg, dayName, shortDate, weekday, volume } from '../format.js';
import { icon } from '../icons.js';
import { openPicker } from './picker.js';
import { forgetHistory } from './sheets.js';

const MAX_SETS = 10;
let st = null; // {app, wo, rows, initial, armDelete}

const localDate = iso => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' }); // YYYY-MM-DD, the server's zone

// rowFrom turns a loaded exercise into an editable row. from is the stored exercise it came from.
function rowFrom(ex) {
  return {
    exercise_id: ex.id, from: ex.id, name: ex.name, image: ex.image, muscle_group: ex.muscle_group,
    planned_name: ex.planned_name || '', added: ex.added,
    max_sets: ex.planned_sets || 3,
    sets: ex.sets.map(s => ({ kg: kg(s.weight_g), reps: String(s.reps) })),
  };
}

// payload is the PUT body, or {error} when an input can't be saved.
function payload() {
  const exercises = [];
  for (const r of st.rows) {
    const sets = [];
    for (const [i, s] of r.sets.entries()) {
      const w = Number(String(s.kg).replace(',', '.')), reps = Number(s.reps);
      if (!Number.isFinite(w) || w < 0 || w > 1000) return { error: `${r.name}, set ${i + 1}: weight must be 0–1000 kg.` };
      if (!Number.isInteger(reps) || reps < 1 || reps > 50) return { error: `${r.name}, set ${i + 1}: reps must be 1–50.` };
      sets.push({ weight_g: Math.round(w * 1000), reps });
    }
    if (!sets.length && r.exercise_id !== r.from) return { error: `Add at least one set for ${r.name}, or remove it.` };
    exercises.push({ exercise_id: r.exercise_id, from: r.from || '', sets });
  }
  if (!exercises.some(e => e.sets.length)) return { error: 'A workout needs at least one set. To remove it entirely, delete it below.' };
  return { body: { exercises } };
}

const dirty = () => JSON.stringify(st.rows) !== st.initial;
const maxSets = r => (r.from && r.exercise_id === r.from ? r.max_sets : MAX_SETS);

function pickExercise(title, onPick) {
  openPicker({
    title, once: true, addedNote: 'is already in this workout.',
    isAdded: id => st.rows.some(r => r.exercise_id === id),
    onPick: (it, close) => { close(); onPick(it); render(); },
  });
}

// replaceRow swaps a row's exercise, keeping its sets. Labels follow the server's rule: the
// routine's exercise stays the planned one, swapping back clears it, and an added row stays added.
function replaceRow(r) {
  pickExercise('Replace ' + r.name, it => {
    const orig = st.wo.exercises.find(e => e.id === r.from);
    Object.assign(r, { exercise_id: it.id, name: it.name, image: it.image || '', muscle_group: it.muscle_group || '' });
    if (orig && !r.added) {
      r.planned_name = it.id === orig.id ? orig.planned_name || ''
        : it.id === orig.planned_exercise_id ? '' : orig.planned_name || orig.name;
    }
    if (!r.sets.length) r.sets.push({ kg: '0', reps: '10' });
  });
}

function addRow() {
  pickExercise('Add an exercise you did', it => {
    st.rows.push({ exercise_id: it.id, from: '', name: it.name, image: it.image || '', muscle_group: it.muscle_group || '',
      planned_name: '', added: true, max_sets: MAX_SETS, sets: [{ kg: it.equipment ? '20' : '0', reps: '10' }] });
    toast(`Added ${it.name}. Enter its sets, then save.`);
  });
}

function numInput(label, value, onInput, mode) {
  return el('label', { class: 'ed-field' },
    el('input', { type: 'text', inputmode: mode, value, 'aria-label': label, autocomplete: 'off', oninput: e => onInput(e.target.value) }),
    el('span', { class: 'muted tiny' }, label.split(' ').at(-1)));
}

function setRow(r, s, i) {
  return el('div', { class: 'ed-set' },
    el('span', { class: 'set-badge' }, String(i + 1)),
    numInput(`Set ${i + 1} kg`, s.kg, v => { s.kg = v; paintSave(); }, 'decimal'),
    el('span', { class: 'muted' }, '×'),
    numInput(`Set ${i + 1} reps`, s.reps, v => { s.reps = v; paintSave(); }, 'numeric'),
    el('button', { type: 'button', class: 'icon-btn ed-del', 'aria-label': `Remove set ${i + 1}`, onclick: () => { r.sets.splice(i, 1); render(); } }, icon('close', 18)));
}

function rowCard(r, i) {
  const tag = r.added ? el('span', { class: 'swap-note' }, icon('plus', 12), 'Added')
    : r.planned_name ? el('span', { class: 'swap-note' }, icon('swap', 12), 'Instead of ' + r.planned_name) : null;
  const canAdd = r.sets.length < maxSets(r);
  return el('section', { class: 'card ed-card' },
    el('div', { class: 'ex-head' },
      thumb(r, 44),
      el('div', { class: 'ex-title' }, el('h2', {}, r.name), tag),
      el('div', { class: 'ed-acts' },
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Replace ' + r.name, title: 'Replace', onclick: () => replaceRow(r) }, icon('swap', 18)),
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Remove ' + r.name, title: 'Remove', onclick: () => {
          st.rows.splice(i, 1); render(); toast(`${r.name} removed. Save to keep this change.`);
        } }, icon('trash', 18)))),
    r.sets.length ? r.sets.map((s, k) => setRow(r, s, k)) : el('p', { class: 'muted small' }, 'Not done (no sets).'),
    canAdd ? el('button', { type: 'button', class: 'link small', onclick: () => {
      const last = r.sets.at(-1);
      r.sets.push(last ? { ...last } : { kg: '0', reps: '10' });
      render();
    } }, icon('plus', 16), 'Add set') : null);
}

function paintSave() {
  const b = document.getElementById('ed-save');
  if (b) b.disabled = !dirty();
}

async function save(ev) {
  const p = payload();
  if (p.error) return toast(p.error);
  await busy(ev.currentTarget, async () => {
    try {
      await api('PUT', `/workouts/${st.wo.id}`, p.body);
      forgetHistory();
      toast('Saved. History and progress are updated.');
      st.app.go('progress');
    } catch (e) { showError(e); }
  });
}

async function remove(ev) {
  if (!st.armDelete) { st.armDelete = true; return render(); }
  await busy(ev.currentTarget, async () => {
    try {
      await api('DELETE', `/workouts/${st.wo.id}`);
      forgetHistory();
      toast('Workout deleted.');
      st.app.go('progress');
    } catch (e) { st.armDelete = false; showError(e); render(); }
  });
}

function leave() {
  if (dirty() && !confirm('Discard your changes?')) return;
  history.length > 1 ? history.back() : st.app.go('progress');
}

function render() {
  if (!st || document.body.dataset.route !== 'edit') return;
  const y = window.scrollY;
  const date = localDate(st.wo.completed_at);
  const sets = st.wo.exercises.reduce((a, e) => a + e.sets.length, 0);
  const vol = st.wo.exercises.reduce((a, e) => a + e.sets.reduce((b, s) => b + s.weight_g * s.reps, 0), 0);
  screen(
    el('header', { class: 'wo-head' },
      el('div', { class: 'wo-bar' },
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Back', onclick: leave }, icon('back', 20)),
        el('div', { class: 'wo-titles' },
          el('div', { class: 'muted tiny' }, 'Edit workout · ' + (st.wo.routine_name || '')),
          el('h1', {}, dayName(st.wo.day))),
        el('span', {})),
      el('p', { class: 'muted small ed-sub' }, icon('calendar', 14), `${weekday(date)}, ${shortDate(date)} · as saved: ${sets} sets · ${volume(vol)}`)),
    el('p', { class: 'explainer' }, 'Correct what you actually did. The date stays the same and your routine is not changed.'),
    st.rows.map(rowCard),
    el('button', { type: 'button', class: 'btn-secondary wide', onclick: addRow }, icon('plus', 18), 'Add an exercise you did'),
    el('div', { class: 'sticky-cta ed-cta' },
      el('button', { type: 'button', class: 'btn-primary wide', id: 'ed-save', disabled: !dirty(), onclick: save }, icon('check', 18), 'Save changes')),
    el('section', { class: 'ed-danger' },
      el('button', { type: 'button', class: 'btn-ghost danger' + (st.armDelete ? ' armed' : ''), onclick: remove }, icon('trash', 18),
        st.armDelete ? 'Delete this workout and its sets? Tap again' : 'Delete this workout'),
      el('p', { class: 'muted tiny center' }, 'For a duplicate or a workout logged by mistake. This cannot be undone.')));
  window.scrollTo(0, y);
}

export default async function edit(app) {
  const wo = await api('GET', '/workouts/' + encodeURIComponent(app.params.id));
  if (wo.status !== 'completed') {
    toast('This workout is still open. Edit it in the workout screen.');
    return app.go('workout');
  }
  const rows = wo.exercises.map(rowFrom);
  st = { app, wo, rows, initial: JSON.stringify(rows), armDelete: false };
  render();
}
