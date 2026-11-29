// [P8] Pure helpers for the title screen, the in-game menu's footer and the About page.
// No DOM, so they are unit-tested (shell-logic.test.js).

/** The placeholder the engine keeps while the player has not given a name. */
export const PLACEHOLDER_NAME = 'Naturalist';

/** The player's chosen name, or '' when there is none (empty or the placeholder). */
export function playerName(profile) {
  const n = String(profile?.name ?? '').trim();
  return n && n !== PLACEHOLDER_NAME ? n : '';
}

/** "Robin · Observer" with a name, just "Observer" without one. */
export function menuSubtitle(profile, rankTitle) {
  const name = playerName(profile);
  const rank = rankTitle || 'Beginner';
  return name ? `${name} · ${rank}` : rank;
}

/**
 * The version line for the title footer and bug reports: "v0.1.0 · a1b2c3d".
 * app.version is the desktop app's version (package.json), app.build the engine's
 * build (commit). In a plain browser there is no app version: "dev · a1b2c3d".
 */
export function versionLine(app, welcome) {
  const v = String(app?.version || '').trim();
  const build = String(app?.build || welcome?.build || '').trim();
  const head = v ? `v${v.replace(/^v/, '')}` : 'dev';
  return build ? `${head} · ${build}` : head;
}

/**
 * Title menu entries, top to bottom. Without an adventure: New Adventure (primary),
 * Settings, About and Quit only. With one: Continue first (primary), then New Adventure,
 * the journal and the map (the other notebook screens are a key away in play),
 * Settings, About and Quit: at most seven, so the list fits a 720 px window with the
 * version line below it. Quit only in the desktop app.
 */
export function titleEntries({ hasSave, desktop }) {
  const out = [];
  if (hasSave) out.push({ id: 'continue', primary: true });
  out.push({ id: 'new', primary: !hasSave });
  if (hasSave) out.push({ id: 'journal' }, { id: 'map' });
  out.push({ id: 'settings' }, { id: 'about' });
  if (desktop) out.push({ id: 'quit' });
  return out;
}

/** The New Adventure request: an optional name (trimmed, at most 40 characters) and seed. */
export function newAdventureHello(nameText, seedText) {
  const name = String(nameText ?? '').trim().slice(0, 40);
  return { name: name === PLACEHOLDER_NAME ? '' : name, newGame: true, seed: String(seedText ?? '').trim() };
}

/** The in-game menu footer: which leave buttons to show beside Resume. */
export function footerButtons({ started, desktop }) {
  if (!started) return [];
  return desktop ? ['mainmenu', 'quit'] : ['mainmenu'];
}

/**
 * Parse the recordings' CREDITS.md into sections for the About page:
 * [{title, items: [{file, text, url}]}]. Only "## Species" headings and "- " lines
 * are used; markdown links become plain text plus the first URL.
 */
export function parseCredits(md) {
  const out = [];
  let cur = null;
  for (const raw of String(md || '').split('\n')) {
    const line = raw.trim();
    if (line.startsWith('## ')) {
      cur = { title: line.slice(3).trim(), items: [] };
      out.push(cur);
    } else if (line.startsWith('- ') && cur) {
      let text = line.slice(2);
      const file = (/^`([^`]+)`/.exec(text) || [])[1] || '';
      const url = (/<(https?:[^>]+)>/.exec(text) || [])[1] || '';
      text = text.replace(/^`[^`]+`\s*(\([^)]*\))?:\s*/, '')
        .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
        .replace(/,?\s*<https?:[^>]+>/g, '')
        .trim();
      if (text.startsWith(cur.title + ', ')) text = text.slice(cur.title.length + 2); // the heading names the bird
      text = text.replace(/^recorded by /, '');
      cur.items.push({ file, text, url });
    }
  }
  return out.filter((s) => s.items.length);
}

/** One line for the Settings page about the first-run frame-rate check, or ''. */
export function probeNote(record, quality) {
  if (!record || typeof record !== 'object') return '';
  const fps = Number(record.fps);
  if (record.switched && quality === 'low') {
    return `Set to Low on first launch: the forest ran at ${Number.isFinite(fps) ? Math.round(fps) : 'under 40'} frames a second here.`;
  }
  if (Number.isFinite(fps) && fps > 0) return `First-launch check: ${Math.round(fps)} frames a second.`;
  return '';
}

/** The fullscreen shortcut on this platform. */
export function fullscreenKeys(platform) {
  return platform === 'darwin' ? 'Ctrl-Cmd-F' : 'F11';
}
