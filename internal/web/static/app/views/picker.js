// Exercise picker / library browser (D55): search by name, filter by muscle group, 20 results at a
// time with more loaded as you scroll, and "create your own" when nothing matches.
import { api } from '../api.js';
import { el, sheet, toast, showError, empty } from '../ui.js';
import { icon } from '../icons.js';
import { historySheet, howToSheet, thumbLink } from './sheets.js';

export const GROUPS = ['chest', 'back', 'shoulders', 'biceps', 'triceps', 'forearms', 'quads', 'hamstrings', 'glutes', 'calves', 'core', 'full_body'];
const EQUIPMENT = [['', 'Any'], ['barbell', 'Barbell'], ['dumbbell', 'Dumbbell'], ['machine', 'Machine'], ['cable', 'Cable'], ['bodyweight', 'Bodyweight'], ['kettlebell', 'Kettlebell']];
const label = s => s.replace('_', ' ');

// openPicker opens the library. With onPick(item) it adds exercises (and stays open for more);
// without it, tapping shows the how-to and history (browse mode). isAdded(id) marks picked items.
// once: pick a single exercise and close (swapping, D64). group: the muscle group to start on.
export function openPicker({ title = 'Exercise library', onPick, isAdded = () => false, once = false, group = '' } = {}) {
  const st = { q: '', group: GROUPS.includes(group) ? group : '', equipment: '', items: [], next: 0, loading: false, seq: 0 };
  const list = el('ul', { class: 'pick-list' });
  const sentinel = el('div', { class: 'pick-more' });
  const status = el('div', { class: 'pick-status' });
  const input = el('input', { type: 'search', class: 'search', placeholder: 'Search 130 exercises', 'aria-label': 'Search exercises', autocomplete: 'off', enterkeyhint: 'search' });
  const chips = el('div', { class: 'chips' });
  const eqChips = el('div', { class: 'chips' });

  function drawChips() {
    chips.replaceChildren(...['', ...GROUPS].map(g => el('button', { type: 'button', class: 'chip' + (st.group === g ? ' on' : ''),
      'aria-pressed': String(st.group === g), onclick: () => { st.group = g; drawChips(); reload(); } }, g ? label(g) : 'All')));
    eqChips.replaceChildren(...EQUIPMENT.map(([v, t]) => el('button', { type: 'button', class: 'chip small-chip' + (st.equipment === v ? ' on' : ''),
      'aria-pressed': String(st.equipment === v), onclick: () => { st.equipment = v; drawChips(); reload(); } }, t)));
  }

  function itemRow(it) {
    const added = onPick && isAdded(it.id);
    const meta = [it.muscle_group && label(it.muscle_group), it.equipment ? label(it.equipment) : 'bodyweight'].filter(Boolean).join(' · ');
    const li = el('li', { class: 'pick-item' + (added ? ' added' : '') },
      thumbLink(it, 46),
      el('button', { type: 'button', class: 'pick-main', onclick: () => choose(it, li) },
        el('div', { class: 'pick-name' }, it.name, it.own ? el('span', { class: 'own-tag' }, 'Yours') : null),
        el('div', { class: 'muted tiny' }, meta + (it.has_engine ? ' · auto progression' : it.measure === 'time' ? ' · timed' : it.measure === 'distance' ? ' · distance' : ''))),
      onPick ? el('button', { type: 'button', class: 'icon-btn' + (added ? ' on' : ''), 'aria-label': (added ? 'Added: ' : 'Add ') + it.name, onclick: () => choose(it, li) },
        icon(added ? 'check' : 'plus', 20))
        : el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'History of ' + it.name, onclick: () => historySheet(it) }, icon('history', 20)));
    return li;
  }

  function choose(it, li) {
    if (!onPick) return howToSheet(it);
    if (isAdded(it.id)) return toast(`${it.name} is already in this ${once ? 'workout' : 'day'}.`);
    if (once) { s.close(); return onPick(it); }
    onPick(it);
    li.replaceWith(itemRow(it));
    toast(`Added ${it.name}`);
  }

  async function load() {
    if (st.loading || st.next === null) return;
    st.loading = true;
    const seq = st.seq;
    const qs = new URLSearchParams({ offset: String(st.next) });
    if (st.q) qs.set('q', st.q);
    if (st.group) qs.set('group', st.group);
    if (st.equipment) qs.set('equipment', st.equipment);
    status.textContent = st.items.length ? '' : 'Loading…';
    try {
      const p = await api('GET', '/exercises?' + qs);
      if (seq !== st.seq) return; // a newer search replaced this one
      st.items.push(...p.items);
      st.next = p.next_offset;
      list.append(...p.items.map(itemRow));
      status.replaceChildren();
      if (!st.items.length) {
        status.append(empty('search', 'No match', st.q ? `Nothing in the library called "${st.q}".` : 'Nothing in this group yet.'));
      }
      const exact = st.items.some(it => it.name.toLowerCase() === st.q.toLowerCase());
      if (st.q && st.next === null && !exact) status.append(createRow()); // after the last page, once; not when the name exists
    } catch (e) {
      if (seq === st.seq) status.replaceChildren(el('p', { class: 'err' }, 'Could not load exercises. ' + (e.message || '')));
    } finally {
      if (seq === st.seq) st.loading = false;
    }
  }

  // createRow offers the search text as the user's own exercise, counted in reps, time or distance (R19).
  function createRow() {
    const name = st.q.trim();
    if (!name) return null;
    let measure = 'reps';
    const kinds = [['reps', 'Reps'], ['time', 'Time'], ['distance', 'Distance']];
    const seg = el('div', { class: 'seg create-seg', role: 'group', 'aria-label': 'Counted in' });
    const drawSeg = () => seg.replaceChildren(...kinds.map(([v, t]) => el('button', { type: 'button', class: measure === v ? 'on' : '',
      'aria-pressed': String(measure === v), onclick: () => { measure = v; drawSeg(); } }, t)));
    drawSeg();
    const btn = el('button', { type: 'button', class: 'create-own', onclick: async ev => {
      ev.currentTarget.disabled = true;
      try {
        const it = await api('POST', '/exercises', { name, muscle_group: st.group || null, measure });
        toast(it.existing ? `"${it.name}" ${it.own ? 'is already one of your exercises' : 'is in the library'}: using that one`
          : `Created "${it.name}" as your own exercise`);
        if (once) { s.close(); return onPick(it); }
        if (onPick) onPick(it);
        reload();
      } catch (e) { showError(e); ev.currentTarget.disabled = false; }
    } }, icon('plus', 18), el('span', {}, `Can't find it? Create "${name}"`),
      el('span', { class: 'muted tiny block' }, 'Saved as your own exercise, with history but no auto-progression.'));
    return el('div', { class: 'create-wrap' }, el('div', { class: 'muted tiny' }, 'Counted in'), seg, btn);
  }

  function reload() {
    st.seq++;
    st.items = [];
    st.next = 0;
    st.loading = false;
    list.replaceChildren();
    status.replaceChildren();
    load();
  }

  let t;
  input.addEventListener('input', () => { clearTimeout(t); t = setTimeout(() => { st.q = input.value.trim(); reload(); }, 220); });
  drawChips();
  const s = sheet(title, [el('div', { class: 'pick-top' }, el('div', { class: 'search-wrap' }, icon('search', 18), input), chips, eqChips), list, status, sentinel], { tall: true });
  const io = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting)) load(); }, { root: s.body, rootMargin: '240px' });
  io.observe(sentinel);
  load();
  return s;
}
