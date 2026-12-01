// [INT round 9] "What you heard": the voice behind a mystery, kept so the player can play
// it again on the journal's mystery page and in the identification screen, next to each
// candidate's own song (friend test 2: "replay the call on the journal page and compare it
// with the field guide"; a sound-only guess must be comparable, not a coin toss).
//
// The engine sends every call the player hears (net:call {bird, sp, call}) and a clue for
// the same source (net:clue {id: bird, mystery}). Joining the two gives, per mystery, the
// call that was heard. It is kept per adventure in ctx.store (a few calls per mystery),
// so it survives a reload. A recording of the mystery (RecMeta spIndex/call) is used when
// nothing was remembered. Nothing here names a species: it only plays the sound back.
//
// Pure helpers first (tested in heard.test.js), then installHeard(ctx) -> ctx.heard =
// { calls(mysteryId) -> [{sp, call}], bestCall(species, evidence) }.

export const HEARD_KEY = 'wildcall.heard.v1';
/** Calls kept per mystery (newest first) and mysteries kept in all. */
export const HEARD_PER_MYSTERY = 3;
export const HEARD_MAX_MYSTERIES = 80;
/** A clue joins a call of the same bird heard at most this long before (ms). */
export const HEARD_JOIN_MS = 30000;

/**
 * Remember that `mystery` was heard as (sp, call). Returns the new memory object (the
 * input is not changed). Newest first; a repeat moves to the front.
 */
export function rememberHeard(mem, mystery, sp, call, day = 0) {
  if (!mystery || !Number.isInteger(sp) || !Number.isInteger(call) || sp < 0 || call < 0) return mem || {};
  const out = { ...(mem || {}) };
  const list = (out[mystery]?.calls || []).filter((c) => !(c.sp === sp && c.call === call));
  list.unshift({ sp, call });
  out[mystery] = { calls: list.slice(0, HEARD_PER_MYSTERY), day: day | 0, n: ((out[mystery]?.n) | 0) + 1 };
  const ids = Object.keys(out);
  if (ids.length > HEARD_MAX_MYSTERIES) {
    // forget the least-heard, oldest ones first
    ids.sort((a, b) => (out[a].day - out[b].day) || (out[a].n - out[b].n));
    for (const id of ids.slice(0, ids.length - HEARD_MAX_MYSTERIES)) delete out[id];
  }
  return out;
}

/** The calls to play back for a mystery: remembered ones, else those of its recordings. */
export function heardCalls(mem, mystery, recordings = []) {
  const kept = mem?.[mystery]?.calls || [];
  if (kept.length) return kept.slice();
  const out = [];
  for (const r of recordings || []) {
    if (r?.mystery !== mystery || !Number.isInteger(r.spIndex) || !Number.isInteger(r.call)) continue;
    if (!out.some((c) => c.sp === r.spIndex && c.call === r.call)) out.push({ sp: r.spIndex, call: r.call });
  }
  return out.slice(0, HEARD_PER_MYSTERY);
}

const low = (s) => String(s || '').trim().toLowerCase();

/**
 * The call of a candidate species to compare with what was heard: the one whose pitch and
 * pattern fit the player's notes best, a song before a call when they fit alike.
 * Returns the call index, or -1 when the species has none.
 */
export function bestCall(species, evidence = {}) {
  const calls = species?.calls || [];
  if (!calls.length) return -1;
  let best = 0, bestScore = -1;
  calls.forEach((c, i) => {
    let s = 0;
    if (evidence.pitch && low(c.pitch) === low(evidence.pitch)) s += 4;
    if (evidence.pattern && low(c.pattern) === low(evidence.pattern)) s += 4;
    if (low(c.kind) === 'song') s += 1;
    if (s > bestScore) { bestScore = s; best = i; }
  });
  return best;
}

/** Install the listener; idempotent. */
export function installHeard(ctx) {
  if (ctx.heard) return ctx.heard;
  const lastCall = new Map(); // bird -> {sp, call, t}
  const store = () => ctx.store?.adventure;
  let mem = null;
  const load = () => {
    if (mem) return mem;
    try { mem = store()?.get(HEARD_KEY, {}) || {}; } catch { mem = {}; }
    return mem;
  };
  let saveTimer = 0;
  const save = () => {
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => { try { store()?.set(HEARD_KEY, mem || {}); } catch { /* optional */ } }, 1500);
  };
  ctx.bus.on('store:adventure', () => { mem = null; lastCall.clear(); });
  const lastClue = new Map(); // bird -> {mystery, t}
  const join = (mystery, hc) => {
    const m = load();
    const cur = m[mystery]?.calls?.[0];
    if (cur && cur.sp === hc.sp && cur.call === hc.call) return; // nothing new
    mem = rememberHeard(m, mystery, hc.sp, hc.call, ctx.state?.env?.day | 0);
    save();
  };
  const trim = (map) => { if (map.size > 200) map.delete(map.keys().next().value); };
  ctx.bus.on('net:call', (m) => {
    if (!m || !m.bird) return;
    const hc = { sp: m.sp, call: m.call, t: Date.now() };
    lastCall.set(m.bird, hc); trim(lastCall);
    const lc = lastClue.get(m.bird); // the clue may come first
    if (lc && hc.t - lc.t <= HEARD_JOIN_MS) join(lc.mystery, hc);
  });
  ctx.bus.on('net:clue', (c) => {
    if (!c?.mystery || !c.id) return;
    lastClue.set(c.id, { mystery: c.mystery, t: Date.now() }); trim(lastClue);
    const hc = lastCall.get(c.id);
    if (!hc || Date.now() - hc.t > HEARD_JOIN_MS) return;
    join(c.mystery, hc);
  });
  ctx.heard = {
    calls(mystery) { return heardCalls(load(), mystery, ctx.state?.profile?.journal?.recordings || []); },
    bestCall,
  };
  return ctx.heard;
}
