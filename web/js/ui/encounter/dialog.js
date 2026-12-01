// Screen "dialog": NPC conversation (spec §16, §28 screen 17).
// A large procedural portrait, a name/role plate, the NPC's standing with their faction,
// lines revealed one at a time (click / Space), then the choices. Quest offers show the
// quest's summary, objectives and rewards; turn-ins show what is being paid out.
import { progressBar, label } from '../kit.js';
import { el, fill, button, ico, sound, reducedMotion } from './shell.js';
import { drawPortrait } from './portrait.js';
import { dialogView, LineCursor, repTier, factionName } from './logic.js';
import { rewardLines, objectiveProgress } from './rewardlogic.js';

const CHAR_MS = 16;
const PENDING_TIMEOUT_MS = 4000;
const SHOP_SUPPRESS_MS = 5000; // a slow server echo must not pull the conversation back over the shop

/** The number key label of choice i (0-based): 1-9, then 0 for the tenth, none after. */
export function choiceKey(i) { return i < 9 ? String(i + 1) : i === 9 ? '0' : ''; }
/** The choice index a key code picks (Digit1 → 0 … Digit9 → 8, Digit0 → 9), or -1. */
export function choiceIndex(code) {
  const m = /^(?:Digit|Numpad)([0-9])$/.exec(code || '');
  if (!m) return -1;
  return m[1] === '0' ? 9 : Number(m[1]) - 1;
}

/**
 * [R4] What a number key does in a conversation. It is never lost: while a line is
 * still typing, or more lines wait, the first press shows the rest of the speech and
 * the choices ('reveal'); once the choices are up it picks one ('choose').
 * @returns 'reveal' | 'choose' | 'none'
 */
export function numberKeyAction({ typing = false, atEnd = true, choices = [], index = -1 } = {}) {
  if (index < 0) return 'none';
  if (typing || !atEnd) return 'reveal';
  return choices[index] ? 'choose' : 'none';
}

/**
 * [S1] The number a key stands for: its code (Digit1, Numpad1), else its key ('1') for
 * keyboards and tools that send no code. -1 when it is not a number.
 */
export function keyChoiceIndex(e) {
  const i = choiceIndex(e?.code);
  if (i >= 0) return i;
  if (e?.code && /^(Digit|Numpad)/.test(e.code)) return -1;
  return /^[0-9]$/.test(e?.key || '') ? (e.key === '0' ? 9 : Number(e.key) - 1) : -1;
}

/**
 * [S1] Round 9 (second friend test): "Dialogue choices show 1/2/3 number badges, but
 * pressing the number keys did nothing." Played with real key events, the keys worked
 * in a plain conversation; they were lost at a hand-in, where the reward card opened
 * over the dialogue and took the keys while Mara's lines typed unseen behind it. The
 * whole key rule, in one place:
 *   - only while the conversation is in front (not under the reward card, not while it
 *     waits for that card to close), never on a key repeat or in a text field;
 *   - Space / Enter advance (a focused button clicks itself);
 *   - a number shows the rest of the speech while it is typing or more lines wait
 *     ('reveal'), then picks that choice ('choose').
 * @returns {{act: 'none'|'advance'|'reveal'|'choose', index: number}}
 */
export function dialogKeyAction(e, { top, view, typing = false, atEnd = true, held = false } = {}) {
  const none = { act: 'none', index: -1 };
  if (!e || !dialogInFront(top) || held || e.repeat) return none;
  const tag = e.target?.tagName || '';
  if (tag === 'INPUT' || tag === 'TEXTAREA') return none;
  if (e.code === 'Space' || e.code === 'Enter') return tag === 'BUTTON' ? none : { act: 'advance', index: -1 };
  const index = keyChoiceIndex(e);
  if (index < 0 || !view) return none;
  const act = numberKeyAction({ typing, atEnd, choices: view.choices || [], index });
  return act === 'none' ? none : { act, index };
}

/**
 * [S1] Is the conversation itself in front of the player? Only then does it type, speak
 * and take keys. Round 9 friend test: the reward card opens over the dialogue at a
 * hand-in, and Mara's lines (the ones that point on to Finn and June) typed and spoke
 * unseen behind it; when the card closed, the speech was over and number keys had been
 * going to the card. The conversation now waits under the card and starts its lines
 * again when it is back on top.
 */
export function dialogInFront(top) { return top === 'dialog'; }

/**
 * [R4] The faction panel beside a portrait. The reward says "+15 Field Naturalists";
 * the panel must read as that same faction reputation (not a personal standing with
 * the speaker), with the live number: the turn-in node is dressed before the reward
 * is paid, so the profile's value wins over the node's.
 */
export function repPanel(faction, nodeRep, profileRep, name, person = '') {
  const rep = Number.isFinite(profileRep) ? profileRep : Number.isFinite(nodeRep) ? nodeRep : 0;
  const t = repTier(rep);
  // The same words as the reward card and the character page (menu/logic.js standingOf):
  // the number is the faction's reputation, the word is how this person knows you.
  return {
    rep, title: `${name} reputation`, value: `${rep}`,
    standing: person ? `${person} knows you as: ${t.name}` : t.name,
    next: t.next ? `${t.next} at ${t.nextMin} reputation` : 'As high as it goes',
  };
}

export function createDialog(ctx) {
  const { state, net, bus, ui } = ctx;
  const S = { node: null, view: null, cursor: new LineCursor([]), shown: 0, typing: false, pending: false, shopAt: 0, npc: '' };
  let typeTimer = 0, pendingTimer = 0;
  const portraitCache = new Map();

  const portraitBox = el('div', { class: 'enc-portrait' });
  const plate = el('div', { class: 'enc-plate' });
  const repBox = el('div', { class: 'enc-rep' });
  const speech = el('div', { class: 'enc-speech' });
  const choicesBox = el('div', { class: 'enc-choices' });
  const questBox = el('div', { class: 'enc-quest-card' });
  const root = el('div', { class: 'enc-root enc-full enc-dialog' },
    el('div', { class: 'enc-backdrop' }),
    el('div', { class: 'enc-card enc-dialog-card' },
      el('div', { class: 'enc-dialog-left' }, portraitBox, plate, repBox),
      el('div', { class: 'enc-dialog-right' }, speech, questBox, choicesBox)));

  /* --------------------------------------------------------------- helpers */

  function npcDef() { return state.npcs[S.node?.npc] || null; }

  function renderPortrait() {
    const def = npcDef() || { id: S.node?.npc || 'npc', name: S.node?.name, look: {} };
    let canvas = portraitCache.get(def.id);
    if (!canvas) {
      try { canvas = drawPortrait(def); } catch (err) { console.warn('[encounter] portrait failed', err); canvas = el('div', { class: 'enc-portrait-canvas' }); }
      portraitCache.set(def.id, canvas);
    }
    fill(portraitBox, canvas);
    fill(plate,
      el('div', { class: 'enc-plate-name' }, S.node?.name || def.name || 'Someone'),
      el('div', { class: 'enc-plate-role' }, S.node?.role || def.role || ''));
    const faction = def.faction;
    if (!faction) return fill(repBox);
    const rp = repPanel(faction, S.node?.rep, state.profile?.rep?.[faction], factionName(faction), S.node?.name || def.name || '');
    const t = repTier(rp.rep);
    const bar = progressBar(t.progress, 1, { height: 8 });
    bar.classList.add('enc-rep-bar');
    fill(repBox,
      el('div', { class: 'enc-rep-title', title: 'Your reputation with this faction: quest rewards add to it' }, ico('reputation', 15), rp.title),
      el('div', { class: 'enc-rep-tier' }, rp.value),
      bar,
      el('div', { class: 'enc-rep-next' }, rp.standing, el('br'), `Next: ${rp.next}`));
  }

  /* ------------------------------------------------------------ speech text */

  function stopTyping() { clearInterval(typeTimer); typeTimer = 0; S.typing = false; }

  function startLine() {
    stopTyping();
    // [S1] Under another screen (the reward card at a hand-in) the line waits, unseen and
    // unspoken, and starts when the conversation is back in front (see 'ui:close').
    if (!dialogInFront(ui.top)) { S.held = true; S.shown = 0; renderSpeech(); return; }
    S.held = false;
    const text = S.cursor.current;
    // [voices hook] the speaker says the line (web/js/voices); the typing keeps pace with the clip.
    const voice = ctx.voices?.line?.(S.node?.npc, text, { next: S.cursor.lines.slice(S.cursor.index + 1), tickMs: CHAR_MS });
    if (!text) { S.shown = 0; return renderSpeech(); }
    if (reducedMotion()) { S.shown = text.length; return renderSpeech(); }
    S.shown = 0; S.typing = true;
    typeTimer = setInterval(() => {
      S.shown = Math.min(text.length, S.shown + (voice?.step || 2)); // [voices hook] step
      if (S.shown >= text.length) { stopTyping(); renderSpeech(); renderChoices(); } else renderSpeechText();
    }, CHAR_MS);
    renderSpeech();
  }

  function renderSpeechText() {
    const t = speech.querySelector('.enc-line-text');
    if (t) t.textContent = S.cursor.current.slice(0, S.shown);
  }

  function renderSpeech() {
    if (!S.view || S.view.lines.length === 0) return fill(speech);
    const text = S.cursor.current;
    const more = !S.cursor.atEnd;
    const done = !S.typing;
    fill(speech,
      el('div', { class: 'enc-bubble', role: 'button', tabindex: 0, onclick: advance },
        el('div', { class: 'enc-line-text' }, text.slice(0, S.shown)),
        el('div', { class: 'enc-advance' + (done && more ? ' show' : '') }, more ? 'Click or press Space to continue' : '', more ? ico('forward', 14) : null),
        S.view.lines.length > 1 ? el('div', { class: 'enc-dots', 'aria-hidden': 'true' }, S.view.lines.map((_, i) => el('i', { class: i === S.cursor.index ? 'on' : i < S.cursor.index ? 'past' : '' }))) : null));
  }

  /** Show the whole speech at once: the last line, fully typed, and the choices. */
  function revealAll() {
    if (!S.view) return;
    stopTyping();
    if (!S.cursor.atEnd) ctx.voices?.stop?.('skip'); // [voices hook] skipping ahead cuts the voice
    while (S.cursor.advance()) { /* to the last line */ }
    S.shown = S.cursor.current.length;
    renderSpeech(); renderChoices();
  }

  function advance() {
    if (!S.view) return;
    if (S.typing) { S.shown = S.cursor.current.length; stopTyping(); renderSpeech(); renderChoices(); return; }
    if (S.cursor.advance()) { sound(ctx, 'page'); startLine(); renderChoices(); }
  }

  /* --------------------------------------------------------- quest + choices */

  function renderQuest() {
    const n = S.node;
    const def = n?.quest ? state.quests[n.quest] : null;
    const reward = n?.rewards || def?.rewards;
    const showCard = S.cursor.atEnd && !S.typing && (def || n?.rewards);
    questBox.hidden = !showCard;
    if (!showCard) return fill(questBox);
    const qs = state.profile?.quests?.[def?.id];
    const lines = rewardLines(reward, state.items, { regions: state.regions, quests: state.quests, collectibles: state.collectibles });
    fill(questBox,
      def ? el('div', { class: 'enc-quest-head' }, ico('quest', 18), el('div', {},
        el('div', { class: 'enc-quest-name' }, def.name), el('div', { class: 'enc-quest-cat' }, label(def.category)))) : el('div', { class: 'enc-quest-head' }, ico('xp', 18), el('div', { class: 'enc-quest-name' }, 'Your reward')),
      def?.summary ? el('p', { class: 'enc-quest-summary' }, def.summary) : null,
      def?.story && qs?.status !== 'active' && qs?.status !== 'complete' && qs?.status !== 'turned_in'
        ? el('p', { class: 'enc-quest-story' }, def.story) : null,
      def?.objectives?.length ? el('ul', { class: 'enc-objectives' }, def.objectives.map((o) => {
        const p = objectiveProgress(o, qs);
        return el('li', { class: p.done ? 'done' : '' }, ico(p.done ? 'check' : 'note', 14), el('span', {}, o.text), p.need > 1 ? el('em', {}, `${p.have}/${p.need}`) : null);
      })) : null,
      lines.length ? el('div', { class: 'enc-reward-lines' }, el('span', { class: 'enc-reward-title' }, qs?.status === 'turned_in' ? 'Paid out' : 'Reward'),
        lines.map((l) => el('span', { class: 'enc-pill' }, ico(l.icon, 15), l.text))) : null);
  }

  function renderChoices() {
    renderQuest();
    const ready = S.view && S.cursor.atEnd && !S.typing && !S.held; // [S1] not while waiting under another screen
    choicesBox.hidden = !ready || S.view.choices.length === 0;
    if (choicesBox.hidden) return fill(choicesBox);
    fill(choicesBox, S.view.choices.map((c, i) => {
      const variant = c.kind === 'accept' || c.kind === 'turnin' ? 'primary' : c.kind === 'decline' || c.kind === 'bye' ? 'ghost' : 'secondary';
      const b = button(c.text, { variant, icon: c.kind === 'shop' ? 'shop' : c.kind === 'turnin' ? 'check' : c.kind === 'accept' ? 'quest' : undefined, disabled: S.pending, onClick: () => choose(c) });
      b.classList.add('enc-choice', 'kind-' + c.kind);
      const key = choiceKey(i);
      if (key) b.prepend(el('span', { class: 'enc-choice-key' }, key));
      // The way out stays in view at the bottom of the card, however long the list.
      if (c.kind === 'bye') Object.assign(b.style, { position: 'sticky', bottom: '0', zIndex: '1', backgroundColor: 'var(--paper-light)', boxShadow: '0 -8px 12px -4px var(--paper-light)' });
      return b;
    }));
  }

  function choose(c) {
    if (S.pending || !S.node) return;
    sound(ctx, c.kind === 'accept' || c.kind === 'turnin' ? 'reward' : 'click');
    net.send('dialogChoice', { npc: S.node.npc, choice: c.id });
    if (c.kind === 'bye') { ui.close('dialog'); return; }
    S.pending = true;
    clearTimeout(pendingTimer);
    pendingTimer = setTimeout(() => { S.pending = false; if (ui.isOpen('dialog')) renderChoices(); }, PENDING_TIMEOUT_MS);
    if (c.kind === 'shop') { S.shopAt = Date.now(); S.backFromShop = S.node.npc; ui.open('shop'); return; }
    renderChoices();
  }

  /* ----------------------------------------------------------------- opening */

  /** Show a node. Keeps the current line position when the same node is re-rendered. */
  function show(node, fresh) {
    const view = dialogView(node);
    S.node = node; S.view = view;
    if (fresh) {
      S.cursor = new LineCursor(view.lines);
      S.pending = false; clearTimeout(pendingTimer);
    }
    renderPortrait();
    if (fresh) startLine(); else renderSpeech();
    renderChoices();
  }

  // Space / Enter advance the conversation; 1-9 and 0 (the tenth) pick a choice.
  window.addEventListener('keydown', (e) => {
    // [S1] one pure rule (dialogKeyAction, tested with keyboard events in every state)
    const k = dialogKeyAction(e, { top: ui.top, view: S.view, typing: S.typing, atEnd: S.cursor.atEnd, held: S.held });
    if (k.act === 'none') return;
    e.preventDefault(); e.stopPropagation();
    if (k.act === 'advance') advance();
    else if (k.act === 'choose') choose(S.view.choices[k.index]);
    else revealAll();
  }, true);

  // Escape: the screen is registered non-closable (so it cannot be dismissed mid-offer);
  // allow it once the conversation offers a way out.
  bus.on('action:escape', () => {
    if (ui.top === 'dialog' && S.view?.canEscape) { sound(ctx, 'close'); ui.close('dialog'); }
  });

  bus.on('profile', () => { if (ui.isOpen('dialog') && S.node) { renderPortrait(); renderQuest(); } });

  // [S1] Another screen over the conversation (the reward card at a hand-in): stop typing
  // and speaking, and go back to the node's first line; it plays when the card closes.
  bus.on('ui:open', ({ name, held } = {}) => {
    if (held || name === 'dialog' || !S.view || !ui.isOpen('dialog') || dialogInFront(ui.top) || S.held) return;
    stopTyping();
    ctx.voices?.stop?.('skip'); // [voices hook] the voice waits with the words
    S.cursor = new LineCursor(S.view.lines);
    S.held = true; S.shown = 0;
    renderSpeech(); renderChoices();
  });
  bus.on('ui:close', ({ name } = {}) => {
    if (name === 'dialog' || !S.held || !S.view || !dialogInFront(ui.top)) return;
    startLine(); renderChoices();
  });

  // [R4] "Let me see what you have" opens the shop; closing the shop comes back to the
  // conversation (the speaker's main menu) instead of dropping the player into the
  // field, so the rest of what Finn offers is still one key away.
  bus.on('ui:close', ({ name, anyOpen } = {}) => {
    if (name !== 'shop' || !S.backFromShop) return;
    const npc = S.backFromShop;
    S.backFromShop = '';
    if (anyOpen) return; // something else took over (the cabin, a reward)
    S.shopAt = 0;
    net.send('dialogChoice', { npc, choice: 'hub' });
  });

  ui.register('dialog', {
    root,
    overlay: false,
    closable: false,
    open(node) {
      if (!node || typeof node !== 'object') return;
      show(node, true);
      sound(ctx, 'open');
    },
    close() { stopTyping(); clearTimeout(pendingTimer); S.pending = false; S.held = false; S.node = null; S.view = null; },
  });

  return {
    /** Handle a server `dialog` node: empty closes, otherwise (re)opens. */
    receive(node) {
      const v = dialogView(node);
      if (v.empty) { if (ui.isOpen('dialog')) ui.close('dialog'); return; }
      // A shop choice already moved on to the shop; ignore the conversation's echo.
      if (Date.now() - S.shopAt < SHOP_SUPPRESS_MS && ui.isOpen('shop')) return;
      ui.open('dialog', node);
    },
  };
}
