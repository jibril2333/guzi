'use strict';

const KINDS = {
  official: '官方周边',
  popup: '快闪店',
  collab: '联动',
  prize: '景品',
  kuji: '抽赏',
  cafe: '餐饮联动',
  ticket: '预售特典',
  novelty: '入场特典',
  music: '音像',
  shop: '发售',
  goods: '周边',
};

// Themes by where they stand against today; PHASES[0] is shown first.
const PHASES = {
  current: ['未结束', p => p.key !== 'ended'],
  open: ['进行中', p => p.key === 'open'],
  closing: ['即将截止', p => p.key === 'open' && p.left <= CLOSING_DAYS],
  ended: ['已结束', p => p.key === 'ended'],
};
const CLOSING_DAYS = 14;

const $ = (sel, root = document) => root.querySelector(sel);
const app = $('#app');

const state = {
  watches: [],
  themes: [],
  watch: localGet('guzi.watch') || '',
  character: '', // of the watch chosen
  kind: '',
  phase: 'current',
  hideSeen: localGet('guzi.hideSeen') === '1',
  purchases: new Map(), // by theme and item, as key() puts them
  lastVisit: 0,
};

function localGet(k) { try { return localStorage.getItem(k); } catch { return null; } }
function localSet(k, v) { try { localStorage.setItem(k, v); } catch { /* private mode */ } }

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
const img = f => '/img/' + encodeURIComponent(f);
// Sizes are those of internal/thumb: cover, tile, mini, hero.
const thumb = (size, f) => `/thumb/${size}/` + encodeURIComponent(f);

function fmtDate(iso) { return iso ? iso.replaceAll('-', '.') : ''; }
function dayOf(unix) {
  const d = new Date(unix * 1000);
  return `${d.getFullYear()}.${String(d.getMonth() + 1).padStart(2, '0')}.${String(d.getDate()).padStart(2, '0')}`;
}
function themeDate(t) { return t.announced ? fmtDate(t.announced) : dayOf(t.firstSeen); }
// Announcements give their dates in Japanese time.
const today = () => new Date().toLocaleDateString('sv-SE', { timeZone: 'Asia/Tokyo' });
function phaseOf(t, now = today()) {
  if (t.ends && t.ends < now) return { key: 'ended', text: '已结束' };
  if (t.starts && t.starts > now) return { key: 'upcoming', text: `${fmtDate(t.starts)} 开始` };
  if (t.ends) {
    const left = Math.round((Date.parse(t.ends) - Date.parse(now)) / 864e5);
    return { key: 'open', left, text: `剩余 ${left} 天` };
  }
  return { key: '', text: '' };
}
function phaseTag(p) {
  if (!p.text) return '';
  return `<span class="phase ${PHASES.closing[1](p) ? 'closing' : p.key}">${p.text}</span>`;
}
const watchName = w => w ? (w.nameZh || w.name) : '';
// A work followed for one character is that character.
const soleCharacter = w => w && w.charactersOnly && w.characters.length === 1;

async function getJSON(url, opts) {
  const r = await fetch(url, opts);
  if (!r.ok) throw new Error(r.status + ' ' + url);
  return r.json();
}

// --- top bar ---

function renderWatches() {
  const nav = $('#watches');
  if (state.watches.length < 2) { nav.innerHTML = ''; return; }
  const chips = [{ id: '', name: '全部' }, ...state.watches];
  nav.innerHTML = chips.map(w =>
    `<button class="chip" type="button" data-watch="${esc(w.id)}" aria-pressed="${state.watch === w.id}">${esc(w.id ? watchName(w) : w.name)}</button>`
  ).join('');
  // Rebuilding the row resets its scroll position; bring the choice back.
  const on = $('[aria-pressed="true"]', nav);
  if (on) nav.scrollLeft = on.offsetLeft - nav.offsetLeft - (nav.clientWidth - on.offsetWidth) / 2;
}

$('#watches').addEventListener('click', e => {
  const b = e.target.closest('[data-watch]');
  if (!b) return;
  state.watch = b.dataset.watch;
  state.character = '';
  state.kind = '';
  localSet('guzi.watch', state.watch);
  renderWatches();
  if (onList()) renderList();
  else if (pageOf(at) === 'calendar') renderCalendar();
  else if (pageOf(at) === 'search') {
    found.drawn = BATCH;
    if (found.view) showFound();
    window.scrollTo(0, 0);
  } else location.hash = '#/';
});

function setSync(st) {
  const btn = $('#refresh');
  btn.classList.toggle('spinning', st.running);
  btn.disabled = st.running;
  const t = st.lastRun ? new Date(st.lastRun * 1000) : null;
  $('#syncTime').textContent = t
    ? `更新于 ${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')} ${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`
    : '';
}

let polling = null;
async function pollStatus() {
  const st = await getJSON('/api/status');
  setSync(st);
  if (st.running) {
    polling = setTimeout(pollStatus, 2000);
  } else if (polling !== null) {
    polling = null;
    await loadThemes();
    if (onList() || at.startsWith('#/t/')) route();
  }
}

$('#refresh').addEventListener('click', async () => {
  setSync({ ...(await getJSON('/api/refresh', { method: 'POST' })), running: true });
  polling = setTimeout(pollStatus, 1500);
});

// --- list ---

const onList = () => !/^#\/(t\/|settings|favorites|purchases|search|calendar)/.test(location.hash);

function visibleThemes() {
  return state.themes.filter(t => !state.watch || t.watchId === state.watch);
}

const pageLinks = $('.topbar .pages').outerHTML;

// Cards are drawn a batch at a time, the next one well before the last card
// comes into view. The number drawn is kept, so that the list is as long as it
// was when it is drawn again.
const BATCH = 60;
let drawn = BATCH;
let shown = []; // the themes listed
let ahead = null;
function grow(list, total, html, note) {
  ahead?.disconnect();
  const n = list.children.length;
  if (!n || n >= total) return;
  ahead = new IntersectionObserver(entries => {
    if (!entries.at(-1).isIntersecting) return;
    list.insertAdjacentHTML('beforeend', html(n, n + BATCH));
    note(n + BATCH);
    grow(list, total, html, note);
  }, { rootMargin: '0px 0px 3000px' });
  ahead.observe(list.lastElementChild);
}
const drawAhead = () => grow($('.grid', app), shown.length, cards, n => { drawn = Math.max(drawn, n); });

function cards(from, to) {
  const work = t => state.watch || state.watches.length < 2 ? '' : watchName(state.watches.find(w => w.id === t.watchId));
  return shown.slice(from, to).map(t => card(t, work(t))).join('');
}

// listing gives the themes chosen, and the rows of filters above them.
function listing() {
  const now = today();
  const watch = state.watches.find(w => w.id === state.watch);
  const cast = watch && !soleCharacter(watch) ? watch.characters : [];
  if (!cast.some(c => c.id === state.character)) state.character = '';
  const names = c => x => !c || x.t.characters.includes(c);
  const everything = visibleThemes().map(t => ({ t, p: phaseOf(t, now) }));
  const ofWork = everything.filter(x => !(state.hideSeen && x.t.seen));
  const inWatch = ofWork.filter(names(state.character));
  const chips = (row, data, on, list) => `<div class="filters ${row}">${list.map(([k, label, n]) =>
    `<button class="chip" type="button" data-${data}="${esc(k)}" aria-pressed="${on === k}">${esc(label)}<span class="n">${n}</span></button>`
  ).join('')}</div>`;
  const inPhaseOfWork = ofWork.filter(x => PHASES[state.phase][1](x.p));
  const characters = cast.length
    ? chips('cast', 'character', state.character, [{ id: '', nameZh: '全部' }, ...cast].map(c => [c.id, c.nameZh, inPhaseOfWork.filter(names(c.id)).length]))
    : '';
  const tabs = seen => `<div class="phases">${Object.entries(PHASES).map(([k, [label, test]]) =>
    `<button type="button" data-phase="${k}" aria-pressed="${state.phase === k}">${label}<span class="n">${inWatch.filter(x => test(x.p)).length}</span></button>`
  ).join('')}${seenTools(seen)}${pageLinks}</div>`;
  const inPhase = inWatch.filter(x => PHASES[state.phase][1](x.p));
  if (state.phase === 'closing') inPhase.sort((a, b) => a.p.left - b.p.left);
  const all = inPhase.map(x => x.t);
  const counts = {};
  for (const t of all) counts[t.kind] = (counts[t.kind] || 0) + 1;
  const kinds = Object.keys(KINDS).filter(k => counts[k]);
  if (state.kind && !counts[state.kind]) state.kind = '';
  const ofKind = t => !state.kind || t.kind === state.kind;
  const seen = everything.filter(x => x.t.seen && names(state.character)(x) && PHASES[state.phase][1](x.p) && ofKind(x.t)).length;

  const filters = characters + tabs(seen) + (kinds.length > 1
    ? chips('kinds', 'kind', state.kind, [['', '全部', all.length], ...kinds.map(k => [k, KINDS[k], counts[k]])])
    : '');
  return { filters, themes: all.filter(ofKind) };
}

// seenTools are the button that hides what was seen and the one that marks all
// that is listed. Where the row is too narrow for both, they are a menu.
function seenTools(seen) {
  const icon = state.hideSeen ? eyeOffIcon : eyeIcon;
  const n = `<span class="n">${seen}</span>`;
  return `<button class="chip hide seen-more" type="button" popovertarget="seenTools" aria-label="看过" title="看过" aria-pressed="${state.hideSeen}">${icon}${n}</button>
    <div class="seen-tools" id="seenTools" popover>
      <button class="chip hide" type="button" data-hide aria-pressed="${state.hideSeen}">${icon}<span class="label">隐藏看过</span>${n}</button>
      <button class="chip hide" type="button" data-all-seen>${checksIcon}<span class="label">全部标为看过</span></button>
    </div>`;
}

app.addEventListener('toggle', e => {
  if (e.target.id !== 'seenTools' || e.newState !== 'open') return;
  const from = $('.seen-more', app).getBoundingClientRect();
  e.target.style.top = `${from.bottom + 8}px`;
  e.target.style.right = `${document.documentElement.clientWidth - from.right}px`;
}, true);

// Marks what is listed. It may be a lot, so it can be taken back for a while.
app.addEventListener('click', async e => {
  const b = e.target.closest('[data-all-seen]');
  if (!b || b.disabled) return;
  const themes = shown.filter(t => !t.seen);
  if (!themes.length) return $('#seenTools').hidePopover?.();
  const mark = async on => {
    await sendJSON('PUT', '/api/seen', { themeIds: themes.map(t => t.id), on });
    for (const old of themes) {
      const t = state.themes.find(x => x.id === old.id); // read again in the meantime
      if (t) t.seen = on;
    }
    if (onList()) renderList();
  };
  b.disabled = true;
  try {
    await mark(true);
    window.scrollTo(0, 0);
    toast(`${themes.length} 个主题已标为看过`, '撤销', () => mark(false));
  } catch {
    b.disabled = false;
    toast('标记失败');
  }
});

// toast tells what was done for some seconds, with a way to undo it.
let toastOver = 0;
function toast(text, action, act) {
  const el = $('#toast');
  clearTimeout(toastOver);
  el.innerHTML = `<span>${esc(text)}</span>${action ? `<button type="button">${esc(action)}</button>` : ''}`;
  el.hidden = false;
  const close = () => { el.hidden = true; };
  if (action) {
    $('button', el).onclick = async () => {
      close();
      try { await act(); } catch { toast(`${action}失败`); }
    };
  }
  toastOver = setTimeout(close, action ? 10_000 : 4_000);
}

function renderList() {
  ahead?.disconnect();
  document.title = '谷子';
  const { filters, themes } = listing();
  shown = themes;
  keepRows(() => {
    app.innerHTML = filters + (shown.length ? `<div class="grid">${cards(0, drawn)}</div>` : '<p class="empty">暂无主题</p>');
  });
  if (shown.length) drawAhead();
}

// keepRows leaves the rows of filters scrolled as they were while draw makes them anew.
function keepRows(draw) {
  const scrolled = ['.cast', '.kinds'].map(row => [row, $(row, app)?.scrollLeft || 0]);
  draw();
  for (const [row, x] of scrolled) if ($(row, app)) $(row, app).scrollLeft = x;
}

// afterSeen brings the list up to date with a theme marked in it. The other
// cards stay as they are, so nothing flickers under the finger.
async function afterSeen(cell, on) {
  const leaves = on && state.hideSeen;
  if (leaves) {
    cell.classList.add('leaving');
    await new Promise(done => setTimeout(done, 160));
  }
  if (!onList() || !cell.isConnected) return;
  const before = shown.length;
  const { filters, themes } = listing();
  if (!themes.length || themes.length !== before - leaves) return renderList();
  shown = themes;
  const grid = $('.grid', app);
  keepRows(() => {
    while (app.firstElementChild !== grid) app.firstElementChild.remove();
    grid.insertAdjacentHTML('beforebegin', filters);
  });
  if (!leaves) return cell.classList.toggle('seen', on);
  cell.remove();
  drawAhead();
}

// card shows a theme; work is the name of its work, where it says more than
// the page does.
function card(t, work) {
  const isNew = state.lastVisit && t.firstSeen > state.lastVisit;
  const thumbs = (t.thumbs || []).slice(0, t.itemCount > 4 ? 3 : 4);
  const more = t.itemCount - thumbs.length;
  const cover = t.cover
    ? `<img src="${thumb('cover', t.cover)}" alt="" loading="lazy">`
    : '';
  return `<div class="cell${t.seen ? ' seen' : ''}"><a class="card" href="#/t/${t.id}">
    <div class="cover">${cover}
      <span class="kind ${esc(t.kind)}">${KINDS[t.kind] || KINDS.goods}</span>
      ${isNew ? '<span class="dot" aria-label="新"></span>' : ''}
      ${phaseTag(phaseOf(t))}
    </div>
    ${thumbs.length ? `<div class="thumbs">${thumbs.map(f => `<img src="${thumb('mini', f)}" alt="" loading="lazy">`).join('')}${thumbs.length && more > 0 ? `<span class="more">+${more}</span>` : ''}</div>` : ''}
    <div class="card-body">
      ${work ? `<div class="card-work">${esc(work)}</div>` : ''}
      <h3 class="card-title">${esc(t.title)}</h3>
      <div class="card-meta">
        <span>${themeDate(t)}</span>
        ${t.period ? `<span class="period">${esc(t.period)}</span>` : ''}
        <span class="count">${t.itemCount} 件</span>
      </div>
    </div>
  </a><div class="over">${seenButton(t.id, t.seen)}${favButton(t.id, t.favorite)}</div></div>`;
}

// --- favorites ---

const starIcon = $('.topbar .pages [href="#/favorites"] svg').outerHTML;
const eye = more => `<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M2.6 12S6 5.6 12 5.6 21.4 12 21.4 12 18 18.4 12 18.4 2.6 12 2.6 12z" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/><circle cx="12" cy="12" r="2.9"/>${more}</svg>`;
const eyeIcon = eye('');
const checksIcon = '<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M2.8 12.6l4.4 4.4 9-10M11.6 16.4l.8.6 9-10" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const eyeOffIcon = eye('<path d="M4.5 4.5l15 15" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>');

// Marks a theme, or the item of that name in it.
function favButton(themeId, on, item = '') {
  return `<button class="fav" type="button" data-fav="${themeId}" data-name="${esc(item)}" aria-label="收藏" title="收藏" aria-pressed="${!!on}">${starIcon}</button>`;
}

// itemMarks are the buttons at the end of the row of an item.
function itemMarks(themeId, it, favorite) {
  return favButton(themeId, favorite, it.name) + bagButton(themeId, it);
}

app.addEventListener('click', async e => {
  const b = e.target.closest('[data-fav]');
  if (!b || b.disabled) return;
  const on = b.getAttribute('aria-pressed') !== 'true';
  const show = v => { b.setAttribute('aria-pressed', v); countMarks(); };
  show(on);
  b.disabled = true;
  try {
    await sendJSON('PUT', '/api/favorites', { themeId: +b.dataset.fav, item: b.dataset.name, on });
    const t = !b.dataset.name && state.themes.find(x => x.id === +b.dataset.fav);
    if (t) t.favorite = on;
  } catch {
    show(!on);
  }
  b.disabled = false;
});

function seenButton(themeId, on) {
  return `<button class="eye" type="button" data-seen="${themeId}" aria-label="看过" title="看过" aria-pressed="${!!on}">${eyeIcon}</button>`;
}

app.addEventListener('click', async e => {
  const b = e.target.closest('[data-seen]');
  if (!b || b.disabled) return;
  const on = b.getAttribute('aria-pressed') !== 'true';
  b.setAttribute('aria-pressed', on);
  b.disabled = true;
  try {
    await sendJSON('PUT', '/api/seen', { themeId: +b.dataset.seen, on });
    const t = state.themes.find(x => x.id === +b.dataset.seen);
    if (t) t.seen = on;
    if (onList()) await afterSeen(b.closest('.cell'), on);
  } catch {
    b.setAttribute('aria-pressed', !on);
  }
  b.disabled = false;
});

// What is unmarked on the favorites page stays there until the page is left,
// so a slip can be undone.
function countMarks() {
  for (const n of app.querySelectorAll('[data-marks]')) {
    n.textContent = `${n.closest('.section').querySelectorAll('.fav[aria-pressed="true"]').length} ${n.dataset.marks}`;
  }
}

// What is marked and what is bought are two sides of one page.
const twins = on => `<h1 class="twins">${[['#/favorites', '收藏'], ['#/purchases', '购买']].map(([to, name]) =>
  to === on ? `<span>${name}</span>` : `<a href="${to}">${name}</a>`).join('')}</h1>`;
const themeLink = it => `<a href="#/t/${it.themeId}">${esc(it.themeTitle)}</a>`;

async function renderFavorites() {
  document.title = '收藏 · 谷子';
  const v = await getJSON('/api/favorites');
  if (location.hash !== '#/favorites') return;
  const section = (title, unit, body) => `<section class="section"><h2>${title}<span class="n" data-marks="${unit}"></span></h2>${body}</section>`;
  app.innerHTML = `
    <a class="back" href="#/">${backIcon}返回</a>
    <div class="favorites">
      ${twins('#/favorites')}
      ${v.themes.length ? section('主题', '个', `<div class="grid">${v.themes.map(t => card(t, v.works[t.watchId])).join('')}</div>`) : ''}
      ${v.items.length ? section('品项', '件', itemTable(v.items, '主题', themeLink, it => itemMarks(it.themeId, it, true))) : ''}
      ${v.themes.length || v.items.length ? '' : '<p class="empty">暂无收藏</p>'}
    </div>`;
  countMarks();
  showBought();
  app.onclick = e => { openItem(e, v.items); }; // returning false would stop links
}

// --- purchases ---

const bagIcon = '<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M5.4 8.4h13.2l1 10a1.8 1.8 0 0 1-1.8 2H6.2a1.8 1.8 0 0 1-1.8-2z" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/><path d="M8.6 11V7a3.4 3.4 0 0 1 6.8 0v4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>';
const STATES = { want: '想买', ordered: '已下单', arrived: '已到货' };
const key = (themeId, name) => `${themeId}\n${name}`;
const yen = n => `¥${n.toLocaleString('en-US')}`;

function bagButton(themeId, it) {
  return `<button class="bag" type="button" data-buy="${themeId}" data-name="${esc(it.name)}" data-yen="${it.yen ?? ''}" aria-label="购买" title="购买" aria-pressed="${state.purchases.has(key(themeId, it.name))}">${bagIcon}</button>`;
}

async function loadPurchases() {
  const v = await getJSON('/api/purchases');
  state.purchases = new Map(v.items.map(p => [key(p.themeId, p.name), p]));
  return v;
}

// showBought puts the state of what is bought beside the items on the page.
function showBought() {
  for (const b of app.querySelectorAll('.bag')) {
    const p = state.purchases.get(key(b.dataset.buy, b.dataset.name));
    b.setAttribute('aria-pressed', !!p);
    const at = b.closest('tr').querySelector('.bought');
    if (at) at.innerHTML = p ? `<span class="state ${p.state}">${STATES[p.state]}${p.count > 1 ? ` × ${p.count}` : ''}</span>` : '';
  }
}

app.addEventListener('click', e => {
  const b = e.target.closest('[data-buy]');
  if (b) openBuy(+b.dataset.buy, b.dataset.name, b.closest('tr').querySelector('.zh').textContent, b.dataset.yen);
});

const buy = $('#buy');
function openBuy(themeId, name, nameZh, price) {
  const p = state.purchases.get(key(themeId, name));
  const v = p || { state: 'want', yen: price, count: 1, day: '' };
  buy.innerHTML = `<form method="dialog" novalidate>
    <h2>${esc(name)}</h2>
    ${nameZh ? `<p class="zh">${esc(nameZh)}</p>` : ''}
    <div class="segments">${Object.entries(STATES).map(([k, label]) =>
      `<label><input type="radio" name="state" value="${k}"${k === v.state ? ' checked' : ''}><span>${label}</span></label>`).join('')}</div>
    <label class="field"><span>单价（円）</span><input name="yen" type="number" inputmode="numeric" min="0" step="1" value="${v.yen ?? ''}"></label>
    <label class="field"><span>数量</span><input name="count" type="number" inputmode="numeric" min="1" max="999" step="1" value="${v.count}"></label>
    <label class="field day"><span>下单日期</span><input name="day" type="date" value="${v.day || today()}"></label>
    <p class="note bad" role="status"></p>
    <div class="actions">
      <button class="btn primary" type="submit" value="save">保存</button>
      <button class="btn" type="button" data-close>取消</button>
      ${p ? '<button class="btn drop" type="submit" value="drop">移除</button>' : ''}
    </div>
  </form>`;
  const form = $('form', buy);
  const f = form.elements;
  const dayOrNot = () => { $('.day', buy).hidden = f.state.value === 'want'; };
  dayOrNot();
  form.onchange = dayOrNot;
  form.onsubmit = async e => {
    e.preventDefault();
    const body = { themeId, item: name, state: '' };
    if (e.submitter?.value !== 'drop') {
      Object.assign(body, { state: f.state.value, yen: f.yen.value === '' ? null : Math.round(+f.yen.value), count: Math.round(+f.count.value), day: f.day.value });
    }
    const buttons = form.querySelectorAll('.btn');
    for (const b of buttons) b.disabled = true;
    try {
      await sendJSON('PUT', '/api/purchases', body);
      await loadPurchases();
      buy.close();
      if (location.hash === '#/purchases') renderPurchases();
      else showBought();
    } catch (err) {
      $('.note', buy).textContent = err.message;
      for (const b of buttons) b.disabled = false;
    }
  };
  buy.showModal();
}
buy.addEventListener('click', e => { if (e.target === buy || e.target.closest('[data-close]')) buy.close(); });

async function renderPurchases() {
  document.title = '购买 · 谷子';
  const v = await loadPurchases();
  if (location.hash !== '#/purchases') return;
  const sum = list => list.reduce((n, p) => n + (p.yen ?? 0) * p.count, 0);
  const pieces = list => list.reduce((n, p) => n + p.count, 0);
  const items = Object.keys(STATES).flatMap(k => v.items.filter(p => p.state === k));
  for (const p of items) {
    p.amount = `<span class="amount">${p.yen == null ? '¥ —' : yen(p.yen)}${p.count > 1 ? ` × ${p.count}` : ''}</span>${p.day ? `<span class="on">${fmtDate(p.day)}</span>` : ''}`;
  }
  const most = Math.max(1, ...v.months.map(m => m.yen));
  const section = k => {
    const list = items.filter(p => p.state === k);
    if (!list.length) return '';
    return `<section class="section"><h2>${STATES[k]}<span class="n">${pieces(list)} 件</span><span class="n">${yen(sum(list))}</span></h2>
      ${itemTable(items, '主题', themeLink, it => bagButton(it.themeId, it), items.indexOf(list[0]), items.indexOf(list[0]) + list.length)}</section>`;
  };
  app.innerHTML = `
    <a class="back" href="#/">${backIcon}返回</a>
    <div class="favorites">
      ${twins('#/purchases')}
      ${v.months.length ? `<section class="section spent"><h2>花费<span class="n">${yen(v.months.reduce((n, m) => n + m.yen, 0))}</span></h2>
        <table>${v.months.map(m => `<tr><th>${m.month.replace('-', '.')}</th>
          <td class="bar"><i style="width:${m.yen / most * 100}%"></i></td><td>${m.count} 件</td><td class="sum">${yen(m.yen)}</td></tr>`).join('')}</table></section>` : ''}
      ${Object.keys(STATES).map(section).join('')}
      ${items.length ? '' : '<p class="empty">暂无购买记录</p>'}
    </div>`;
  app.onclick = e => { openItem(e, items); };
}

// --- search ---

const found = { q: '', view: null, part: '', drawn: BATCH };
let asked = 0;

function renderSearch(q, back) {
  document.title = '搜索 · 谷子';
  app.innerHTML = `
    <a class="back" href="#/">${backIcon}返回</a>
    <label class="searchbar">${$('.topbar .pages [href="#/search"] svg').outerHTML}<input type="search" enterkeyhint="search" aria-label="搜索" placeholder="搜索主题、品项" autocomplete="off" autocapitalize="off" spellcheck="false" value="${esc(q)}"></label>
    <div class="results"></div>`;
  const input = $('.searchbar input', app);
  if (back && q === found.q && found.view) showFound();
  else if (q) lookFor(q);
  if (!back) input.focus({ preventScroll: true });
  let typing = 0;
  const go = () => {
    const now = input.value.trim();
    if (now === found.q && found.view) return;
    at = now ? `#/search/${encodeURIComponent(now)}` : '#/search';
    backTo = at;
    history.replaceState(null, '', at);
    lookFor(now);
  };
  input.oninput = e => {
    clearTimeout(typing);
    if (!e.isComposing) typing = setTimeout(go, 250);
  };
  input.addEventListener('compositionend', () => { typing = setTimeout(go, 250); });
  input.onkeydown = e => {
    if (e.key !== 'Enter' || e.isComposing) return;
    clearTimeout(typing);
    go();
    if (matchMedia('(pointer: coarse)').matches) input.blur(); // the keyboard covers what was found
  };
}

async function lookFor(q) {
  const n = ++asked;
  Object.assign(found, { q, view: null, drawn: BATCH });
  if (!q) { $('.results', app).innerHTML = ''; return; }
  try {
    const view = await getJSON(`/api/search?q=${encodeURIComponent(q)}`);
    if (n !== asked || !at.startsWith('#/search')) return;
    found.view = view;
    showFound();
  } catch {
    if (n === asked && at.startsWith('#/search')) $('.results', app).innerHTML = '<p class="empty">搜索失败</p>';
  }
}

function showFound() {
  ahead?.disconnect();
  const { works } = found.view;
  const watchOf = new Map(state.themes.map(t => [t.id, t.watchId]));
  const themes = found.view.themes.filter(t => !state.watch || t.watchId === state.watch);
  const items = found.view.items.filter(it => !state.watch || watchOf.get(it.themeId) === state.watch);
  const el = $('.results', app);
  if (!themes.length && !items.length) { el.innerHTML = '<p class="empty">暂无结果</p>'; return; }
  const lists = { themes, items };
  const part = lists[found.part]?.length ? found.part : themes.length ? 'themes' : 'items';
  const mark = it => itemMarks(it.themeId, it, it.favorite);
  const draw = part === 'themes'
    ? (a, b) => themes.slice(a, b).map(t => card(t, state.watch ? '' : works[t.watchId])).join('')
    : (a, b) => itemRows(items, a, b, themeLink, mark);
  el.innerHTML = `<div class="phases">${[['themes', '主题'], ['items', '品项']].map(([k, label]) =>
    `<button type="button" data-part="${k}" aria-pressed="${k === part}"${lists[k].length ? '' : ' disabled'}>${label}<span class="n">${lists[k].length}</span></button>`).join('')}</div>
    ${part === 'themes' ? `<div class="grid">${draw(0, found.drawn)}</div>` : itemTable(items, '主题', themeLink, mark, 0, found.drawn)}`;
  showBought();
  grow($('.grid, .items tbody', el), lists[part].length, (a, b) => draw(a, b), n => { found.drawn = n; showBought(); });
  app.onclick = e => {
    const b = e.target.closest('[data-part]');
    if (!b) return void openItem(e, items);
    Object.assign(found, { part: b.dataset.part, drawn: BATCH });
    showFound();
  };
}

// --- calendar ---

new ResizeObserver(([e]) => document.documentElement.style.setProperty('--bar', `${e.target.offsetHeight}px`)).observe($('.topbar'));
const WEEK = ['一', '二', '三', '四', '五', '六', '日'];
const calendar = { day: '', favorites: false };
const dayText = d => d.toISOString().slice(0, 10);

function renderCalendar() {
  document.title = '日历 · 谷子';
  const now = today();
  const day = calendar.day ||= now;
  const month = day.slice(0, 7);
  const [y, m] = month.split('-').map(Number);
  const starts = {}, ends = {};
  for (const t of visibleThemes()) {
    if (calendar.favorites && !t.favorite) continue;
    if (t.starts) (starts[t.starts] ||= []).push(t);
    if (t.ends) (ends[t.ends] ||= []).push(t);
  }
  const first = (new Date(Date.UTC(y, m - 1, 1)).getUTCDay() + 6) % 7;
  const cells = Array.from({ length: new Date(Date.UTC(y, m, 0)).getUTCDate() }, (_, i) => {
    const d = `${month}-${String(i + 1).padStart(2, '0')}`;
    const count = (list, kind, word) => list ? `<span class="${kind}"><b>${word} </b>${list.length}</span>` : '';
    return `<button type="button" data-day="${d}" class="${d === now ? 'today' : ''}" aria-pressed="${d === day}"${i ? '' : ` style="grid-column:${first + 1}"`}>
      <span class="d">${i + 1}</span>${count(starts[d], 'starts', '开始')}${count(ends[d], 'ends', '截止')}</button>`;
  });
  const works = Object.fromEntries(state.watches.map(w => [w.id, watchName(w)]));
  const part = (list, kind, word) => list ? `<h3><span class="mark ${kind}">${word}</span></h3>
    <div class="grid">${list.map(t => card(t, state.watch ? '' : works[t.watchId])).join('')}</div>` : '';
  // The day chosen, and those of the month after it.
  const rest = Object.keys({ ...starts, ...ends }).filter(d => d > day && d.startsWith(month)).sort();
  const days = [day, ...rest].map(d => `<section class="section">
    <h2>${fmtDate(d)}<span class="n">周${WEEK[(new Date(`${d}T00:00:00Z`).getUTCDay() + 6) % 7]}</span><span class="n">${(starts[d]?.length || 0) + (ends[d]?.length || 0)} 个</span></h2>
    ${part(starts[d], 'starts', '开始')}${part(ends[d], 'ends', '截止')}</section>`);
  const all = by => Object.keys(by).reduce((n, d) => n + (d.startsWith(month) ? by[d].length : 0), 0);
  app.innerHTML = `
    <a class="back" href="#/">${backIcon}返回</a>
    <div class="calendar">
      <section class="panel month">
        <header>
          <button class="icon-btn" type="button" data-turn="-1" aria-label="上个月">${backIcon}</button>
          <h1>${month.replace('-', '.')}</h1>
          <button class="icon-btn next" type="button" data-turn="1" aria-label="下个月">${backIcon}</button>
          <button class="chip" type="button" data-day="${now}"${day === now ? ' disabled' : ''}>今天</button>
          <button class="chip only" type="button" data-only aria-pressed="${calendar.favorites}">${starIcon}收藏</button>
        </header>
        <div class="days">${WEEK.map(w => `<span class="w">${w}</span>`).join('')}${cells.join('')}</div>
        <footer><span class="mark starts">开始 ${all(starts)}</span><span class="mark ends">截止 ${all(ends)}</span></footer>
      </section>
      <div class="agenda">${days.join('')}</div>
    </div>`;
  app.onclick = e => {
    const b = e.target.closest('[data-day], [data-turn], [data-only]');
    if (!b) return;
    if (b.dataset.day) calendar.day = b.dataset.day;
    else if (b.dataset.turn) {
      const d = dayText(new Date(Date.UTC(y, m - 1 + +b.dataset.turn, 1)));
      calendar.day = now.startsWith(d.slice(0, 7)) ? now : d;
    } else calendar.favorites = !calendar.favorites;
    at = backTo = `#/calendar/${calendar.day}`;
    history.replaceState(null, '', at);
    renderCalendar();
    $(b.dataset.turn ? `[data-turn="${b.dataset.turn}"]` : b.dataset.day ? `.days [data-day="${b.dataset.day}"]` : '[data-only]', app)?.focus({ preventScroll: true });
  };
}

// itemTable lists items. The last column but the marks is up to the page.
function itemTable(items, last, cell, mark, from = 0, to = items.length) {
  return `<table class="items">
    <thead><tr><th>图片</th><th>品项</th><th>中文</th><th>价格</th><th>${last}</th><th aria-label="收藏和购买"></th></tr></thead>
    <tbody>${itemRows(items, from, to, cell, mark)}</tbody>
  </table>`;
}

function itemRows(items, from, to, cell, mark) {
  return items.slice(from, to).map((it, i) => {
    const imgs = it.images || [];
    const ph = imgs.length
      ? `<div class="ph" data-item="${from + i}"><img src="${thumb('mini', imgs[0])}" alt="" loading="lazy">${imgs.length > 1 ? `<span class="n">${imgs.length}</span>` : ''}</div>`
      : '<div class="ph none"></div>';
    return `<tr>
      <td class="img">${ph}</td>
      <td class="name">${esc(it.name)}</td>
      <td class="zh">${esc(it.nameZh)}</td>
      <td class="price">${it.amount ?? `${esc(it.price)}<span class="bought" data-of="${it.themeId ?? ''}" data-name="${esc(it.name)}"></span>`}</td>
      <td class="spec">${cell(it)}</td>
      <td class="mark"><div class="marks">${mark(it)}</div></td>
    </tr>`;
  }).join('');
}

// openItem shows the pictures of the item clicked, if one was.
function openItem(e, items) {
  const ph = e.target.closest('[data-item]');
  if (!ph) return false;
  const it = items[+ph.dataset.item];
  openLightbox(it.images.map(f => ({ src: img(f), caption: it.nameZh ? `${it.name} · ${it.nameZh}` : it.name })), 0);
  return true;
}

app.addEventListener('click', e => {
  const b = e.target.closest('[data-kind], [data-phase], [data-character], [data-hide]');
  if (!b) return;
  if (b.dataset.hide !== undefined) {
    state.hideSeen = !state.hideSeen;
    localSet('guzi.hideSeen', state.hideSeen ? '1' : '');
  } else if (b.dataset.phase) state.phase = b.dataset.phase;
  else if (b.dataset.character !== undefined) state.character = b.dataset.character;
  else state.kind = b.dataset.kind;
  renderList();
});

// --- detail ---

// A tour gives one date or shop per stop: 【东京】… / 【大阪】….
const lines = s => String(s || '').split(/ \/ (?=【)/).map(esc).join('<br>');

async function renderTheme(id) {
  let t;
  try {
    t = await getJSON('/api/themes/' + id);
  } catch {
    app.innerHTML = `<a class="back" href="${backTo}">` + backIcon + '返回</a><p class="empty">暂无该主题</p>';
    return;
  }
  document.title = t.title + ' · 谷子';
  const watch = t.watch;
  const facts = [
    [soleCharacter(watch) ? '角色' : '作品', esc(watchName(watch))],
    ['角色', soleCharacter(watch) ? '' : (watch?.characters || []).filter(c => t.characters.includes(c.id)).map(c => esc(c.nameZh)).join('、')],
    ['公布', t.announced ? fmtDate(t.announced) : ''],
    ['期间', lines(t.period)],
    ['地点', lines(t.venue)],
    ['来源', `<span class="links">${(t.sources || []).map(s =>
      `<a href="${esc(s.url)}" target="_blank" rel="noopener noreferrer">${esc(s.label)}${extIcon}</a>`).join('')}</span>`],
  ].filter(([, v]) => v);

  const items = t.items || [];
  const marked = new Set(t.favoriteItems);
  const spec = it => {
    const variants = it.variants && !it.name.includes(it.variants) ? it.variants : '';
    return [variants, ...(it.spec ? it.spec.split(' / ') : [])].filter(Boolean)
      .map(s => `<span>${esc(s)}</span>`).join('');
  };

  const gallery = t.gallery || [];
  const cover = t.cover ? `<div class="hero-cover" data-cover><img src="${thumb('hero', t.cover)}" alt=""></div>` : '';

  app.innerHTML = `
    <a class="back" href="${backTo}">${backIcon}返回</a>
    <section class="hero">
      ${cover}
      <div class="hero-info">
        <div class="tags"><span class="kind ${esc(t.kind)}">${KINDS[t.kind] || KINDS.goods}</span>${phaseTag(phaseOf(t))}<span class="marks">${seenButton(t.id, t.seen)}${favButton(t.id, t.favorite)}</span></div>
        <h1>${esc(t.title)}</h1>
        <dl class="facts">${facts.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>
        ${t.summary ? `<p class="summary">${esc(t.summary)}</p>` : ''}
      </div>
    </section>
    <section class="section">
      <h2>品项<span class="n">${items.length} 件</span></h2>
      ${items.length ? itemTable(items, '规格', spec, it => itemMarks(t.id, it, marked.has(it.name))) : '<p class="empty">暂无品项</p>'}
    </section>
    ${gallery.length ? `<section class="section">
      <h2>图片<span class="n">${gallery.length} 张</span></h2>
      <div class="gallery">${gallery.map((f, i) => `<button type="button" data-gallery="${i}"><img src="${thumb('tile', f)}" alt="" loading="lazy"></button>`).join('')}</div>
    </section>` : ''}`;
  showBought();

  app.onclick = e => {
    if (openItem(e, items)) return;
    const g = e.target.closest('[data-gallery]');
    if (g) {
      openLightbox(gallery.map(f => ({ src: img(f), caption: '' })), +g.dataset.gallery);
      return;
    }
    if (e.target.closest('[data-cover]')) {
      openLightbox([t.cover, ...gallery].map(f => ({ src: img(f), caption: '' })), 0);
    }
  };
}

const backIcon = '<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const extIcon = '<svg viewBox="0 0 24 24" width="11" height="11" aria-hidden="true"><path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

// --- settings ---

const HOURS = [1, 3, 6, 12, 24];

async function sendJSON(method, url, body) {
  const r = await fetch(url, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const v = r.status === 204 ? null : await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(v.error || `请求失败：${r.status}`);
  return v;
}

async function renderSettings() {
  document.title = '设置 · 谷子';
  const s = await getJSON('/api/settings');
  if (location.hash !== '#/settings') return;
  const hours = HOURS.includes(s.intervalHours) ? HOURS : [...HOURS, s.intervalHours].sort((a, b) => a - b);
  const days = [...new Set([0, 1, 3, 7, s.ntfy.remindDays])].sort((a, b) => a - b);
  const field = (name, label, value, attrs = '') =>
    `<label class="field"><span>${label}</span><input name="${name}" value="${esc(value)}" autocomplete="off" autocapitalize="off" spellcheck="false" ${attrs}></label>`;
  app.innerHTML = `
    <a class="back" href="#/">${backIcon}返回</a>
    <div class="settings">
      <section class="panel">
        <h2>抓取</h2>
        <label class="field"><span>抓取间隔</span><select name="intervalHours">${hours.map(h =>
          `<option value="${h}"${h === s.intervalHours ? ' selected' : ''}>${h} 小时</option>`).join('')}</select></label>
        <p class="note" role="status"></p>
      </section>
      <form class="panel" id="ntfy" novalidate>
        <h2>ntfy 通知</h2>
        ${field('server', '服务器', s.ntfy.server, 'type="url" inputmode="url"')}
        ${field('topic', '主题', s.ntfy.topic)}
        ${field('token', '令牌', '', `type="password" placeholder="${s.ntfy.hasToken ? '已设置' : ''}"`)}
        <label class="field"><span>截止提醒</span><select name="remindDays">${days.map(d =>
          `<option value="${d}"${d === s.ntfy.remindDays ? ' selected' : ''}>${d ? `提前 ${d} 天` : '关闭'}</option>`).join('')}</select></label>
        ${field('siteUrl', '跳转网址', s.ntfy.siteUrl, 'type="url" inputmode="url" placeholder="https://guzi.example.com"')}
        <div class="actions">
          <button class="btn primary" type="submit">保存</button>
          <button class="btn" type="button" data-test>发送测试通知</button>
          ${s.ntfy.hasToken ? '<button class="btn" type="button" data-clear>清除令牌</button>' : ''}
        </div>
        <p class="note" role="status"></p>
      </form>
      <section class="panel">
        <h2>关注<span class="n"></span></h2>
        <div class="switches">${s.watches.map(w => `<label class="switch"><span>${esc(watchName(w))}</span>
          <input type="checkbox" role="switch" data-follow="${esc(w.id)}"${w.followed ? ' checked' : ''}></label>`).join('')}</div>
        <p class="note" role="status"></p>
      </section>
    </div>`;

  const count = () => {
    $('.panel h2 .n', app).textContent = `${app.querySelectorAll('[data-follow]:checked').length} 个`;
  };
  count();
  // Each panel tells what became of its own change.
  const attempt = async (panel, done, fn) => {
    const note = $('.note', panel);
    note.className = 'note';
    note.textContent = '';
    try {
      await fn();
      note.textContent = done;
      return true;
    } catch (err) {
      note.classList.add('bad');
      note.textContent = err.message;
      return false;
    }
  };
  const ntfy = clear => {
    const f = $('#ntfy').elements;
    const v = { server: f.server.value, topic: f.topic.value, siteUrl: f.siteUrl.value, remindDays: +f.remindDays.value };
    if (clear) v.token = '';
    else if (f.token.value) v.token = f.token.value;
    return v;
  };

  app.onchange = async e => {
    const el = e.target;
    const panel = el.closest('.panel');
    if (el.name === 'intervalHours') {
      await attempt(panel, '已保存', () => sendJSON('PUT', '/api/settings', { intervalHours: +el.value }));
    } else if (el.dataset.follow) {
      const saved = await attempt(panel, '已保存', () => sendJSON('PUT', '/api/settings', { followed: { [el.dataset.follow]: el.checked } }));
      if (!saved) { el.checked = !el.checked; return; }
      count();
      await Promise.all([loadWatches(), loadThemes()]);
      if (el.checked && polling === null) polling = setTimeout(pollStatus, 500); // its refresh has begun
    }
  };
  app.onsubmit = async e => {
    e.preventDefault();
    if (await attempt(e.target, '已保存', () => sendJSON('PUT', '/api/settings', { ntfy: ntfy() }))) await afterNtfy();
  };
  app.onclick = async e => {
    const form = $('#ntfy');
    if (e.target.closest('[data-test]')) {
      e.target.disabled = true;
      await attempt(form, '已发送', () => sendJSON('POST', '/api/settings/test', ntfy()));
      e.target.disabled = false;
    } else if (e.target.closest('[data-clear]')) {
      if (await attempt(form, '已清除', () => sendJSON('PUT', '/api/settings', { ntfy: ntfy(true) }))) await afterNtfy();
    }
  };
  // Shows the saved state, such as a token that is now set, and keeps the note.
  const afterNtfy = async () => {
    const note = $('#ntfy .note').textContent;
    await renderSettings();
    const el = $('#ntfy .note');
    if (el) el.textContent = note;
  };
}

// --- lightbox ---

const lb = { el: $('#lightbox'), list: [], i: 0 };
function openLightbox(list, i) {
  if (!list.length) return;
  lb.list = list; lb.i = i;
  showLightbox();
  lb.el.hidden = false;
  document.body.style.overflow = 'hidden';
}
function showLightbox() {
  const cur = lb.list[lb.i];
  $('img', lb.el).src = cur.src;
  $('figcaption', lb.el).textContent = cur.caption + (lb.list.length > 1 ? `  ${lb.i + 1} / ${lb.list.length}` : '');
  $('.lb-prev', lb.el).hidden = lb.list.length < 2;
  $('.lb-next', lb.el).hidden = lb.list.length < 2;
}
function closeLightbox() {
  lb.el.hidden = true;
  document.body.style.overflow = '';
}
function step(d) {
  lb.i = (lb.i + d + lb.list.length) % lb.list.length;
  showLightbox();
}
lb.el.addEventListener('click', e => {
  if (e.target.closest('.lb-prev')) step(-1);
  else if (e.target.closest('.lb-next')) step(1);
  else if (e.target.closest('.lb-close') || e.target === lb.el || e.target.tagName === 'FIGURE') closeLightbox();
});
let swipe = null;
lb.el.addEventListener('touchstart', e => {
  // Two fingers zoom, and a zoomed picture is dragged about.
  const zoomed = window.visualViewport && window.visualViewport.scale > 1.01;
  swipe = e.touches.length === 1 && !zoomed ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null;
}, { passive: true });
lb.el.addEventListener('touchend', e => {
  if (!swipe || lb.list.length < 2) return;
  const dx = e.changedTouches[0].clientX - swipe.x;
  const dy = e.changedTouches[0].clientY - swipe.y;
  swipe = null;
  if (Math.abs(dx) > 40 && Math.abs(dx) > 1.5 * Math.abs(dy)) step(dx < 0 ? 1 : -1);
});
document.addEventListener('keydown', e => {
  if (lb.el.hidden) return;
  if (e.key === 'Escape') closeLightbox();
  if (e.key === 'ArrowLeft') step(-1);
  if (e.key === 'ArrowRight') step(1);
});

// --- routing ---

let listScroll = 0;
const scrolls = {}; // of the other pages a theme is opened from
let backTo = '#/'; // the page a theme was opened from
let at = '';

// Safari on a phone unfolds its toolbar on a tap, and while it does, puts the
// page back where it was: a page shorter than the one before would open at its
// end. The top is held until that is over or the page is touched.
function toTop() {
  window.scrollTo(0, 0);
  if (!matchMedia('(pointer: coarse)').matches) return;
  const over = new AbortController();
  const opts = { passive: true, signal: over.signal };
  window.addEventListener('scroll', () => { if (window.scrollY > 0) window.scrollTo(0, 0); }, opts);
  window.addEventListener('touchstart', () => over.abort(), opts);
  setTimeout(() => over.abort(), 800);
}

function route() {
  closeLightbox();
  if (buy.open) buy.close();
  ahead?.disconnect();
  app.onclick = app.onchange = app.onsubmit = null;
  const m = location.hash.match(/^#\/t\/(\d+)/);
  const fromTheme = at.startsWith('#/t/');
  at = location.hash;
  const page = pageOf(at);
  if (!m) backTo = page ? at : '#/';
  if (m) {
    renderTheme(m[1]).then(toTop);
  } else if (page) {
    const y = fromTheme ? scrolls[page] || 0 : 0;
    const rest = decodeURIComponent(at.split('/').slice(2).join('/'));
    if (page === 'calendar' && /^\d{4}-\d\d-\d\d$/.test(rest) && !isNaN(Date.parse(rest))) calendar.day = rest;
    Promise.resolve({
      favorites: renderFavorites, purchases: renderPurchases, calendar: renderCalendar,
      search: () => renderSearch(rest, fromTheme),
    }[page]()).then(() => y ? window.scrollTo(0, y) : toTop());
  } else if (at === '#/settings') {
    renderSettings().then(toTop);
  } else {
    renderList();
    window.scrollTo(0, listScroll);
  }
}
const pageOf = hash => hash.match(/^#\/(favorites|purchases|search|calendar)(?=\/|$)/)?.[1];
window.addEventListener('hashchange', route);
// A phone brings up its keyboard only for a field focused within the tap.
document.addEventListener('click', e => {
  if (!e.target.closest('a[href="#/search"]') || e.metaKey || e.ctrlKey || e.shiftKey) return;
  e.preventDefault();
  if (pageOf(at) === 'search') return $('.searchbar input', app).select();
  history.pushState(null, '', '#/search');
  route();
});
window.addEventListener('scroll', () => {
  if (onList()) listScroll = window.scrollY;
  else if (pageOf(location.hash)) scrolls[pageOf(location.hash)] = window.scrollY;
}, { passive: true });

async function loadWatches() {
  state.watches = await getJSON('/api/watches');
  if (state.watch && !state.watches.some(w => w.id === state.watch)) state.watch = '';
  renderWatches();
}

async function loadThemes() {
  state.themes = await getJSON('/api/themes');
}

async function init() {
  // Themes first seen after the previous visit get a dot for this session.
  const prev = +localGet('guzi.lastVisit') || 0;
  state.lastVisit = prev;
  localSet('guzi.lastVisit', String(Math.floor(Date.now() / 1000)));

  const [, , st] = await Promise.all([loadWatches(), loadThemes(), getJSON('/api/status'), loadPurchases()]);
  setSync(st);
  if (st.running) polling = setTimeout(pollStatus, 2000);
  route();
}

init().catch(() => {
  app.innerHTML = '<p class="empty">加载失败</p><p class="retry"><button class="btn" type="button">重新加载</button></p>';
  $('.retry button').onclick = () => location.reload();
});
