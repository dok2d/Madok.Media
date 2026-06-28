// Extended volume scale and its coupling with the equalizer (SPEC §12).
//
// Scale: [-N .. 0 .. 100 .. 100+N].
//  - 0..100  → only the master GainNode (0..1).
//  - below 0 → master is 0 and every EQ band is lowered by a shared delta.
//  - above 100 → master is 1 and every EQ band is raised by a shared delta.
// A single shared delta keeps the user's EQ proportions intact.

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

export const VOLUME_MIN = (c: VolumeConfig = defaultVolumeConfig) => -c.reserve;
export const VOLUME_MAX = (c: VolumeConfig = defaultVolumeConfig) => 100 + c.reserve;

export function clampVolume(v: number, c: VolumeConfig = defaultVolumeConfig): number {
  return Math.max(VOLUME_MIN(c), Math.min(VOLUME_MAX(c), v));
}

// masterGain maps the [0..100] window linearly to [0..1]; outside it clamps.
export function masterGain(v: number): number {
  if (v <= 0) return 0;
  if (v >= 100) return 1;
  return v / 100;
}

// eqDelta is the shared dB shift applied to all bands outside the [0..100] window.
export function eqDelta(v: number, c: VolumeConfig = defaultVolumeConfig): number {
  if (v < 0) {
    const frac = Math.max(-1, v / c.reserve); // 0..-1
    return frac * c.maxDownDb;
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
