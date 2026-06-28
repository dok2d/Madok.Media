// Extended volume scale and its coupling with the equalizer (SPEC §12).
//
// Scale: [0 .. 1 .. 100 .. 100+N].
//  - 1..100   → the master GainNode covers the audible range (0.01 .. 1).
//  - below 1  → master holds at its v=1 floor and every EQ band is lowered by a
//               shared delta, so the volume keeps fading proportionally to 0.
//  - above 100 → master is 1 and every EQ band is raised by a shared delta.
// A single shared delta keeps the user's EQ proportions intact. (Previously the
// EQ attenuation lived below 0, where master was already 0 and it did nothing.)

export interface VolumeConfig {
  reserve: number; // N — extra units below 0 and above 100
  maxDownDb: number; // max EQ attenuation at v = -reserve
  maxUpDb: number; // max EQ boost at v = 100 + reserve
}

export const defaultVolumeConfig: VolumeConfig = {
  reserve: 20,
  maxDownDb: 40,
  maxUpDb: 12,
};

export const VOLUME_MIN = (_c: VolumeConfig = defaultVolumeConfig) => 0;
export const VOLUME_MAX = (c: VolumeConfig = defaultVolumeConfig) => 100 + c.reserve;

export function clampVolume(v: number, c: VolumeConfig = defaultVolumeConfig): number {
  return Math.max(VOLUME_MIN(c), Math.min(VOLUME_MAX(c), v));
}

// masterGain maps the [1..100] window to [0.01..1]; it holds the 0.01 floor in
// (0..1] (where the EQ does the further attenuation) and is 0 only at v=0.
export function masterGain(v: number): number {
  if (v <= 0) return 0;
  if (v >= 100) return 1;
  return Math.max(0.01, v / 100);
}

// eqDelta is the shared dB shift applied to all bands outside the [1..100]
// window: below 1 it attenuates (down to -maxDownDb at v=0), above 100 it boosts.
export function eqDelta(v: number, c: VolumeConfig = defaultVolumeConfig): number {
  if (v < 1) {
    const frac = Math.min(1, Math.max(0, 1 - v)); // 0 at v=1 → 1 at v≤0
    return -frac * c.maxDownDb;
  }
  if (v > 100) {
    const frac = Math.min(1, (v - 100) / c.reserve); // 0..1
    return frac * c.maxUpDb;
  }
  return 0;
}

// computeEffectiveEq returns userEq shifted by the volume-derived delta.
export function computeEffectiveEq(
  userEq: number[],
  v: number,
  c: VolumeConfig = defaultVolumeConfig,
): number[] {
  const delta = eqDelta(v, c);
  return userEq.map((g) => g + delta);
}
