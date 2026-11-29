import test from 'node:test';
import assert from 'node:assert/strict';
import {
  playerName, menuSubtitle, versionLine, titleEntries, newAdventureHello, footerButtons, parseCredits, probeNote, fullscreenKeys,
} from './shell-logic.js';

test('the placeholder name is never shown as a name', () => {
  assert.equal(playerName({ name: 'Naturalist' }), '');
  assert.equal(playerName({ name: '  ' }), '');
  assert.equal(playerName(null), '');
  assert.equal(playerName({ name: 'Robin' }), 'Robin');
  assert.equal(menuSubtitle({ name: 'Naturalist' }, 'Naturalist'), 'Naturalist'); // the rank only, once
  assert.equal(menuSubtitle({ name: 'Robin' }, 'Observer'), 'Robin · Observer');
  assert.equal(menuSubtitle({}, ''), 'Beginner');
});

test('the version line is the app version plus the build, never the wire version', () => {
  assert.equal(versionLine({ version: '0.1.0', build: 'bcb3132' }, { version: '0.2.0' }), 'v0.1.0 · bcb3132');
  assert.equal(versionLine({ version: '', build: 'bcb3132+dirty' }, { version: '0.2.0' }), 'dev · bcb3132+dirty');
  assert.equal(versionLine({ version: '0.1.2' }, { build: 'abc1234' }), 'v0.1.2 · abc1234');
  assert.equal(versionLine(null, null), 'dev');
});

test('without an adventure the title offers only New Adventure, Settings, About and Quit', () => {
  assert.deepEqual(titleEntries({ hasSave: false, desktop: true }).map((e) => e.id), ['new', 'settings', 'about', 'quit']);
  assert.equal(titleEntries({ hasSave: false, desktop: true })[0].primary, true);
  assert.deepEqual(titleEntries({ hasSave: false, desktop: false }).map((e) => e.id), ['new', 'settings', 'about']);
  const full = titleEntries({ hasSave: true, desktop: true });
  assert.deepEqual(full.map((e) => e.id), ['continue', 'new', 'journal', 'map', 'settings', 'about', 'quit']);
  assert.deepEqual(full.filter((e) => e.primary).map((e) => e.id), ['continue']);
});

test('the New Adventure hello carries an optional name', () => {
  assert.deepEqual(newAdventureHello('  Robin ', ' oakvale '), { name: 'Robin', newGame: true, seed: 'oakvale' });
  assert.deepEqual(newAdventureHello('', ''), { name: '', newGame: true, seed: '' });
  assert.equal(newAdventureHello('Naturalist', '').name, '');
  assert.equal(newAdventureHello('x'.repeat(60), '').name.length, 40);
});

test('the menu footer offers Main menu and (on desktop) Quit once play has started', () => {
  assert.deepEqual(footerButtons({ started: false, desktop: true }), []);
  assert.deepEqual(footerButtons({ started: true, desktop: true }), ['mainmenu', 'quit']);
  assert.deepEqual(footerButtons({ started: true, desktop: false }), ['mainmenu']);
});

test('recording credits are parsed for the About page', () => {
  const md = `# Bird recordings: credits\n\nIntro text.\n\n## Blue Tit\n\n` +
    '- `blue_tit/0-song-1.ogg` (song): Blue Tit, recorded by Benoît Van Hecke, [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/), Wikimedia Commons <https://xeno-canto.org/539309>\n' +
    '\n## Empty\n\n## Wren\n- `wren/0.ogg` (call): Wren, recorded by A. N. Other, [CC BY 4.0](https://x), Wikimedia Commons <https://y>\n';
  const out = parseCredits(md);
  assert.equal(out.length, 2);
  assert.equal(out[0].title, 'Blue Tit');
  assert.deepEqual(out[0].items[0], {
    file: 'blue_tit/0-song-1.ogg',
    text: 'Benoît Van Hecke, CC BY-SA 4.0, Wikimedia Commons',
    url: 'https://xeno-canto.org/539309',
  });
  assert.equal(out[1].items[0].text, 'A. N. Other, CC BY 4.0, Wikimedia Commons');
  assert.deepEqual(parseCredits(''), []);
});

test('settings explain the first-run quality check', () => {
  assert.match(probeNote({ fps: 31.6, switched: true }, 'low'), /Set to Low on first launch: .*32 frames/);
  assert.equal(probeNote({ fps: 31.6, switched: true }, 'medium'), 'First-launch check: 32 frames a second.');
  assert.equal(probeNote({ fps: 72, switched: false }, 'medium'), 'First-launch check: 72 frames a second.');
  assert.equal(probeNote(null, 'low'), '');
  assert.equal(fullscreenKeys('darwin'), 'Ctrl-Cmd-F');
  assert.equal(fullscreenKeys('win32'), 'F11');
});
