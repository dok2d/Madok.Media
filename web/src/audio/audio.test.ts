import { describe, it, expect } from 'vitest';
import { masterGain, eqDelta, computeEffectiveEq, defaultVolumeConfig } from './volume';
import { dbToLinear, replayGainLinear } from './replaygain';
import { nextIndex, prevIndex, shuffleRest, restoreOrder } from './queue';

describe('volume + EQ coupling', () => {
  it('master gain maps 1..100 to the audible range, 0 only at 0, holds floor below 1', () => {
    expect(masterGain(0)).toBe(0);
    expect(masterGain(0.5)).toBe(0.01); // floor held in (0..1]
    expect(masterGain(1)).toBe(0.01);
    expect(masterGain(50)).toBe(0.5);
    expect(masterGain(100)).toBe(1);
    expect(masterGain(-10)).toBe(0);
    expect(masterGain(120)).toBe(1);
  });

  it('no EQ delta inside the 1..100 window', () => {
    expect(eqDelta(1)).toBe(0);
    expect(eqDelta(50)).toBe(0);
    expect(eqDelta(100)).toBe(0);
  });

  it('lowers EQ below 1 (to 0) and raises above 100, full at the edges', () => {
    const c = defaultVolumeConfig;
    expect(eqDelta(0)).toBeCloseTo(-c.maxDownDb);
    expect(eqDelta(0.5)).toBeCloseTo(-c.maxDownDb / 2);
    expect(eqDelta(100 + c.reserve)).toBeCloseTo(c.maxUpDb);
    expect(eqDelta(100 + c.reserve / 2)).toBeCloseTo(c.maxUpDb / 2);
  });

  it('preserves EQ proportions when shifting', () => {
    const user = [3, -2, 0, 5, 1, -1, 2, 4, 0, -3];
    const eff = computeEffectiveEq(user, 110);
    const delta = eqDelta(110);
    for (let i = 1; i < user.length; i++) {
      // differences between bands are unchanged
      expect(eff[i] - eff[i - 1]).toBeCloseTo(user[i] - user[i - 1]);
    }
    expect(eff[0]).toBeCloseTo(user[0] + delta);
  });
});

describe('replaygain', () => {
  it('converts dB to linear', () => {
    expect(dbToLinear(0)).toBeCloseTo(1);
    expect(dbToLinear(-6)).toBeCloseTo(0.501, 2);
    expect(dbToLinear(6)).toBeCloseTo(1.995, 2);
  });

  it('selects mode and falls back, defaulting to 1', () => {
    const t = { replaygain_track: -3, replaygain_album: -6 };
    expect(replayGainLinear(t, 'off')).toBe(1);
    expect(replayGainLinear(t, 'track')).toBeCloseTo(dbToLinear(-3));
    expect(replayGainLinear(t, 'album')).toBeCloseTo(dbToLinear(-6));
    expect(replayGainLinear({ replaygain_album: -6 }, 'track')).toBeCloseTo(dbToLinear(-6)); // fallback
    expect(replayGainLinear({}, 'track')).toBe(1);
  });
});

describe('queue ordering', () => {
  it('nextIndex respects repeat modes', () => {
    expect(nextIndex(0, 3, 'off')).toBe(1);
    expect(nextIndex(2, 3, 'off')).toBe(-1);
    expect(nextIndex(2, 3, 'queue')).toBe(0);
    expect(nextIndex(1, 3, 'track')).toBe(1);
  });

  it('prevIndex clamps and wraps', () => {
    expect(prevIndex(1, 3, 'off')).toBe(0);
    expect(prevIndex(0, 3, 'off')).toBe(0);
    expect(prevIndex(0, 3, 'queue')).toBe(2);
  });

  it('shuffle keeps head up to active and permutes the tail', () => {
    const q = [0, 1, 2, 3, 4, 5];
    const rng = (() => {
      let s = 0.42;
      return () => (s = (s * 9301 + 49297) % 233280) / 233280;
    })();
    const shuffled = shuffleRest(q, 1, rng);
    expect(shuffled.slice(0, 2)).toEqual([0, 1]); // head preserved
    expect([...shuffled].sort((a, b) => a - b)).toEqual(q); // same multiset
  });

  it('restoreOrder finds the active track in the original order', () => {
    const orig = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];
    const { queue, index } = restoreOrder(orig, 'c');
    expect(queue.map((t) => t.id)).toEqual(['a', 'b', 'c']);
    expect(index).toBe(2);
  });
});
