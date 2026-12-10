// The title screen ('mainmenu'): wordmark over the live forest, a short vertical menu,
// and the New Adventure panel. The backdrop is deliberately left clear: only a soft
// gradient on the left edge sits behind the text.
import { el, fill, icon, button, confirmDialog } from '../kit.js';
import { saveSummary } from './logic.js';
import { sfx } from './common.js';
import { titleEntries, versionLine, newAdventureHello, parseCredits, playerName } from './shell-logic.js';
import { createJoinPanel, linkedSub } from '../../link/join-panel.js'; // [MP] Play with friends
import { titleLinkedLine, titleWithFriends } from '../../link/logic.js';

const TAGLINE = 'Listen closer. Look further. Discover more.';

/**
 * @param ctx
 * @param session {started:boolean} shared with index.js, which brings this screen back
 *        whenever a screen opened from it closes before play has started.
 */
export function createMainMenu(ctx, session) {
  const { bus, net, ui, state, input } = ctx;
  const desktop = () => window.wildcallDesktop;

  const list = el('nav', { class: 'menu-main-list', 'aria-label': 'Main menu' });
  const summaryEl = el('div', { class: 'menu-continue-sub' });
  const newPanel = el('div', { class: 'menu-newgame', hidden: true });
  const aboutPanel = el('div', { class: 'menu-newgame menu-about', hidden: true, role: 'dialog', 'aria-label': 'About Wildcall' });
  const versionEl = el('div', { class: 'menu-version', title: 'Version and build: please mention it when you report a problem' });
  // One calm line when the previous save could not be opened (welcome.saveNotice).
  const noticeEl = el('p', { class: 'menu-save-notice', role: 'status', hidden: true });
  // [MP] "Play with friends": the join panel (web/js/link/join-panel.js).
  const joinPanel = createJoinPanel(ctx, {
    defaultName: () => playerName(state.profile),
    onClose: () => { toggleJoinPanel(false); list.querySelector('[data-id="friends"]')?.focus(); },
    sfx: (name) => sfx(ctx, name),
  });

  const wordmark = el('header', { class: 'menu-wordmark' },
    el('div', { class: 'menu-wordmark-mark' }, icon('bird', 30)),
    el('h1', { class: 'menu-wordmark-text' }, 'WILDCALL'),
    el('div', { class: 'menu-wordmark-rule' }, el('span'), icon('feather', 16), el('span')),
    el('p', { class: 'menu-tagline' }, TAGLINE));

  const column = el('div', { class: 'menu-main-column' }, wordmark, list, noticeEl, newPanel, aboutPanel, joinPanel.root);
  const root = el('div', { class: 'menu-root menu-main' }, el('div', { class: 'menu-main-shade' }), column, versionEl);

  /* --------------------------------------------------------------- actions */

  function startPlaying() {
    sfx(ctx, 'open');
    session.started = true;
    ui.close('mainmenu');
    bus.emit('game:start', { fresh: !state.welcome?.hasSave });
    input.lock();
  }

  /** Open another screen over the menu; index.js brings the menu back when it closes. */
  function openOver(name, data = {}) {
    sfx(ctx, 'click');
    ui.open(name, data);
  }

  let busy = false;
  async function beginNewAdventure(nameInput, seedInput, beginBtn, status) {
    if (busy) return;
    if (state.welcome?.hasSave) {
      const ok = await confirmDialog('Start a new adventure? The journal, gear and progress of your current adventure will be replaced.',
        { ok: 'Start anew', cancel: 'Keep my adventure', danger: true });
      if (!ok) return;
    }
    busy = true;
    beginBtn.disabled = true;
    status.textContent = 'Growing a new world…';
    sfx(ctx, 'open');
    const hello = newAdventureHello(nameInput.value, seedInput.value);
    const failTimer = setTimeout(() => {
      busy = false; beginBtn.disabled = false; off();
      status.textContent = 'The forest is taking its time. You can try again.';
    }, 20000);
    // Subscribe BEFORE sending so the reply cannot slip past us.
    const off = bus.once('net:welcome', () => {
      clearTimeout(failTimer);
      location.assign(location.pathname + '?play=1');
    });
    net.send('hello', hello);
  }

  function toggleNewPanel(show) {
    newPanel.hidden = !show;
    if (show) {
      aboutPanel.hidden = true;
      joinPanel.hide(); // [MP]
      sfx(ctx, 'click');
      newPanel.querySelector('input')?.focus();
    }
  }

  function buildNewPanel() {
    const nameInput = el('input', {
      class: 'menu-seed', type: 'text', maxlength: 40, placeholder: 'Leave blank to skip',
      'aria-label': 'Your name', spellcheck: 'false', autocomplete: 'off',
    });
    const seedInput = el('input', {
      class: 'menu-seed', type: 'text', maxlength: 40, placeholder: 'Leave blank for a random world',
      'aria-label': 'World seed', spellcheck: 'false', autocomplete: 'off',
    });
    const status = el('div', { class: 'menu-newgame-status', 'aria-live': 'polite' });
    const beginBtn = button('Begin', { variant: 'primary', icon: 'forward', onClick: () => beginNewAdventure(nameInput, seedInput, beginBtn, status) });
    for (const input of [nameInput, seedInput]) {
      input.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') beginNewAdventure(nameInput, seedInput, beginBtn, status);
        if (e.key === 'Escape') { e.stopPropagation(); toggleNewPanel(false); list.querySelector('[data-id="new"]')?.focus(); }
      });
    }
    fill(newPanel,
      el('h2', { class: 'menu-newgame-title' }, 'A new adventure'),
      el('label', { class: 'menu-newgame-field' }, el('span', 'Your name (optional)'), nameInput),
      el('label', { class: 'menu-newgame-field menu-newgame-field-gap' }, el('span', 'World seed (optional)'), seedInput),
      el('p', { class: 'menu-newgame-note' }, 'Every seed grows a different world: its own forests, marshes and hidden places. Share a seed to explore the same one together.'),
      status,
      el('div', { class: 'menu-newgame-actions' },
        button('Cancel', { variant: 'ghost', onClick: () => toggleNewPanel(false) }), beginBtn));
  }

  /** [MP] The "Play with friends" panel beside the menu. */
  function toggleJoinPanel(show) {
    if (!show) { joinPanel.hide(); return; }
    newPanel.hidden = true;
    aboutPanel.hidden = true;
    sfx(ctx, 'click');
    joinPanel.show();
  }

  /** [MP] Leave the server from the title: back to the single-player adventure. */
  let leaving = false;
  async function leaveServer(btn) {
    if (leaving) return;
    leaving = true;
    sfx(ctx, 'close');
    btn?.classList.add('busy');
    const text = btn?.querySelector('.menu-main-btn-text');
    if (text) text.firstChild.textContent = 'Leaving the server…';
    await ctx.link?.leave();
    location.assign(location.pathname);
  }

  /* ------------------------------------------------------------------ list */

  function entry(id, text, iconName, onClick, extra) {
    return el('button', { class: 'menu-main-btn' + (extra?.primary ? ' primary' : ''), type: 'button', dataset: { id }, onclick: onClick },
      el('span', { class: 'menu-main-btn-icon' }, icon(iconName, 20)),
      el('span', { class: 'menu-main-btn-text' }, text, extra?.sub || null));
  }

  // [P8] What each title entry shows and does; the order and which appear come from
  // titleEntries (shell-logic.js): before any adventure exists only New Adventure,
  // Settings, About and Quit.
  const ENTRIES = {
    continue: ['Continue', 'play', () => startPlaying()],
    new: ['New Adventure', 'plus', () => { buildNewPanelIfNeeded(); toggleNewPanel(newPanel.hidden); }],
    friends: ['Play with friends', 'npc', () => toggleJoinPanel(joinPanel.hidden)], // [MP]
    leaveServer: ['Leave the server', 'back', (e) => leaveServer(e?.currentTarget)], // [MP]
    journal: ['Journal', 'journal', () => openOver('journal', {})],
    equipment: ['Equipment', 'backpack', () => openOver('menu', { tab: 'equipment' })],
    skills: ['Skills', 'skillpoint', () => openOver('menu', { tab: 'skills' })],
    map: ['Map', 'map', () => openOver('map', {})],
    quests: ['Quests', 'quest', () => openOver('quests', {})],
    collection: ['Collection', 'feather', () => openOver('collection', {})],
    settings: ['Settings', 'settings', () => openOver('menu', { tab: 'settings' })],
    about: ['About', 'info', () => toggleAbout(aboutPanel.hidden)],
    quit: ['Quit', 'close', () => { sfx(ctx, 'close'); desktop()?.quit?.(); }],
  };

  function render() {
    const welcome = state.welcome;
    const hasSave = !!welcome?.hasSave;
    const sum = hasSave ? saveSummary(state.profile, state.ranks, welcome) : null;
    versionEl.textContent = versionLine(state.app, welcome);
    noticeEl.textContent = welcome?.saveNotice || '';
    noticeEl.hidden = !welcome?.saveNotice;
    if (sum) {
      fill(summaryEl,
        el('span', { class: 'menu-continue-row' },
          el('span', `Level ${sum.level} ${sum.rank}`),
          el('span', `${sum.species} species`),
          el('span', `Day ${sum.day}`)),
        // The seed on its own line: it can be long, and it is a different kind of fact.
        sum.seed ? el('span', { class: 'menu-continue-seed' }, `Seed: ${sum.seed}`) : null);
    }
    fill(list, titleWithFriends(titleEntries({ hasSave: hasSave && !!sum, desktop: !!desktop() }), welcome?.linked).map(({ id, primary }) => {
      const [text, iconName, onClick] = ENTRIES[id];
      return entry(id, text, iconName, onClick, { primary, sub: id === 'continue' ? summaryEl : null });
    }));
    // [MP] With a linked adventure loaded the title says where you play and with whom.
    if (welcome?.linked && sum) summaryEl.append(linkedSub(titleLinkedLine(ctx.link?.serverName || welcome.linked.serverName, ctx.link?.others ?? (welcome.linked.players || []).length)));
  }

  /* ----------------------------------------------------------------- about */

  let aboutBuilt = false;
  function toggleAbout(show) {
    aboutPanel.hidden = !show;
    if (!show) return;
    newPanel.hidden = true;
    joinPanel.hide(); // [MP]
    sfx(ctx, 'click');
    if (!aboutBuilt) { aboutBuilt = true; buildAbout(); }
    aboutPanel.querySelector('button')?.focus({ preventScroll: true });
  }

  // Who made what: the version (for bug reports), the bird recordings (most are
  // CC BY-SA, which asks for visible attribution) and the Three.js licence.
  function buildAbout() {
    const credits = el('div', { class: 'menu-about-credits' }, el('p', { class: 'menu-newgame-note' }, 'Loading the credits…'));
    const licence = el('pre', { class: 'menu-about-licence' }, '');
    const close = button('Close', { variant: 'ghost', onClick: () => { toggleAbout(false); list.querySelector('[data-id="about"]')?.focus(); } });
    fill(aboutPanel,
      el('h2', { class: 'menu-newgame-title' }, 'About Wildcall'),
      el('p', { class: 'menu-about-version' }, versionLine(state.app, state.welcome)),
      el('p', { class: 'menu-newgame-note' }, 'A cozy birdwatching game by Rik Stokmans. Everything runs on your own computer; nothing is sent anywhere.'),
      el('h3', { class: 'menu-about-head' }, 'Bird recordings'),
      el('p', { class: 'menu-about-small' }, 'Every bird sound is an excerpt of a recording by the person named, used under the licence shown (share-alike licences keep the excerpts under the same licence).'),
      credits,
      el('h3', { class: 'menu-about-head' }, 'Three.js'),
      licence,
      el('div', { class: 'menu-newgame-actions' }, close));
    aboutPanel.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') { e.stopPropagation(); toggleAbout(false); list.querySelector('[data-id="about"]')?.focus(); }
    });
    const text = (url) => fetch(url).then((r) => (r.ok ? r.text() : Promise.reject(new Error(String(r.status)))));
    text('/birdsong/CREDITS.md').then((md) => {
      const sections = parseCredits(md);
      fill(credits, sections.map((sec) => el('section', { class: 'menu-about-species' },
        el('h4', sec.title),
        sec.items.map((it) => el('p', { title: [it.file, it.url].filter(Boolean).join('  ') }, it.text)))));
    }).catch(() => fill(credits, el('p', { class: 'menu-newgame-note' }, 'The credits file is missing from this build (birdsong/CREDITS.md).')));
    text('/vendor/THREE-LICENSE').then((t) => { licence.textContent = t.trim(); })
      .catch(() => { licence.textContent = 'Three.js is released under the MIT licence.'; });
  }

  let panelBuilt = false;
  function buildNewPanelIfNeeded() { if (!panelBuilt) { buildNewPanel(); panelBuilt = true; } }

  // Arrow-key navigation: Tab is reserved by the game's key map, so arrows (and Home/End)
  // move between entries; Enter activates the focused one natively.
  root.addEventListener('keydown', (e) => {
    if (e.target.tagName === 'INPUT' || aboutPanel.contains(e.target) || joinPanel.root.contains(e.target)) return;
    const btns = [...list.querySelectorAll('button')];
    if (!btns.length) return;
    const i = btns.indexOf(document.activeElement);
    let to = -1;
    if (e.key === 'ArrowDown') to = (i + 1) % btns.length;
    else if (e.key === 'ArrowUp') to = (i - 1 + btns.length) % btns.length;
    else if (e.key === 'Home') to = 0;
    else if (e.key === 'End') to = btns.length - 1;
    if (to >= 0) { e.preventDefault(); btns[to].focus(); sfx(ctx, 'click'); }
  });

  let off = null;
  return {
    root,
    overlay: false,
    closable: false,
    open() {
      toggleNewPanel(false);
      newPanel.hidden = true;
      aboutPanel.hidden = true;
      joinPanel.hide(); // [MP]
      render();
      off?.();
      const offProfile = bus.on('profile', () => { if (!busy) render(); });
      // [MP] the company on the server changes while the title is open
      const offJoined = bus.on('player:joined', () => { if (!busy && state.welcome?.linked) render(); });
      const offLeft = bus.on('player:left', () => { if (!busy && state.welcome?.linked) render(); });
      off = () => { offProfile(); offJoined(); offLeft(); };
      queueMicrotask(() => list.querySelector('button')?.focus({ preventScroll: true }));
    },
    close() { off?.(); off = null; },
  };
}

