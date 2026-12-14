import test from 'node:test';
import assert from 'node:assert/strict';
import {
  normalizeAddr, cleanName, validateJoin, statusText, reconnectDetail, othersCount, companyText, titleLinkedLine,
  chipContent, linkQuality, createCadence, sanitizeServers, rememberServer, forgetServer, lastPlayedText,
  playerEventToast, joinOutcome, waitText, secretKey, MAX_SERVERS, REST_LINKED_TEXT, REFUSAL_TEXT, titleWithFriends,
} from './logic.js';

test('addresses are normalised like proto.LinkAddr', () => {
  assert.deepEqual(normalizeAddr('203.0.113.7'), { ok: true, addr: '203.0.113.7:47800' });
  assert.deepEqual(normalizeAddr('  203.0.113.7:47801 '), { ok: true, addr: '203.0.113.7:47801' });
  assert.deepEqual(normalizeAddr('ws://valley.example.net/link'), { ok: true, addr: 'valley.example.net:47800' });
  assert.deepEqual(normalizeAddr('ws://valley.example.net:9000/link/'), { ok: true, addr: 'valley.example.net:9000' });
  assert.deepEqual(normalizeAddr('[2001:db8::1]:47800'), { ok: true, addr: '[2001:db8::1]:47800' });
  assert.deepEqual(normalizeAddr('2001:db8::1'), { ok: true, addr: '[2001:db8::1]:47800' });
  assert.deepEqual(normalizeAddr('[::1]'), { ok: true, addr: '[::1]:47800' });
  assert.deepEqual(normalizeAddr('wildcall.rikstokmans.com'), { ok: true, addr: 'wss://wildcall.rikstokmans.com:443' });
  assert.deepEqual(normalizeAddr('wss://wildcall.example.com/link'), { ok: true, addr: 'wss://wildcall.example.com:443' });
  assert.deepEqual(normalizeAddr('https://Wildcall.example.com/'), { ok: true, addr: 'wss://Wildcall.example.com:443' });
  assert.deepEqual(normalizeAddr('wss://example.com:8443'), { ok: true, addr: 'wss://example.com:8443' });
  assert.deepEqual(normalizeAddr('wildcall.example.com:8080'), { ok: true, addr: 'wildcall.example.com:8080' });
  assert.deepEqual(normalizeAddr('wss://wildcall.rikstokmans.com:443'), { ok: true, addr: 'wss://wildcall.rikstokmans.com:443' });
  assert.deepEqual(normalizeAddr('192.168.1.20'), { ok: true, addr: '192.168.1.20:47800' });
  assert.deepEqual(normalizeAddr('mini.local'), { ok: true, addr: 'mini.local:47800' });
  assert.deepEqual(normalizeAddr('localhost'), { ok: true, addr: 'localhost:47800' });
  assert.equal(normalizeAddr('').ok, false);
  assert.equal(normalizeAddr('   ').error, "Enter the server's address.");
  assert.match(normalizeAddr('ftp://x.net').error, /should look like/);
  assert.match(normalizeAddr('user@x.net').error, /should look like/);
  assert.match(normalizeAddr('my host').error, /should look like/);
  assert.match(normalizeAddr('x.net:0').error, /port/);
  assert.match(normalizeAddr('x.net:65536').error, /port/);
  assert.match(normalizeAddr('x.net:abc').error, /port/);
  assert.equal(normalizeAddr(':47800').error, "Enter the server's address.");
  assert.equal(normalizeAddr(null).ok, false);
});

test('names are cleaned like the server does: no control characters, folded spaces, 24 runes', () => {
  assert.equal(cleanName('  Sam   the\tbirder '), 'Sam the birder');
  assert.equal(cleanName('Sa\u0000m​'), 'Sam');
  assert.equal(cleanName('x'.repeat(40)).length, 24);
  assert.equal([...cleanName('🐦'.repeat(30))].length, 24);
  assert.equal(cleanName(undefined), '');
});

test('the join form says the first thing to fix, in form order', () => {
  const ok = validateJoin({ addr: 'riks.example.net', name: ' Sam ', password: 'wren-oak-47' });
  assert.equal(ok.ok, true);
  assert.equal(ok.addr, 'wss://riks.example.net:443');
  assert.equal(ok.name, 'Sam');
  assert.equal(ok.password, 'wren-oak-47');
  assert.equal(ok.first, '');
  const none = validateJoin({});
  assert.equal(none.ok, false);
  assert.equal(none.first, "Enter the server's address.");
  assert.deepEqual(Object.keys(none.errors).sort(), ['addr', 'name', 'password']);
  assert.equal(validateJoin({ addr: 'a', name: 'b', password: '' }).first, 'Enter the password your host gave you.');
  assert.equal(validateJoin({ addr: 'a', name: 'b', password: '   ' }).errors.password, 'Enter the password your host gave you.');
  assert.match(validateJoin({ addr: 'a', name: 'b', password: 'abc' }).first, /at least 4/);
  assert.match(validateJoin({ addr: 'a', name: 'b', password: 'x'.repeat(129) }).first, /too long/);
  assert.equal(validateJoin({ addr: 'a', name: '\u0000', password: 'abcd' }).first, 'Choose a name to play with.');
});

test('status lines are calm and say what happened', () => {
  assert.equal(statusText({ state: 'off' }), '');
  assert.equal(statusText(null), '');
  assert.equal(statusText({ state: 'connecting' }), 'Finding the server…');
  assert.equal(statusText({ state: 'linked', serverName: "Rik's valley" }), "Joined Rik's valley. Walking into the valley…");
  assert.equal(statusText({ state: 'refused', reason: 'password' }), 'Onjuist wachtwoord.');
  assert.equal(statusText({ state: 'refused', reason: 'password', text: 'Onjuist wachtwoord.', retryAfter: 4 }), 'Onjuist wachtwoord. You can try again in 4 s.');
  assert.equal(statusText({ state: 'refused', reason: 'blocked', retryAfter: 900 }), `${REFUSAL_TEXT.blocked} You can try again in about 15 min.`);
  assert.equal(statusText({ state: 'refused', reason: 'version' }), REFUSAL_TEXT.version);
  assert.equal(statusText({ state: 'refused', reason: 'version', retryAfter: 3 }), REFUSAL_TEXT.version); // no wait for a version
  assert.equal(statusText({ state: 'refused', reason: 'full' }), REFUSAL_TEXT.full);
  assert.equal(statusText({ state: 'refused', reason: 'odd' }), 'The server did not let you in.');
  assert.match(statusText({ state: 'failed' }), /Could not reach the server/);
  assert.equal(statusText({ state: 'failed', text: 'Nothing answered at 1.2.3.4:47800.' }), 'Nothing answered at 1.2.3.4:47800.');
  assert.equal(statusText({ state: 'reconnecting', serverName: 'Wrenfield' }), 'Lost the connection to Wrenfield - reconnecting…');
  assert.equal(statusText({ state: 'reconnecting', addr: '1.2.3.4:47800' }), 'Lost the connection to 1.2.3.4:47800 - reconnecting…');
});

test('reconnect detail, waits and company', () => {
  assert.equal(reconnectDetail({ attempt: 3, retryIn: 3.2 }), 'Attempt 3 · next try in 4 s');
  assert.equal(reconnectDetail({ attempt: 1 }), 'Attempt 1 · trying now');
  assert.equal(reconnectDetail({}), '');
  assert.equal(waitText(0.2), '1 s');
  assert.equal(waitText(59), '59 s');
  assert.equal(waitText(125), 'about 2 min');
  assert.equal(othersCount(3), 2);
  assert.equal(othersCount(0), 0);
  assert.equal(othersCount(undefined), 0);
  assert.equal(companyText(0), 'Just you so far');
  assert.equal(companyText(1), 'You and 1 friend');
  assert.equal(companyText(4), 'You and 4 friends');
  assert.equal(titleLinkedLine("Rik's valley", 2), "Playing on Rik's valley with 2 others");
  assert.equal(titleLinkedLine("Rik's valley", 1), "Playing on Rik's valley with 1 other");
  assert.equal(titleLinkedLine('', 0), 'Playing on a server, on your own for now');
});

test('the in-play chip shows only while linked or reconnecting, never the word online', () => {
  assert.deepEqual(chipContent({ state: 'linked', serverName: 'Wrenfield' }, 2), { show: true, title: 'Wrenfield', sub: 'You and 2 friends', tone: 'calm' });
  assert.deepEqual(chipContent({ state: 'reconnecting', serverName: 'Wrenfield' }, 2), { show: true, title: 'Wrenfield', sub: 'Reconnecting…', tone: 'warn' });
  for (const state of ['off', 'connecting', 'refused', 'failed']) assert.equal(chipContent({ state }, 1).show, false);
  for (const n of [0, 1, 5]) assert.doesNotMatch(JSON.stringify(chipContent({ state: 'linked', serverName: 'x' }, n)), /online/i);
});

test('connection quality reads the cadence of the others, and is good when alone', () => {
  assert.equal(linkQuality({ state: 'reconnecting', others: 2 }), 'lost');
  assert.equal(linkQuality({ state: 'linked', others: 0, sinceMs: 9000 }), 'good');
  assert.equal(linkQuality({ state: 'linked', others: 1, sinceMs: 80, gapMs: 120 }), 'good');
  assert.equal(linkQuality({ state: 'linked', others: 1, sinceMs: 80, gapMs: 700 }), 'patchy');
  assert.equal(linkQuality({ state: 'linked', others: 1, sinceMs: 2500, gapMs: 100 }), 'poor');
  const c = createCadence(4);
  assert.deepEqual(c.read(0), { sinceMs: 0, gapMs: 0 });
  for (const t of [0, 100, 200, 900, 1000]) c.push(t);
  assert.deepEqual(c.read(1050), { sinceMs: 50, gapMs: 700 });
  c.push(1100); c.push(1200); c.push(1300); // the long gap scrolls out
  assert.deepEqual(c.read(1300), { sinceMs: 0, gapMs: 100 });
  c.reset();
  assert.deepEqual(c.read(5), { sinceMs: 0, gapMs: 0 });
});

test('remembered servers: most recent first, one per address, at most twelve, never a password', () => {
  let list = [];
  list = rememberServer(list, { addr: 'a.lan', name: 'Sam', serverName: 'A', serverId: 'aa11', password: 'secret' }, '2026-12-01T10:00:00Z');
  assert.deepEqual(list, [{ addr: 'a.lan:47800', name: 'Sam', serverName: 'A', serverId: 'aa11', lastPlayed: '2026-12-01T10:00:00Z' }]);
  assert.doesNotMatch(JSON.stringify(list), /secret|password/);
  list = rememberServer(list, { addr: 'b.net:9000', name: 'Sam' }, '2026-12-02T10:00:00Z');
  list = rememberServer(list, { addr: 'a.lan:47800', name: '' }, '2026-12-03T10:00:00Z');
  assert.deepEqual(list.map((s) => s.addr), ['a.lan:47800', 'b.net:9000']);
  assert.equal(list[0].serverName, 'A'); // kept from before
  assert.equal(list[0].name, 'Sam');
  for (let i = 0; i < 20; i++) list = rememberServer(list, { addr: `h${i}.lan` });
  assert.equal(list.length, MAX_SERVERS);
  assert.equal(list[0].addr, 'h19.lan:47800');
  assert.deepEqual(sanitizeServers('junk'), []);
  assert.deepEqual(sanitizeServers([null, { addr: 'bad addr' }, { addr: 'x.lan', serverId: 'NOT-HEX', password: 'p' }]),
    [{ addr: 'x.lan:47800', name: '', serverName: '', serverId: '', lastPlayed: '' }]);
  assert.deepEqual(forgetServer(list, 'h19.lan').map((s) => s.addr).includes('h19.lan:47800'), false);
  assert.equal(forgetServer(list, 'h19.lan').length, MAX_SERVERS - 1);
  assert.equal(secretKey('a.lan:47800'), 'link:a.lan:47800');
});

test('last played reads as a day, not a timestamp', () => {
  const now = new Date(2026, 11, 10, 15, 0);
  assert.equal(lastPlayedText(new Date(2026, 11, 10, 9, 0).toISOString(), now), 'today');
  assert.equal(lastPlayedText(new Date(2026, 11, 9, 23, 0).toISOString(), now), 'yesterday');
  assert.equal(lastPlayedText(new Date(2026, 11, 6, 12, 0).toISOString(), now), '4 days ago');
  assert.equal(lastPlayedText(new Date(2026, 2, 12, 12, 0).toISOString(), now), '12 Mar');
  assert.equal(lastPlayedText('', now), '');
});

test('joining and leaving are quiet toasts; a replaced connection says nothing', () => {
  assert.deepEqual(playerEventToast({ kind: 'joined', id: 2, name: 'Sam' }), { kind: 'info', title: 'Sam joined the valley', text: '', icon: 'npc', group: 'players' });
  assert.equal(playerEventToast({ kind: 'left', id: 2, name: 'Sam', reason: 'lost' }).title, 'Sam left');
  assert.equal(playerEventToast({ kind: 'left', id: 2, name: 'Sam', reason: 'replaced' }), null);
  assert.equal(playerEventToast({ kind: 'odd' }), null);
  assert.equal(playerEventToast({ kind: 'joined' }).title, 'Someone joined the valley');
});

test('a join settles on linked, refused or failed once it was sent', () => {
  assert.equal(joinOutcome({ state: 'refused', reason: 'password' }, false), null);
  assert.equal(joinOutcome({ state: 'connecting' }, true), null);
  assert.deepEqual(joinOutcome({ state: 'linked' }, true), { ok: true, state: 'linked' });
  assert.deepEqual(joinOutcome({ state: 'refused', reason: 'full', retryAfter: 30 }, true),
    { ok: false, state: 'refused', reason: 'full', text: `${REFUSAL_TEXT.full} You can try again in 30 s.`, retryAfter: 30 });
  assert.equal(joinOutcome({ state: 'failed' }, true).ok, false);
});

test('the rest line is the contract sentence', () => {
  assert.equal(REST_LINKED_TEXT, 'The world keeps time with your friends: no resting while you play together.');
});

test('the title offers Play with friends after New Adventure, and Leave the server while linked', () => {
  const plain = [{ id: 'continue', primary: true }, { id: 'new' }, { id: 'journal' }, { id: 'settings' }];
  assert.deepEqual(titleWithFriends(plain, null).map((e) => e.id), ['continue', 'new', 'friends', 'journal', 'settings']);
  assert.deepEqual(titleWithFriends(plain, { serverName: 'x' }).map((e) => e.id), ['continue', 'leaveServer', 'journal', 'settings']);
  assert.deepEqual(titleWithFriends([{ id: 'new', primary: true }, { id: 'about' }], null), [{ id: 'new', primary: true }, { id: 'friends' }, { id: 'about' }]);
});

test('a refusal from the engine carries its wait in retryIn (integration)', () => {
  // what the linked engine really sends after a wrong password (LinkStatus has no retryAfter)
  const st = { state: 'refused', reason: 'password', text: 'Onjuist wachtwoord.', retryIn: 2 };
  assert.equal(statusText(st), 'Onjuist wachtwoord. You can try again in 2 s.');
  assert.equal(joinOutcome(st, true).retryAfter, 2);
});
