// One-tap Google sign-in (spec: no email/password forms).
import { api } from '../api.js';
import { el, screen, showError } from '../ui.js';
import { icon } from '../icons.js';

// waitForGoogle resolves with window.google once the GIS script has loaded, or null after 10 s.
function waitForGoogle() {
  return new Promise(resolve => {
    const t0 = Date.now();
    (function poll() {
      if (window.google && window.google.accounts && window.google.accounts.id) return resolve(window.google);
      if (Date.now() - t0 > 10000) return resolve(null);
      setTimeout(poll, 100);
    })();
  });
}

// isStandalone reports whether the app runs from the home screen (installed PWA).
export function isStandalone(win = window) {
  return win.matchMedia('(display-mode: standalone)').matches || win.navigator.standalone === true;
}

// gisOptions builds the google.accounts.id.initialize options. In the installed app the button's
// default popup can't hand the credential back (the popup opens outside the app window; iOS needs
// redirect mode anyway), so the button there uses redirect mode: Google POSTs the credential to
// /auth/google/redirect, which sets the session and sends the user back to /app inside the app.
// In a browser tab the popup + callback flow stays as it was. One Tap always uses the callback.
export function gisOptions({ clientId, standalone, origin, callback }) {
  const opts = { client_id: clientId, use_fedcm_for_prompt: true, callback };
  if (standalone) {
    opts.ux_mode = 'redirect';
    opts.login_uri = origin + '/auth/google/redirect';
  }
  return opts;
}

// GIS must be initialized once per page; the view can render several times (sign-out, retries).
let initialized = false;

export default async function signin(app) {
  const host = el('div', { class: 'gsi' });
  const notice = app.notice;
  app.notice = null;
  const step = (cls, ic, text) => el('li', { class: 'si-step ' + cls }, icon(ic, 22), text);
  const arrow = () => el('li', { class: 'si-arrow', 'aria-hidden': 'true' }, icon('next', 16));
  screen(el('section', { class: 'signin' },
    el('div', { class: 'si-brand' }, el('img', { src: '/static/icons/icon-192.png', alt: '', width: 38, height: 38 }), 'CalmFit'),
    notice ? el('p', { class: 'explainer', role: 'status' }, notice) : null,
    el('span', { class: 'si-badge' }, el('i'), 'YOUR CONSISTENCY GYM'),
    el('h1', {}, 'Tired of starting over? ', el('span', { class: 'mark' }, "Let's make this one stick.")),
    el('p', { class: 'si-lead' }, 'Your next workout. Your next step. One day at a time.'),
    el('ol', { class: 'si-flow', 'aria-label': 'Workout, then progress, then consistency' },
      step('p-mint', 'dumbbell', 'Workout'), arrow(), step('p-lav', 'chart', 'Progress'), arrow(), step('p-butter', 'flame', 'Consistency')),
    el('div', { class: 'si-card' },
      host,
      el('p', { class: 'si-fine' }, 'Free to use · No forms · No passwords.')),
    el('p', { class: 'si-promise' }, 'No calorie counting. No guilt. Just progress.')));

  const g = await waitForGoogle();
  if (!g) {
    host.append(el('p', { class: 'err' }, "Google sign-in didn't load. Check your connection, then reload."));
    return;
  }
  const first = !initialized;
  initialized = true;
  if (first) g.accounts.id.initialize(gisOptions({
    clientId: document.body.dataset.clientId,
    standalone: isStandalone(),
    origin: location.origin,
    callback: async resp => {
      try {
        await api('POST', '/auth/google', { credential: resp.credential });
        app.me = await api('GET', '/me');
        app.go('today');
      } catch (e) { showError(e); }
    },
  }));
  g.accounts.id.renderButton(host, { theme: 'filled_blue', size: 'large', shape: 'pill', text: 'continue_with', width: 280 });
  if (first) g.accounts.id.prompt(); // One Tap, once per page load
}
