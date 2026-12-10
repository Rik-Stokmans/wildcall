// [MP] The Esc menu's "Players" page while on a server (docs/contract.md MP.8): you,
// then everyone else connected with how far away and which way they are. Nothing to
// click: "Leave server" sits in the menu's footer.

import { el, emptyState } from '../ui/kit.js';
import { relativeText, stanceWord, nameColor } from '../players/logic.js';
import { QUALITY_TEXT, companyText, REST_LINKED_TEXT } from './logic.js';

const row = (name, sub, you = false) => el('div', { class: 'pl-list-row' + (you ? ' you' : '') },
  el('span', { class: 'pl-list-hat', style: { background: nameColor(name) } }),
  el('span', { class: 'pl-list-name' }, name || 'A friend', you ? el('small', ' (you)') : null),
  el('span', { class: 'pl-list-sub' }, sub || ''));

export function renderPlayers(ctx) {
  const link = ctx.link;
  if (!link?.linked) return emptyState('npc', 'Not on a server', 'Play with friends from the title screen.');
  const me = ctx.player?.pos || null;
  const others = [];
  for (const [id, name] of link.roster) {
    const p = ctx.players?.get(id) || null;
    const where = p && me ? relativeText(me, p) : 'somewhere in the valley';
    const doing = p ? stanceWord(p.stance, p.move) : '';
    others.push({ name, sub: [where, doing].filter(Boolean).join(' · '), d: p && me ? Math.hypot(p.x - me.x, p.z - me.z) : Infinity });
  }
  others.sort((a, b) => a.d - b.d || a.name.localeCompare(b.name));
  return el('div', { class: 'menu-cols pl-players' },
    el('div', { class: 'menu-col', 'data-scroll': 'pl-l' },
      el('section', { class: 'menu-section' },
        el('h3', { class: 'menu-h3' }, link.serverName || link.addr || 'The server'),
        el('p', { class: 'menu-note' }, `${companyText(others.length)} · ${QUALITY_TEXT[link.quality] || ''}`),
        el('div', { class: 'menu-card pl-list' },
          row(link.name || ctx.state.profile?.name || 'You', 'here', true),
          others.map((o) => row(o.name, o.sub))))),
    el('div', { class: 'menu-col', 'data-scroll': 'pl-r' },
      el('section', { class: 'menu-section' },
        el('h3', { class: 'menu-h3' }, 'Playing together'),
        el('div', { class: 'menu-card pl-about' },
          el('p', 'Everyone here shares the same birds, weather and time of day. A friend who walks up to a bird can scare it off for you too, and seed they scatter brings birds for everyone.'),
          el('p', REST_LINKED_TEXT),
          el('p', 'Your journal, photos, quests and gear stay yours, saved on this computer.'),
          el('p', { class: 'pl-about-addr' }, link.addr ? `Server address: ${link.addr}` : ''),
          el('p', { class: 'pl-about-addr' }, 'Leave server (below) takes you back to the title, and to your own adventure.')))));
}
