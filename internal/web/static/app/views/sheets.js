// Shared bottom sheets: an exercise's history (shared across routines, D56) and its how-to.
import { api } from '../api.js';
import { el, sheet, thumb, empty, skeleton } from '../ui.js';
import { kg, friendly, shortDate, setLabel, compareSets, trendOf, isTimed } from '../format.js';
import { setOneChart } from '../charts.js';
import { icon } from '../icons.js';

// fill replaces a node's children, skipping null/false and flattening arrays (replaceChildren doesn't).
const fill = (node, ...kids) => node.replaceChildren(...kids.flat(Infinity).filter(k => k !== null && k !== undefined && k !== false));

const cache = new Map(); // exercise id → history response, for this page load

// loadHistory fetches (once per page) an exercise's history.
export async function loadHistory(id, fresh = false) {
  if (!fresh && cache.has(id)) return cache.get(id);
  const h = await api('GET', `/exercises/${encodeURIComponent(id)}/history`);
  cache.set(id, h);
  return h;
}

// forgetHistory drops cached history (after a workout is completed).
export function forgetHistory() { cache.clear(); }

// lastTime is the previous session's sets as one compact line, or ''.
export function lastTimeLine(h) {
  const s = h && h.sessions && h.sessions[0];
  return s ? s.sets.map(x => isTimed(x) ? setLabel(x) : x.weight_g ? `${kg(x.weight_g)}×${x.reps}` : `${x.reps}`).join(' · ') : '';
}

function recordTile(label, best, extra) {
  return el('div', { class: 'rec-tile' },
    el('div', { class: 'label' }, label),
    el('div', { class: 'rec-val' }, best ? setLabel(best) : '–'),
    el('div', { class: 'muted tiny' }, best ? shortDate(best.date) : extra || 'No sets yet'));
}

// longestTile is a hold's or a carry's best: the longest time or distance in one set (R19).
function longestTile(sessions) {
  let best = null;
  for (const s of sessions) for (const x of s.sets) {
    const v = x.duration_s || x.distance_m || 0;
    if (!best || v > (best.duration_s || best.distance_m || 0)) best = { ...x, date: s.date };
  }
  return recordTile(best && best.distance_m ? 'Furthest' : 'Longest', best);
}

// trendLine summarises strength over the last (up to) 4 sessions: oldest best set vs newest.
function trendLine(sessions) {
  const recent = sessions.slice(0, 4);
  if (recent.length < 2) return null;
  const c = compareSets(recent.at(-1).sets, recent[0].sets);
  if (!c) return null; // holds and carries have no strength trend
  const t = trendOf(c.strength_pct);
  const text = t === 'up' ? `↑ +${c.strength_pct}%` : t === 'same' ? '= Steady' : `↓ ${Math.abs(c.strength_pct)}%`;
  return el('div', { class: 'trend-row' }, el('span', { class: 'trend-chip t-' + t }, text), el('span', { class: 'muted tiny' }, `strength over your last ${recent.length} sessions`));
}

// historySheet shows every logged session of an exercise. today (optional) is today's target list
// so the user can compare with last time.
export function historySheet(ex, today) {
  return sheet(ex.name, async body => {
    body.append(skeleton(4));
    let h;
    try { h = await loadHistory(ex.id, true); }
    catch (e) { body.replaceChildren(el('p', { class: 'err' }, friendly(e))); return; }
    if (!h.sessions.length) {
      body.replaceChildren(empty('history', 'No history yet', 'Your first logged set of this exercise will show up here, in every routine that uses it.'));
      return;
    }
    const r = h.records;
    const timed = h.sessions[0].sets.some(isTimed);
    // The chart: the heaviest set of each session, oldest first.
    const points = h.sessions.slice().reverse().map(s => {
      const top = s.sets.reduce((a, b) => (b.weight_g > a.weight_g || (b.weight_g === a.weight_g && b.reps > a.reps) ? b : a));
      return { date: s.date, weight_g: top.weight_g, reps: top.reps };
    });
    fill(body,
      today && today.length ? el('div', { class: 'compare' },
        el('div', {}, el('div', { class: 'label' }, 'Today'), el('div', { class: 'cmp-sets' }, today.map(setLabel).join(' · '))),
        el('div', {}, el('div', { class: 'label' }, 'Last time · ' + shortDate(h.sessions[0].date)),
          el('div', { class: 'cmp-sets muted' }, h.sessions[0].sets.map(setLabel).join(' · ')))) : null,
      el('div', { class: 'rec-row' },
        timed ? longestTile(h.sessions) : recordTile('Personal record', r.best),
        timed ? null : recordTile('Most reps', r.most_reps),
        el('div', { class: 'rec-tile' }, el('div', { class: 'label' }, 'Sessions'),
          el('div', { class: 'rec-val' }, String(h.sessions.length) + (h.sessions.length >= 30 ? '+' : '')),
          el('div', { class: 'muted tiny' }, 'since ' + shortDate(h.sessions.at(-1).date)))),
      trendLine(h.sessions),
      points.length > 1 && !timed ? el('div', { class: 'chart-card' }, el('div', { class: 'label' }, 'Heaviest set per session'), setOneChart({ name: h.name, points })) : null,
      el('div', { class: 'label section-label' }, 'Every session'),
      el('ul', { class: 'sessions' }, h.sessions.map(s => el('li', { class: 'session' },
        el('div', { class: 'session-head' },
          el('strong', {}, shortDate(s.date)),
          el('span', { class: 'muted small' }, [s.routine_name, s.day && s.day[0].toUpperCase() + s.day.slice(1)].filter(Boolean).join(' · '))),
        el('div', { class: 'set-chips' }, s.sets.map((x, i) => el('span', { class: 'set-chip' },
          el('span', { class: 'set-chip-n' }, String(i + 1)), setLabel(x))))))));
  }, { tall: true });
}

// thumbLink is an exercise picture that opens its how-to when tapped.
export function thumbLink(ex, size) {
  return el('button', { type: 'button', class: 'thumb-btn', 'aria-label': `How to do ${ex.name}`,
    onclick: ev => { ev.stopPropagation(); howToSheet(ex); } }, thumb(ex, size));
}

// howToSheet shows an exercise's photos (or a muscle tile), muscles, cues and steps.
export function howToSheet(ex) {
  return sheet(ex.name, async body => {
    body.append(skeleton(5));
    let x;
    try { x = await api('GET', '/exercises/' + encodeURIComponent(ex.id)); }
    catch (e) { body.replaceChildren(el('p', { class: 'err' }, friendly(e))); return; }
    const chip = t => el('span', { class: 'chip static' }, t.replace(/_/g, ' '));
    fill(body,
      x.images.length ? el('div', { class: 'imgs' }, x.images.map(src => el('img', { src, alt: x.name, loading: 'lazy' })))
        : el('div', { class: 'howto-fb' }, thumb({ ...x, image: '' }, 96)),
      el('div', { class: 'chips wrap' },
        x.muscle_group ? chip(x.muscle_group) : null,
        x.target_muscle && x.target_muscle !== x.muscle_group ? chip(x.target_muscle) : null,
        (x.secondary_muscles || []).map(chip),
        el('span', { class: 'chip static alt' }, x.equipment ? x.equipment.replace(/_/g, ' ') : 'bodyweight'),
        x.movement_type ? el('span', { class: 'chip static alt' }, x.movement_type) : null),
      x.own ? el('p', { class: 'muted' }, 'Your own exercise. CalmFit logs it and keeps its history, without auto-progression.') : null,
      x.cues.length ? el('div', { class: 'cues' }, el('div', { class: 'label' }, 'Cues'),
        x.cues.map(c => el('div', { class: 'cue' }, icon('check', 18), el('span', {}, c))),
        x.cues_status === 'review' ? el('p', { class: 'muted tiny' }, 'Cues not yet checked by a coach.') : null) : null,
      x.instructions.length ? [el('div', { class: 'label section-label' }, 'How to do it'),
        el('ol', { class: 'steps' }, x.instructions.map(i => el('li', {}, i)))] : null);
  }, { tall: true });
}
