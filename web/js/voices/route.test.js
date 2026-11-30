// The people's voices share the narrator's bus (ducking, limiter) but not his volume:
// route 'people' goes straight to the master (audio/narratorbus.js [voices hook]).
import test from 'node:test';
import assert from 'node:assert/strict';
import { FakeAudioContext } from '../audio/fakeaudio.js';
import { AudioEngine } from '../audio/engine.js';
import { NarratorBus, duckGains } from '../audio/narratorbus.js';

function setup() {
  const eng = new AudioEngine(FakeAudioContext);
  eng.ac.state = 'running';
  return { eng, bus: new NarratorBus(eng, {}), ac: eng.ac };
}

test("route 'people' skips the narrator volume, ducks music and ambience alike", () => {
  const { eng, bus, ac } = setup();
  let ended = 0;
  const h = bus.play(ac.createBuffer(1, 8000, 8000), { gain: 0.9, route: 'people', onEnded: () => ended++ });
  assert.ok(h.g.outputs.has(eng.master), 'to the master');
  assert.ok(!h.g.outputs.has(eng.narIn), 'not through volNarrator');
  assert.equal(h.g.gain.value, 0.9, 'the per-clip gain carries volVoices');
  assert.equal(bus.speaking, true, 'the duck engages');
  h.stop();
  assert.equal(ended, 1);
  assert.equal(bus.speaking, false);
  // the narrator's own clips are unchanged
  const n = bus.play(ac.createBuffer(1, 8000, 8000), {});
  assert.ok(n.g.outputs.has(eng.narIn));
  assert.ok(duckGains(true).music < 1);
});
