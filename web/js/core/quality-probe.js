// First-run quality probe (phase 3). On the very first run on a machine (no quality
// chosen yet), the frame rate is measured over 5 s of play; below 40 fps the game
// switches to the 'low' preset once, says so in one quiet toast, and remembers that the
// probe ran (ctx.store machine 'qualityProbe'). Pure: main.js feeds it frame times.

export const PROBE_SECONDS = 5;
export const PROBE_SETTLE_SECONDS = 2; // let the world stream in before measuring
export const PROBE_MIN_FPS = 40;

/**
 * Should the probe run at all? Only when the player never chose a quality (no 'quality'
 * in the saved settings), the probe never ran on this machine, and this is not an
 * automated/dev session (?nolock / ?noprobe).
 */
export function probeWanted({ savedSettings, probeRecord, params }) {
  if (probeRecord) return false;
  if (savedSettings && Object.prototype.hasOwnProperty.call(savedSettings, 'quality')) return false;
  if (params && (params.has?.('nolock') || params.has?.('noprobe'))) return false;
  return true;
}

/** A frame-rate sampler: feed(dt, playing) every frame; returns a result once. */
export function createProbe({ seconds = PROBE_SECONDS, settle = PROBE_SETTLE_SECONDS, minFps = PROBE_MIN_FPS } = {}) {
  let settled = 0, time = 0, frames = 0, done = false;
  return {
    get done() { return done; },
    /**
     * @param dt       seconds since the last frame (unclamped)
     * @param playing  only frames while playing (mode 'play', page visible) count
     * @returns null while measuring; then once {fps, low}
     */
    feed(dt, playing) {
      if (done || !playing || !(dt > 0) || dt > 1) return null; // a hitch over 1 s is a stall, not a frame rate
      if (settled < settle) { settled += dt; return null; }
      time += dt; frames++;
      if (time < seconds) return null;
      done = true;
      const fps = frames / time;
      return { fps: Math.round(fps * 10) / 10, low: fps < minFps };
    },
  };
}
