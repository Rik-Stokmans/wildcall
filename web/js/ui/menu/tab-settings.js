// Settings tab: every key in state.settings, the one controls reference, desktop options.
// Unlike the other tabs this one does NOT re-render on profile events (a refresh would drop
// a slider mid-drag); each control writes through state.setSetting and updates itself.
import { el, fill, button } from '../kit.js';
import { KEYMAP } from '../../core/input.js';
import { controlsReference, uncoveredControls, actionsInGroups } from './controls.js';
import { referenceGroups } from '../toolkeys/legend.js';
import { section, sfx } from './common.js';
import { narratorVoiceLabel } from '../journal/sky-logic.js';
import { probeNote, fullscreenKeys } from './shell-logic.js';

const pct = (v) => Math.round(v * 100) + '%';
const SLIDERS = [
  ['Sound', [
    ['volMaster', 'Master volume', 0, 1, 0.01, pct],
    ['volBirds', 'Birdsong', 0, 1, 0.01, pct],
    ['volAmbient', 'Ambience', 0, 1, 0.01, pct],
    ['volMusic', 'Music', 0, 1, 0.01, pct],
    ['volUI', 'Interface sounds', 0, 1, 0.01, pct],
  ]],
  ['View & controls', [
    ['sensitivity', 'Look sensitivity', 0.2, 3, 0.05, (v) => v.toFixed(2) + '×'],
    ['fov', 'Field of view', 50, 100, 1, (v) => Math.round(v) + '°'],
  ]],
];

export function renderSettings(ctx, st) {
  const { state } = ctx;
  const desktop = window.wildcallDesktop;

  const slider = ([key, name, min, max, step, fmt]) => {
    const out = el('output', fmt(state.settings[key]));
    const input = el('input', { type: 'range', min, max, step, value: state.settings[key], 'aria-label': name,
      oninput: (e) => { const v = Number(e.target.value); state.setSetting(key, v); out.textContent = fmt(v); paint(e.target); },
      onchange: () => sfx(ctx, 'click') });
    paint(input);
    return el('label', { class: 'menu-setting' }, el('span', { class: 'menu-setting-name' }, name), input, out);
  };
  const toggle = (key, name, hint) => {
    const b = el('button', { class: 'menu-switch' + (state.settings[key] ? ' on' : ''), type: 'button', role: 'switch',
      'aria-checked': String(!!state.settings[key]), 'aria-label': name,
      onclick: () => {
        const v = !state.settings[key];
        state.setSetting(key, v); b.classList.toggle('on', v); b.setAttribute('aria-checked', String(v)); sfx(ctx, 'click');
      } }, el('i'));
    return el('div', { class: 'menu-setting' }, el('span', { class: 'menu-setting-name' }, name, hint ? el('small', hint) : null), b);
  };
  const segmented = (key, name, options, after = null, hint = null) => {
    const wrap = el('div', { class: 'menu-seg', role: 'group', 'aria-label': name });
    const mark = () => wrap.querySelectorAll('button').forEach((b) => b.classList.toggle('on', b.dataset.v === state.settings[key]));
    for (const [v, text] of options) {
      wrap.appendChild(el('button', { type: 'button', dataset: { v }, onclick: () => { state.setSetting(key, v); mark(); sfx(ctx, 'click'); after?.(); } }, text));
    }
    mark();
    return el('div', { class: 'menu-setting' }, el('span', { class: 'menu-setting-name' }, name, hint ? el('small', hint) : null), wrap);
  };

  // The inner voice (docs/contract.md §8) is optional and off by default: while it is
  // off the card is one line; switched on, its volume and the recorded-voice state show.
  const narratorBody = el('div', { class: 'menu-card menu-settings-card' });
  const drawNarrator = () => {
    const on = state.settings.narrator && state.settings.narrator !== 'off';
    fill(narratorBody,
      segmented('narrator', 'Inner voice', [['off', 'Off'], ['sparse', 'Sparse'], ['normal', 'Normal'], ['chatty', 'Chatty']], drawNarrator,
        on ? null : 'Spoken thoughts of the naturalist; optional'),
      on ? slider(['volNarrator', 'Inner voice volume', 0, 1, 0.01, pct]) : null,
      on ? voiceInUse() : null);
  };
  const voiceInUse = () => {
    const recorded = narratorVoiceLabel(ctx.narrator) === 'Recorded voice';
    return recorded ? null : el('div', { class: 'menu-setting menu-voice-in-use' },
      el('span', { class: 'menu-setting-name' }, 'Voice', el('small', 'The recorded voice did not load: its lines show as captions')),
      el('span', { class: 'menu-pill amber' }, 'Captions only'));
  };
  drawNarrator();

  // The first-launch frame-rate check (core/quality-probe.js) may have chosen Low.
  let probeRecord = null;
  try { probeRecord = ctx.store?.machine?.get('qualityProbe', null); } catch { probeRecord = null; }
  const probeText = probeNote(probeRecord, state.settings.quality);

  const left = el('div', { class: 'menu-col', 'data-scroll': 'set-l' },
    SLIDERS.map(([title, rows]) => section(title, el('div', { class: 'menu-card menu-settings-card' }, rows.map(slider)))),
    // [voices hook] the people's recorded voices in conversations (web/js/voices), apart from the narrator.
    section('Conversations', el('div', { class: 'menu-card menu-settings-card' },
      toggle('spokenDialogue', 'Spoken dialogue', 'The people you meet say their lines aloud'),
      slider(['volVoices', 'Voices', 0, 1, 0.01, pct]))),
    section('Narrator', narratorBody),
    section('Comfort', el('div', { class: 'menu-card menu-settings-card' },
      toggle('invertY', 'Invert vertical look'),
      segmented('quality', 'Graphics quality', [['low', 'Low'], ['medium', 'Medium'], ['high', 'High']], null, probeText || null),
      toggle('hints', 'Tutorial hints', 'Gentle first-time tips'))),
    // [birds module hook] spotting aids (docs: web/js/birds/visibility.js).
    section('Spotting', el('div', { class: 'menu-card menu-settings-card' },
      toggle('birdOutline', 'Bird outline', 'A soft light edge on birds in clear sight'),
      toggle('leafFade', 'Leaf windows', 'Leaves right in front of a nearby bird thin out'),
      toggle('songRipples', 'Song ripples', 'Faint rings where a nearby bird is singing'), // [songsight hook]
      toggle('flightTrails', 'Flight trails', 'A faint streak behind a bird you scared off'))), // [birds flight hook]
    // [soundring hook] the ring around the centre of the view that shows where calls come from.
    section('Hearing aids', el('div', { class: 'menu-card menu-settings-card' },
      toggle('soundRing', 'Sound ring', 'Where each call comes from, around the centre of the view'),
      soundRingSize(ctx, sfx),
      // one card for the voice being followed (Q pins it), or a card for every voice
      segmented('clueCards', 'Clue cards', [['one', 'One at a time'], ['all', 'All']]))),
    // [minimap module hook] the corner map: on/off, heading-up or north-up, and its range.
    section('Minimap', el('div', { class: 'menu-card menu-settings-card' },
      toggle('minimap', 'Minimap', 'A small map in the top-left corner'),
      toggle('minimapRotate', 'Turns with you', 'Off: north stays up'),
      ctx.minimap ? minimapRange(ctx) : null)),
    // [MP] other players on a server: their names over their hats
    section('Playing together', el('div', { class: 'menu-card menu-settings-card' },
      toggle('playerTags', 'Name tags', 'Names over your friends when you play on a server'))),
    // Leaving the game lives in the menu's footer (Main menu, Quit to desktop).
    section('Game', el('div', { class: 'menu-card menu-settings-card' },
      el('div', { class: 'menu-setting' },
        el('span', { class: 'menu-setting-name' }, 'Fullscreen', el('small', `Or press ${fullscreenKeys(desktop?.platform)}`)),
        fullscreenButton(ctx, desktop)),
      desktop?.openLogs ? el('div', { class: 'menu-setting' },
        el('span', { class: 'menu-setting-name' }, 'Something odd?', el('small', 'Send the files in the log folder with a note of what happened')),
        logButton(ctx, desktop)) : null)));

  // [P8] ONE controls reference: the equipment card (every key and mouse button, grouped
  // by what you are doing), plus any key it does not mention yet.
  const extra = uncoveredControls(KEYMAP, actionsInGroups(referenceGroups(KEYMAP)));
  const keyRows = (rows) => el('div', { class: 'menu-card menu-keys' }, rows.map((r) =>
    el('div', { class: 'menu-keyrow' }, el('span', r.text), el('span', { class: 'menu-keycaps' }, r.keys.map((k) => el('kbd', k))))));
  const right = el('div', { class: 'menu-col', 'data-scroll': 'set-r' },
    // [toolkeys module hook] what each piece of equipment does, with its keys and mouse buttons
    ctx.toolkeys?.referenceCard
      ? [section('Controls', ctx.toolkeys.referenceCard({ plain: true, title: false })), extra.length ? section('More keys', keyRows(extra)) : null]
      : controlsReference(KEYMAP).map((sec) => section(sec.title, keyRows(sec.rows))));

  return el('div', { class: 'menu-cols menu-settings' }, left, right);
}

/** [minimap module hook] Near / far range of the minimap (kept by ctx.minimap, not a setting key). */
function minimapRange(ctx) {
  const wrap = el('div', { class: 'menu-seg', role: 'group', 'aria-label': 'Minimap range' });
  const mark = () => wrap.querySelectorAll('button').forEach((b) => b.classList.toggle('on', Number(b.dataset.v) === ctx.minimap.zoom));
  for (const [v, text] of [[0, 'Near'], [1, 'Far']]) {
    wrap.appendChild(el('button', { type: 'button', dataset: { v }, onclick: () => { ctx.minimap.setZoom(v); mark(); sfx(ctx, 'click'); } }, text));
  }
  mark();
  return el('div', { class: 'menu-setting' }, el('span', { class: 'menu-setting-name' }, 'Range', el('small', '120 m or 300 m around you')), wrap);
}

/** Paint the filled portion of a range track via a CSS variable. */
function paint(input) {
  const min = Number(input.min), max = Number(input.max);
  input.style.setProperty('--fill', ((Number(input.value) - min) / (max - min) * 100) + '%');
}

/** [P8] Opens <userData>/logs (engine.log and its older copies) in the file browser. */
function logButton(ctx, desktop) {
  const b = button('Open log folder', { icon: 'note', onClick: async () => {
    sfx(ctx, 'click');
    try { await desktop.openLogs(); } catch { /* the folder could not be opened; nothing else to do */ }
  } });
  return b;
}

function fullscreenButton(ctx, desktop) {
  const toggle = async () => {
    sfx(ctx, 'click');
    try {
      if (desktop?.toggleFullscreen) await desktop.toggleFullscreen();
      else if (document.fullscreenElement) await document.exitFullscreen();
      else await document.documentElement.requestFullscreen();
    } catch { /* fullscreen can be refused; nothing to do */ }
  };
  return button('Toggle', { icon: 'eye', onClick: toggle });
}

/** [soundring hook] Small / normal / large sound ring (settings.soundRingSize, default normal). */
function soundRingSize(ctx, sfx) {
  const { state } = ctx;
  const cur = () => state.settings.soundRingSize || 'normal';
  const wrap = el('div', { class: 'menu-seg', role: 'group', 'aria-label': 'Sound ring size' });
  const mark = () => wrap.querySelectorAll('button').forEach((b) => b.classList.toggle('on', b.dataset.v === cur()));
  for (const [v, text] of [['small', 'Small'], ['normal', 'Normal'], ['large', 'Large']]) {
    wrap.appendChild(el('button', { type: 'button', dataset: { v }, onclick: () => { state.setSetting('soundRingSize', v); mark(); sfx(ctx, 'click'); } }, text));
  }
  mark();
  return el('div', { class: 'menu-setting' }, el('span', { class: 'menu-setting-name' }, 'Ring size'), wrap);
}
