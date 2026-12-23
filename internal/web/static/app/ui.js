// Small DOM helpers shared by the views.
import { friendly } from './format.js';

import { icon } from './icons.js';

// el builds an element: el('button', {class: 'primary', onclick: fn}, 'Save').
// on* attributes become listeners; true/false set or drop boolean attributes (hidden, disabled).
export function el(tag, attrs = {}, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) n.addEventListener(k.slice(2), v);
    else if (v === true) n.setAttribute(k, '');
    else n.setAttribute(k, v);
  }
  for (const k of kids.flat(Infinity)) if (k !== null && k !== undefined && k !== false) n.append(k);
  return n;
}

let toastTimer;
// toast shows a short message at the bottom of the screen.
export function toast(msg) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 4000);
}

// showError toasts an API error in plain English.
export function showError(err) {
  console.warn(err);
  toast(friendly(err));
}

// busy disables a button while fn runs, so a double tap can't send twice.
export async function busy(btn, fn) {
  if (btn.disabled) return;
  btn.disabled = true;
  try { return await fn(); } finally { btn.disabled = false; }
}

// stepper: [−] value [+] with big tap targets; onStep(n) gets −1 or +1. caption labels the value.
export function stepper(label, value, onStep, caption) {
  return el('div', { class: 'stepper', role: 'group', 'aria-label': label },
    el('button', { type: 'button', class: 'step', 'aria-label': 'less ' + label, onclick: () => onStep(-1) }, icon('minus', 20)),
    el('span', { class: 'val' }, el('span', { class: 'val-num' }, value), caption ? el('span', { class: 'val-cap' }, caption) : null),
    el('button', { type: 'button', class: 'step', 'aria-label': 'more ' + label, onclick: () => onStep(1) }, icon('plus', 20)));
}

// iconBtn is a round icon-only button with an accessible label.
export function iconBtn(name, label, onclick, cls = '') {
  return el('button', { type: 'button', class: 'icon-btn ' + cls, 'aria-label': label, title: label, onclick }, icon(name, 20));
}

// ring is a circular progress indicator (0–1) with content in the middle.
export function ring(fraction, size, ...kids) {
  const NS = 'http://www.w3.org/2000/svg';
  const r = 42, c = 2 * Math.PI * r;
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 100 100');
  svg.setAttribute('class', 'ring-svg');
  const f = Math.max(0, Math.min(1, fraction || 0));
  for (const [cls, dash] of f > 0 ? [['ring-bg', c], ['ring-fg', c * f]] : [['ring-bg', c]]) {
    const ci = document.createElementNS(NS, 'circle');
    ci.setAttribute('cx', 50); ci.setAttribute('cy', 50); ci.setAttribute('r', r);
    ci.setAttribute('class', cls);
    ci.setAttribute('stroke-dasharray', `${dash} ${c}`);
    svg.append(ci);
  }
  return el('div', { class: 'ring', style: `width:${size}px;height:${size}px` }, svg, el('div', { class: 'ring-in' }, ...kids));
}

// thumb is an exercise picture: its first photo, or a muscle-group tile (no invented images).
const GROUP_ABBR = { chest: 'CH', back: 'BK', shoulders: 'SH', biceps: 'BI', triceps: 'TR', forearms: 'FA', quads: 'QD',
  hamstrings: 'HM', glutes: 'GL', calves: 'CV', core: 'CO', full_body: 'FB' };
export function thumb(ex, size = 52) {
  const src = ex.image || (ex.id && ex.has_photo ? `/static/exercises/${ex.id}/0.jpg` : null);
  const group = ex.muscle_group || '';
  if (src) return el('img', { class: 'thumb', src, alt: '', loading: 'lazy', width: size, height: size });
  return el('div', { class: 'thumb thumb-fb g-' + (group || 'none'), style: `width:${size}px;height:${size}px`, 'aria-hidden': 'true' },
    el('span', {}, GROUP_ABBR[group] || (ex.name || '?').slice(0, 2).toUpperCase()));
}

// sheet opens a bottom sheet over the current screen. Returns {body, close}. content may be a
// function (body) => void for async fills.
export function sheet(title, content, opts = {}) {
  const body = el('div', { class: 'sheet-body' });
  const close = () => {
    wrap.classList.remove('open');
    document.body.classList.remove('sheet-open');
    document.removeEventListener('keydown', onKey);
    setTimeout(() => wrap.remove(), 200);
    if (opts.onClose) opts.onClose();
  };
  const onKey = e => { if (e.key === 'Escape') close(); };
  const wrap = el('div', { class: 'sheet-wrap', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
    el('div', { class: 'sheet-backdrop', onclick: close }),
    el('div', { class: 'sheet' + (opts.tall ? ' tall' : '') },
      el('div', { class: 'sheet-grip', 'aria-hidden': 'true' }),
      el('div', { class: 'sheet-head' },
        el('h2', {}, title),
        el('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Close', onclick: close }, icon('close', 20))),
      body));
  document.body.append(wrap);
  document.body.classList.add('sheet-open');
  document.addEventListener('keydown', onKey);
  requestAnimationFrame(() => wrap.classList.add('open'));
  if (typeof content === 'function') content(body); else body.append(...[content].flat().filter(Boolean));
  return { body, close };
}

// choose asks a question in an in-app sheet instead of the browser's confirm(). choices are
// [{label, value, primary}]; it resolves to the picked value, or dismissed (backdrop, Escape, close).
export function choose(title, text, choices, dismissed = null) {
  return new Promise(resolve => {
    let picked = dismissed;
    const s = sheet(title, el('div', { class: 'choice' },
      text ? el('p', { class: 'muted' }, text) : null,
      el('div', { class: 'choice-actions' }, choices.map(c => el('button', {
        type: 'button', class: (c.primary ? 'btn-primary' : 'btn-secondary') + ' wide',
        onclick: () => { picked = c.value; s.close(); },
      }, c.label)))), { onClose: () => resolve(picked) });
  });
}

// empty is a friendly empty state.
export function empty(iconName, title, text, action) {
  return el('div', { class: 'empty' }, el('div', { class: 'empty-ico' }, icon(iconName, 28)),
    el('div', { class: 'empty-title' }, title), text ? el('p', { class: 'muted small' }, text) : null, action || null);
}

// skeleton is a loading placeholder of n lines.
export function skeleton(n = 3) {
  return el('div', { class: 'skel-wrap', 'aria-label': 'Loading' }, Array.from({ length: n }, (_, i) =>
    el('div', { class: 'skel', style: `width:${[92, 70, 84, 60][i % 4]}%` })));
}

// screen replaces the main view and scrolls to the top.
export function screen(...kids) {
  const main = document.getElementById('view');
  main.replaceChildren(...kids.flat(Infinity).filter(k => k !== null && k !== undefined && k !== false));
  window.scrollTo(0, 0);
  return main;
}
