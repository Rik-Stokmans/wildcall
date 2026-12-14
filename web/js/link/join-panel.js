// [MP] The title screen's "Multiplayer" panel ("Play with friends") (docs/contract.md MP.8): the server
// address with the servers played before, your name, the password (show/hide),
// "Remember password on this computer" (unticked by default; only when the desktop
// shell can keep it encrypted) and Join. Calm lines for every outcome. On success the
// page reloads into play exactly like New Adventure.

import { el, fill, button, icon } from '../ui/kit.js';
import { validateJoin, statusText, lastPlayedText, normalizeAddr, cleanName, MAX_NAME, DEFAULT_ADDR } from './logic.js';

/**
 * @param ctx
 * @param {{defaultName: () => string, onClose: () => void, sfx: (name: string) => void}} opts
 * @returns {{root: HTMLElement, show(): void, hide(): void, readonly hidden: boolean}}
 */
export function createJoinPanel(ctx, { defaultName, onClose, sfx }) {
  const { bus } = ctx;
  const link = () => ctx.link;

  const addrInput = el('input', {
    class: 'menu-seed', type: 'text', maxlength: 120, placeholder: 'wildcall.rikstokmans.com, wss://… or 192.168.1.20:47800',
    'aria-label': 'Server address', spellcheck: 'false', autocomplete: 'off', autocapitalize: 'off',
  });
  const nameInput = el('input', {
    class: 'menu-seed', type: 'text', maxlength: MAX_NAME + 8, placeholder: 'How your friends see you',
    'aria-label': 'Your name', spellcheck: 'false', autocomplete: 'off',
  });
  const pwInput = el('input', {
    class: 'menu-seed pl-join-pw', type: 'password', maxlength: 160, placeholder: 'Wachtwoord',
    'aria-label': 'Password', spellcheck: 'false', autocomplete: 'off', autocapitalize: 'off',
  });
  const showBtn = el('button', { class: 'pl-join-show', type: 'button', title: 'Show the password', 'aria-pressed': 'false',
    onclick: () => {
      const show = pwInput.type === 'password';
      pwInput.type = show ? 'text' : 'password';
      showBtn.textContent = show ? 'Hide' : 'Show';
      showBtn.title = show ? 'Hide the password' : 'Show the password';
      showBtn.setAttribute('aria-pressed', String(show));
      sfx('click');
    } }, 'Show');
  const rememberBox = el('input', { type: 'checkbox', class: 'pl-join-check' });
  const rememberRow = el('label', { class: 'pl-join-remember' }, rememberBox, el('span', 'Remember password on this computer'));
  const serversEl = el('div', { class: 'pl-join-servers', role: 'list', 'aria-label': 'Servers you played on' });
  const status = el('div', { class: 'menu-newgame-status pl-join-status', 'aria-live': 'polite' });
  const joinBtn = button('Join', { variant: 'primary', icon: 'forward', onClick: () => submit() });
  const cancelBtn = button('Cancel', { variant: 'ghost', onClick: () => { if (!busy) onClose(); } });

  const root = el('div', { class: 'menu-newgame pl-join', hidden: true, role: 'dialog', 'aria-label': 'Multiplayer' },
    el('h2', { class: 'menu-newgame-title' }, 'Multiplayer'),
    el('label', { class: 'menu-newgame-field' }, el('span', 'Server address'), addrInput),
    serversEl,
    el('label', { class: 'menu-newgame-field menu-newgame-field-gap' }, el('span', 'Your name'), nameInput),
    el('label', { class: 'menu-newgame-field menu-newgame-field-gap' }, el('span', 'Password'),
      el('span', { class: 'pl-join-pwrow' }, pwInput, showBtn)),
    rememberRow,
    el('p', { class: 'menu-newgame-note' }, 'You share the birds, the weather and the time of day with everyone on the server. What you find there is saved on this computer, in an adventure of its own.'),
    status,
    el('div', { class: 'menu-newgame-actions' }, cancelBtn, joinBtn));

  const fields = { addr: addrInput, name: nameInput, password: pwInput };
  let busy = false;
  let offStatus = null;

  function setStatus(text, tone = '') {
    status.textContent = text || '';
    status.classList.toggle('error', tone === 'error');
  }
  function markInvalid(errors = {}) {
    for (const [k, input] of Object.entries(fields)) {
      if (errors[k]) input.setAttribute('aria-invalid', 'true'); else input.removeAttribute('aria-invalid');
    }
  }

  /** Fill the form from a remembered server (its password too, when one was kept). */
  function choose(s) {
    addrInput.value = s.addr;
    if (s.name) nameInput.value = s.name;
    const pw = link()?.password(s.addr) || '';
    pwInput.value = pw;
    rememberBox.checked = !!pw;
    markInvalid();
    setStatus('');
    sfx('click');
    (pw ? joinBtn : pwInput).focus();
  }

  function renderServers() {
    const list = link()?.servers() || [];
    serversEl.hidden = !list.length;
    fill(serversEl, list.slice(0, 5).map((s) => el('div', { class: 'pl-join-server', role: 'listitem' },
      el('button', { class: 'pl-join-server-pick', type: 'button', title: `Fill in ${s.addr}`, onclick: () => choose(s) },
        el('span', { class: 'pl-join-server-name' }, s.serverName || s.addr),
        el('span', { class: 'pl-join-server-sub' }, [s.serverName ? s.addr : '', lastPlayedText(s.lastPlayed), s.hasPassword ? 'password kept' : ''].filter(Boolean).join(' · '))),
      el('button', { class: 'pl-join-forget', type: 'button', title: `Forget ${s.serverName || s.addr}${s.hasPassword ? ' and its password' : ''}`,
        onclick: () => { link()?.forget(s.addr); sfx('click'); renderServers(); } }, 'Forget'))));
  }

  async function submit() {
    if (busy) return;
    const v = validateJoin({ addr: addrInput.value, name: nameInput.value, password: pwInput.value });
    markInvalid(v.errors);
    if (!v.ok) {
      setStatus(v.first, 'error');
      (v.errors.addr ? addrInput : v.errors.name ? nameInput : pwInput).focus();
      sfx('error');
      return;
    }
    if (!link()) { setStatus('Playing together is not available in this build.', 'error'); return; }
    busy = true;
    joinBtn.disabled = true;
    addrInput.value = v.addr;
    setStatus('Finding the server…');
    sfx('open');
    // the engine follows 'linked' with a fresh welcome for the linked adventure: then
    // the page reloads into play, exactly like New Adventure
    const offWelcome = bus.on('net:welcome', (w) => {
      if (!w?.linked) return;
      offWelcome();
      location.assign(location.pathname + '?play=1');
    });
    offStatus?.();
    offStatus = bus.on('link:status', (s) => { if (busy && (s?.state === 'connecting' || s?.state === 'linked')) setStatus(statusText(s)); });
    const res = await link().join({ addr: v.addr, name: v.name, password: v.password, remember: rememberBox.checked });
    offStatus?.(); offStatus = null;
    if (res.ok) {
      setStatus(statusText({ state: 'linked', serverName: link().serverName, addr: v.addr }));
      return; // waiting for the welcome
    }
    offWelcome();
    busy = false;
    joinBtn.disabled = false;
    setStatus(res.text || 'Could not join.', 'error');
    markInvalid(res.reason === 'password' ? { password: true } : res.reason === 'name' ? { name: true } : res.state === 'failed' ? { addr: true } : {});
    if (res.reason === 'password') { pwInput.select(); pwInput.focus(); }
    sfx('error');
  }

  for (const input of [addrInput, nameInput, pwInput]) {
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); submit(); }
      if (e.key === 'Escape') { e.stopPropagation(); if (!busy) onClose(); }
    });
    input.addEventListener('input', () => { input.removeAttribute('aria-invalid'); if (!busy) setStatus(''); });
  }
  root.addEventListener('keydown', (e) => { if (e.key === 'Escape' && !busy) { e.stopPropagation(); onClose(); } });

  return {
    root,
    get hidden() { return root.hidden; },
    show() {
      root.hidden = false;
      const canKeep = !!link()?.canRemember;
      rememberRow.hidden = !canKeep;
      if (!busy) {
        const last = link()?.last() || null;
        const servers = link()?.servers() || [];
        const addr = normalizeAddr(last?.addr).ok ? last.addr : servers[0]?.addr || DEFAULT_ADDR;
        if (!addrInput.value) addrInput.value = addr;
        if (!nameInput.value) nameInput.value = cleanName(last?.name || servers[0]?.name || defaultName() || '');
        if (!pwInput.value && addrInput.value) {
          const pw = canKeep ? link()?.password(addrInput.value) || '' : '';
          pwInput.value = pw;
          rememberBox.checked = !!pw;
        }
        setStatus('');
        markInvalid();
      }
      renderServers();
      queueMicrotask(() => (!addrInput.value ? addrInput : !nameInput.value ? nameInput : !pwInput.value ? pwInput : joinBtn).focus({ preventScroll: true }));
    },
    hide() { root.hidden = true; },
  };
}

/** An icon-and-text title entry sub line for the linked title screen. */
export function linkedSub(text) {
  return el('span', { class: 'pl-title-linked' }, icon('npc', 14), el('span', text));
}
