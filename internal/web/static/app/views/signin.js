// One-tap Google sign-in (spec: no email/password forms).
import { api } from '../api.js';
import { el, screen, showError } from '../ui.js';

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
  screen(el('section', { class: 'hero' },
    notice ? el('p', { class: 'explainer', role: 'status' }, notice) : null,
    el('img', { src: '/static/icons/icon-192.png', alt: '', width: 64, height: 64, class: 'logo' }),
    el('h1', {}, 'CalmFit'),
    el('p', { class: 'lead' }, "You don't have to decide what to lift next time. CalmFit already knows."),
    host,
    el('p', { class: 'muted small' }, 'Sign in with your Google account. No forms, no passwords.')));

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
