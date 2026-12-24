'use strict';
const $ = s => document.querySelector(s);
const main = $('#main');
let view = 'tidy', part = 'ready', status = {}, list = [], picked = new Map(), editing = 0, open = new Set(), shelf = '', seenLast = -1, query = '';

// h builds an element: h('p', {class: 'x', onclick: fn}, 'text', child)
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === false || v == null) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'value' || k === 'checked' || k === 'indeterminate') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat().filter(x => x != null && x !== false));
  return e;
}
const show = (...kids) => main.replaceChildren(...kids.flat().filter(Boolean));
const label = t => t.replaceAll('/', '/\u200b'); // lets long folder names wrap at the slashes
const files = n => n === 1 ? '1 file' : n.toLocaleString('en-IN') + ' files';

async function get(u) { return done(await fetch('/api/' + u)); }
async function post(u, body) {
  return done(await fetch('/api/' + u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }));
}
async function done(r) {
  if (r.status === 403) throw new Error('This window has expired. Open Beeruva again from its icon.');
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || 'Something went wrong.');
  return j;
}
let toastTimer;
function toast(text, label, fn) {
  const t = $('#toast');
  t.replaceChildren(h('span', {}, text), label && h('button', { class: 'link', onclick: () => { t.hidden = true; fn(); } }, label) || '');
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, label ? 12000 : 6000);
}
const guard = fn => async (...a) => { try { await fn(...a); } catch (e) { toast(e.message); } };

function size(b) {
  if (b < 1024) return b + ' bytes';
  const u = ['KB', 'MB', 'GB'];
  let i = -1;
  do { b /= 1024; i++; } while (b >= 1024 && i < 2);
  return b.toFixed(b < 10 ? 1 : 0) + ' ' + u[i];
}
const day = t => new Date(t * 1000).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' });

/* ---------- frame ---------- */
function tabs() {
  const waiting = (status.sort || 0) + (status.copies || 0);
  $('#tabs').replaceChildren(...[['tidy', 'Tidy'], ['find', 'Find'], ['history', 'History'], ['settings', 'Settings']].map(([id, name]) =>
    h('button', { type: 'button', 'aria-current': view === id && 'page', onclick: () => go(id) }, name, id === 'tidy' && waiting > 0 && h('span', { class: 'n' }, String(waiting)))));
}
function state() {
  let t = '';
  if (status.busy) t = (status.phase || 'Working') + (status.total ? ` (${status.done} of ${status.total})` : status.done ? ` (${status.done})` : '');
  else if (status.folders) t = files(status.files) + ' indexed';
  if ($('#state').textContent !== t) $('#state').textContent = t;
}
function go(v) {
  view = v; editing = 0; shelf = ''; $('#toast').hidden = true;
  if (v !== 'find') { query = ''; $('#q').value = ''; }
  tabs(); render(); main.focus({ preventScroll: true }); scrollTo(0, 0);
}
const render = guard(async () => { await ({ tidy, find, history: past, settings })[view](); });

async function poll() {
  if (!document.hidden) {
    try {
      const old = status;
      status = await get('status');
      state(); tabs();
      if (view === 'tidy' && !editing && !status.busy && (status.last !== seenLast || old.busy || old.sort !== status.sort || old.copies !== status.copies)) { seenLast = status.last; await tidy(); }
    } catch (e) { $('#state').textContent = 'Beeruva is not running'; }
  }
  setTimeout(poll, status.busy ? 900 : 4000);
}

/* ---------- tidy ---------- */
const partOf = s => s.kind !== 'sort' ? 'copies' : s.score >= 70 || s.edited ? 'ready' : 'check';
const ticked = s => picked.has(s.id) ? picked.get(s.id) : s.edited || s.score >= 70;

async function tidy() {
  if (!status.folders) { status = await get('status'); }
  if (!status.folders) return welcome();
  list = await get('suggestions');
  drawTidy();
}
function drawTidy() {
  const by = { ready: [], check: [], copies: [] };
  for (const s of list) by[partOf(s)].push(s);
  if (!by[part].length) part = ['ready', 'check', 'copies'].find(p => by[p].length) || 'ready';
  const top = [h('h2', {}, 'Tidy')];
  if (!list.length) {
    show(...top, h('p', { class: 'lead' }, status.busy ? 'Looking through your files. Suggestions appear here when the scan is done.' : 'Everything is tidy. New files in your folders show up here on their own.'),
      h('button', { class: 'btn', onclick: scan }, 'Scan now'));
    return;
  }
  const words = {
    ready: 'Beeruva is confident about these. Untick or edit anything that looks wrong.',
    check: 'Beeruva is not sure about these. Tick the ones you agree with, or edit them first.',
    copies: 'Exact copies are ticked. Look-alike photos are not, so check those yourself. Copies go to a folder named _Duplicates and are never deleted.',
  };
  const names = { ready: 'Ready', check: 'Check these', copies: 'Copies' };
  const rows = by[part], groups = new Map();
  for (const s of rows) {
    const k = part === 'copies' ? (s.kind === 'copy' ? 'Exact copies' : 'Look-alike photos') : s.folder;
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(s);
  }
  const chosen = rows.filter(ticked);
  show(...top,
    h('p', { class: 'lead' }, words[part]),
    status.aiError && h('p', { class: 'note small' }, status.aiError),
    h('div', { class: 'pick', role: 'group', 'aria-label': 'Show' }, ...Object.keys(by).filter(p => by[p].length).map(p =>
      h('button', { type: 'button', 'aria-pressed': String(p === part), onclick: () => { part = p; editing = 0; drawTidy(); } }, `${names[p]} (${by[p].length})`))),
    ...[...groups].sort((a, b) => renames(b[1]) - renames(a[1]) || a[0].localeCompare(b[0])).map(([k, g]) => drawer(k, g)),
    h('div', { class: 'go' },
      h('button', { class: 'btn main', disabled: !chosen.length, onclick: () => apply(chosen.map(s => s.id)) }, chosen.length ? `Move ${files(chosen.length)}` : 'Tick files to move'),
      h('p', { class: 'small soft' }, 'Nothing moves until you press this, and you can undo it.')));
}
const renames = g => g.some(s => s.name !== s.old) ? 1 : 0; // drawers with new names come first
function drawer(name, g) {
  const on = g.filter(ticked).length, all = open.has(part + name), shown = all ? g : g.slice(0, 40);
  return h('section', { class: 'drawer', 'aria-label': name },
    h('div', { class: 'front' },
      h('input', { type: 'checkbox', 'aria-label': 'Tick everything in ' + name, checked: on === g.length, indeterminate: on > 0 && on < g.length, onchange: e => { for (const s of g) picked.set(s.id, e.target.checked); drawTidy(); } }),
      h('h3', { class: 'plate' }, label(name)), h('span', { class: 'soft' }, files(g.length))),
    h('div', { class: 'rows' }, ...shown.map(row),
      shown.length < g.length && h('div', { class: 'more' }, h('button', { class: 'link', onclick: () => { open.add(part + name); drawTidy(); } }, `Show all ${g.length}`))));
}
function row(s) {
  const box = h('input', { type: 'checkbox', checked: ticked(s), 'aria-label': 'Move ' + s.old, onchange: e => { picked.set(s.id, e.target.checked); drawTidy(); } });
  if (editing === s.id) return h('div', { class: 'row' }, box, editForm(s));
  const same = s.name === s.old;
  return h('div', { class: 'row' }, box,
    h('div', { class: 'names' }, h('span', { class: 'new' }, s.name), h('span', { class: 'old' }, same ? 'Keeps its name' : h('s', {}, s.old))),
    h('div', { class: 'why' }, s.edited ? 'Edited by you' : s.why, s.source === 'ai' && !s.edited && '. Named by local AI'),
    h('div', { class: 'acts' },
      h('button', { class: 'link', onclick: guard(() => post('file/open', { id: s.id })) }, 'Open'),
      s.kind === 'sort' && h('button', { class: 'link', onclick: () => { editing = s.id; drawTidy(); $('#ename').focus(); } }, 'Edit'),
      h('button', { class: 'link', onclick: () => skip(s) }, 'Skip')));
}
function editForm(s) {
  const dot = s.name.lastIndexOf('.'), base = dot > 0 ? s.name.slice(0, dot) : s.name;
  const name = h('input', { id: 'ename', value: base, maxlength: 140 }), folder = h('input', { value: s.folder === 'Unsorted' ? '' : s.folder, list: 'shelves', placeholder: 'Finance/Bills' });
  const stop = () => { editing = 0; drawTidy(); };
  return h('form', { class: 'edit', onkeydown: e => { if (e.key === 'Escape') stop(); }, onsubmit: guard(async e => {
    e.preventDefault();
    const r = await post('edit', { id: s.id, name: name.value, folder: folder.value });
    Object.assign(s, { name: r.name, folder: r.folder, edited: true });
    picked.set(s.id, true); stop();
  }) },
    h('label', {}, 'Name', name), h('label', {}, 'Folder in your library', folder),
    h('button', { class: 'btn' }, 'Save'), h('button', { class: 'btn', type: 'button', onclick: stop }, 'Cancel'));
}
const skip = guard(async s => {
  await post('skip', { ids: [s.id], on: true });
  list = list.filter(x => x.id !== s.id); drawTidy();
  toast(`${s.old} stays where it is.`, 'Bring it back', guard(async () => { await post('skip', { ids: [s.id], on: false }); await tidy(); }));
});
const scan = guard(async () => { await post('scan'); status.busy = true; state(); });
const apply = guard(async ids => {
  const b = $('.go .btn'); b.disabled = true; b.textContent = 'Moving…';
  const r = await post('apply', { ids });
  picked.clear(); await refresh();
  if (r.failed.length) toast(`Moved ${files(r.done)}. ${files(r.failed.length)} stayed put: ${r.failed[0]}`, r.done && 'Undo', () => undo(r.batch));
  else toast(`Moved ${files(r.done)}.`, 'Undo', () => undo(r.batch));
});
const undo = guard(async id => {
  const r = await post('undo', { id });
  await refresh();
  toast(r.failed.length ? `Put back ${files(r.done)}. ${files(r.failed.length)} could not go back: ${r.failed[0]}` : `Put back ${files(r.done)} with the old names.`);
});
async function refresh() { status = await get('status'); state(); tabs(); await render(); }

async function welcome() {
  const b = await get('browse');
  show(h('div', { class: 'start' }, h('h2', {}, 'Which folder gets messy?'),
    h('p', { class: 'lead' }, 'Pick one to start. Beeruva reads it and suggests names and folders. It moves nothing until you agree, and your files never leave this computer.'),
    h('div', { class: 'cabinet' }, ...b.dirs.filter(d => !/^([A-Z]:\\|\/)$/.test(d.name)).slice(0, 6).map(d =>
      h('button', { onclick: guard(async () => { await post('folders/add', { path: d.path }); await refresh(); }) }, h('span', { class: 'plate' }, d.name)))),
    h('button', { class: 'btn', onclick: () => choose('Pick a folder to tidy', guard(async p => { await post('folders/add', { path: p }); await refresh(); })) }, 'Pick another folder')));
}

/* ---------- find ---------- */
let findSeq = 0;
async function find() {
  const n = ++findSeq, q = query.trim();
  const [all, r] = await Promise.all([q ? [] : get('shelves'), get(`search?q=${encodeURIComponent(q)}&folder=${encodeURIComponent(shelf)}`)]);
  if (n !== findSeq || view !== 'find') return;
  const count = r.length === 80 ? 'First 80 files' : files(r.length);
  if (!q && !shelf) {
    return show(h('h2', {}, 'Find'),
      h('p', { class: 'lead' }, 'Type in the box at the top. Beeruva looks at names, folders and the text inside files. You can say things like “payslip last month” or “photo march”.'),
      cabinet(all, ''), r.length > 0 && h('h3', {}, 'Newest files'), hits(r.slice(0, 12)));
  }
  show(h('h2', {}, shelf ? label(shelf) : 'Find'),
    shelf && h('p', { class: 'lead' }, h('button', { class: 'link', onclick: () => { shelf = shelf.includes('/') ? shelf.slice(0, shelf.lastIndexOf('/')) : ''; render(); } }, 'Back')),
    cabinet(all, shelf),
    h('p', { class: 'lead' }, r.length ? count : 'No file matches. Try fewer words, or a word from inside the file.'),
    hits(r));
}
function cabinet(all, at) { // one tile per folder directly inside "at"
  const sum = new Map(), pre = at ? at + '/' : '';
  for (const x of all) {
    if (!x.folder.startsWith(pre) || x.folder === at) continue;
    const k = pre + x.folder.slice(pre.length).split('/')[0];
    sum.set(k, (sum.get(k) || 0) + x.files);
  }
  return sum.size > 0 && h('div', { class: 'cabinet' }, ...[...sum].map(([k, c]) =>
    h('button', { onclick: () => { shelf = k; render(); } }, h('span', { class: 'plate' }, k.slice(pre.length)), h('span', { class: 'small' }, files(c)))));
}
function hits(r) {
  return h('ul', { class: 'hits' }, ...r.map(f => h('li', {},
    h('div', {}, h('button', { class: 'name', onclick: guard(() => post('file/open', { id: f.id })) }, f.name),
      h('div', { class: 'small soft' }, f.lib ? label(f.folder) : 'Not sorted yet, in ' + f.folder)),
    h('div', { class: 'side' }, h('div', {}, `${day(f.at)}, ${size(f.size)}`), h('button', { class: 'link', onclick: guard(() => post('file/reveal', { id: f.id })) }, 'Show in folder')),
    f.bit && h('p', { class: 'bit' }, ...marks(f.bit)))));
}
const marks = t => t.split('\x01').flatMap((p, i) => { if (!i) return [p]; const [a, b] = p.split('\x02'); return [h('mark', {}, a), b || '']; });

let typing;
$('#q').addEventListener('input', e => {
  clearTimeout(typing);
  typing = setTimeout(() => { query = e.target.value; $('#toast').hidden = true; if (view !== 'find') { view = 'find'; shelf = ''; tabs(); } render(); }, 160);
});
$('#find').addEventListener('submit', e => { e.preventDefault(); clearTimeout(typing); query = $('#q').value; view = 'find'; tabs(); render(); });
addEventListener('keydown', e => { if (e.key === '/' && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) { e.preventDefault(); $('#q').focus(); } });

/* ---------- history ---------- */
async function past() {
  const b = await get('history');
  show(h('h2', {}, 'History'), h('p', { class: 'lead' }, b.length ? 'Undo puts files back in their old place with their old names.' : 'Nothing has been moved yet. Every move you make is listed here and can be undone.'),
    ...b.map(x => {
      const left = x.moved - x.back;
      return h('section', { class: 'past' }, h('header', {},
        h('div', {}, h('h3', {}, `${files(x.moved)} moved`), h('p', { class: 'small soft' }, new Date(x.at * 1000).toLocaleString('en-IN', { dateStyle: 'medium', timeStyle: 'short' }) + (x.back ? `, ${left ? x.back + ' put back' : 'all put back'}` : ''))),
        left > 0 && h('button', { class: 'btn', onclick: () => undo(x.id) }, 'Undo')),
        h('details', {}, h('summary', {}, 'See the files'), h('ul', {}, ...x.items.map(m => h('li', {}, h('strong', {}, m.to), h('div', { class: 'soft' }, 'Was ' + m.from), m.note && h('div', { class: 'soft' }, 'Not moved: ' + m.note))))));
    }));
}

/* ---------- settings ---------- */
async function settings() {
  const [s, m] = await Promise.all([get('settings'), get('models')]);
  if (view !== 'settings') return;
  const save = o => guard(async () => { await post('settings', { settings: o }); toast('Saved.'); })();
  const part = (title, ...kids) => h('section', { class: 'set' }, h('h3', {}, title), h('div', {}, ...kids));
  const radio = (v, t) => h('label', { class: 'opt' }, h('input', { type: 'radio', name: 'rename', checked: s.rename === v, onchange: () => save({ rename: v }) }), h('span', {}, t));
  const rules = h('textarea', { rows: 4, value: s.rules, placeholder: 'ShipGlobal = Work/ShipGlobal\nschool fees = Education/Fees', spellcheck: 'false' });
  show(h('h2', {}, 'Settings'), h('p', { class: 'lead' }, 'Everything here stays on this computer.'),
    part('Folders to tidy',
      h('ul', { class: 'watch' }, ...s.folders.map(f => h('li', {}, h('span', { class: 'p' }, f.path),
        h('label', { class: 'opt small' }, h('input', { type: 'checkbox', checked: f.deep, onchange: guard(async e => { await post('folders/deep', { id: f.id, on: e.target.checked }); }) }), 'Sort subfolders too'),
        h('button', { class: 'link', onclick: guard(async () => { await post('folders/remove', { id: f.id }); await refresh(); }) }, 'Stop')))),
      h('button', { class: 'btn', onclick: () => choose('Pick a folder to tidy', guard(async p => { await post('folders/add', { path: p }); await refresh(); })) }, 'Add a folder'),
      h('p', { class: 'small soft' }, 'Subfolders are always included in search. Code projects and installed programs are left alone.')),
    part('Library',
      h('p', {}, h('strong', {}, s.library)), s.cloudy && h('p', { class: 'note small' }, 'This folder looks like it is copied to the internet by OneDrive or a similar app. Pick a folder outside it to keep your files only on this computer.'),
      h('button', { class: 'btn', onclick: () => choose('Pick where sorted files go', guard(async p => { await post('settings', { settings: { library: p } }); await refresh(); })) }, 'Change'),
      h('p', { class: 'small soft' }, 'Sorted files go here. Changing it does not move files that are already sorted.')),
    part('Names', radio('unclear', 'Rename only unclear names, such as “scan0042”'), radio('all', 'Rename every document Beeruva recognises'), radio('never', 'Never rename, only sort')),
    part('Your own rules', h('label', { class: 'field' }, 'One per line: a word in the file = the folder it belongs in', rules), h('button', { class: 'btn', onclick: () => save({ rules: rules.value }) }, 'Save rules')),
    part('Local AI',
      h('label', { class: 'field' }, 'Writes better names for unusual documents', h('select', { onchange: e => save({ ai: e.target.value }) },
        h('option', { value: '' }, 'Off (built-in rules only)'), ...m.models.map(x => h('option', { value: x.id, selected: x.id === s.ai }, `${x.name}, ${size(x.mb * 1e6)}`)))),
      !m.models.length && h('p', { class: 'small soft' }, 'No AI model was found on this computer. Beeruva works fine without one. To add one, run setup-ai.ps1 or install Ollama, then come back here.'),
      s.ai && h('button', { class: 'btn', onclick: guard(async () => { await post('ainow'); toast('The local AI is working through your unclear files.'); }) }, 'Name unclear files now'),
      h('p', { class: 'small soft' }, `It loads only when needed and closes itself after. Free memory now: ${size(m.free * 1048576)}.`)),
    part('This computer',
      s.canAutostart && h('label', { class: 'opt' }, h('input', { type: 'checkbox', checked: s.autostart, onchange: e => save({ autostart: e.target.checked ? '1' : '0' }) }), h('span', {}, 'Start quietly when I sign in to Windows')),
      h('button', { class: 'btn', onclick: guard(async () => { await post('quit'); show(h('h2', {}, 'Beeruva has stopped'), h('p', { class: 'lead' }, 'You can close this window. Open Beeruva again from its icon.')); $('#tabs').replaceChildren(); }) }, 'Quit Beeruva'),
      h('p', { class: 'small soft' }, `Version ${s.version}. Its index is in ${s.data}.`)));
}

/* ---------- folder picker ---------- */
async function choose(title, fn) {
  const d = $('#picker');
  const load = guard(async path => {
    const b = await get('browse?path=' + encodeURIComponent(path));
    d.replaceChildren(h('div', { class: 'dlg' },
      h('header', {}, h('h3', { id: 'pickTitle' }, title), h('p', { class: 'small soft' }, b.path || 'Your folders and drives')),
      h('ul', {}, b.path && h('li', {}, h('button', { onclick: () => load(b.parent) }, 'Up one level')),
        ...b.dirs.map(x => h('li', {}, h('button', { onclick: () => load(x.path) }, x.name))),
        !b.dirs.length && h('li', {}, h('p', { class: 'soft', style: null }, b.error || 'No folders inside this one.'))),
      h('footer', {}, h('button', { class: 'btn', onclick: () => d.close() }, 'Cancel'),
        h('button', { class: 'btn main', disabled: !b.path, onclick: () => { d.close(); fn(b.path); } }, 'Use this folder'))));
  });
  await load('');
  if (!d.open) d.showModal();
}

(async () => {
  try {
    status = await get('status'); seenLast = status.last;
    state(); tabs(); await render();
    const s = await get('shelves');
    const base = ['Identity', 'Certificates', 'Finance/Bank Statements', 'Finance/Bills', 'Finance/Invoices', 'Finance/Salary', 'Finance/Tax', 'Finance/Insurance', 'Finance/Loans', 'Work/Letters', 'Work/Meetings', 'Resumes', 'Education/Marks', 'Education/Exams', 'Education/Notes', 'Medical', 'Travel', 'Legal', 'Property', 'Vehicle', 'Personal/Letters', 'Personal/Notes'];
    $('#shelves').append(...[...new Set([...s.map(x => x.folder), ...base])].sort().map(f => h('option', { value: f })));
  } catch (e) { show(h('p', { class: 'lead' }, e.message)); }
  setTimeout(poll, 700);
})();
