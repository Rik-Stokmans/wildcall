// Phase 3 (P6): moon at night, season on the pill, the naked-eye "too far" hint, the
// familiar voice and the tutorial singer tag.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { weatherIconName, forecastIconName, seasonDayText, isNightHour, weatherTitle } from './weather.js';
import { sightingView, blockedWord, RAISE_BINOCULARS } from './sighting.js';
import { clueCard, FAMILIAR_VOICE, TUTORIAL_TAG } from './clues.js';

const ICONS = ['sunny', 'cloudy', 'rain', 'wind'];

test('a clear night shows a moon, never a sun', () => {
  assert.equal(weatherIconName({ weather: 0, phase: 'Night', light: 0.02, time: 23 }, ICONS), 'moon');
  assert.equal(weatherIconName({ weather: 0, phase: 'Evening', light: 0.1, time: 21 }, ICONS), 'moon');
  assert.equal(weatherIconName({ weather: 0, phase: 'Morning', light: 0.8, time: 7.5 }, ICONS), 'sunny');
  assert.equal(weatherIconName({ weather: 2, phase: 'Night', light: 0 }, ICONS), 'rain');
  assert.equal(weatherTitle({ weather: 0, phase: 'Night', light: 0 }, ['Sunny'], ICONS), 'Clear night');
  assert.equal(forecastIconName({ hour: 0, weather: 0 }, ICONS), 'moon');
  assert.equal(forecastIconName({ hour: 12, weather: 0 }, ICONS), 'sunny');
  assert.equal(isNightHour(23), true);
  assert.equal(isNightHour(4.6), false);
});

test('the time pill names the season and day', () => {
  assert.equal(seasonDayText({ season: 0, day: 3 }, ['Spring', 'Summer']), 'Spring · Day 3');
  assert.equal(seasonDayText(null, ['Spring']), '');
});

test('too far for the naked eye says how to bring it closer', () => {
  const s = { bird: 2, mystery: 'm', blocked: 'distance', evidence: {} };
  assert.equal(sightingView(s, () => '', () => false, { optic: false }).blocked, RAISE_BINOCULARS);
  assert.equal(sightingView(s, () => '', () => false, { optic: true }).blocked, 'too far');
  assert.equal(blockedWord('dark', false), 'too dark');
});

test('a familiar voice stays recognisable; the tutorial singer is tagged', () => {
  const resolve = { species: () => '', mystery: (m) => 'Unknown bird A', quest: () => 'The Unseen Singer', tutorial: (m) => m === 'm1' };
  const fam = clueCard({ id: 1, familiar: true, strength: 0.5 }, resolve);
  assert.equal(fam.title, FAMILIAR_VOICE);
  assert.equal(fam.familiar, true);
  assert.equal(clueCard({ id: 1, strength: 0.5 }, resolve).title, 'A call');
  const singer = clueCard({ id: 2, mystery: 'm1', strength: 0.5 }, resolve);
  assert.equal(singer.quest, `${TUTORIAL_TAG} · The Unseen Singer`);
  assert.equal(clueCard({ id: 3, mystery: 'm2', strength: 0.5 }, resolve).quest, 'The Unseen Singer');
});

test("light named as the weakest factor reads 'low light' until it is really dark", () => {
  // [integration] friend checklist 19: no "too dark" on a bright evening.
  assert.equal(blockedWord('dark', true, 0.6), 'low light');
  assert.equal(blockedWord('dark', true, 0.05), 'too dark');
  const s = { bird: 2, mystery: 'm', blocked: 'dark', evidence: {} };
  assert.equal(sightingView(s, () => '', () => false, { optic: true, light: 0.6 }).blocked, 'low light');
  assert.equal(sightingView(s, () => '', () => false, { optic: true, light: 0.1 }).blocked, 'too dark');
});
