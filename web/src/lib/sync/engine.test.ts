import { describe, expect, it } from 'vitest';
import { ClockSync, correct, correctPaused, targetPos, type PlaybackLike } from './engine';

const base: PlaybackLike = { playing: true, stalled: false, posMs: 10_000, rate: 1, updatedAt: 1_000_000, durationMs: 60_000, mediaId: 1 };

describe('targetPos', () => {
  it('advances while running', () => {
    expect(targetPos(base, 1_005_000)).toBe(15_000);
  });
  it('holds while paused or stalled', () => {
    expect(targetPos({ ...base, playing: false }, 1_005_000)).toBe(10_000);
    expect(targetPos({ ...base, stalled: true }, 1_005_000)).toBe(10_000);
  });
  it('clamps to the duration', () => {
    expect(targetPos(base, 9_000_000)).toBe(60_000);
  });
});

describe('ClockSync', () => {
  it('uses the sample with the smallest round trip', () => {
    const c = new ClockSync();
    // Server is 5000ms ahead. A slow, lopsided sample is ignored once a fast one arrives.
    c.add(0, 5000 + 400, 500); // rtt 500, asymmetric
    c.add(1000, 6000 + 10, 1020); // rtt 20
    expect(c.rtt).toBe(20);
    expect(Math.abs(c.offset - 5000)).toBeLessThan(5);
    expect(Math.abs(c.serverNow(2000) - 7000)).toBeLessThan(5);
  });
  it('ignores impossible samples', () => {
    const c = new ClockSync();
    c.add(100, 0, 50);
    expect(c.ready).toBe(false);
  });
});

describe('correct', () => {
  it('leaves small drift alone', () => {
    expect(correct(150, 0, 1)).toEqual({ kind: 'none' });
    expect(correct(-299, 0, 1)).toEqual({ kind: 'none' });
  });
  it('nudges speed for medium drift', () => {
    expect(correct(800, 0, 1)).toEqual({ kind: 'rate', rate: 0.95 }); // ahead → slower
    expect(correct(-800, 0, 1)).toEqual({ kind: 'rate', rate: 1.05 }); // behind → faster
  });
  it('keeps nudging until settled, then returns to normal speed', () => {
    expect(correct(-200, 0, 1.05)).toEqual({ kind: 'none' });
    expect(correct(-50, 0, 1.05)).toEqual({ kind: 'rate', rate: 1 });
  });
  it('stops nudging if it overshoots', () => {
    expect(correct(200, 0, 1.05)).toEqual({ kind: 'rate', rate: 1 });
  });
  it('seeks for large drift', () => {
    expect(correct(5000, 42_000, 1)).toEqual({ kind: 'seek', posMs: 42_000 });
    expect(correct(-2500, 42_000, 0.95)).toEqual({ kind: 'seek', posMs: 42_000 });
  });
  it('respects a non-1 room rate', () => {
    expect(correct(800, 0, 1.5, 1.5)).toEqual({ kind: 'rate', rate: 1.5 * 0.95 });
  });
});

describe('simulated playback converges', () => {
  it('a client 1.5s behind catches up without seeking', () => {
    let actual = 8_500; // target starts at 10_000
    let target = 10_000;
    let rate = 1;
    let seeks = 0;
    for (let tick = 0; tick < 120; tick++) {
      const c = correct(actual - target, target, rate);
      if (c.kind === 'rate') rate = c.rate;
      if (c.kind === 'seek') {
        actual = c.posMs;
        seeks++;
      }
      actual += 500 * rate;
      target += 500;
    }
    expect(seeks).toBe(0);
    expect(Math.abs(actual - target)).toBeLessThanOrEqual(300);
  });
});

describe('correctPaused', () => {
  it('only seeks on noticeable differences', () => {
    expect(correctPaused(100, 5000)).toEqual({ kind: 'none' });
    expect(correctPaused(-400, 5000)).toEqual({ kind: 'seek', posMs: 5000 });
  });
});
