// CalmFit app (D51): boot, routing and the shared app state. Each view is a function (app) that
// renders into <main id="view">; the server is the source of truth, so views re-fetch what they show.
import { api } from './api.js';
import * as router from './router.js';
import { el, screen } from './ui.js';
import { friendly } from './format.js';
import signin from './views/signin.js';
import onboarding from './views/onboarding.js';
import today from './views/today.js';
import workout from './views/workout.js';
import next from './views/next.js';
import plate from './views/plate.js';
import account from './views/account.js';
import routines from './views/routines.js';
import routineEdit from './views/routine.js';
import overview from './views/overview.js';
import dashboard from './views/dashboard.js';

// Routes without the tab bar are full-screen.
const FULL = new Set(['signin', 'onboarding', 'workout', 'next', 'overview', 'routine', 'dashboard']);
// Which tab a non-tab route belongs to.
const TAB_OF = { overview: 'routines', routine: 'routines', account: 'today', dashboard: 'progress' };

export const views = { signin, onboarding, today, workout, next, plate, progress: dashboard, account, routines, routine: routineEdit, overview, dashboard };

export const app = {
  me: null,
  summary: null, // the last completion summary, shown once by #/next
  usualWeights: false, // "Use my old weights": plan the next workout without easing off (D81)
  params: {},    // the current route's {id}
  go: router.go,
  startWorkout: () => router.go('workout'),
  render: () => renderRoute(router.parse(location.hash)),
};

async function renderRoute(route) {
  let { name } = route;
  app.params = route;
  if (!app.me) name = 'signin';
  else if (name === 'signin' || !views[name]) name = 'today';
  document.body.dataset.route = name;
  document.getElementById('toast').hidden = true; // a toast belongs to the screen it was shown on
  for (const s of document.querySelectorAll('.sheet-wrap')) s.remove(); // sheets belong to their screen
  document.body.classList.remove('sheet-open');
  document.body.classList.toggle('full', FULL.has(name));
  const tab = TAB_OF[name] || name;
  for (const a of document.querySelectorAll('.tabs a')) {
    a.toggleAttribute('aria-current', a.dataset.tab === tab);
  }
  try {
    await views[name](app);
  } catch (e) {
    if (e.code === 'onboarding_required') return app.go('onboarding');
    if (e.status === 401) return; // the signedout handler shows sign-in
    screen(el('section', { class: 'card center' },
      el('h1', {}, "Can't load this right now"),
      el('p', { class: 'muted' }, friendly(e)),
      el('button', { type: 'button', class: 'primary', onclick: () => app.render() }, 'Try again')));
  }
}

window.addEventListener('calmfit:signedout', () => {
  app.me = null;
  app.render();
});

let started = false;

async function boot() {
  try {
    app.me = await api('GET', '/me');
  } catch (e) {
    app.me = null;
    if (e.status !== 401) {
      // Offline or server down: don't send a signed-in user to the sign-in screen.
      document.body.dataset.route = 'loading';
      screen(el('section', { class: 'card center' },
        el('h1', {}, "Can't reach CalmFit"),
        el('p', { class: 'muted' }, friendly(e)),
        el('button', { type: 'button', class: 'primary', onclick: boot }, 'Try again')));
      return;
    }
  }
  if (started) return app.render();
  started = true;
  router.start(renderRoute);
}

boot();
