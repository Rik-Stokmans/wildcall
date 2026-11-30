// Spoken dialogue: the people you meet (Mara, Finn, June, Alder, …) speak their lines
// in their own recorded voices. ctx.voices = {
//   line(npc, text, {next, tickMs})  a dialogue line is shown: plays its clip (cutting the
//                                    previous line with a short fade) and returns
//                                    {step, dur} for the typing effect, or null when the
//                                    line is shown silently (no clip, setting off, no audio)
//   stop(reason)                     cut the voice (fade); the dialogue closes or skips ahead
//   get loaded / speakers / speaking
//   debug {log, level()}             diagnostics for the test harness
// }
// Settings: spokenDialogue (default on) and volVoices (default 0.9), in state.settings.
//
// Clips play on the audio engine's voice bus (ctx.audio.voice.play, route 'people'): they
// pass the master volume and limiter, and music and ambience duck under them as they do
// for the narrator. The narrator's own volume does not apply to them; volVoices does.
// The system's speech synthesis is never used: a line without a recording is just text.
// Files: logic.js (lookup, pacing, cache, the speaking state machine; unit tested).
import { createSpeaker, typingStep, validManifest, cutsVoice } from './logic.js';

const BASE = 'voice/npc/';
export const DEFAULTS = { spokenDialogue: true, volVoices: 0.9 };

const STYLE = `
.enc-dialog .enc-plate-name::after {
  content: ''; display: inline-block; width: 3px; height: 9px; margin-left: 10px; vertical-align: 2px;
  border-radius: 2px; background: currentColor; opacity: 0; color: var(--cream, #f5efe0);
  box-shadow: 5px -2px 0 0 currentColor, 10px 0 0 0 currentColor;
  transition: opacity .35s ease; margin-right: 10px;
}
.enc-dialog.voices-speaking .enc-plate-name::after { opacity: .55; animation: voices-breathe 1.6s ease-in-out infinite; }
@keyframes voices-breathe { 0%, 100% { opacity: .35; } 50% { opacity: .7; } }
@media (prefers-reduced-motion: reduce) { .enc-dialog.voices-speaking .enc-plate-name::after { animation: none; } }
`;

function injectStyle() {
  try {
    if (typeof document === 'undefined' || document.getElementById('voices-style')) return;
    const s = document.createElement('style');
    s.id = 'voices-style';
    s.textContent = STYLE;
    document.head.appendChild(s);
  } catch { /* no DOM */ }
}

export default {
  name: 'voices',

  init(ctx) {
    const { state, bus } = ctx;
    for (const [k, v] of Object.entries(DEFAULTS)) if (state?.settings && state.settings[k] === undefined) state.settings[k] = v;
    injectStyle();

    let manifest = null;
    let base = BASE;
    const logRing = [];
    let analyser = null;

    const audio = () => ctx.audio || null;
    const ac = () => audio()?.context || null;
    const setting = (k) => state?.settings?.[k] ?? DEFAULTS[k];

    function tap(node) {
      try {
        const a = ac();
        if (!a || !node) return;
        if (!analyser) { analyser = a.createAnalyser(); analyser.fftSize = 2048; }
        node.connect(analyser);
      } catch { /* diagnostics only */ }
    }

    const speaker = createSpeaker({
      manifest: () => manifest,
      enabled: () => setting('spokenDialogue') !== false,
      gain: () => clamp01(+setting('volVoices')),
      canPlay: () => !!ac() && typeof audio()?.voice?.play === 'function',
      now: () => performance.now() / 1000,
      later: (fn, ms) => setTimeout(fn, ms),
      async load(entry) {
        const r = await fetch(base + entry.file, { cache: 'force-cache' });
        if (!r.ok) throw new Error(`HTTP ${r.status}`);
        const bytes = await r.arrayBuffer();
        const a = ac();
        if (!a) throw new Error('no audio');
        return a.decodeAudioData(bytes);
      },
      play(buf, { gain, onEnded }) {
        const h = audio().voice.play(buf, { gain, onEnded, route: 'people' });
        tap(h?.g);
        return {
          stop() { try { h.stop(); } catch { /* ignore */ } },
          fade(s) {
            const g = h?.g?.gain, a = ac();
            if (!g || !a) { h.stop(); return; }
            const t = a.currentTime;
            try {
              g.cancelScheduledValues(t);
              g.setValueAtTime(g.value, t);
              g.linearRampToValueAtTime(0, t + s);
            } catch { h.stop(); return; }
            setTimeout(() => { try { h.stop(); } catch { /* ignore */ } }, s * 1000 + 40);
          },
          setGain(v) {
            const g = h?.g?.gain, a = ac();
            if (g && a && h.playing) g.setTargetAtTime(clamp01(v), a.currentTime, 0.05);
          },
        };
      },
      onChange({ speaking }) {
        try { document.querySelector('.enc-dialog')?.classList.toggle('voices-speaking', !!speaking); } catch { /* no DOM */ }
      },
      log(r) { logRing.push({ t: Math.round(performance.now()), ...r }); if (logRing.length > 200) logRing.shift(); },
    });

    // The manifest, once, at start. Absent (404) = a silent game.
    (async () => {
      try {
        const r = await fetch(BASE + 'manifest.json', { cache: 'no-cache' });
        if (!r.ok) return;
        const m = await r.json();
        if (!validManifest(m)) return;
        manifest = m;
        console.info(`[voices] ${Object.keys(m.lines).length} spoken lines for ${Object.keys(m.speakers || {}).length} people`);
      } catch { /* no pack */ }
    })();

    bus?.on?.('ui:close', ({ name } = {}) => { if (name === 'dialog') speaker.dispose(); });
    // Something opened over the conversation (the menu, the shop): cut cleanly. The reward,
    // rank-up, region and rare-find cards arrive with a hand-in and sit over the talking
    // person: the line goes on under them (cutting there silenced every thank-you).
    bus?.on?.('ui:open', ({ name } = {}) => { if (cutsVoice(name) && ctx.ui?.isOpen?.('dialog')) speaker.stop('screen'); });
    bus?.on?.('settings', ({ key, value } = {}) => {
      if (key === 'spokenDialogue' && value === false) speaker.stop('setting');
      if (key === 'volVoices') speaker.setGain(clamp01(+value));
    });

    ctx.voices = {
      line(npc, text, { next = [], tickMs = 16 } = {}) {
        try {
          const r = speaker.say(String(npc || ''), String(text ?? ''), { next });
          if (!r) return null;
          return { dur: r.dur, step: typingStep(String(text).length, r.dur, tickMs) };
        } catch { return null; }
      },
      stop(reason) { try { speaker.stop(reason); } catch { /* ignore */ } },
      get loaded() { return !!manifest; },
      get speakers() { return manifest ? Object.keys(manifest.speakers || {}) : []; },
      get speaking() { return speaker.speaking; },
      debug: {
        log: logRing,
        get cacheSize() { return speaker.cacheSize; },
        /** Test harness only: use another pack ({speakers, lines}) served under `at`. */
        usePack(m, at = BASE) { if (validManifest(m)) { speaker.dispose(); manifest = m; base = at; return true; } return false; },
        /** RMS of the people's voices right now (0 = silence). */
        level() {
          if (!analyser) return 0;
          const b = new Float32Array(analyser.fftSize);
          analyser.getFloatTimeDomainData(b);
          let s = 0;
          for (let i = 0; i < b.length; i++) s += b[i] * b[i];
          return Math.sqrt(s / b.length);
        },
      },
    };
  },
};

function clamp01(v) { return Number.isFinite(v) ? Math.max(0, Math.min(1, v)) : DEFAULTS.volVoices; }
