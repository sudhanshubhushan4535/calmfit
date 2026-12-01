// Switch routine sheet: every routine (the built-in Push/Pull/Legs first) as one tappable row, the
// active one checked. Each routine keeps its own position (D55), so switching back resumes it.
import { api } from '../api.js';
import { el, sheet, toast, showError, skeleton } from '../ui.js';
import { dayName } from '../format.js';
import { icon } from '../icons.js';

function option(r, onPick) {
  const nd = r.days[r.next_day_index] || r.days[0] || {};
  return el('button', {
    type: 'button', class: 'sw-opt' + (r.active ? ' on' : ''), 'aria-pressed': String(!!r.active),
    onclick: () => onPick(r),
  },
  el('span', { class: 'sw-radio', 'aria-hidden': 'true' }, r.active ? icon('check', 14) : null),
  el('span', { class: 'sw-main' },
    el('span', { class: 'sw-name' }, r.name, r.builtin ? el('span', { class: 'tag' }, 'Built-in') : null),
    el('span', { class: 'muted small' }, `${r.days.map(d => dayName(d.name)).join(' · ')}`),
    el('span', { class: 'muted tiny' }, r.active ? `Using now · next: ${dayName(nd.name)}` : `Picks up at ${dayName(nd.name)}`)));
}

// openSwitcher shows the sheet; after a switch it re-renders the current screen.
export function openSwitcher(app) {
  const s = sheet('Switch routine', body => {
    body.append(skeleton(3));
    api('GET', '/routines').then(({ routines }) => {
      const pick = async r => {
        if (r.active) return s.close();
        try {
          await api('POST', `/routines/${r.id}/activate`);
          s.close();
          toast(`Switched to ${r.name}. It picks up where you left it.`);
          app.render();
        } catch (e) { showError(e); }
      };
      body.replaceChildren(
        el('p', { class: 'muted small' }, 'Your progress is kept for every routine. Switching back resumes where you left off.'),
        el('div', { class: 'sw-list' }, routines.map(r => option(r, pick))),
        el('button', { type: 'button', class: 'create-card', onclick: () => { s.close(); app.go('routine', 'new'); } },
          el('span', { class: 'quick-ico' }, icon('plus', 22)),
          el('div', {}, el('strong', {}, 'Build your own routine'), el('div', { class: 'muted small' }, 'Your days, your exercises, your sets and reps.'))));
    }).catch(e => { s.close(); showError(e); });
  });
  return s;
}
