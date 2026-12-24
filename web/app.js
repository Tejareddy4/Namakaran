'use strict';
const $ = s => document.querySelector(s);
const main = $('#main'), info = $('#info'), bar = $('#bar');

// Screen state
let view = 'ready';        // ready, check, copies, kept, files, history or settings
let folder = '', query = ''; // what the Files view shows
let status = {}, list = [], shelves = [], found = [];
let chosen = 0, dirty = false, seen = -1;
const picked = new Map(), shut = new Set(), full = new Set();

// h builds an element: h('p', { class: 'x', onclick: fn }, 'text', child)
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === false || v == null) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'value' || k === 'checked' || k === 'indeterminate') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat().filter(x => x != null && x !== false && x !== ''));
  return e;
}
const put = (el, ...kids) => el.replaceChildren(...kids.flat().filter(Boolean));
const soft = t => t.replaceAll('/', '/\u200b'); // lets long folder names wrap at the slashes
const files = n => n === 1 ? '1 file' : n.toLocaleString('en-IN') + ' files';
const btn = (name, ic, fn, props) => h('button', { type: 'button', class: 'btn', onclick: fn, ...props }, ic && icon(ic), name);

async function get(u) { return done(await fetch('/api/' + u)); }
async function post(u, body) {
  return done(await fetch('/api/' + u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }));
}
async function done(r) {
  if (r.status === 403) throw new Error('This window has expired. Open Beeruva again from its icon.');
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || 'Something went wrong. Try again.');
  return j;
}
const guard = fn => async (...a) => { try { return await fn(...a); } catch (e) { toast(e.message); } };

let toastTimer;
function toast(text, name, fn) {
  const t = $('#toast'), hide = () => { t.hidden = true; };
  put(t, h('span', {}, text), name && btn(name, 'undo', () => { hide(); fn(); }), h('button', { class: 'tool', 'aria-label': 'Close message', onclick: hide }, icon('close')));
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(hide, name ? 15000 : 7000);
}
function size(b) {
  if (b < 1024) return b + ' bytes';
  const u = ['KB', 'MB', 'GB'];
  let i = -1;
  do { b /= 1024; i++; } while (b >= 1024 && i < 2);
  return b.toFixed(b < 10 ? 1 : 0) + ' ' + u[i];
}
const day = t => new Date(t * 1000).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' });
const base = p => p.split(/[\\/]/).filter(Boolean).pop() || p;

/* ---------- sidebar and toolbar ---------- */
const TITLES = { ready: 'Ready to move', check: 'Needs a look', copies: 'Copies', kept: 'Left in place', files: 'All files', history: 'History', settings: 'Settings' };

function item(id, ic, name, n, at) {
  const on = view === id && (id !== 'files' || folder.split('/')[0] === (at || ''));
  return h('button', { class: 'item', type: 'button', 'aria-current': on && 'page', onclick: () => go(id, at) }, icon(ic), h('span', { class: 't' }, name), n > 0 && h('span', { class: 'n' }, n.toLocaleString('en-IN')));
}
function nav() {
  const s = status, tops = new Map();
  for (const x of shelves) { const k = x.folder.split('/')[0]; tops.set(k, (tops.get(k) || 0) + x.files); }
  const focus = document.activeElement?.closest?.('#nav') ? [...$('#nav').querySelectorAll('button')].indexOf(document.activeElement) : -1;
  put($('#nav'),
    h('h3', {}, 'To tidy'),
    item('ready', 'ready', TITLES.ready, s.ready), item('check', 'check', TITLES.check, s.check), item('copies', 'copies', TITLES.copies, s.copies),
    s.kept > 0 && item('kept', 'kept', TITLES.kept, s.kept),
    h('h3', {}, 'Beeruva'),
    item('files', 'files', TITLES.files, s.files, ''), item('history', 'history', TITLES.history), item('settings', 'settings', TITLES.settings),
    tops.size > 0 && h('h3', {}, 'Your folders'), ...[...tops].map(([k, n]) => item('files', 'folder', k, n, k)));
  if (focus >= 0) $('#nav').querySelectorAll('button')[focus]?.focus();
}
function head(title, sub) { $('#title').textContent = title; $('#sub').dataset.idle = sub || ''; busy(); }
function busy() {
  const p = $('#prog'), on = !!status.busy;
  p.hidden = !on;
  if (on && status.total) { p.max = status.total; p.value = status.done; } else p.removeAttribute('value');
  const t = !on ? $('#sub').dataset.idle || '' : (status.phase || 'Working') + (status.total ? `, ${status.done} of ${status.total}` : status.done ? `, ${status.done} so far` : '');
  if ($('#sub').textContent !== t) $('#sub').textContent = t;
  $('#scan').disabled = on || !status.folders;
}
function side(open) { $('#side').classList.toggle('open', open); $('#veil').hidden = !open; }
function go(v, at) {
  view = v; folder = at || ''; dirty = false; close();
  if (v !== 'files' || at !== undefined) { query = ''; $('#q').value = ''; }
  $('#toast').hidden = true;
  side(false); nav(); render(); main.scrollTop = 0;
}
const render = guard(async () => {
  if (view !== 'settings' && !status.folders) return welcome();
  await ({ ready: tidy, check: tidy, copies: tidy, kept, files: find, history: past, settings })[view]();
});
async function refresh() {
  [status, shelves] = await Promise.all([get('status'), get('shelves')]);
  seen = status.last; nav(); busy(); await render();
}

/* ---------- details panel ---------- */
function close() {
  chosen = 0; dirty = false; info.hidden = true; put(info);
  main.querySelectorAll('.row.on').forEach(r => { r.classList.remove('on'); r.lastElementChild.removeAttribute('aria-current'); });
}
function pick(id, draw) {
  main.querySelectorAll('.row').forEach(r => {
    const on = +r.dataset.id === id;
    r.classList.toggle('on', on);
    if (on) r.querySelector('button').setAttribute('aria-current', 'true'); else r.querySelector('button').removeAttribute('aria-current');
  });
  chosen = id; dirty = false; info.hidden = false; info.scrollTop = 0;
  draw();
}
const act = (ic, name, text, fn) => h('button', { class: 'act', type: 'button', onclick: fn }, icon(ic), h('span', { class: 'what' }, h('b', {}, name), h('span', {}, text)));
const fact = (k, v) => v && h('div', {}, h('dt', {}, k), h('dd', {}, v));
const openFile = id => guard(() => post('file/open', { id }))();
const reveal = id => guard(() => post('file/reveal', { id }))();
const panelHead = (ic, name) => h('header', {}, h('span', { class: 'kind' }, icon(ic)), h('h3', {}, name), h('button', { class: 'tool', type: 'button', 'aria-label': 'Close details', onclick: close }, icon('close')));

/* ---------- tidy ---------- */
const partOf = s => s.kind !== 'sort' ? 'copies' : s.score >= 70 || s.edited ? 'ready' : 'check';
const ticked = s => picked.has(s.id) ? picked.get(s.id) : s.edited || s.score >= 70;
const rowsNow = () => list.filter(s => partOf(s) === view);

async function tidy() {
  list = await get('suggestions');
  drawTidy();
}
function drawTidy() {
  const rows = rowsNow(), groups = new Map();
  head(TITLES[view], rows.length ? files(rows.length) : '');
  if (!rows.length) { bar.hidden = true; close(); return nothing(); }
  for (const s of rows) {
    const k = view === 'copies' ? (s.kind === 'copy' ? 'Exact copies' : 'Look-alike photos') : s.folder;
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(s);
  }
  const hint = {
    ready: 'Beeruva is confident about these. Select a file to see why, or to change its name or folder.',
    check: 'Beeruva could not tell what these are. Select one and give it a folder, and it joins Ready to move.',
    copies: 'You already have these files somewhere else. Exact copies are ticked. Look-alike photos are not, so compare them first.',
  };
  const renamed = g => g.some(s => s.name !== s.old) ? 1 : 0;
  put(main, h('p', { class: 'hint' }, hint[view]),
    status.aiError && h('p', { class: 'notice small' }, icon('warn'), status.aiError),
    ...[...groups].sort((a, b) => renamed(b[1]) - renamed(a[1]) || a[0].localeCompare(b[0])).flatMap(([k, g]) => drawer(k, g)));
  sync();
  if (chosen) { const s = rows.find(x => x.id === chosen); if (s) pick(s.id, () => sortPanel(s)); else close(); }
}
function drawer(name, g) {
  const key = view + name, closed = shut.has(key), rows = full.has(key) ? g : g.slice(0, 60);
  const all = h('input', { type: 'checkbox', 'aria-label': `Tick every file in ${name}`, onchange: e => { for (const s of g) picked.set(s.id, e.target.checked); sync(); } });
  all.group = g;
  const body = h('ul', { hidden: closed }, ...rows.map(sortRow),
    rows.length < g.length && h('li', { class: 'more' }, btn(`Show all ${g.length} files`, null, () => { full.add(key); drawTidy(); }, { class: 'btn plain' })));
  const toggle = h('button', { type: 'button', 'aria-expanded': String(!closed), onclick: e => { const b = e.currentTarget, on = b.getAttribute('aria-expanded') === 'true'; b.setAttribute('aria-expanded', String(!on)); body.hidden = on; if (on) shut.add(key); else shut.delete(key); } },
    icon('chevron', 'turn'), icon(view === 'copies' ? 'copies' : 'folder'), h('h3', {}, soft(name)), h('span', { class: 'n' }, files(g.length)));
  return [h('div', { class: 'group' }, h('label', { class: 'box' }, all), toggle), body];
}
function sortRow(s) {
  const same = s.name === s.old;
  const under = view === 'copies' ? s.why : view === 'check' ? (s.edited ? 'Edited by you' : s.why) + (same ? '' : `. Currently ${s.old}`) : same ? 'Keeps its name' : `Currently ${s.old}`;
  const tick = h('input', { type: 'checkbox', checked: ticked(s), 'aria-label': `Include ${s.old}`, onchange: e => { picked.set(s.id, e.target.checked); sync(); } });
  tick.file = s;
  return h('li', { class: 'row', 'data-id': s.id }, h('label', { class: 'box' }, tick),
    h('button', { type: 'button', onclick: () => pick(s.id, () => sortPanel(s)), ondblclick: () => openFile(s.id) },
      h('span', { class: 'kind' }, icon(s.type || 'file')), h('span', { class: 'what' }, h('b', {}, s.name), h('span', {}, under)),
      s.edited ? h('span', { class: 'tag' }, 'Edited by you') : s.source === 'ai' && h('span', { class: 'tag' }, icon('ai'), 'Named by AI')));
}
// sync updates ticks and the bottom bar without redrawing the list
function sync() {
  const rows = rowsNow(), on = rows.filter(ticked);
  main.querySelectorAll('.row input').forEach(i => { i.checked = ticked(i.file); });
  main.querySelectorAll('.group input').forEach(i => { const n = i.group.filter(ticked).length; i.checked = n === i.group.length; i.indeterminate = n > 0 && n < i.group.length; });
  const every = on.length === rows.length, copies = view === 'copies';
  put(bar,
    h('span', { role: 'status' }, `${on.length} of ${rows.length} ticked`),
    btn(every ? 'Untick all' : 'Tick all', null, () => { for (const s of rows) picked.set(s.id, !every); sync(); }, { class: 'btn plain' }),
    h('p', { class: 'say' }, copies ? 'They go to the _Duplicates folder. Nothing is deleted.' : `They go to ${base(status.library)}. You can undo this.`),
    btn(on.length ? (copies ? `Set aside ${files(on.length)}` : `Move ${files(on.length)}`) : 'Tick files to move', copies ? 'copies' : 'move', () => apply(on.map(s => s.id)), { class: 'btn main', id: 'move', disabled: !on.length || !!status.busy }));
  bar.hidden = false;
}
function sortPanel(s) {
  const dot = s.name.lastIndexOf('.'), ext = dot > 0 ? s.name.slice(dot) : '', plain = dot > 0 ? s.name.slice(0, dot) : s.name;
  const name = h('input', { value: plain, maxlength: 140, spellcheck: 'false' }), where = h('input', { value: s.folder === 'Unsorted' ? '' : s.folder, list: 'shelves', placeholder: 'For example, Finance/Bills', spellcheck: 'false' });
  const save = h('div', { class: 'pair', hidden: true }, h('button', { class: 'btn main' }, 'Save changes'), btn('Cancel', null, () => sortPanel(s)));
  const typed = () => { dirty = name.value !== plain || where.value !== (s.folder === 'Unsorted' ? '' : s.folder); save.hidden = !dirty; };
  name.addEventListener('input', typed); where.addEventListener('input', typed);
  dirty = false;
  const edit = s.kind === 'sort' && h('form', { onsubmit: guard(async e => {
    e.preventDefault();
    const r = await post('edit', { id: s.id, name: name.value, folder: where.value });
    dirty = false; picked.set(s.id, true);
    [status, list] = await Promise.all([get('status'), get('suggestions')]);
    const moved = view === 'check';
    if (moved) chosen = 0;
    nav(); drawTidy();
    toast(moved ? `${r.name} is now in Ready to move.` : 'Changes saved.');
  }) }, h('section', {},
    h('label', { class: 'field' }, 'New name', h('span', { class: 'with' }, name, ext && h('span', {}, ext))),
    h('label', { class: 'field' }, 'Goes to this folder', where), save));
  put(info, panelHead(s.type || 'file', s.name), edit,
    h('section', {}, h('h4', {}, s.edited ? 'Your choice' : partOf(s) === 'ready' ? 'Why Beeruva suggests this' : partOf(s) === 'check' ? 'Why it needs a look' : 'Why it is here'), h('p', { class: 'soft' }, s.edited ? 'You chose this name and folder.' : s.why + '.', s.source === 'ai' && !s.edited && ' The name was written by the local AI, so check it.')),
    h('section', {}, h('h4', {}, 'Before you decide'),
      act('open', 'Open file', 'Look inside. Nothing changes.', () => openFile(s.id)),
      act('reveal', 'Show in folder', 'Opens File Explorer with this file selected.', () => reveal(s.id)),
      act('kept', 'Leave it in place', 'Takes it off this list and does not move it.', () => leave(s))),
    h('section', {}, h('dl', { class: 'facts' }, fact('Current name', s.old), fact('Current folder', s.in), fact('Size', size(s.size)))));
}
const leave = guard(async s => {
  await post('skip', { ids: [s.id], on: true });
  close(); await refresh();
  toast(`${s.old} stays where it is.`, 'Undo', guard(async () => { await post('skip', { ids: [s.id], on: false }); await refresh(); }));
});
const apply = guard(async ids => {
  const b = $('#move'), copies = view === 'copies';
  b.disabled = true; b.lastChild.textContent = `Moving ${files(ids.length)}…`;
  const r = await post('apply', { ids });
  picked.clear(); close(); await refresh();
  const did = copies ? `${files(r.done)} set aside.` : `${files(r.done)} moved to ${base(status.library)}.`;
  toast(r.failed.length ? `${did} ${files(r.failed.length)} stayed in place. ${r.failed[0]}.` : did, r.done && 'Undo', () => undo(r.batch));
});
const undo = guard(async id => {
  const r = await post('undo', { id });
  await refresh();
  toast(r.failed.length ? `${files(r.done)} put back. ${files(r.failed.length)} could not go back. ${r.failed[0]}.` : `${files(r.done)} put back with the old names.`);
});
const scan = guard(async () => { await post('scan'); status.busy = true; busy(); });

function empty(ic, title, text, ...kids) { put(main, h('div', { class: 'empty' }, icon(ic), h('h3', {}, title), h('p', { class: 'soft' }, text), ...kids)); }
function nothing() {
  if (status.busy && !list.length) return empty('scan', 'Reading your files', 'Suggestions appear here when the scan is done. You can close this window and come back.');
  const next = ['ready', 'check', 'copies'].find(v => v !== view && status[v] > 0);
  const words = { ready: ['Nothing waiting to move', 'New files in your folders show up here on their own.'], check: ['Nothing needs a look', 'Files that Beeruva cannot recognise appear here.'], copies: ['No copies found', 'If you save the same file twice, the extra one appears here.'] };
  empty(view === 'copies' ? 'copies' : 'ready', ...words[view], next ? btn(`Go to ${TITLES[next]} (${status[next]})`, null, () => go(next)) : btn('Scan now', 'scan', scan));
}
async function kept() {
  list = await get('suggestions?skipped=1');
  head(TITLES.kept, files(list.length)); bar.hidden = true;
  if (!list.length) return empty('kept', 'No files here', 'Files you choose to leave in place are listed here.');
  put(main, h('p', { class: 'hint' }, 'You asked Beeruva to leave these alone. Put one back on the list if you change your mind.'),
    h('ul', {}, ...list.map(s => h('li', { class: 'row' }, h('div', { class: 'line grow' }, h('span', { class: 'kind' }, icon(s.type || 'file')), h('span', { class: 'what' }, h('b', {}, s.old), h('span', {}, s.in)),
      btn('Put back on the list', 'undo', guard(async () => { await post('skip', { ids: [s.id], on: false }); await refresh(); })))))));
}

/* ---------- first start ---------- */
async function welcome() {
  const b = await get('browse');
  head('Welcome', ''); bar.hidden = true;
  const add = guard(async p => { await post('folders/add', { path: p }); view = 'ready'; await refresh(); });
  put(main, h('div', { class: 'start' }, h('h3', {}, 'Which folder gets messy?'), h('p', { class: 'soft' }, 'Pick one to start. You can add more later in Settings.'),
    h('ul', { class: 'choices' },
      ...b.dirs.filter(d => !/^([A-Z]:\\|\/)$/.test(d.name)).slice(0, 6).map(d => h('li', {}, h('button', { type: 'button', onclick: () => add(d.path) }, icon('folder'), h('span', { class: 'what' }, h('b', {}, d.name), h('span', {}, d.path)), icon('chevron', 'turn')))),
      h('li', {}, h('button', { type: 'button', onclick: () => choose('Pick a folder to tidy', add) }, icon('plus'), h('span', { class: 'what' }, h('b', {}, 'Another folder…'), h('span', {}, 'Browse this computer')), icon('chevron', 'turn')))),
    h('ul', { class: 'vows' },
      h('li', {}, icon('ready'), h('span', {}, 'You approve every move. Beeruva only suggests.')),
      h('li', {}, icon('undo'), h('span', {}, 'Any move can be undone from History.')),
      h('li', {}, icon('lock'), h('span', {}, 'Your files never leave this computer.')))));
}

/* ---------- files ---------- */
let turn = 0;
async function find() {
  const n = ++turn, q = query.trim();
  const r = await get(`search?q=${encodeURIComponent(q)}&folder=${encodeURIComponent(folder)}`);
  if (n !== turn || view !== 'files') return;
  found = r; bar.hidden = true;
  const count = r.length === 200 ? 'First 200 files' : files(r.length);
  head(q ? `Results for “${q}”` : folder ? folder.replaceAll('/', ' / ') : TITLES.files, `${count}, ${q ? 'best match first' : 'newest first'}`);
  const pre = folder ? folder + '/' : '', subs = new Map();
  if (folder && !q) for (const x of shelves) if (x.folder.startsWith(pre)) { const k = pre + x.folder.slice(pre.length).split('/')[0]; subs.set(k, (subs.get(k) || 0) + x.files); }
  if (!r.length) return empty('search', q ? 'No file matches' : 'No files here', q ? 'Try fewer words, or a word from inside the file. For example, “payslip last month”.' : 'Sorted files appear here after you move them.');
  put(main,
    folder && (subs.size > 0 || folder.includes('/')) && h('div', { class: 'subs' },
      folder.includes('/') && btn('Back', 'back', () => go('files', folder.slice(0, folder.lastIndexOf('/')))),
      ...[...subs].map(([k, c]) => btn(`${k.slice(pre.length)} (${c})`, 'folder', () => go('files', k)))),
    h('ul', {}, ...r.map(fileRow)));
  if (chosen) { const f = r.find(x => x.id === chosen); if (f) pick(f.id, () => filePanel(f)); else close(); }
}
function fileRow(f) {
  return h('li', { class: 'row', 'data-id': f.id }, h('button', { type: 'button', onclick: () => pick(f.id, () => filePanel(f)), ondblclick: () => openFile(f.id) },
    h('span', { class: 'kind' }, icon(f.kind || 'file')),
    h('span', { class: 'what' }, h('b', {}, f.name), h('span', {}, ...(f.bit ? marks(f.bit) : [f.folder]))),
    !f.lib && h('span', { class: 'tag look' }, 'Not sorted yet'),
    h('span', { class: 'end' }, day(f.at), h('br'), size(f.size))));
}
const marks = t => t.split('\x01').flatMap((p, i) => { if (!i) return [p]; const [a, b] = p.split('\x02'); return [h('mark', {}, a), b || '']; });
function filePanel(f) {
  put(info, panelHead(f.kind || 'file', f.name),
    h('section', {}, h('h4', {}, 'What you can do'),
      act('open', 'Open file', f.kind === 'app' || f.kind === 'code' ? 'Shows it in its folder. Beeruva never runs programs.' : 'Opens it in its usual app.', () => openFile(f.id)),
      act('reveal', 'Show in folder', 'Opens File Explorer with this file selected.', () => reveal(f.id)),
      act('link', 'Copy location', 'Copies the full path, handy for upload boxes.', guard(async () => { await navigator.clipboard.writeText(f.path); toast('Location copied.'); }))),
    f.bit && h('section', {}, h('h4', {}, 'Where it matches'), h('p', { class: 'bit' }, ...marks(f.bit))),
    h('section', {}, h('dl', { class: 'facts' }, fact('Folder', f.lib ? soft(f.folder) : f.folder), fact('Changed on', day(f.at)), fact('Size', size(f.size)))));
}

/* ---------- history ---------- */
async function past() {
  const b = await get('history');
  head(TITLES.history, b.length ? 'Newest first' : ''); bar.hidden = true;
  if (!b.length) return empty('history', 'No moves yet', 'Every move you make is listed here, and you can undo it at any time.');
  put(main, h('p', { class: 'hint' }, 'Undo puts files back in their old folder with their old names.'), ...b.map(x => {
    const left = x.moved - x.back, when = new Date(x.at * 1000).toLocaleString('en-IN', { dateStyle: 'medium', timeStyle: 'short' });
    return h('section', { class: 'past' },
      h('div', {}, h('span', { class: 'kind' }, icon(left ? 'move' : 'undo')), h('span', { class: 'what' }, h('b', {}, `${files(x.moved)} moved`), h('span', {}, when + (x.back ? `, ${left ? x.back + ' put back' : 'all put back'}` : ''))),
        left > 0 && btn(`Undo ${files(left)}`, 'undo', () => undo(x.id))),
      h('details', {}, h('summary', {}, 'See the files'), h('ul', {}, ...x.items.map(m => h('li', {}, h('div', {}, base(m.to)), h('div', { class: 'soft small' }, m.note ? `Not moved. ${m.note}.` : `Was ${m.from}`))))));
  }));
}

/* ---------- settings ---------- */
async function settings() {
  const [s, m] = await Promise.all([get('settings'), get('models')]);
  if (view !== 'settings') return;
  head(TITLES.settings, 'Saved on this computer only'); bar.hidden = true;
  const save = (o, words) => guard(async () => { await post('settings', { settings: o }); toast(words || 'Saved.'); status = await get('status'); busy(); })();
  const part = (title, text, ...lines) => h('section', {}, h('h3', {}, title), h('p', { class: 'small' }, text), h('div', { class: 'card' }, ...lines.flat()));
  const words = (name, text) => h('span', { class: 'grow' }, h('b', {}, name), text && h('span', {}, text));
  const radio = (v, name, text) => h('label', { class: 'line' }, h('input', { type: 'radio', name: 'rename', checked: s.rename === v, onchange: () => save({ rename: v }) }), words(name, text));
  const add = guard(async p => { await post('folders/add', { path: p }); await refresh(); });

  const rules = s.rules.split('\n').filter(l => l.includes('=')).map(l => { const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim()]; });
  const box = h('div', { class: 'card' });
  const keep = () => save({ rules: rules.filter(r => r[0] && r[1]).map(r => `${r[0].replaceAll('=', ' ')} = ${r[1]}`).join('\n') }, 'Rule saved.');
  const drawRules = () => put(box, ...rules.map((r, i) => h('div', { class: 'line rule' },
    h('input', { value: r[0], placeholder: 'Word in the file', 'aria-label': 'Word in the file', onchange: e => { r[0] = e.target.value.trim(); if (r[1]) keep(); } }), h('span', { class: 'soft' }, 'goes to'),
    h('input', { value: r[1], placeholder: 'Folder', list: 'shelves', 'aria-label': 'Folder', onchange: e => { r[1] = e.target.value.trim(); if (r[0]) keep(); } }),
    btn('Remove', null, () => { rules.splice(i, 1); drawRules(); keep(); }))),
    h('div', { class: 'line' }, btn('Add a rule', 'plus', () => { rules.push(['', '']); drawRules(); [...box.querySelectorAll('.rule')].pop().querySelector('input').focus(); })));
  drawRules();

  put(main, h('div', { class: 'prefs' },
    part('Folders to tidy', 'Beeruva watches these and suggests what to do with new files. Code projects and installed programs are left alone.',
      s.folders.map(f => h('div', { class: 'line' }, icon('folder'), words(base(f.path), f.path),
        h('label', { class: 'tag' }, 'Include subfolders', h('input', { type: 'checkbox', role: 'switch', class: 'switch', checked: f.deep, onchange: guard(async e => { await post('folders/deep', { id: f.id, on: e.target.checked }); toast(e.target.checked ? 'Files in subfolders will be sorted too.' : 'Only loose files will be sorted.'); }) })),
        btn('Stop watching', null, guard(async () => { await post('folders/remove', { id: f.id }); await refresh(); toast(`${base(f.path)} is no longer watched. Its files were not touched.`); })))),
      h('div', { class: 'line' }, btn('Add a folder…', 'plus', () => choose('Pick a folder to tidy', add)))),
    part('Library', 'Sorted files go here. Changing it does not move files that are already sorted.',
      h('div', { class: 'line' }, icon('folder'), words(base(s.library), s.library), btn('Change…', null, () => choose('Pick where sorted files go', guard(async p => { await post('settings', { settings: { library: p } }); await refresh(); toast('Library changed.'); })))),
      s.cloudy && h('div', { class: 'line' }, icon('warn'), words('This folder may be copied to the internet', 'OneDrive or a similar app seems to sync it. Pick a folder outside it to keep files only on this computer.'))),
    part('Renaming', 'You can always change a name before you move a file.',
      radio('unclear', 'Only unclear names', 'Renames files like “scan0042” and keeps names that already make sense.'),
      radio('all', 'Every document it recognises', 'Gives all documents the same tidy pattern.'),
      radio('never', 'Never rename', 'Only sorts files into folders.')),
    h('section', {}, h('h3', {}, 'Your own rules'), h('p', { class: 'small' }, 'Send every file that mentions a word to the folder you want. For example, “school fees” goes to Education/Fees.'), box),
    part('Local AI', 'Writes better names for unusual documents. It runs on this computer, opens only when needed and closes itself after.',
      h('label', { class: 'line' }, icon('ai'), words('AI model', m.models.length ? `Free memory now: ${size(m.free * 1048576)}` : 'No model found. Beeruva works fine without one. To add one, run setup-ai.ps1, then open Settings again.'),
        h('select', { disabled: !m.models.length, onchange: async e => { await save({ ai: e.target.value }); settings(); } }, h('option', { value: '' }, 'Off'), ...m.models.map(x => h('option', { value: x.id, selected: x.id === s.ai }, `${x.name}, ${size(x.mb * 1e6)}`)))),
      s.ai && h('div', { class: 'line' }, words('Name unclear files now', 'Goes through your unclear files straight away, even on battery.'), btn('Start naming', 'ai', guard(async () => { await post('ainow'); toast('The local AI is naming your unclear files.'); })))),
    part('This app', `Version ${s.version}. Beeruva keeps its index in ${s.data}.`,
      s.canAutostart && h('label', { class: 'line' }, words('Start with Windows', 'Opens quietly near the clock when you sign in.'), h('input', { type: 'checkbox', role: 'switch', class: 'switch', checked: s.autostart, onchange: e => save({ autostart: e.target.checked ? '1' : '0' }) })),
      h('div', { class: 'line' }, words('Quit Beeruva', 'Stops watching your folders until you open it again. Closing this window does not stop it.'), btn('Quit', 'power', guard(async () => {
        await post('quit'); $('#side').hidden = true; document.querySelector('.tools').hidden = true;
        empty('power', 'Beeruva has stopped', 'You can close this window. Open Beeruva again from its icon.'); status = null;
      }))))));
}

/* ---------- dialogs ---------- */
const dlg = $('#dlg');
const dlgHead = (title, sub, ...lead) => h('header', {}, ...lead, h('div', {}, h('h3', { id: 'dlgTitle' }, title), sub && h('p', { class: 'path' }, sub)), h('button', { class: 'tool', type: 'button', 'aria-label': 'Close', onclick: () => dlg.close() }, icon('close')));
async function choose(title, fn) {
  const load = guard(async path => {
    const b = await get('browse?path=' + encodeURIComponent(path));
    put(dlg, dlgHead(title, b.path || 'Your folders and drives', b.path && h('button', { class: 'tool', type: 'button', 'aria-label': 'Up one level', onclick: () => load(b.parent) }, icon('back'))),
      h('ul', { class: 'dirs scroll' }, ...b.dirs.map(x => h('li', {}, h('button', { type: 'button', onclick: () => load(x.path) }, icon('folder'), h('span', { class: 'what' }, x.name)))),
        !b.dirs.length && h('li', { class: 'hint' }, b.error || 'No folders inside this one.')),
      h('footer', {}, btn('Cancel', null, () => dlg.close()), btn(b.path ? `Use “${base(b.path)}”` : 'Open a folder first', null, () => { dlg.close(); fn(b.path); }, { class: 'btn main', disabled: !b.path })));
  });
  await load('');
  if (!dlg.open) dlg.showModal();
}
function guide() {
  const line = (ic, name, text) => h('li', {}, icon(ic), h('div', {}, h('b', {}, name), h('p', { class: 'soft small' }, text)));
  const key = (k, text) => h('li', {}, h('kbd', {}, k), h('span', {}, text));
  put(dlg, dlgHead('What the buttons do'), h('div', { class: 'guide scroll', tabindex: '0' },
    h('h4', {}, 'Tidying'), h('ul', {},
      line('scan', 'Scan now', 'Looks for new and changed files straight away. Beeruva also does this by itself.'),
      line('move', 'Move files', 'Moves the ticked files into your library with their new names. You can undo it.'),
      line('copies', 'Set aside', 'Moves extra copies into the _Duplicates folder. Nothing is deleted.'),
      line('kept', 'Leave it in place', 'Takes a file off the list and does not move it.')),
    h('h4', {}, 'Any file'), h('ul', {},
      line('open', 'Open file', 'Opens it in its usual app.'),
      line('reveal', 'Show in folder', 'Opens File Explorer with the file selected.'),
      line('link', 'Copy location', 'Copies the full path, handy for upload boxes.'),
      line('undo', 'Undo', 'Puts files back in their old folder with their old names.')),
    h('h4', {}, 'Keyboard'), h('ul', {}, key('/', 'Search'), key('↑ ↓', 'Go through the list'), key('Space', 'Tick or untick the file'), key('Enter', 'Show its details'), key('Esc', 'Close the details'), key('?', 'This guide'))));
  if (!dlg.open) dlg.showModal();
}
dlg.addEventListener('click', e => { if (e.target === dlg) dlg.close(); });

/* ---------- search box, keyboard, tooltips ---------- */
let typing;
const search = () => { query = $('#q').value; if (view !== 'files') { view = 'files'; folder = ''; } if (query) folder = ''; chosen = 0; info.hidden = true; nav(); render(); };
$('#q').addEventListener('input', () => { clearTimeout(typing); typing = setTimeout(search, 170); });
$('#find').addEventListener('submit', e => { e.preventDefault(); clearTimeout(typing); search(); });
$('#find').prepend(icon('search'));
$('#scan').append(icon('scan'), 'Scan now');
$('#scan').addEventListener('click', scan);
$('#help').append(icon('help'));
$('#help').addEventListener('click', guide);
$('#menu').append(icon('menu'));
$('#menu').addEventListener('click', () => side(true));
$('#veil').addEventListener('click', () => side(false));
$('#scan').dataset.tip = 'Look for new and changed files now';

addEventListener('keydown', e => {
  const typingNow = /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName) && !/checkbox|radio/.test(document.activeElement.type);
  if (dlg.open) return;
  if (e.key === 'Escape') { if ($('#side').classList.contains('open')) side(false); else if (chosen) { const r = main.querySelector('.row.on > button'); close(); r?.focus(); } return; }
  if (typingNow || e.ctrlKey || e.altKey || e.metaKey) return;
  if (e.key === '/') { e.preventDefault(); $('#q').focus(); }
  if (e.key === '?') { e.preventDefault(); guide(); }
  const at = document.activeElement.closest?.('.row > button');
  if (at && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
    e.preventDefault();
    const all = [...main.querySelectorAll('.row > button')].filter(b => b.offsetParent), to = all[all.indexOf(at) + (e.key === 'ArrowDown' ? 1 : -1)];
    if (to) { to.focus(); if (chosen && !dirty) to.click(); }
  }
  if (at && e.key === ' ') { const t = at.parentElement.querySelector('.box input'); if (t) { e.preventDefault(); t.click(); } }
});

// Tooltips name icon-only buttons and explain the rest. They appear on hover and on keyboard focus.
let tipTimer;
const tip = $('#tip');
function showTip(e) {
  const b = e.target.closest?.('button'), text = b && (b.dataset.tip || (b.classList.contains('tool') && b.getAttribute('aria-label')));
  clearTimeout(tipTimer); tip.hidden = true;
  if (!text) return;
  tipTimer = setTimeout(() => {
    if (!b.isConnected) return;
    tip.textContent = text; tip.hidden = false;
    const r = b.getBoundingClientRect(), t = tip.getBoundingClientRect(), under = r.bottom + 8 + t.height < innerHeight;
    tip.style.left = Math.max(8, Math.min(innerWidth - t.width - 8, r.left + r.width / 2 - t.width / 2)) + 'px';
    tip.style.top = (under ? r.bottom + 8 : r.top - t.height - 8) + 'px';
  }, 450);
}
addEventListener('mouseover', showTip);
addEventListener('focusin', e => { if (e.target.matches?.(':focus-visible')) showTip(e); });
addEventListener('mousedown', () => { clearTimeout(tipTimer); tip.hidden = true; });
addEventListener('focusout', () => { clearTimeout(tipTimer); tip.hidden = true; });

/* ---------- start ---------- */
async function poll() {
  if (!status) return; // stopped by the person
  if (!document.hidden) {
    try {
      const old = status;
      status = await get('status');
      busy();
      const news = status.last !== seen || old.busy !== status.busy || ['ready', 'check', 'copies', 'kept', 'files'].some(k => old[k] !== status[k]);
      if (news) {
        shelves = await get('shelves'); nav();
        if (!status.busy) seen = status.last;
        if (!dirty && !dlg.open && ['ready', 'check', 'copies'].includes(view) && !status.busy) { const y = main.scrollTop; await tidy(); main.scrollTop = y; }
      }
    } catch (e) { $('#sub').textContent = 'Beeruva is not running. Open it again from its icon.'; }
  }
  setTimeout(poll, status?.busy ? 800 : 4000);
}
(async () => {
  try {
    await refresh();
    const names = ['Identity', 'Certificates', 'Finance/Bank Statements', 'Finance/Bills', 'Finance/Invoices', 'Finance/Salary', 'Finance/Tax', 'Finance/Insurance', 'Finance/Loans', 'Work/Letters', 'Work/Meetings', 'Resumes', 'Education/Marks', 'Education/Exams', 'Education/Notes', 'Medical', 'Travel', 'Legal', 'Property', 'Vehicle', 'Personal/Letters', 'Personal/Notes'];
    $('#shelves').append(...[...new Set([...shelves.map(x => x.folder), ...names])].sort().map(f => h('option', { value: f })));
    if (status.folders && !status.ready) { const v = ['check', 'copies'].find(k => status[k] > 0); if (v) go(v); }
  } catch (e) { head('Beeruva', ''); empty('warn', 'Beeruva could not load', e.message); }
  setTimeout(poll, 700);
})();
