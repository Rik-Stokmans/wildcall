// Pure helpers for the time / weather / forecast readout.

/**
 * Forecast slots to show for stats.forecast hours. Slots are 3-hour steps from the
 * server; keep those starting within `hoursAllowed` of now (at least one when allowed > 0).
 */
export function forecastSlots(forecast, now, hoursAllowed) {
  if (!(hoursAllowed > 0) || !Array.isArray(forecast)) return [];
  const withOffset = forecast.map((s) => ({ ...s, offset: (((s.hour - now) % 24) + 24) % 24 }));
  withOffset.sort((a, b) => a.offset - b.offset);
  const within = withOffset.filter((s) => s.offset <= hoursAllowed);
  return within.length ? within : withOffset.slice(0, 1);
}

/** Night by the clock (internal/core PhaseAt: before 04:30 or from 21:30). */
export function isNightHour(h) {
  const x = (((Number(h) || 0) % 24) + 24) % 24;
  return x < 4.5 || x >= 21.5;
}

/** Below this daylight a clear sky shows the moon, not the sun. */
export const MOON_LIGHT = 0.15;

/**
 * The icon for the weather now: a clear sky after dark is a moon, never a sun.
 * @param env {weather, phase, light, time}  (net:env)
 * @param icons WEATHER_ICONS (index → icon name)
 */
export function weatherIconName(env, icons = []) {
  const w = env?.weather | 0;
  const name = icons[w] || 'sunny';
  if (name !== 'sunny') return name;
  const dark = env?.phase === 'Night' || (typeof env?.light === 'number' && env.light < MOON_LIGHT);
  return dark ? 'moon' : name;
}

/** The icon for a forecast slot: a clear slot at a night hour is a moon. */
export function forecastIconName(slot, icons = []) {
  const name = icons[slot?.weather | 0] || 'sunny';
  return name === 'sunny' && isNightHour(slot?.hour) ? 'moon' : name;
}

/** "Spring · Day 3" for the time pill ('' before the first env). */
export function seasonDayText(env, seasonNames = []) {
  if (!env) return '';
  const season = seasonNames[env.season | 0] || '';
  const day = env.day | 0;
  return [season, day > 0 ? `Day ${day}` : ''].filter(Boolean).join(' · ');
}

/** "Clear night" / "Sunny": the tooltip under the weather icon. */
export function weatherTitle(env, names = [], icons = []) {
  const n = names[env?.weather | 0] || '';
  return weatherIconName(env, icons) === 'moon' ? 'Clear night' : n;
}
