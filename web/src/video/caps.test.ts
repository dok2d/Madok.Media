import { describe, it, expect } from 'vitest';
import { planPlayback, type CanPlay } from './caps';

const none: CanPlay = () => '';
const hevcOnly: CanPlay = (m) => (m.includes('hvc1') ? 'probably' : '');
const dvAndHevc: CanPlay = () => 'probably';

describe('planPlayback', () => {
  it('SDR/HDR10 — без вмешательства', () => {
    expect(planPlayback({ hdr: 'sdr' }, none)).toEqual({ kind: 'default' });
    expect(planPlayback({ hdr: 'hdr10' }, none)).toEqual({ kind: 'default' });
    expect(planPlayback({}, none)).toEqual({ kind: 'default' });
  });
  it('браузер с Dolby Vision — исходник напрямую', () => {
    expect(planPlayback({ hdr: 'dv', dv_profile: 5 }, dvAndHevc)).toEqual({ kind: 'raw' });
    expect(planPlayback({ hdr: 'dv', dv_profile: 8 }, dvAndHevc)).toEqual({ kind: 'raw' });
  });
  it('DV 8 без DV-декодера: базовый слой через HLS, если есть HEVC', () => {
    expect(planPlayback({ hdr: 'dv', dv_profile: 8 }, hevcOnly)).toEqual({ kind: 'hls' });
    expect(planPlayback({ hdr: 'dv', dv_profile: 8 }, none).kind).toBe('unsupported');
  });
  it('DV 5 без DV-декодера — честное сообщение, а не зелёная картинка', () => {
    const p = planPlayback({ hdr: 'dv', dv_profile: 5 }, hevcOnly);
    expect(p.kind).toBe('unsupported');
    if (p.kind === 'unsupported') expect(p.message).toContain('профиль 5');
  });
});
