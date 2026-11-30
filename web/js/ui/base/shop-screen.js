// Finn's Field Supply: gear, supplies and upgrades for owned equipment. The tradeoffs
// (strengths vs. downsides) and the comparison with what is currently equipped are the
// centre of each item page. Re-renders fully from ctx.state on open and on every 'profile'.
import { el, fill, icon, button, panel, tabs, itemCard, formatMod } from '../kit.js';
import * as L from './logic.js';
import { creditsChip, priceTag, itemTitle, prosCons, modChips, deltaRows, reqRow, issueRow, emptyState, sectionTitle, upgradeCard } from './views.js';
import { footprintMini } from '../menu/packgrid.js';
import { footprint } from '../menu/packlogic.js';

/** "Takes 2×3 cells" with a little diagram, so players can plan where it goes. */
function footprintTag(item, long = false) {
  const { w, h } = footprint(item);
  return el('span', { class: 'base-fp' + (long ? ' long' : ''), title: `Takes ${w}×${h} cell${w * h === 1 ? '' : 's'} of your pack` },
    footprintMini(item), long ? `Takes ${w}×${h} cell${w * h === 1 ? '' : 's'} of your pack` : `${w}×${h}`);
}

const TABS = [
  { id: 'gear', label: 'Gear', icon: 'binoculars' },
  { id: 'supplies', label: 'Supplies', icon: 'film' },
  { id: 'upgrades', label: 'Upgrades', icon: 'upgrade' },
];

export function createShopScreen(ctx) {
  const { state, bus } = ctx;
  const view = { tab: 'gear', sel: { gear: null, supplies: null, upgrades: null }, qty: 1 };
  let isOpen = false;

  const snd = (name) => { try { ctx.audio?.uiSound?.(name); } catch { /* audio is optional */ } };
  const api = {
    ctx, state, view,
    get profile() { return state.profile; },
    get stats() { return state.stats; },
    send(type, data, sound = 'click') { ctx.net.send(type, data); snd(sound); view.sentAt = state.shopSentAt = performance.now(); },
  };
  // [R6] A refusal from the engine while the shop is open is said here, beside the Buy
  // button, not as a card over the shop (main.js leaves 'error' toasts to an open shop).
  view.refusal = null; view.sentAt = 0;
  bus.on('net:error', (e) => {
    // only an answer to something sent from the shop (a buy, equip, tidy) in the last moments
    if (!isOpen || performance.now() - (state.shopSentAt || 0) > 4000) return;
    view.refusal = { text: e?.msg || 'Finn shakes his head.', at: performance.now() };
    render();
  });
  // [R6] ... and what a buy did ("Explorer Binoculars – now in your hands. Your Basic
  // Binoculars went into your pack."): toasts wait while a screen is open, so the shop
  // says it where the player is looking.
  view.done = null;
  bus.on('net:toast', (t) => {
    if (!isOpen || t?.title !== 'Bought' || performance.now() - (state.shopSentAt || 0) > 4000) return;
    view.done = { text: t.text || '', at: performance.now() };
    view.refusal = null;
    render();
  });

  const frame = panel({ title: "Finn's Field Supply", subtitle: 'Outfitters', icon: 'shop', wide: true, onClose: () => ctx.ui.close('shop') });
  const chips = el('div', { class: 'base-head-chips' });
  frame.header.insertBefore(chips, frame.header.querySelector('.kit-panel-close') || null);
  const bar = tabs(TABS, view.tab, (id) => { snd('click'); view.tab = id; render(); });
  bar.classList.add('base-tabbar', 'base-shop-tabs');
  const list = el('div', { class: 'base-shop-list' });
  const detail = el('div', { class: 'base-shop-detail' });
  frame.body.append(el('div', { class: 'base-shop-layout' }, el('div', { class: 'base-shop-left' }, bar, list), detail));
  const finnLine = el('div', { class: 'base-finn' });
  // One calm line for a full pack instead of a badge on every card.
  const roomNote = el('div', { class: 'base-room-note', hidden: true });
  frame.footer.append(finnLine, roomNote, button('Done', { variant: 'primary', onClick: () => { snd('close'); ctx.ui.close('shop'); } }));
  const root = el('div', { class: 'base-screen base-shop' }, el('div', { class: 'base-frame' }, frame.root));

  const stockFor = (tab) => L.shopStock(state.shop, state.items).filter((it) => L.shopTabOf(it) === tab);

  // --- list ------------------------------------------------------------------
  function shopCard(item, selected) {
    const chk = L.purchaseCheck(item, state.profile, state.stats, state.ranks, state.items);
    const locked = chk.requirements.some((r) => !r.met);
    const noRoom = chk.noRoom && !chk.owned && !locked && !chk.canWear; // [R6] worn gear needs no room
    const card = el('div', { class: 'base-shop-card' + (selected ? ' selected' : '') + (chk.owned ? ' owned' : '') + (locked ? ' locked' : '') + (!chk.canBuy && !chk.owned && !locked ? ' short' : '') + (noRoom ? ' noroom' : ''),
      onclick: () => { snd('click'); if (view.sel[view.tab] !== item.id) { view.qty = 1; view.refusal = null; view.done = null; } view.sel[view.tab] = item.id; render(); } },
      itemCard(item, { price: chk.price, selected, owned: chk.owned }),
      footprintTag(item),
      chk.owned ? el('span', { class: 'base-ribbon' }, icon('check', 12), 'Owned') : null,
      locked ? el('span', { class: 'base-ribbon lock' }, icon('lock', 12), 'Locked') : null,
      // a small grey pack mark; the footer says it once in words
      noRoom ? el('span', { class: 'base-ribbon room', title: L.NO_ROOM_TEXT, 'aria-label': 'No room in your pack' }, icon('backpack', 12)) : null);
    return { card, noRoom };
  }

  function renderList(stock, selId) {
    const cards = stock.map((it) => shopCard(it, it.id === selId));
    fill(list, stock.length ? el('div', { class: 'base-shop-grid' }, cards.map((c) => c.card))
      : emptyState('Nothing on this shelf.', 'Finn is restocking.'));
    return cards.some((c) => c.noRoom);
  }

  function renderUpgradeList(owned, selId) {
    fill(list, owned.length ? el('div', { class: 'base-shop-grid' }, owned.map(({ item, where }) =>
      el('div', { class: 'base-shop-card' + (item.id === selId ? ' selected' : ''),
        onclick: () => { snd('click'); view.sel.upgrades = item.id; render(); } },
        itemCard(item, { selected: item.id === selId, equipped: where === 'equipped' }))))
      : emptyState('No gear to improve yet.', 'Upgrades appear here for equipment you own that can be improved.'));
  }

  // --- detail ------------------------------------------------------------------
  function comparison(item) {
    const cmp = L.compareToEquipped(item, state.profile, state.items);
    if (item.kind !== 'equipment') return null;
    if (cmp.same) return el('div', { class: 'base-block' }, sectionTitle('Compared with your gear'), el('div', { class: 'base-muted' }, 'This is what you have equipped right now.'));
    const heading = cmp.current ? `Compared with your ${cmp.current.name}` : `Your ${L.SLOT_INFO[item.slot]?.label.toLowerCase() || 'slot'} slot is empty`;
    return el('div', { class: 'base-block' }, sectionTitle(heading),
      deltaRows(cmp.deltas, (d) => `${formatMod(d.key, d.cur)} → ${formatMod(d.key, d.next)}`));
  }

  /** − n + for supplies and food: several in one purchase (one action, one toast). */
  function stepper(max) {
    const n = Math.max(1, Math.min(view.qty, max));
    view.qty = n;
    const set = (v) => { snd('click'); view.qty = Math.max(1, Math.min(max, v)); render(); };
    return el('div', { class: 'base-qty', role: 'group', 'aria-label': 'How many' },
      button('', { small: true, icon: 'minus', title: 'One fewer', disabled: n <= 1, onClick: () => set(n - 1) }),
      el('b', { class: 'base-qty-n', 'aria-live': 'polite' }, String(n)),
      button('', { small: true, icon: 'plus', title: 'One more', disabled: n >= max, onClick: () => set(n + 1) }));
  }

  function buyMany(item, n) {
    // Each unit is one 'buy' message, so the engine's rules apply to every one; the HUD
    // folds the "Bought" toasts into one card, and one coin sound plays.
    for (let i = 0; i < n; i++) ctx.net.send('buy', { item: item.id });
    snd('coin');
    view.sentAt = state.shopSentAt = performance.now(); view.refusal = null;
    view.qty = 1;
  }

  function renderItemDetail(item) {
    const chk = L.purchaseCheck(item, state.profile, state.stats, state.ranks, state.items);
    const carried = item.kind === 'supply' ? L.countOwned(state.profile, item.id) : 0;
    const discounted = chk.price !== item.price;
    const many = L.buysInQuantity(item) && chk.canBuy ? L.maxBuyQuantity(item, state.profile, state.stats, state.items) : 0;
    const qty = many > 1 ? Math.max(1, Math.min(view.qty, many)) : 1;
    // [R6] Gear for a slot: "Buy and wear" is the main action (one step; the old item goes
    // into the pack, or to cabin storage when there is no room), "Buy" keeps it in the pack.
    const wearing = !chk.owned && !!chk.wear;
    const issues = wearing && (chk.canWear || chk.wear.ok) ? chk.issues.filter((i) => i.code !== 'capacity') : chk.issues; // worn gear needs no room
    const buyButtons = wearing
      ? [button('Buy and wear', { variant: 'primary', icon: 'check', disabled: !chk.canWear,
          onClick: () => { ctx.net.send('buy', { item: item.id, wear: true }); snd('coin'); view.sentAt = state.shopSentAt = performance.now(); view.refusal = null; } }),
        chk.canBuy && !chk.wearNow ? button('Buy, keep in pack', { variant: 'ghost', small: true, icon: 'backpack', onClick: () => buyMany(item, 1) }) : null]
      : null;
    const wearLine = wearing && chk.canWear ? [L.wearOutcomeText(chk.wear),
      item.slot === 'backpack' ? 'Everything you carry moves into it.' : ''].filter(Boolean).join(' ') : '';
    const buy = el('div', { class: 'base-buy' },
      el('div', { class: 'base-buy-price' }, priceTag(chk.price * qty, (state.profile.credits || 0) >= chk.price * qty),
        discounted ? el('s', { class: 'base-muted' }, L.formatCredits(item.price)) : null,
        discounted ? el('span', { class: 'base-chip done' }, `${Math.round(Math.min(0.5, state.stats.discount || 0) * 100)}% off`) : null),
      chk.owned && item.kind === 'equipment' && state.profile.equipped?.[item.slot] !== item.id
        // Bought but not in use yet: let the player put it on right here.
        ? button('Equip', { variant: 'primary', icon: 'check', onClick: () => api.send('equip', { item: item.id }, 'equip') })
        : buyButtons || button(chk.owned ? (state.profile.equipped?.[item.slot] === item.id ? 'Equipped' : 'Owned') : chk.wearNow ? 'Buy and wear it now' : qty > 1 ? `Buy ${qty}` : 'Buy',
          { variant: 'primary', icon: chk.wearNow ? 'backpack' : 'credits', disabled: !chk.canBuy,
            onClick: () => buyMany(item, qty) }),
      many > 1 ? stepper(many) : null,
      wearLine ? el('div', { class: 'base-room-hint base-wear-hint' }, icon(item.icon || 'backpack', 14), el('span', wearLine)) : null,
      !wearing && chk.wearNow ? el('div', { class: 'base-room-hint' }, icon('backpack', 14),
        el('span', `Your pack is full, so you will wear the ${item.name} straight away: everything you carry${state.profile.equipped?.backpack ? `, and the ${state.items[state.profile.equipped.backpack]?.name || 'old pack'},` : ''} goes into it.`)) : null,
      view.done && !view.refusal && performance.now() - view.done.at < 12000 ? el('div', { class: 'base-bought', role: 'status' }, icon('check', 14), el('span', view.done.text)) : null,
      view.refusal && performance.now() - view.refusal.at < 12000 ? el('div', { class: 'base-refusal', role: 'status' }, icon('warning', 14), el('span', view.refusal.text)) : null,
      issues.length && !chk.owned ? el('div', { class: 'base-reqs' }, issues.map((i) => issueRow(i.text))) : null,
      chk.noRoom && !chk.owned && !(wearing && chk.wear.ok) ? el('div', { class: 'base-room-hint' }, chk.tidyFits
        ? [el('span', 'Tidied, your pack would have room for it.'),
          button('Tidy my pack', { small: true, icon: 'sort', onClick: () => api.send('tidy', { where: 'inventory' }, 'page') })]
        : el('span', 'Leave something in your cabin storage, or take something out of your pack, to make room.')) : null);
    fill(detail, el('div', { class: 'base-shop-scroll' },
      itemTitle(item),
      footprintTag(item, true),
      el('p', { class: 'base-desc' }, item.desc),
      prosCons(item),
      chk.requirements.length ? el('div', { class: 'base-block' }, sectionTitle('Requirements'), el('div', { class: 'base-reqs' }, chk.requirements.map(reqRow))) : null,
      modChips(item.mods) ? el('div', { class: 'base-block' }, sectionTitle('Stat changes'), modChips(item.mods)) : null,
      comparison(item),
      carried ? el('div', { class: 'base-muted' }, `You are carrying ${carried}.`) : null),
      buy);
  }

  function renderUpgradeDetail(owned, selId) {
    const entry = owned.find((o) => o.item.id === selId);
    if (!entry) { fill(detail, emptyState('Choose a piece of gear to see its upgrades.')); return; }
    const { item, where } = entry;
    fill(detail, el('div', { class: 'base-shop-scroll' },
      itemTitle(item),
      el('div', { class: 'base-muted' }, where === 'equipped' ? 'Currently equipped' : where === 'backpack' ? 'In your backpack' : 'In cabin storage'),
      sectionTitle('Upgrades'),
      item.upgrades.map((u) => upgradeCard(api, item, u)),
      el('div', { class: 'base-muted' }, 'Some upgrades need a workshop in your cabin or a higher rank.')));
  }

  // --- render ------------------------------------------------------------------
  function render() {
    if (!state.profile) return;
    let fullNote = false;
    fill(chips, creditsChip(state.profile.credits || 0, 'big'));
    bar.setActive(view.tab);
    const finn = Object.values(state.npcs).find((n) => n.id === 'finn');
    frame.setTitle("Finn's Field Supply", finn ? `${finn.name}, ${finn.role}` : 'Outfitters');
    let item = null;
    if (view.tab === 'upgrades') {
      const owned = L.upgradableItems(state.profile, state.items);
      if (!owned.some((o) => o.item.id === view.sel.upgrades)) view.sel.upgrades = owned[0]?.item.id || null;
      renderUpgradeList(owned, view.sel.upgrades);
      renderUpgradeDetail(owned, view.sel.upgrades);
      item = owned.find((o) => o.item.id === view.sel.upgrades)?.item || null;
    } else {
      const stock = stockFor(view.tab);
      if (!stock.some((s) => s.id === view.sel[view.tab])) view.sel[view.tab] = stock[0]?.id || null;
      item = stock.find((s) => s.id === view.sel[view.tab]) || null;
      fullNote = renderList(stock, view.sel[view.tab]);
      if (item) renderItemDetail(item); else fill(detail, emptyState('Nothing to show.'));
    }
    roomNote.hidden = !fullNote;
    fill(roomNote, fullNote ? [icon('backpack', 14), el('span', 'Your pack is full: tidy it, or leave something in your cabin storage.')] : null);
    fill(finnLine, icon('shop', 16), el('span', { class: 'base-hand' }, `${finn?.name || 'Finn'}: "${L.finnLine(view.tab === 'upgrades' ? null : item, view.tab)}"`));
  }

  bus.on('profile', () => { if (isOpen) render(); });
  ctx.ui.register('shop', {
    root,
    open(data = {}) {
      isOpen = true;
      if (data.tab && TABS.some((t) => t.id === data.tab)) view.tab = data.tab;
      snd('open');
      render();
    },
    close() { isOpen = false; },
    overlay: false,
    closable: true,
  });
  return { render };
}
