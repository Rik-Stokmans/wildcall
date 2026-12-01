// Quest Log: Active / Available / Completed tabs, quests grouped by category with icons,
// and a detail pane with story, objectives, hints, rewards and tracking.

import { el, fill, icon, button, progressBar, itemCard, confirmDialog } from '../kit.js';
import {
  questTabs, groupByCategory, objectiveRows, questProgress, giverName, turnInText, availableText, rewardLines, readyToTurnIn, categoryInfo,
  objectiveConditions, requirementRows, lockedQuests, suggestedQuest, laterView,
} from './quest-logic.js';
import { formatDay, plural } from './format.js';
import { personPos } from '../hud/quest.js'; // [S1] where a giver stands
import { screenRoot, sheet, emptyNote, chip, sectionTitle, keepScroll, uiSound } from './widgets.js';

const TABS = [
  { id: 'active', label: 'Active' },
  { id: 'available', label: 'Available' },
  { id: 'completed', label: 'Completed' },
];

export function createQuestScreen(ctx) {
  const root = screenRoot(ctx, 'quests');
  const frame = sheet(ctx, 'quests', { title: 'Quest Log', subtitle: '', ico: 'quest', className: 'jr-quests' });
  root.appendChild(frame.panel);
  // later: the quiet "Later" disclosure (quests not yet open) is folded away until asked.
  const st = { tab: 'active', sel: null, later: false };
  let isOpen = false;

  function render() {
    if (!isOpen || !ctx.state.profile) return;
    const restore = keepScroll(frame.panel);
    const profile = ctx.state.profile;
    const tabs = questTabs(Object.values(ctx.state.quests), profile.quests);
    const list = tabs[st.tab];
    // Quests in sight but still gated by rank or reputation (shown under Available).
    const locked = st.tab === 'available' ? lockedQuests(Object.values(ctx.state.quests), profile, { ranks: ctx.state.ranks, quests: ctx.state.quests }) : [];
    // [R4] A beginner sees only what can be started now: the quests not yet open sit
    // behind one folded "Later" line with a count, and only open when asked.
    const later = laterView(locked, st.later);
    const all = [...list, ...later.rows];
    // One quest is marked "Suggested": the next step when the player wonders what now.
    st.suggested = suggestedQuest(profile.quests);
    if (!all.some((e) => e.def.id === st.sel)) st.sel = (all.some((e) => e.def.id === st.suggested) ? st.suggested : all[0]?.def.id) || null;
    const entry = all.find((e) => e.def.id === st.sel);
    const ready = readyToTurnIn(profile.quests);
    frame.setSubtitle(ready ? `${plural(ready, 'quest')} ready to turn in` : '');

    fill(frame.headRight, el('div', { class: 'jr-pilltabs', role: 'tablist' }, TABS.map((t) => el('button', {
      type: 'button', role: 'tab', class: 'jr-pilltab' + (t.id === st.tab ? ' active' : ''),
      onclick: () => { if (st.tab !== t.id) { st.tab = t.id; st.sel = null; uiSound(ctx, 'page'); render(); } },
    }, t.label, el('span', { class: 'jr-pilltab-n' }, String(tabs[t.id].length))))));

    const groups = groupByCategory(list);
    fill(frame.body,
      el('div', { class: 'jr-qlist', 'data-scroll': 'qlist' },
        groups.length ? groups.map((g) => el('div', { class: 'jr-group' },
          el('div', { class: 'jr-qcat' }, icon(g.icon, 16), el('span', g.label), el('small', String(g.entries.length))),
          g.entries.map((e) => questRow(e))))
          : emptyNote(emptyText(st.tab), 'quest'),
        later.count ? el('div', { class: 'jr-group jr-group-locked' },
          el('button', {
            type: 'button', class: 'jr-qcat jr-later-toggle', 'aria-expanded': String(later.open),
            title: later.open ? 'Fold these away' : 'Quests that open as you earn rank and trust',
            style: { width: '100%', background: 'none', border: '0', cursor: 'pointer', font: 'inherit', color: 'inherit', textAlign: 'left', opacity: later.open ? '1' : '.72' },
            onclick: () => { st.later = !st.later; if (!st.later && locked.some((e) => e.def.id === st.sel)) st.sel = null; uiSound(ctx, 'click'); render(); },
          }, icon(later.open ? 'lock' : 'forward', 14), el('span', later.label), el('small', String(later.count))),
          later.rows.map((e) => questRow(e))) : null),
      el('div', { class: 'jr-qdetail', 'data-scroll': 'qdetail' }, entry ? questDetail(entry) : emptyNote('Choose a quest to read its details.', 'journal')));
    restore();
  }

  function emptyText(tab) {
    if (tab === 'active') return 'No active quests. Talk to people around the valley, or check the research board in your cabin.';
    if (tab === 'available') return 'Nothing is on offer right now. New opportunities appear as you explore and earn trust.';
    return 'No quests completed yet.';
  }

  function questRow({ def, state }) {
    const prog = questProgress(def, state);
    const readyNow = state.status === 'complete';
    return el('button', {
      type: 'button', class: 'jr-qrow' + (def.id === st.sel ? ' selected' : '') + (readyNow ? ' ready' : '') + (state.status === 'locked' ? ' locked' : ''),
      onclick: () => { st.sel = def.id; uiSound(ctx, 'click'); render(); },
    },
    el('span', { class: 'jr-qrow-main' }, el('b', def.name), el('small', readyNow ? 'Ready to turn in' : state.status === 'turned_in' ? `Completed ${formatDay(state.day)}`
      : state.status === 'available' ? (def.id === st.suggested ? `Suggested · ${giverName(def.giver, ctx.state.npcs)}` : giverName(def.giver, ctx.state.npcs))
        : state.status === 'locked' ? lockedSummary(def) : `${prog.done} of ${prog.total} steps`)),
    def.id === st.suggested && state.status === 'available' ? el('span', { class: 'jr-qrow-pin amber', title: 'Suggested next' }, icon('star', 14)) : null,
    state.tracked ? el('span', { class: 'jr-qrow-pin', title: 'Tracked' }, icon('pin', 14)) : null,
    readyNow ? el('span', { class: 'jr-qrow-pin amber', title: 'Ready to turn in' }, icon('check', 14)) : null);
  }

  /** "Needs 40 Rangers reputation" — the first thing still missing. */
  function lockedSummary(def) {
    const miss = requirementRows(def, ctx.state.profile, { ranks: ctx.state.ranks, quests: ctx.state.quests }).find((r) => !r.met);
    if (!miss) return giverName(def.giver, ctx.state.npcs);
    return miss.short;
  }

  function requirementsBlock(def, state) {
    const reqs = requirementRows(def, ctx.state.profile, { ranks: ctx.state.ranks, quests: ctx.state.quests });
    if (!reqs.length || state.status === 'turned_in' || state.status === 'active' || state.status === 'complete') return null;
    return [sectionTitle('Requirements', reqs.every((r) => r.met) ? 'all met' : 'not yet met'),
      el('ul', { class: 'jr-reqs' }, reqs.map((r) => el('li', { class: 'jr-req ' + (r.met ? 'met' : 'unmet') },
        el('span', { class: 'jr-req-icon' }, icon(r.met ? 'check' : r.kind === 'rep' ? 'reputation' : 'lock', 13)),
        el('span', { class: 'jr-req-text' }, r.text),
        r.kind === 'rep' ? el('span', { class: 'jr-req-standing' },
          progressBar(Math.min(r.have, r.need), r.need, { height: 6 }), el('b', `${r.have} / ${r.need}`))
          : r.kind === 'rank' && !r.met ? el('span', { class: 'jr-req-standing' }, el('small', `you are ${/^[aeiou]/i.test(r.have) ? 'an' : 'a'} ${r.have}`)) : null)))];
  }

  function questDetail({ def, state }) {
    const rows = objectiveRows(def, state);
    // A quest not yet open reads as a preview: every step dim, no hints yet.
    if (state.status === 'locked') for (const r of rows) { r.status = 'locked'; r.hint = ''; }
    const prog = questProgress(def, state);
    const cat = categoryInfo(def.category);
    const rewards = rewardLines(def.rewards, { regions: ctx.state.regions, quests: ctx.state.quests, lore: ctx.state.lore, rep: ctx.state.profile?.rep, items: ctx.state.items });
    const items = (def.rewards?.items || []).map((id) => ctx.state.items[id]).filter(Boolean);
    const active = state.status === 'active' || state.status === 'complete';
    const npcs = ctx.state.npcs;

    return el('div', { class: 'jr-qd' },
      el('div', { class: 'jr-qd-top' },
        el('div', { class: 'jr-sp-chips' }, chip(cat.label, { ico: cat.icon }),
          state.tracked ? chip('Tracked', { tone: 'good', ico: 'pin' }) : null,
          def.id === st.suggested && state.status === 'available' ? chip('Suggested', { tone: 'amber', ico: 'star' }) : null,
          def.giver === 'board' ? chip('Research contract', { tone: 'amber' }) : null),
        el('h2', def.name),
        el('div', { class: 'jr-muted' }, `From ${giverName(def.giver, npcs)}`)),
      state.status === 'complete' ? el('div', { class: 'jr-banner' }, icon('check', 18), el('span', turnInText(def, npcs)), showOnMap(def)) : null,
      state.status === 'available' ? el('div', { class: 'jr-banner soft' }, icon('info', 18), el('span', availableText(def, npcs, { pois: ctx.state.pois })), showOnMap(def)) : null,
      state.status === 'locked' ? el('div', { class: 'jr-banner soft locked' }, icon('lock', 18), el('span', `Not yet open. ${giverName(def.giver, npcs)} will offer it once you meet the requirements below.`)) : null,
      def.summary ? el('p', { class: 'jr-qsummary' }, def.summary) : null,
      def.story ? el('p', { class: 'jr-qstory' }, def.story) : null,
      requirementsBlock(def, state),
      sectionTitle('Objectives', prog.total ? `${prog.done} of ${prog.total}` : ''),
      prog.total ? progressBar(prog.done, prog.total, { height: 8 }) : null,
      el('ul', { class: 'jr-objs' }, rows.map((r) => el('li', { class: 'jr-obj ' + r.status },
        el('span', { class: 'jr-obj-check' }, r.done ? icon('check', 13) : ''),
        el('span', { class: 'jr-obj-body' },
          el('span', { class: 'jr-obj-text' }, r.text, r.need > 1 ? el('b', { class: 'jr-obj-count' }, ` ${r.have}/${r.need}`) : null),
          objConditions(r, active),
          r.hint ? el('small', { class: 'jr-obj-hint' }, r.hint) : null)))),
      sectionTitle('Rewards'),
      (rewards.length || items.length) ? [
        el('ul', { class: 'jr-rewards' }, rewards.map((l) => el('li', { class: l.kind ? 'jr-reward-' + l.kind : '' }, icon(l.icon, 16), el('span', l.text),
          l.note ? el('small', { class: 'jr-reward-note' }, l.note) : null))),
        items.length ? el('div', { class: 'jr-reward-items' }, items.map((it) => itemCard(it, { compact: true }))) : null,
      ] : el('p', { class: 'jr-muted' }, 'The satisfaction of a job well done.'),
      active ? el('div', { class: 'jr-actions' },
        button(state.tracked ? 'Stop tracking' : 'Track quest', {
          variant: state.tracked ? 'secondary' : 'primary', icon: 'pin',
          onClick: () => { uiSound(ctx, 'click'); ctx.net.send('quest', { id: def.id, action: state.tracked ? 'untrack' : 'track' }); },
        }),
        !def.tutorial && state.status === 'active' ? button('Set aside', {
          variant: 'ghost', title: 'Put this quest down. You can pick it up again later.',
          onClick: async () => {
            if (await confirmDialog(`Set aside “${def.name}”? You can pick it up again later.`, { ok: 'Set aside', cancel: 'Keep it' })) ctx.net.send('quest', { id: def.id, action: 'abandon' });
          },
        }) : null) : null);
  }

  /**
   * [S1] Round 9: every quest on offer names its giver and shows where they stand: one
   * small button opens the map on that person (the desk's cabin for a contract).
   */
  function showOnMap(def) {
    const pos = def.giver === 'board' ? (ctx.state.pois?.cabin?.pos || ctx.state.welcome?.world?.home) : personPos(def.giver, { npcs: ctx.state.npcs, pois: ctx.state.pois });
    if (!pos || !Number.isFinite(pos.x)) return null;
    const b = button('Show on map', { variant: 'secondary', small: true, icon: 'map', onClick: () => { uiSound(ctx, 'click'); ctx.ui.open('map', { focus: { x: pos.x, z: pos.z } }); } });
    b.style.marginLeft = 'auto';
    b.style.flex = '0 0 auto';
    return b;
  }

  /** Where and how an objective counts, and for counted ones the credited tally as pips. */
  function objConditions(r, active) {
    // Skip words the objective already says ("Identify two species in Frostveil").
    const text = String(r.text || '').toLowerCase();
    const words = objectiveConditions(r.params, ctx.state.regions).filter((w) => !text.includes(w.replace(/^in /, '').toLowerCase()));
    if (!words.length && !(r.need > 1 && active)) return null;
    return el('span', { class: 'jr-obj-cond' },
      words.length ? el('span', { class: 'jr-obj-where' }, words.join(' · ')) : null,
      r.need > 1 && active && r.need <= 12 ? el('span', { class: 'jr-obj-pips', title: `${r.have} of ${r.need} counted so far` },
        Array.from({ length: r.need }, (_, i) => el('i', { class: i < r.have ? 'on' : '' }))) : null,
      r.need > 1 && active ? el('small', { class: 'jr-obj-credited' }, `${r.have} of ${r.need} counted`) : null);
  }

  ctx.bus.on('profile', () => { if (isOpen) render(); });

  return {
    root,
    closable: true,
    open(data = {}) {
      isOpen = true;
      if (data.tab && TABS.some((t) => t.id === data.tab)) st.tab = data.tab;
      if (data.quest) {
        const state = ctx.state.profile?.quests?.[data.quest];
        const tab = state && ({ active: 'active', complete: 'active', available: 'available', turned_in: 'completed' })[state.status];
        if (tab) { st.tab = tab; st.sel = data.quest; }
      }
      // Nothing under way: show what is on offer rather than an empty page.
      if (!data.tab && !data.quest && st.tab === 'active') {
        const tabs = questTabs(Object.values(ctx.state.quests), ctx.state.profile?.quests || {});
        if (!tabs.active.length && tabs.available.length) { st.tab = 'available'; st.sel = null; }
      }
      uiSound(ctx, 'open');
      render();
    },
    close() { isOpen = false; uiSound(ctx, 'close'); },
  };
}
