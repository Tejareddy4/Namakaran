'use strict';
const $ = s => document.querySelector(s);
const main = $('#main');
const start = new URLSearchParams(location.search); // a view or a folder, when the right-click menu opened this window
history.replaceState(null, '', '/'); // the key in the address works once; a reload must not ask with it again

let view = start.get('view') || 'search'; // search, people, renamed, check, copies, folders or settings
let status = {};
let seen = '';        // the counts the current list was drawn with
let offline = false;

// h builds an element: h('p', { class: 'x', onclick: fn }, 'text', child)
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === false || v == null) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'value' || k === 'checked' || k === 'max') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat().filter(x => x != null && x !== false && x !== ''));
  return e;
}
const put = (el, ...kids) => el.replaceChildren(...kids.flat().filter(Boolean));
const num = n => n.toLocaleString('en-IN');
const files = n => n === 1 ? '1 file' : num(n) + ' files';
const btn = (name, ic, fn, props) => h('button', { type: 'button', class: 'btn', onclick: fn, ...props }, ic && icon(ic), name);
const tool = (name, ic, fn, cls) => h('button', { type: 'button', class: 'tool ' + (cls || ''), 'aria-label': name, title: name, onclick: fn }, icon(ic));

async function get(u) { return read(await fetch('/api/' + u)); }
async function post(u, body) {
  return read(await fetch('/api/' + u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }));
}
async function read(r) {
  if (r.status === 403) throw new Error('This window has expired. Open Namakaran again from its icon.');
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || 'Something went wrong. Try again.');
  return j;
}
const guard = fn => async (...a) => {
  try { return await fn(...a); } catch (e) { toast(e instanceof TypeError ? 'Namakaran is not running. Open it again from its icon.' : e.message); }
};

let toastTimer;
function toast(text, name, fn, ic = 'undo') {
  const t = $('#toast'), hide = () => { t.hidden = true; };
  put(t, h('span', {}, text), name && btn(name, ic, () => { hide(); fn(); }), tool('Close message', 'close', hide));
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(hide, name ? 15000 : 7000);
}
function size(b) {
  if (b < 1e3) return b + ' bytes';
  const u = ['KB', 'MB', 'GB'];
  let i = -1;
  do { b /= 1e3; i++; } while (b >= 1e3 && i < 2);
  return b.toFixed(b < 10 ? 1 : 0) + ' ' + u[i];
}
function when(t) {
  const d = new Date(t * 1000), days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 864e5);
  const day = days === 0 ? 'Today' : days === 1 ? 'Yesterday' : d.toLocaleDateString('en-IN', { day: 'numeric', month: 'long', year: 'numeric' });
  return day + ', ' + d.toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit' });
}
function left(s) {
  if (s < 60) return 'less than a minute left';
  if (s < 3600) return `about ${Math.round(s / 60)} min left`;
  return `about ${(s / 3600).toFixed(s < 36000 ? 1 : 0)} hours left`;
}
const base = p => p.split(/[\\/]/).filter(Boolean).pop() || p;
const split = n => { const i = n.lastIndexOf('.'); return i > 0 ? [n.slice(0, i), n.slice(i)] : [n, '']; };
const same = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);

/* ---------- menu ---------- */
const MENU = [
  ['search', 'search', 'Search', () => 0],
  ['people', 'person', 'People', s => s.same],
  ['renamed', 'ready', 'Renamed', s => s.renamed],
  ['check', 'check', 'To check', s => s.check],
  ['copies', 'copies', 'Copies', s => s.copies],
  ['folders', 'folder', 'Folders', s => s.folders],
  ['settings', 'settings', 'Settings', () => 0],
];
function nav() {
  const box = $('#nav');
  if (!box.children.length) {
    put(box, MENU.map(([id, ic, name]) => h('button', { type: 'button', 'data-view': id, onclick: () => go(id) }, icon(ic), h('span', {}, name), h('b', {}))));
  }
  MENU.forEach(([id, , , count], i) => {
    const b = box.children[i], n = count(status) || 0;
    if (id === view) b.setAttribute('aria-current', 'page'); else b.removeAttribute('aria-current');
    b.classList.toggle('call', (id === 'check' || id === 'people') && n > 0);
    b.lastChild.textContent = n ? num(n) : '';
  });
}
async function go(v) {
  view = v;
  main.replaceChildren();
  nav(); now();
  await render();
  main.scrollTop = 0;
}

/* ---------- updates of the app ---------- */
let news = {}, newsTimer;
const askNews = async () => {
  clearTimeout(newsTimer);
  if (offline) return;
  try { news = await get('update'); } catch { news = {}; }
  const b = $('#news');
  b.hidden = !news.version;
  if (news.version) put(b, icon('scan'), h('span', {}, news.busy ? `Updating, ${Math.round(100 * news.got / news.size)}%` : `Update to ${news.version}`));
  b.disabled = !!news.busy;
  const card = $('#updates');
  if (card) drawUpdates(card);
  if (news.busy) lastSeen = 'updating'; else if (lastSeen === 'updating' && news.error) { lastSeen = ''; toast(news.error); }
  newsTimer = setTimeout(askNews, news.busy ? 700 : 60000);
};
let lastSeen = '';
const install = () => ask(`Update to Namakaran ${news.version}?`, 'Namakaran downloads it, closes, and opens again as the new version. The old version is removed. Your folders and history are kept.', `Update, ${size(news.size)}`, guard(async () => { await post('update/install'); await askNews(); }));
$('#news').addEventListener('click', install);
function drawUpdates(card) {
  const s = news, line = s.busy ? `Downloading, ${size(s.got)} of ${size(s.size)}` : s.error || (s.version ? `Version ${s.version} is ready to download` : s.checked ? 'You have the newest version' : 'Not checked yet');
  const sig = JSON.stringify([line, s.look, s.auto, s.version, s.busy]);
  if (card.dataset.sig === sig) return;
  card.dataset.sig = sig;
  const choose = v => post('update/set', { on: s.look, auto: s.auto, ...v }).then(askNews);
  put(card,
    h('header', {}, icon('scan'), h('div', {}, h('h3', {}, 'Updates'), h('p', { role: 'status' }, line)),
      s.version ? btn(`Update to ${s.version}`, null, install, { class: 'btn main', disabled: s.busy }) : btn('Check now', null, guard(async e => { e.target.disabled = true; try { await post('update/check'); } finally { e.target.disabled = false; } await askNews(); }))),
    toggle('Look for updates once a day', 'Asks the download page on GitHub for the newest version number. Nothing about you or your files is sent.', s.look, on => choose({ on })),
    toggle('Install updates by itself', 'When Namakaran is not busy. Needs the switch above.', s.auto, on => choose({ auto: on })));
}

/* ---------- what is happening now ---------- */
let nowKey = '';
function now() {
  const s = status, box = $('#now'), ai = s.ai;
  box.hidden = !s.folders && !s.files;
  if (box.hidden) return;
  const total = s.done + s.left, waiting = s.left > 0;
  let kind = 'idle', title = '', text = '', actions = [];
  const pause = () => btn('Pause', 'pause', guard(async () => { await post('pause', { on: true }); await poll(); }));
  const resume = () => btn('Carry on', 'play', guard(async () => { await post('pause', { on: false }); await poll(); }), { class: 'btn main' });
  const again = () => btn('Look again', 'scan', look);
  const force = () => btn('Continue anyway', 'play', guard(async () => { await post('force'); await poll(); }));

  if (s.hold === 'paused') {
    kind = 'hold'; title = s.busy ? 'Pausing after this file' : 'Paused'; text = waiting ? files(s.left) + ' still to name' : 'New files are not named until you carry on.';
    actions = [resume];
  } else if (ai.loading) {
    kind = 'load'; title = 'Downloading the local AI'; text = `${size(ai.got)} of ${size(ai.size)}. You can keep using your laptop, or close this window.`;
    actions = [() => btn('Stop', 'close', guard(async () => { await post('ai/cancel'); await poll(); }))];
  } else if (s.busy || looking) {
    kind = 'work';
    title = !s.busy || s.phase === 'Looking for files' ? 'Looking for files' : s.phase === 'Learning' ? `Getting to know ${files(s.learn)} for the search` : `${s.phase || 'Working'} ${num(Math.min(s.done + 1, total) || 1)} of ${num(total || 1)}`;
    text = s.file; actions = [() => s.busy && pause()];
  } else if (s.hold === 'ai') {
    kind = 'ask'; title = `${files(s.left)} need${s.left === 1 ? 's' : ''} the local AI`;
    text = ai.error || 'It looks at photos, videos and letters, and gives them a name. It runs on this laptop, so your files never leave it. It also finds photos by what they show. One free download, then no internet needed.';
    actions = [() => btn(ai.got ? 'Carry on downloading' : `Download, ${size(ai.size)}`, 'ai', setup, { class: 'btn main' }), again];
  } else if (!ai.sees && s.files) {
    kind = 'ask'; title = 'Search photos like in Google Photos';
    text = ai.error || 'Find “beach” or “dog”, and name a person once to see all their photos. It runs on this laptop, so no photo leaves it. One free download.';
    actions = [() => btn(ai.got ? 'Carry on downloading' : `Download, ${size(ai.size)}`, 'ai', setup, { class: 'btn main' }), again];
  } else if (s.hold === 'battery') {
    kind = 'hold'; title = 'Waiting for the charger'; text = `${files(s.left)} still to name. Naming uses the battery faster, so Namakaran waits.`; actions = [again, force];
  } else if (s.hold === 'memory') {
    kind = 'hold'; title = 'Waiting for free memory'; text = `${files(s.left)} still to name. Close a few programs or browser tabs. Namakaran looks again every minute.`; actions = [again, force];
  } else if (s.hold === 'error') {
    kind = 'ask'; title = 'The local AI stopped'; text = ai.error || 'It could not start.'; actions = [() => btn('Try again', 'scan', look, { class: 'btn main' })];
  } else {
    title = s.check ? `${files(s.check)} to check` : s.files ? 'Every name is clear' : 'No photos, videos or documents here yet';
    text = (s.check ? 'Namakaran has done the rest.' : 'New files are named soon after they arrive.') + (s.last ? ` Last look: ${when(s.last)}.` : '');
    if (s.learn) text = `The search does not know ${files(s.learn)} yet. ` + ({ battery: 'It carries on when the charger is in.', memory: 'It carries on when more memory is free.' }[s.wait] || 'It carries on soon.');
    actions = [() => s.check > 0 && view !== 'check' && btn('See names', 'check', () => go('check'), { class: 'btn main' }), again];
  }

  // Buttons are only rebuilt when the state changes, so a click or the focus is never lost to an update.
  const key = kind + s.hold + (view === 'check') + title.replace(/[\d,]+/g, '');
  if (key !== nowKey) {
    nowKey = key;
    box.dataset.kind = kind;
    put(box,
      h('span', { class: 'pic' }, icon({ idle: s.check ? 'check' : 'ready', work: 'ai', load: 'ai', ask: 'ai', hold: 'pause' }[kind])),
      h('div', { class: 'say' }, h('h2', { role: 'status' }), h('p', {}, h('span', { class: 'what' }), h('span', { class: 'eta' })), (kind === 'work' || kind === 'load') && h('progress', { 'aria-label': 'Progress' })),
      h('div', { class: 'do' }, actions.map(a => a()).filter(Boolean)));
  }
  const set = (q, t) => { const e = box.querySelector(q); if (e.textContent !== t) e.textContent = t; };
  set('h2', title); set('.what', text); set('.eta', kind === 'work' && s.seconds ? left(s.seconds) : '');
  const bar = box.querySelector('progress');
  if (bar) {
    if (kind === 'load') { bar.max = ai.size; bar.value = ai.got; }
    else if (total && s.busy && s.phase !== 'Looking for files' && s.phase !== 'Learning') { bar.max = total; bar.value = s.done; }
    else bar.removeAttribute('value');
  }
  const pic = box.querySelector('.pic'), src = kind === 'work' && s.phase === 'Naming' && s.id ? '/api/thumb?id=' + s.id : '';
  if ((pic.dataset.src || '') !== src) {
    pic.dataset.src = src;
    pic.querySelector('img')?.remove();
    if (src) pic.append(h('img', { src, alt: '', onerror: e => e.target.remove() }));
  }
}
const sleep = ms => new Promise(r => setTimeout(r, ms));
let looking = false;
// A look at a small folder takes milliseconds. Show it for a moment, then say what came out of it.
const look = guard(async () => {
  if (looking) return;
  looking = true;
  now();
  let again, looks;
  try {
    ({ again, looks } = await post('scan'));
    const from = Date.now();
    do { await sleep(300); status = await get('status'); } while (status.looks < looks && Date.now() - from < 120000);
    await sleep(from + 700 - Date.now());
  } finally { looking = false; await poll(); }
  if (status.looks < looks) return; // still busy with a large folder; the box above shows how far it is
  const say = [status.new ? `Found ${files(status.new)} that ${status.new === 1 ? 'is' : 'are'} new or changed.` : `Nothing new in ${files(status.files)}.`];
  if (again) say.push(`Trying again to name ${files(again)}.`);
  const flat = !status.new && (await get('settings')).folders.some(f => !f.deep);
  if (flat) say.push('Folders inside are left out. You can change that.');
  toast(say.join(' '), flat && 'Folders', () => go('folders'), 'folder');
});
const setup = guard(async () => { await post('ai/setup'); await poll(); });

/* ---------- lists ---------- */
// keyed keeps rows that did not change, so typed text, the focus and the scroll position survive an update.
function keyed(box, list, key, draw) {
  const old = new Map([...box.children].map(e => [e.dataset.key, e])), first = !box.dataset.drawn;
  const fresh = list.map(x => {
    const k = String(key(x)), sig = JSON.stringify(x), had = old.get(k);
    if (had && had.dataset.sig === sig) return had;
    const e = draw(x);
    e.dataset.key = k; e.dataset.sig = sig;
    if (!had && !first) e.classList.add('fresh');
    return e;
  });
  box.dataset.drawn = '1';
  if (!same(fresh, [...box.children])) {
    fresh.forEach((e, i) => { if (box.children[i] !== e) box.insertBefore(e, box.children[i] || null); });
    while (box.children.length > fresh.length) box.lastChild.remove();
  }
}
function face(id, kind, has, name) {
  const pic = h('button', { type: 'button', class: 'face', 'aria-label': 'Open ' + name, title: 'Open', onclick: guard(() => post('file/open', { id })) }, icon(kind));
  if (!id) pic.disabled = true;
  if (has) pic.append(h('img', { src: '/api/thumb?id=' + id, alt: '', loading: 'lazy', width: 52, height: 52, onerror: e => e.target.remove() }));
  return pic;
}
const reveal = id => tool('Show in its folder', 'reveal', guard(() => post('file/reveal', { id })));
const nameOf = n => { const [a, b] = split(n); return [a, h('span', { class: 'ext' }, b)]; };
// frame gives a view its heading and body once; later updates only change what is inside.
function frame(title, sub, actions) {
  if (!main.firstChild) put(main, h('header', { class: 'top' }, h('div', {}, h('h2', {}), h('p', {})), h('div', { class: 'do' })), h('div', { class: 'body' }));
  const [head, body] = main.children;
  head.querySelector('h2').textContent = title;
  head.querySelector('p').textContent = sub || '';
  put(head.querySelector('.do'), actions || []);
  return body;
}
const empty = (ic, title, text, ...more) => h('div', { class: 'empty', 'data-key': 'empty' }, icon(ic), h('h3', {}, title), h('p', {}, text), ...more);

function result(o, verb, undo) {
  const bad = o.failed.length ? ` ${files(o.failed.length)} not changed. ${o.failed[0]}` : '';
  if (o.done || bad) toast((o.done ? `${verb} ${files(o.done)}.` : '') + bad, undo && o.moves.length && 'Undo', () => undoMoves({ ids: o.moves }));
}
const undoMoves = guard(async body => { toast('Putting old names back…'); result(await post('undo', body), 'Old name back on'); await refresh(); });

/* ---------- search ---------- */
const KINDS = [['', 'All'], ['photo', 'Photos'], ['video', 'Videos'], ['document', 'Documents']];
const find = { q: '', kind: '', who: null, most: 0 }; // who is a person without a name, or the one that was clicked
const dayOf = d => /^\d{4}-\d\d-\d\d$/.test(d) ? new Date(d + 'T12:00').toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' }) : /^\d{4}-\d\d$/.test(d) ? new Date(d + '-15T12:00').toLocaleDateString('en-IN', { month: 'long', year: 'numeric' }) : d;
const valid = f => f.till && (f.since ? `Valid ${dayOf(f.since)} to ${dayOf(f.till)}` : `Valid till ${dayOf(f.till)}`);
const over = f => f.till && f.till < new Date().toISOString().slice(0, f.till.length);
let findTimer, findTurn = 0;
function searchNow(v, now) {
  Object.assign(find, { most: 0 }, v);
  const box = $('#q');
  if (box && box.value !== find.q) box.value = find.q;
  clearTimeout(findTimer);
  findTimer = setTimeout(render, now ? 0 : 250);
}
async function search() {
  const body = frame('Search', '');
  if (!$('#q')) {
    const box = h('input', { id: 'q', type: 'search', value: find.q, placeholder: 'A name, a place, a paper, or what a photo shows', 'aria-label': 'Search', spellcheck: 'false', autocomplete: 'off', autofocus: true,
      onfocus: () => post('warm').catch(() => {}), oninput: () => searchNow({ q: box.value }), onkeydown: e => { if (e.key === 'Escape') searchNow({ q: '', who: null }, true); } });
    put(body, h('div', { class: 'find' }, h('label', { class: 'plate big' }, icon('search'), box),
      h('div', { class: 'chips', role: 'group', 'aria-label': 'Kind of file' }, KINDS.map(([k, name]) => h('button', { type: 'button', class: 'chip', 'data-kind': k, onclick: () => searchNow({ kind: k }, true) }, name)))),
    h('div', { id: 'offers' }), h('p', { id: 'said', class: 'said', role: 'status' }), h('div', { id: 'found' }));
    box.focus();
  }
  for (const c of body.querySelectorAll('[data-kind]')) c.setAttribute('aria-pressed', String(c.dataset.kind === find.kind));
  const turn = ++findTurn, idle = !find.q.trim() && !find.who;
  const [r, all] = await Promise.all([get('search?' + new URLSearchParams({ q: find.q, kind: find.kind, who: find.who?.id || 0, most: find.most })), get('overview')]);
  if (view !== 'search' || turn !== findTurn) return; // typed on since
  offers(all, idle);
  const said = $('#said'), learn = status.learn ? ` ${files(status.learn)} still to get to know.` : '';
  said.textContent = idle ? '' : (r.total ? files(r.total) : 'Nothing found.') + learn;
  const words = r.files.filter(f => !f.alike), looks = r.files.filter(f => f.alike);
  const parts = [['words', idle ? 'Newest files' : looks.length ? 'By name, words and people' : '', words], ['looks', 'Photos that look like it, best match first', looks]].filter(p => p[2].length);
  if (!parts.length) {
    return keyed($('#found'), [idle], () => 'none' + idle, () => idle ? empty('search', 'No files yet', 'Add a folder, and its photos, videos and documents show up here.')
      : empty('search', 'Nothing fits', status.ai?.sees ? 'Try fewer words, or a word that is printed in the paper.' : 'Try fewer words. To find photos by what they show, download the local AI above.'));
  }
  keyed($('#found'), parts.map(p => ({ id: p[0], name: p[1] })), p => p.id, p => h('section', { class: 'group' }, p.name && h('header', {}, h('h3', {}, p.name)), h('div', { class: 'tiles' })));
  for (const [id, , list] of parts) keyed($('#found').querySelector(`[data-key="${id}"] .tiles`), list, f => f.id, tile);
  if (r.total > r.files.length) $('#found').lastChild.after(h('div', { class: 'more', 'data-key': 'more' }, btn('Show more', null, () => searchNow({ most: r.files.length + 240 }, true))));
}
function tile(f) {
  const line = valid(f) || [f.day && dayOf(f.day), f.place.split(', ')[0]].filter(Boolean).join(', ') || base(f.dir);
  return h('button', { type: 'button', class: 'tile', title: f.name, onclick: () => details(f.id) },
    h('span', { class: f.type || f.kind === 'doc' ? 'shot paper' : 'shot' }, icon(f.kind), f.thumb && h('img', { src: '/api/thumb?id=' + f.id, alt: '', loading: 'lazy', onerror: e => e.target.remove() }), f.kind === 'video' && h('span', { class: 'badge' }, icon('play'))),
    h('b', {}, split(f.name)[0]), h('small', { class: over(f) ? 'over' : '' }, line));
}
function person(p) {
  const pick = () => p.name ? searchNow({ q: p.name, who: null }, true) : searchNow({ q: '', who: p }, true);
  return h('button', { type: 'button', class: 'person', title: `${p.name || 'No name yet'}, ${files(p.files)}`, onclick: pick }, h('img', { src: '/api/face?id=' + p.face, alt: '', width: 68, height: 68, loading: 'lazy' }), h('span', { class: p.name ? '' : 'dim' }, p.name || 'Who is this?'));
}
let everyone = [];
function offers(all, idle) {
  everyone = all.people;
  const list = [];
  if (find.who) list.push({ id: 'who', who: all.people.find(p => p.id === find.who.id) || find.who });
  if (idle) {
    if (all.people.length) list.push({ id: 'people', title: 'People', people: all.people, same: status.same });
    if (all.places.length) list.push({ id: 'places', title: 'Places', ic: 'place', groups: all.places });
    if (all.types.length) list.push({ id: 'types', title: 'Papers', ic: 'doc', groups: all.types });
  }
  keyed($('#offers'), list, o => o.id, o => o.who ? h('div', { class: 'who' }, h('img', { src: '/api/face?id=' + o.who.face, alt: '', width: 68, height: 68 }),
    h('div', {}, h('h3', {}, o.who.name || 'Who is this?'), h('p', {}, o.who.name ? '' : 'Give a name once. Then you find all their photos by name.')),
    h('div', { class: 'do' }, btn(o.who.name ? 'Change name' : 'Add a name', 'person', () => naming(o.who), { class: 'btn main' }), btn('Merge', 'join', () => pick(o.who.id)), btn('Not needed', null, () => hide(o.who), { class: 'btn quiet' }), tool('Back to all files', 'close', () => searchNow({ who: null }, true))))
    : h('section', { class: 'group' }, h('header', {}, h('h3', {}, o.title), o.people && btn(o.same ? `Same person? ${num(o.same)}` : 'All people', null, () => go('people'), { class: 'btn quiet' })), o.people ? h('div', { class: 'people' }, o.people.map(person))
      : h('div', { class: 'chips' }, o.groups.slice(0, 16).map(g => h('button', { type: 'button', class: 'chip', onclick: () => searchNow({ q: o.id === 'places' ? g.name.split(', ').slice(0, 2).join(' ') : g.name }, true) }, icon(o.ic), o.id === 'places' ? g.name.split(', ')[0] : g.name, h('span', {}, num(g.files)))))));
}
// typeIn asks for one line of text.
function typeIn(title, text, value, yes, fn, list) {
  const box = h('input', { value, 'aria-label': title, spellcheck: 'false', autocomplete: 'off', maxlength: 60, list: list && 'known', autofocus: true, onkeydown: e => { if (e.key === 'Enter') ok(); } });
  const bad = h('p', { class: 'bad', role: 'alert' });
  const ok = async () => { if (!box.value.trim()) return box.focus(); try { await fn(box.value.trim()); dlg.close(); } catch (e) { bad.textContent = e.message; } };
  put(dlg, h('h2', { id: 'dlgTitle' }, title), h('p', {}, text), h('label', { class: 'plate' }, box), list && h('datalist', { id: 'known' }, list.map(v => h('option', { value: v }))), bad,
    h('div', { class: 'end' }, btn('Cancel', null, () => dlg.close()), btn(yes, null, ok, { class: 'btn main' })));
  if (!dlg.open) dlg.showModal();
  box.focus(); box.select();
}
const naming = p => typeIn('Who is this?', 'The name stays on this laptop. If you use the name of someone else in the list, they count as one person.', p.name, 'Save', async name => {
  await post('person', { id: p.id, name });
  if (view === 'people') await refresh(); else searchNow({ q: name, who: null }, true);
  toast(`Search for ${name} any time to see these again. New photos get the name too.`);
}, everyone.filter(x => x.name).map(x => x.name));
const teach = f => typeIn('What do you call this kind of paper?', 'Namakaran remembers the words printed on it, and gives other papers like it this name, with the person and the date.', f.type || '', 'Remember', async name => {
  const { others } = await post('teach', { id: f.id, name });
  toast(`Papers like this are now called “${name}”.` + (others > 0 ? ` ${files(others)} like it found.` : ''));
  await poll();
});
const details = guard(async id => {
  const f = await get('file?id=' + id), [name, ext] = split(f.name);
  const again = () => details(id);
  const box = h('input', { value: name, 'aria-label': 'Name', spellcheck: 'false', autocomplete: 'off', maxlength: 150, onkeydown: e => { if (e.key === 'Enter') save(); }, oninput: () => { ok.hidden = !box.value.trim() || box.value.trim() === name; } });
  const save = guard(async () => { dlg.close(); result(await post('rename', { files: [{ id, name: box.value.trim() }] }), 'Renamed', true); await refresh(); });
  const ok = btn('Rename', 'ready', save, { class: 'btn main', hidden: true });
  const row = (k, ...v) => v.some(Boolean) && [h('dt', {}, k), h('dd', {}, ...v)];
  const img = f.thumb && h('img', { src: '/api/thumb?id=' + id, alt: '' });
  if (img) { const big = new Image(); big.onload = () => { img.src = big.src; }; big.src = '/api/pic?id=' + id; }
  put(dlg, h('h2', { id: 'dlgTitle', class: 'gone' }, f.name), img && h('div', { class: 'shown' }, img),
    h('label', { class: 'plate' }, box, h('span', { class: 'ext' }, ext), ok),
    h('dl', {}, row('What it is', f.type), row('Date', f.day && dayOf(f.day)), row('Validity', valid(f) && h('span', { class: over(f) ? 'over' : '' }, valid(f) + (over(f) ? ', it has run out' : ''))),
      row('Place', f.place), row('Old name', f.old), row('Folder', f.dir), row('Size', size(f.size))),
    f.people.length > 0 && h('div', { class: 'people' }, f.people.map(p => h('div', { class: 'person' }, h('button', { type: 'button', title: p.name ? 'Change name' : 'Add a name', onclick: () => naming(p) }, h('img', { src: '/api/face?id=' + p.face, alt: '', width: 68, height: 68 }), h('span', { class: p.name ? '' : 'dim' }, p.name || 'Who is this?')),
      p.name && h('button', { type: 'button', class: 'not', onclick: guard(async () => { await post('person/not', { id: p.face }); await again(); }) }, 'Not them')))),
    f.text && h('details', {}, h('summary', {}, 'Words in it'), h('p', { class: 'words' }, f.text)),
    h('div', { class: 'end' }, f.paper && btn('Name papers like this', 'doc', () => teach(f), { class: 'btn quiet' }), btn('Show in folder', 'reveal', guard(() => post('file/reveal', { id }))), btn('Open', 'file', guard(() => post('file/open', { id })), { class: 'btn main' })), tool('Close', 'close', () => dlg.close(), 'shut'));
  if (!dlg.open) dlg.showModal();
  dlg.scrollTop = 0;
});

/* ---------- people ---------- */
let picking = null;      // the people chosen to be merged, while choosing
const later = new Set(); // questions answered with "Not sure"; they come back with a new window
const pairOf = q => Math.min(q.a.id, q.b.id) + '-' + Math.max(q.a.id, q.b.id);
const pick = id => { picking = new Set(id ? [id] : []); return go('people'); };
const stopPicking = () => { picking = null; return go('people'); };
// undoable says what changed and offers to take it back. rows is how the people were before.
const undoable = (text, rows) => toast(text, 'Undo', guard(async () => { await post('person/restore', { rows }); await refresh(); }));
const hide = guard(async p => {
  const rows = await post('person/hide', { id: p.id });
  find.who = null;
  await refresh();
  undoable(`${p.name || 'This face'} is off the list. The photos stay.`, rows);
});
const merge = guard(async ids => {
  const rows = await post('person/same', { ids }), name = rows.find(r => r.name)?.name;
  picking = null;
  await refresh();
  undoable(name ? `Merged. All of them are ${name} now.` : 'Merged into one person.', rows);
});
const answer = (q, how) => guard(async () => {
  if (how === 'same') await merge([q.a.id, q.b.id]);
  else if (how === 'later') { later.add(pairOf(q)); await render(); }
  else {
    const ids = [q.a.id, q.b.id];
    await post('person/different', { ids, on: true });
    await refresh();
    toast('They stay two people.', 'Undo', guard(async () => { await post('person/different', { ids, on: false }); await refresh(); }));
  }
  main.querySelector('.ask .main')?.focus();
});
const shot = (id, n) => h('img', { src: '/api/face?id=' + id, alt: '', width: n, height: n });
function question(q) {
  const side = p => h('div', {}, shot(p.face, 128), h('b', { class: p.name ? '' : 'dim' }, p.name || 'No name yet'), h('small', {}, files(p.files)), p.more && h('div', { class: 'more-faces' }, p.more.map(id => shot(id, 44))));
  return h('section', { class: 'card ask' }, h('h3', {}, q.a.name || q.b.name ? `Are both of these ${q.a.name || q.b.name}?` : 'Is this the same person?'), h('p', { class: 'dim' }, q.left > 1 ? `${num(q.left)} questions` : 'Last question'),
    h('div', { class: 'pair' }, side(q.a), side(q.b)),
    h('div', { class: 'end' }, btn('Not sure', null, answer(q, 'later'), { class: 'btn quiet' }), btn('Different', 'close', answer(q, 'different')), btn('Same person', 'ready', answer(q, 'same'), { class: 'btn main' })));
}
function whois(p) {
  return guard(async () => {
    const looks = p.looks > 1 ? await get('looks?id=' + p.id) : [];
    const act = fn => () => { dlg.close(); return fn(); };
    put(dlg, h('h2', { id: 'dlgTitle' }, p.name || 'Who is this?'), looks.length < 2 ? h('div', { class: 'who' }, shot(p.face, 68), h('p', {}, files(p.files)))
      : [h('p', {}, 'Merged from these. Take out a face that is someone else.'), h('div', { class: 'people all' }, looks.map(l => h('div', { class: 'person' }, shot(l.face, 68), h('span', {}, files(l.files)),
        h('button', { type: 'button', class: 'not', onclick: act(guard(async () => { const rows = await post('person/split', { id: l.id }); await refresh(); undoable('Taken out. It is someone without a name now.', rows); })) }, 'Take out'))))],
      h('div', { class: 'end wrap' }, btn('Not needed', null, act(() => hide(p)), { class: 'btn quiet' }), btn('Merge', 'join', act(() => pick(p.id))), btn(p.name ? 'Change name' : 'Add a name', 'person', () => naming(p)),
        btn('See photos', 'image', act(() => { Object.assign(find, p.name ? { q: p.name, who: null } : { q: '', who: p }, { kind: '', most: 0 }); return go('search'); }), { class: 'btn main' })), tool('Close', 'close', () => dlg.close(), 'shut'));
    if (!dlg.open) dlg.showModal();
  });
}
async function people() {
  const { same: all, people: list } = await get('people');
  if (view !== 'people') return;
  everyone = list;
  if (picking) picking = new Set(list.map(p => p.id).filter(id => picking.has(id)));
  const asks = all.filter(q => !later.has(pairOf(q))), n = picking?.size;
  const body = frame('People', picking ? 'Click everyone who is the same person.' : list.length ? 'Name a person once, and find all their photos.' : '',
    picking ? [btn('Cancel', null, stopPicking, { class: 'btn quiet' }), btn(n > 1 ? `Merge ${num(n)}` : 'Merge', 'join', () => merge([...picking]), { class: 'btn main', disabled: n < 2 })]
      : list.length > 1 && [btn('Merge people', 'join', () => pick())]);
  if (!list.length) {
    return keyed(body, [0], () => 'none', () => empty('person', 'No people yet', status.ai?.sees ? 'Faces in your photos show up here. You can switch this on or off in Settings.' : 'To find people in photos, download the local AI above.'));
  }
  const many = list.filter(p => p.name || p.files > 1), one = list.filter(p => !p.name && p.files < 2), parts = [];
  if (!picking && asks.length) parts.push({ id: 'ask', q: { ...asks[0], left: asks.length } });
  else if (!picking && all.length) parts.push({ id: 'later', n: all.length });
  if (many.length) parts.push({ id: 'many', title: '', people: many });
  if (one.length) parts.push({ id: 'one', title: 'In one file', people: one });
  keyed(body, parts.map(p => ({ ...p, people: p.people && 1 })), p => p.id, p => p.q ? question(p.q)
    : p.n ? h('p', { class: 'later' }, `${p.n === 1 ? '1 question' : num(p.n) + ' questions'} left for later.`, btn('Ask again', null, () => { later.clear(); render(); }, { class: 'btn quiet' }))
      : h('section', { class: 'group' }, p.title && h('header', {}, h('h3', {}, p.title)), h('div', { class: 'people all' })));
  for (const p of parts) {
    if (p.people) keyed(body.querySelector(`[data-key="${p.id}"] .people`), p.people.map(x => ({ ...x, on: picking && picking.has(x.id) })), x => x.id, ({ on, ...x }) => h('button', { type: 'button', class: 'person', 'aria-pressed': on === null ? null : String(on), title: `${x.name || 'No name yet'}, ${files(x.files)}`,
      onclick: on === null ? whois(x) : () => { if (!picking.delete(x.id)) picking.add(x.id); people().then(() => main.querySelector(`.person[data-key="${x.id}"]`)?.focus()); } }, h('img', { src: '/api/face?id=' + x.face, alt: '', width: 68, height: 68, loading: 'lazy' }), on && h('i', {}, icon('ready')), h('span', { class: x.name ? '' : 'dim' }, x.name || 'Who is this?')));
  }
}

/* ---------- renamed ---------- */
const past = new Map();
async function renamed() {
  const last = Math.min(...past.keys());
  let page = await get('history');
  const all = [...page];
  while (page.length === 200 && page.at(-1).id > last) all.push(...page = await get('history?before=' + page.at(-1).id)); // older pages that are open
  if (view !== 'renamed') return;
  past.clear();
  for (const p of all) past.set(p.id, p);
  drawPast();
}
function drawPast() {
  const list = [...past.values()].sort((a, b) => b.id - a.id), groups = [];
  for (const p of list) {
    if (groups.at(-1)?.id !== p.batch) groups.push({ id: p.batch, at: p.at, count: p.count, rows: [] });
    groups.at(-1).rows.push(p);
  }
  const body = frame('Renamed', status.renamed ? files(status.renamed) + ' with a clear name' : '');
  if (!list.length) return keyed(body, [0], () => 'none', () => empty('ready', 'Nothing renamed yet', 'Each file that gets a new name shows up here, with its old name. You can undo any of them.'));
  const more = list.length >= 200 && list.at(-1).id > 1 && !past.end;
  keyed(body, [...groups.map(g => ({ id: g.id })), ...(more ? [{ id: 'more' }] : [])], g => g.id, g => g.id === 'more'
    ? h('div', { class: 'more' }, btn('Show older', null, guard(async () => {
      const old = await get('history?before=' + Math.min(...past.keys()));
      past.end = old.length < 200;
      for (const p of old) past.set(p.id, p);
      drawPast();
    })))
    : h('section', { class: 'group' }, h('header', {}), h('div', { class: 'rows' })));
  for (const g of groups) {
    const [head, rows] = body.querySelector(`[data-key="${g.id}"]`).children;
    if (head.dataset.n !== String(g.count)) {
      head.dataset.n = g.count;
      put(head, h('h3', {}, when(g.at)), g.count > 1 && btn(`Undo all ${num(g.count)}`, 'undo', () => ask('Give the old names back?', `${files(g.count)} renamed ${when(g.at)} get their old names again. Namakaran then leaves them alone.`, 'Undo all', () => undoMoves({ batch: g.id })), { class: 'btn quiet' }));
    }
    keyed(rows, g.rows.map(({ count, ...p }) => p), p => p.id, p => h('article', { class: 'row' + (p.state === 'undone' ? ' off' : '') },
      face(p.file, p.kind, p.thumb, p.new),
      h('div', { class: 'names' },
        h('h4', { title: p.dir }, nameOf(p.state === 'undone' ? p.old : p.new)),
        h('p', {}, p.state === 'undone' ? h('span', {}, 'Old name is back') : h('s', { 'aria-label': 'was ' + p.old, title: p.old }, p.old), p.state !== 'undone' && p.why && h('span', { class: 'why' }, p.why), p.from && h('span', { class: 'why' }, 'Moved from ' + base(p.from)))),
      h('div', { class: 'do' }, p.file > 0 && reveal(p.file), p.state === 'done' && btn('Undo', 'undo', () => undoMoves({ ids: [p.id] }), { class: 'btn quiet', 'aria-label': 'Undo ' + p.new }))));
  }
}

/* ---------- to check ---------- */
async function check() {
  const list = await get('list?view=check');
  if (view !== 'check') return;
  const plan = list.filter(i => i.state === 'plan'), stuck = list.filter(i => i.state !== 'plan');
  const all = () => ask(`Rename ${files(plan.length)}?`, 'They get the names shown in the list. You can undo this.', 'Rename all', guard(async () => {
    toast('Renaming…');
    result(await post('rename', { files: plan.map(i => ({ id: i.id, name: typed(i) })) }), 'Renamed', true);
    await refresh();
  }));
  const body = frame('To check', list.length ? 'Change a name if you like, then rename.' : '', plan.length > 1 && [btn(`Rename all ${num(plan.length)}`, 'ready', all, { class: 'btn main' })]);
  const parts = [['plan', 'Suggested names', plan], ['stuck', 'Needs a name from you', stuck]].filter(p => p[2].length);
  if (!parts.length) return keyed(body, [0], () => 'none', () => empty('ready', 'Nothing to check', 'When Namakaran is not sure of a name, the file waits here for you.'));
  keyed(body, parts.map(p => ({ id: p[0], name: p[1] })), p => p.id, p => h('section', { class: 'group' }, h('header', {}, h('h3', {}, p.name)), h('div', { class: 'rows' })));
  for (const [id, , items] of parts) keyed(body.querySelector(`[data-key="${id}"] .rows`), items, i => i.id, checkRow);
}
const field = i => main.querySelector(`#n${i.id}`);
const typed = i => { const v = field(i)?.value.trim() ?? ''; return v === split(i.new)[0] ? '' : v; };
function checkRow(i) {
  const [name, ext] = split(i.new || i.name);
  const save = guard(async () => {
    const v = typed(i);
    if (!v && i.state !== 'plan') { field(i).focus(); return toast('Type a name first.'); }
    const o = await post('rename', { files: [{ id: i.id, name: v }] });
    const f = v && o.done && i.kind !== 'video' ? await get('file?id=' + i.id) : {};
    if (f.paper) toast('Renamed. Should other papers like this get the same kind of name?', 'Teach', () => teach(f), 'doc'); // it can be undone under Renamed
    else result(o, 'Renamed', true);
    await refresh();
  });
  const keep = guard(async () => {
    await post('keep', { ids: [i.id], on: true });
    toast(`${i.name} stays as it is.`, 'Undo', guard(async () => { await post('keep', { ids: [i.id], on: false }); await refresh(); }));
    await refresh();
  });
  return h('article', { class: 'row edit' },
    face(i.id, i.kind, i.thumb, i.name),
    h('div', { class: 'names' },
      h('label', { class: 'plate' }, h('input', { id: 'n' + i.id, value: i.state === 'plan' ? name : '', placeholder: 'Type a name', 'aria-label': 'New name for ' + i.name, spellcheck: 'false', autocomplete: 'off', maxlength: 150, onkeydown: e => { if (e.key === 'Enter') save(); } }), h('span', { class: 'ext' }, split(i.name)[1] || ext)),
      h('p', {}, h('span', { class: 'old', title: i.dir + '\\' + i.name }, i.name), i.why && h('span', { class: 'why' }, i.why))),
    h('div', { class: 'do' }, reveal(i.id), btn('Leave as is', null, keep, { class: 'btn quiet' }), btn('Rename', 'ready', save)));
}

/* ---------- copies ---------- */
async function copies() {
  const list = await get('list?view=copies');
  if (view !== 'copies') return;
  const groups = new Map();
  for (const i of list) { if (!groups.has(i.twin)) groups.set(i.twin, []); groups.get(i.twin).push(i); }
  const bytes = l => l.reduce((n, i) => n + i.size, 0);
  const bin = l => ask(`Move ${l.length === 1 ? 'this copy' : files(l.length)} to the Recycle Bin?`, 'The original of each one stays where it is. Namakaran compares every copy with its original once more first. You can get them back from the Recycle Bin.', 'Move to Recycle Bin', guard(async () => {
    toast('Comparing and moving…');
    result(await post('recycle', { ids: l.map(i => i.id) }), 'Moved to the Recycle Bin:');
    await refresh();
  }), true);
  const body = frame('Copies', list.length ? `${files(list.length)} with exactly the same content as another one. They take ${size(bytes(list))}.` : '', list.length > 0 && [btn(`Recycle all ${num(list.length)}`, 'trash', () => bin(list))]);
  if (!list.length) return keyed(body, [0], () => 'none', () => empty('copies', 'No copies', 'Files with exactly the same content show up here, so you can clear the extra ones.'));
  keyed(body, [...groups].map(([id, l]) => ({ id, l })), g => g.id, ({ id, l }) => h('section', { class: 'group twin' },
    h('div', { class: 'row' }, face(id, l[0].kind, true, base(l[0].of)),
      h('div', { class: 'names' }, h('h4', { title: l[0].of }, nameOf(base(l[0].of))), h('p', {}, h('span', { class: 'tag' }, 'Original, stays'), h('span', { class: 'why' }, l[0].of.slice(0, -base(l[0].of).length - 1)))),
      h('div', { class: 'do' }, reveal(id), l.length > 1 && btn(`Recycle ${l.length} copies`, 'trash', () => bin(l), { class: 'btn quiet' }))),
    h('div', { class: 'rows' }, l.map(i => h('div', { class: 'row small' },
      h('div', { class: 'names' }, h('h4', {}, nameOf(i.name)), h('p', {}, h('span', { class: 'why' }, `${size(i.size)} in ${i.dir}`))),
      h('div', { class: 'do' }, reveal(i.id), tool('Move this copy to the Recycle Bin', 'trash', () => bin([i]))))))));
}

/* ---------- folders and settings ---------- */
const toggle = (name, text, on, fn) => h('label', { class: 'switch' }, h('span', {}, h('b', {}, name), h('small', {}, text)), h('input', { type: 'checkbox', role: 'switch', checked: on, onchange: guard(async e => { try { await fn(e.target.checked); } catch (err) { e.target.checked = !e.target.checked; throw err; } }) }));
const AUTO = ['Rename without asking', 'When Namakaran is sure. The rest waits in To check. You can undo every rename.'];
const DEEP = ['Folders inside it too', 'Program and project folders are always left alone.'];

async function folders() {
  const s = await get('settings');
  if (view !== 'folders') return;
  const body = frame('Folders', 'Namakaran names the files in these folders. They stay where they are.', [btn('Add a folder', 'plus', () => choose(), { class: 'btn main' })]);
  keyed(body, s.folders, f => f.id, f => {
    const set = async v => { Object.assign(f, v); await post('folders/set', f); await poll(); };
    return h('section', { class: 'card' },
      h('header', {}, icon('folder'), h('div', {}, h('h3', {}, base(f.path)), h('p', {}, `${f.path}, ${files(f.files)}`)),
        btn('Remove', null, () => ask(`Stop naming files in ${base(f.path)}?`, 'No file is touched. Names that Namakaran gave stay, and you can still undo them.', 'Remove', guard(async () => { await post('folders/remove', { id: f.id }); await refresh(); })), { class: 'btn quiet' })),
      toggle(...AUTO, f.auto, on => set({ auto: on })),
      toggle(...DEEP, f.deep, on => set({ deep: on })));
  });
}
async function settings() {
  const s = await get('settings'), ai = status.ai;
  if (view !== 'settings') return;
  const body = frame('Settings', '');
  put(body,
    h('section', { class: 'card' },
      h('header', {}, icon('ai'), h('div', {}, h('h3', {}, 'Local AI'), h('p', {}, ai.ready && ai.sees ? 'Ready. It works without internet.' : ai.loading ? `Downloading, ${size(ai.got)} of ${size(ai.size)}` : ai.ready ? 'It names files. The part that finds photos and people is not downloaded yet.' : 'Not downloaded yet')),
        !(ai.ready && ai.sees) && !ai.loading && btn(`Download, ${size(ai.size)}`, 'ai', setup, { class: 'btn main' })),
      h('p', { class: 'note' }, 'Qwen3.5 0.8B, a small open model. It uses about 1.2 GB of memory while it names files and closes when it is done. It waits when the laptop is on battery or short of memory. Four smaller models find photos by what they show, and tell people apart.')),
    h('section', { class: 'card' },
      h('header', {}, icon('person'), h('div', {}, h('h3', {}, 'People'), h('p', {}, 'Faces and names are kept on this laptop only.'))),
      toggle('Recognise people in photos', 'Switching this off deletes all saved faces and their names.', s.faces, async on => {
        if (on) return post('faces', { on });
        dlg.addEventListener('close', () => render(), { once: true }); // the switch goes back if they cancel
        ask('Delete all faces and names?', 'Your photos stay as they are. Namakaran forgets who is in them.', 'Delete', guard(async () => { await post('faces', { on: false }); await refresh(); }), true);
      })),
    h('section', { class: 'card' },
      h('header', {}, icon('doc'), h('div', {}, h('h3', {}, 'Your names for papers'), h('p', {}, s.kinds.length ? 'Papers like the one you showed get this name.' : 'Open a paper in Search and choose “Name papers like this”, for example for a 10th Class Short Memo.'))),
      s.kinds.map(k => h('div', { class: 'line' }, h('span', {}, k.label), btn('Forget', null, guard(async () => { await post('teach/remove', { id: k.id }); await refresh(); }), { class: 'btn quiet', 'aria-label': 'Forget ' + k.label })))),
    h('section', { class: 'card', id: 'updates' }),
    h('section', { class: 'card' },
      s.canAutostart && toggle('Start with Windows', 'Namakaran waits quietly near the clock and names new files as they arrive.', s.autostart, on => post('autostart', { on })),
      s.canAutostart && toggle('Rename from the right-click menu', 'Right-click a photo, video or document and choose “Rename with Namakaran”. On Windows 11 it is under “Show more options”.', s.menu, on => post('menu', { on })),
      h('p', { class: 'note' }, 'Closing this window does not stop Namakaran. Quit does.'),
      h('div', { class: 'end' }, s.canRemove && btn('Remove Namakaran', 'trash', guard(() => post('remove'))), btn('Quit Namakaran', 'power', () => ask('Quit Namakaran?', 'New files are not named until you open it again. It carries on where it stopped.', 'Quit', guard(async () => {
        offline = true;
        await post('quit');
        put(document.body, h('div', { class: 'bye' }, h('img', { src: '/icon.png', alt: '', width: 64, height: 64 }), h('h2', {}, 'Namakaran is closed'), h('p', {}, 'You can close this window.')));
      }))))),
    h('p', { class: 'fine' }, `Version ${s.version}. Your names and history are kept in ${s.data}`));
  await askNews();
}

/* ---------- first start ---------- */
function welcome() {
  if (main.querySelector('.hello')) return;
  const pairs = [['IMG_20260412_1193.jpg', 'Cow standing in a field 2026-04-12.jpg'], ['other 1 copy copy.jpg', 'Ravi Kumar Aadhaar Card.jpg'], ['scan0007.pdf', 'Kaveri Electronics Invoice 2026-12-04.pdf']];
  put(main, h('div', { class: 'hello' },
    h('h2', {}, 'Every file gets its proper name, and you find it again'),
    h('p', {}, 'Choose a folder. Namakaran looks inside each photo, video, PDF and document, and gives badly named ones a clear name. Files stay in their folder, and nothing leaves this laptop.'),
    btn('Choose a folder', 'folder', () => choose(), { class: 'btn main big' }),
    h('ul', { class: 'demo', 'aria-label': 'Examples' }, pairs.map(([a, b]) => h('li', {}, h('s', {}, a), icon('chevron'), h('b', {}, b))))));
}

/* ---------- dialogs ---------- */
const dlg = $('#dlg');
dlg.addEventListener('click', e => { if (e.target === dlg) dlg.close(); });
document.addEventListener('keydown', e => { if (e.key === '/' && !e.target.closest('input') && !dlg.open) { e.preventDefault(); if (view === 'search') $('#q')?.focus(); else go('search'); } });
function ask(title, text, yes, fn, danger) {
  put(dlg, h('h2', { id: 'dlgTitle' }, title), h('p', {}, text),
    h('div', { class: 'end' }, btn('Cancel', null, () => dlg.close()), btn(yes, null, () => { dlg.close(); fn(); }, { class: 'btn main' + (danger ? ' danger' : ''), autofocus: true })));
  dlg.showModal();
}
async function choose(first = '') {
  let at = { path: '' }, auto = true, deep = true;
  const list = h('div', { class: 'dirs' }), path = h('input', { 'aria-label': 'Folder path', placeholder: 'Pick a folder below, or paste its path', spellcheck: 'false', onkeydown: e => { if (e.key === 'Enter') open(path.value.trim()); }, oninput: () => { add.disabled = !path.value.trim(); } });
  const bad = h('p', { class: 'bad', role: 'alert' });
  const add = btn('Use this folder', null, async () => {
    try {
      await post('folders/add', { path: path.value.trim(), auto, deep });
      dlg.close();
      go('search');
      setTimeout(poll, 150);
    } catch (e) { bad.textContent = e.message; }
  }, { class: 'btn main', disabled: true });
  const up = tool('Back', 'back', () => open(at.parent || ''));
  const open = guard(async p => {
    at = await get('browse?path=' + encodeURIComponent(p));
    path.value = at.path; add.disabled = !at.path; up.disabled = !at.path; bad.textContent = at.error;
    put(list, at.dirs.map(d => h('button', { type: 'button', onclick: () => open(d.path) }, icon('folder'), h('span', {}, d.name), icon('chevron'))), !at.dirs.length && !at.error && h('p', {}, 'No folders inside this one.'));
    list.scrollTop = 0;
  });
  put(dlg, h('h2', { id: 'dlgTitle' }, 'Which folder needs clear names?'), h('div', { class: 'path' }, up, path), list, bad,
    toggle(...AUTO, auto, async on => { auto = on; }), toggle(...DEEP, deep, async on => { deep = on; }),
    h('div', { class: 'end' }, btn('Cancel', null, () => dlg.close()), add));
  dlg.showModal();
  await open(first);
}

/* ---------- updates ---------- */
const VIEWS = { search, people, renamed, check, copies, folders, settings };
const render = guard(async () => {
  if (!status.folders && !status.files && !status.renamed && view !== 'folders' && view !== 'settings') return welcome();
  if (main.querySelector('.hello')) main.replaceChildren();
  await VIEWS[view]();
});
const counts = () => [status.renamed, status.check, status.copies, status.folders, status.last, status.ai.ready, status.ai.loading, (view === 'folders' || view === 'search' || view === 'people') && status.files, (view === 'search' || view === 'people') && Math.ceil(status.learn / 20), status.same, status.ai.sees].join();
async function refresh() {
  status = await get('status');
  seen = counts();
  nav(); now();
  await render();
}
let timer;
async function poll() {
  clearTimeout(timer);
  if (offline) return;
  try {
    if (!document.hidden) {
      status = await get('status');
      nav(); now();
      const c = counts();
      if (c !== seen) { seen = c; await render(); }
    }
    timer = setTimeout(poll, status.busy || status.ai?.loading ? 1000 : 3000);
  } catch (e) {
    if (lastSeen === 'updating') {
      offline = true;
      return put(document.body, h('div', { class: 'bye' }, h('h2', {}, 'Namakaran is updating'), h('p', {}, 'The new version opens in its own window in a moment. You can close this one.')));
    }
    put($('#now'), h('span', { class: 'pic' }, icon('warn')), h('div', { class: 'say' }, h('h2', { role: 'status' }, 'Namakaran is not running'), h('p', {}, 'Open it again from its icon.')));
    $('#now').hidden = false; $('#now').dataset.kind = 'ask'; nowKey = '';
    timer = setTimeout(poll, 5000);
  }
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) poll(); });
poll().then(() => { if (start.get('folder')) choose(start.get('folder')); });
askNews();
