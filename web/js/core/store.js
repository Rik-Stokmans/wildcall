// ctx.store — the client's small persistent key-value store (docs/contract.md, Phase 3).
//
// Why: the desktop app starts the engine on a random port every launch, and browsers
// key localStorage by origin (port included), so anything kept there is lost on the
// next launch. The store writes through window.wildcallDesktop.store (a JSON file in
// the app's userData folder, desktop/src/store.js) when the desktop shell provides
// it, and falls back to localStorage (every access in try/catch) in a plain browser,
// and to memory when even that is blocked. It is synchronous.
//
// Namespaces:
//   'machine'           this computer: settings (key 'settings'), the quality probe
//   'adventure:<id>'    one adventure (welcome.adventureId): hints, waypoints, region
//                       memory. store.adventure always points at the current one.
//
// API (each namespace):
//   ns.get(key, fallback = null)  → the stored JSON value, or fallback
//   ns.set(key, value)            → true when it reached persistent storage
//   ns.remove(key)
//   ns.keys()                     → string[]
//   ns.storage                    → a localStorage-like {getItem, setItem, removeItem}
//                                   over raw strings, for code that takes a "storage"
//
// The store:
//   store.machine, store.adventure, store.ns(name)
//   store.adventureId             → the bound adventure id, or ''
//   store.bindAdventure(id, { seed, hasSave })   main.js calls it on every net:welcome,
//                                   before any module sees it; emits 'store:adventure' {id}
//   store.backend                 → 'desktop' | 'local' | 'memory'
//
// Keys that existed in localStorage before the store are migrated once, verbatim:
//   wildcall.settings.v1        → machine 'settings' (as an object)
//   wildcall.hud.hints.v1       → adventure 'wildcall.hud.hints.v1'      (first adventure bound
//   wildcall.waypoints.<seed>   → adventure 'wildcall.waypoints.<seed>'   with hasSave and the
//   wildcall.regions.<seed>     → adventure 'wildcall.regions.<seed>'     same seed)
// so a module only has to swap `localStorage` for `ctx.store.adventure.storage`.

const LOCAL_PREFIX = 'wildcall:';
export const LEGACY_SETTINGS_KEY = 'wildcall.settings.v1';
export const LEGACY_HINTS_KEY = 'wildcall.hud.hints.v1';

/** The desktop bridge's store when present and well-formed, else null. */
export function desktopBackend(bridge = globalThis.window?.wildcallDesktop) {
  const s = bridge?.store;
  if (!s || typeof s.get !== 'function' || typeof s.set !== 'function') return null;
  return {
    kind: 'desktop',
    get: (k) => { try { const v = s.get(k); return typeof v === 'string' ? v : null; } catch { return null; } },
    set: (k, v) => { try { return s.set(k, v) !== false; } catch { return false; } },
    remove: (k) => { try { s.remove?.(k); } catch { /* ignore */ } },
    keys: () => { try { const ks = s.keys?.(); return Array.isArray(ks) ? ks : []; } catch { return []; } },
  };
}

/** A backend over a localStorage-like object; null when it cannot even be reached. */
export function localBackend(getLocal = () => globalThis.localStorage) {
  let ls = null;
  try { ls = getLocal(); } catch { return null; }
  if (!ls) return null;
  return {
    kind: 'local',
    get: (k) => { try { return ls.getItem(LOCAL_PREFIX + k); } catch { return null; } },
    set: (k, v) => { try { ls.setItem(LOCAL_PREFIX + k, v); return true; } catch { return false; } },
    remove: (k) => { try { ls.removeItem(LOCAL_PREFIX + k); } catch { /* ignore */ } },
    keys: () => {
      const out = [];
      try {
        for (let i = 0; i < ls.length; i++) {
          const k = ls.key(i);
          if (k && k.startsWith(LOCAL_PREFIX)) out.push(k.slice(LOCAL_PREFIX.length));
        }
      } catch { /* blocked */ }
      return out;
    },
    raw: ls, // for the one-time migration of pre-store keys
  };
}

function memoryBackend() {
  const m = new Map();
  return {
    kind: 'memory',
    get: (k) => (m.has(k) ? m.get(k) : null),
    set: (k, v) => { m.set(k, v); return false; }, // not persistent
    remove: (k) => { m.delete(k); },
    keys: () => [...m.keys()],
  };
}

/**
 * @param {object} [opts]
 * @param {object|null} [opts.bridge]  window.wildcallDesktop (tests pass a fake)
 * @param {Function} [opts.getLocal]   () => localStorage (may throw; tests pass a fake)
 * @param {object} [opts.bus]          for 'store:adventure'
 */
export function createStore(opts = {}) {
  const bridge = 'bridge' in opts ? opts.bridge : globalThis.window?.wildcallDesktop;
  const getLocal = opts.getLocal || (() => globalThis.localStorage);
  const bus = opts.bus || null;
  const local = localBackend(getLocal);
  const backend = desktopBackend(bridge) || local || memoryBackend();
  // Write-through cache: the backend is read once per key; the cache also keeps a
  // value when the backend refuses it (full disk, blocked storage) for this session.
  const cache = new Map();
  const legacy = local?.raw || null; // pre-store keys live in this origin's localStorage

  const full = (ns, key) => `${ns}/${key}`;
  function readRaw(ns, key) {
    const k = full(ns, key);
    if (cache.has(k)) return cache.get(k);
    const v = backend.get(k);
    cache.set(k, v);
    return v;
  }
  function writeRaw(ns, key, value) {
    const k = full(ns, key);
    const v = value == null ? null : String(value);
    cache.set(k, v);
    if (v == null) { backend.remove(k); return true; }
    return backend.set(k, v);
  }

  const namespaces = new Map();
  function makeNs(nameFn) {
    return {
      get name() { return nameFn(); },
      get(key, fallback = null) {
        const raw = readRaw(nameFn(), key);
        if (raw == null) return fallback;
        try { return JSON.parse(raw); } catch { return fallback; }
      },
      set(key, value) {
        if (value === undefined) { writeRaw(nameFn(), key, null); return true; }
        let raw;
        try { raw = JSON.stringify(value); } catch { return false; }
        return writeRaw(nameFn(), key, raw);
      },
      remove(key) { writeRaw(nameFn(), key, null); },
      keys() {
        const prefix = nameFn() + '/';
        const seen = new Set();
        for (const k of backend.keys()) if (k.startsWith(prefix)) seen.add(k.slice(prefix.length));
        for (const [k, v] of cache) {
          if (!k.startsWith(prefix)) continue;
          if (v == null) seen.delete(k.slice(prefix.length)); else seen.add(k.slice(prefix.length));
        }
        return [...seen];
      },
      storage: {
        getItem: (key) => readRaw(nameFn(), key),
        setItem: (key, value) => { writeRaw(nameFn(), key, value); },
        removeItem: (key) => { writeRaw(nameFn(), key, null); },
      },
    };
  }
  function ns(name) {
    let n = namespaces.get(name);
    if (!n) { n = makeNs(() => name); namespaces.set(name, n); }
    return n;
  }

  let adventureId = '';
  // Before the first welcome there is no adventure: store.adventure then reads and
  // writes a scratch map that is never persisted, and is cleared on binding.
  const scratch = new Map();
  const bound = makeNs(() => 'adventure:' + adventureId);
  const scratchGet = (key, fallback) => {
    if (!scratch.has(key)) return fallback;
    try { return JSON.parse(scratch.get(key)); } catch { return fallback; }
  };
  const adventure = {
    get name() { return adventureId ? bound.name : ''; },
    get: (key, fallback = null) => (adventureId ? bound.get(key, fallback) : scratchGet(key, fallback)),
    set(key, value) {
      if (adventureId) return bound.set(key, value);
      try { scratch.set(key, JSON.stringify(value)); } catch { /* ignore */ }
      return false;
    },
    remove(key) { if (adventureId) bound.remove(key); else scratch.delete(key); },
    keys: () => (adventureId ? bound.keys() : [...scratch.keys()]),
    storage: {
      getItem: (key) => (adventureId ? bound.storage.getItem(key) : (scratch.has(key) ? scratch.get(key) : null)),
      setItem: (key, value) => { if (adventureId) bound.storage.setItem(key, value); else scratch.set(key, String(value)); },
      removeItem: (key) => { if (adventureId) bound.storage.removeItem(key); else scratch.delete(key); },
    },
  };

  const machine = ns('machine');

  // --- one-time migration of the keys kept in localStorage before the store -------
  const legacyGet = (k) => { try { return legacy ? legacy.getItem(k) : null; } catch { return null; } };
  if (!machine.get('migrated.settings')) {
    const raw = legacyGet(LEGACY_SETTINGS_KEY);
    if (raw != null && machine.get('settings') == null) {
      try { const v = JSON.parse(raw); if (v && typeof v === 'object') machine.set('settings', v); } catch { /* corrupt: ignore */ }
    }
    machine.set('migrated.settings', true);
  }
  function migrateAdventure(seed, hasSave) {
    if (machine.get('migrated.adventure')) return;
    // Only an adventure that existed before the store can own the old memory.
    if (!hasSave) return;
    const keys = [LEGACY_HINTS_KEY];
    if (seed != null && seed !== '') keys.push(`wildcall.waypoints.${seed}`, `wildcall.regions.${seed}`);
    for (const k of keys) {
      const raw = legacyGet(k);
      if (raw != null && adventure.storage.getItem(k) == null) adventure.storage.setItem(k, raw);
    }
    machine.set('migrated.adventure', true);
  }

  const store = {
    get backend() { return backend.kind; },
    machine,
    adventure,
    ns,
    get adventureId() { return adventureId; },
    /** Bind store.adventure to an adventure (main.js, on every net:welcome). */
    bindAdventure(id, { seed = null, hasSave = false } = {}) {
      const next = String(id || '');
      if (!next) return;
      const changed = next !== adventureId;
      adventureId = next;
      scratch.clear();
      migrateAdventure(seed, hasSave);
      if (changed) bus?.emit?.('store:adventure', { id: adventureId });
    },
  };
  return store;
}

/** The adventure id of a welcome message; older engines without one fall back to the seed. */
export function adventureIdOf(welcome) {
  if (welcome?.adventureId) return String(welcome.adventureId);
  const seed = welcome?.world?.seed ?? welcome?.seed;
  return seed != null ? 'seed-' + seed : '';
}
