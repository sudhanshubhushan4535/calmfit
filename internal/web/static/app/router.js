// Hash router: "#/workout" → {name: "workout"}, "#/routine/<id>" → {name: "routine", id}. parse is
// pure (tested); start wires it to the page.

export const TABS = ['today', 'routines', 'plate', 'progress'];

export function parse(hash) {
  const m = /^#\/([a-z]+)(?:\/([A-Za-z0-9_-]{1,64}))?\/?$/.exec(hash || '');
  if (!m) return { name: 'today' };
  return m[2] ? { name: m[1], id: m[2] } : { name: m[1] };
}

// go navigates to a route name, optionally with an id ("routine", "new").
export function go(name, id) {
  const h = '#/' + name + (id ? '/' + id : '');
  if (location.hash !== h) location.hash = h;
  else window.dispatchEvent(new HashChangeEvent('hashchange'));
}

// start calls render(name) now and on every hash change.
export function start(render) {
  const run = () => render(parse(location.hash));
  window.addEventListener('hashchange', run);
  run();
}
