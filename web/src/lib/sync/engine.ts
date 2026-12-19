// Pure sync logic: clock offset estimation and drift correction.
// No DOM here, so it is fully unit-tested (engine.test.ts).

export interface PlaybackLike {
  playing: boolean;
  stalled: boolean;
  posMs: number;
  rate: number;
  updatedAt: number;
  durationMs: number;
  mediaId: number;
}

export function running(p: PlaybackLike): boolean {
  return p.playing && !p.stalled && p.mediaId !== 0;
}

/** Where the movie should be at the given server time. */
export function targetPos(p: PlaybackLike, serverNow: number): number {
  let pos = p.posMs;
  if (running(p)) pos += (serverNow - p.updatedAt) * p.rate;
  if (pos < 0) pos = 0;
  if (p.durationMs > 0 && pos > p.durationMs) pos = p.durationMs;
  return pos;
}

/**
 * Estimates (server clock − local clock) from ping/pong samples. The sample
 * with the smallest round trip is the most trustworthy, so it wins.
 */
export class ClockSync {
  private samples: { offset: number; rtt: number; at: number }[] = [];
  offset = 0;
  rtt = 0;

  /** c0: local send time, s: server time, c1: local receive time (ms). */
  add(c0: number, s: number, c1: number) {
    const rtt = c1 - c0;
    if (rtt < 0 || rtt > 10_000) return;
    this.samples.push({ offset: s - (c0 + rtt / 2), rtt, at: c1 });
    // Keep the last 20 samples, and only those from the last 5 minutes.
    const cut = c1 - 5 * 60_000;
    this.samples = this.samples.filter((x) => x.at >= cut).slice(-20);
    const best = this.samples.reduce((a, b) => (b.rtt < a.rtt ? b : a));
    this.offset = best.offset;
    this.rtt = best.rtt;
  }

  get ready() {
    return this.samples.length > 0;
  }

  serverNow(localNow: number = Date.now()) {
    return localNow + this.offset;
  }
}

export type Correction =
  | { kind: 'none' }
  | { kind: 'rate'; rate: number }
  | { kind: 'seek'; posMs: number };

export const SYNC = {
  /** Within this, leave playback alone. */
  tolerance: 300,
  /** While nudging, keep going until we're this close. */
  settle: 80,
  /** Beyond this, jump instead of nudging. */
  seekBeyond: 2000,
  /** Speed change while nudging (±5%). */
  nudge: 0.05,
} as const;

/**
 * Decides how to correct drift (actual − target, ms). `currentRate` is the
 * player's rate relative to the room rate (1 = not nudging).
 */
export function correct(driftMs: number, targetMs: number, currentRate: number, roomRate = 1): Correction {
  const abs = Math.abs(driftMs);
  const nudging = Math.abs(currentRate - roomRate) > 1e-3;
  if (abs > SYNC.seekBeyond) return { kind: 'seek', posMs: targetMs };
  if (nudging) {
    if (abs <= SYNC.settle || Math.sign(driftMs) !== Math.sign(roomRate - currentRate)) {
      // Close enough, or we overshot: back to normal speed.
      return { kind: 'rate', rate: roomRate };
    }
    return { kind: 'none' };
  }
  if (abs <= SYNC.tolerance) return { kind: 'none' };
  // Ahead: slow down. Behind: speed up.
  return { kind: 'rate', rate: roomRate * (driftMs > 0 ? 1 - SYNC.nudge : 1 + SYNC.nudge) };
}

/** Correction while paused: only fix noticeable differences. */
export function correctPaused(driftMs: number, targetMs: number): Correction {
  return Math.abs(driftMs) > 100 ? { kind: 'seek', posMs: targetMs } : { kind: 'none' };
}
