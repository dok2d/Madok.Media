// Выбор способа воспроизведения по динамическому диапазону исходника.
//
// Dolby Vision декодируют единицы браузеров (Safari на устройствах Apple с
// DV). У профиля 5 нет совместимого базового слоя: без DV-декодера картинка
// выходит зелёно-фиолетовой — честнее сказать, что браузер это не покажет. У
// профилей 8.x базовый слой — обычный HEVC с HDR10/HLG: его можно играть через
// HLS (сервер вырезает RPU), если браузер умеет HEVC.

export type HdrKind = 'sdr' | 'hdr10' | 'hlg' | 'dv';

export interface MediaInfo {
  hdr?: HdrKind;
  dv_profile?: number;
}

/** canPlayType-подобная проверка: '' | 'maybe' | 'probably'. */
export type CanPlay = (mime: string) => string;

export type PlayPlan =
  | { kind: 'default' } // как раньше: режим пользователя (raw/HLS)
  | { kind: 'raw' } // браузер умеет DV — исходник напрямую
  | { kind: 'hls' } // DV 8.x без DV-декодера — базовый слой через HLS
  | { kind: 'unsupported'; message: string };

// Профиль 05, уровень 06 (UHD 24) — для вопроса «умеет ли вообще» уровень не
// принципиален, берём типичный для 4K-WEB-DL.
const dvCodec = (profile: number) => `video/mp4; codecs="dvh1.${String(profile).padStart(2, '0')}.06"`;
// HEVC Main10, уровень 5.1 — 4K HDR10.
const HEVC_MAIN10 = 'video/mp4; codecs="hvc1.2.4.L153.B0"';

export function planPlayback(info: MediaInfo, canPlay: CanPlay): PlayPlan {
  if (info.hdr !== 'dv') return { kind: 'default' };
  const profile = info.dv_profile ?? 0;
  if (profile > 0 && canPlay(dvCodec(profile)) !== '') return { kind: 'raw' };
  if (profile === 8 || profile === 7) {
    if (canPlay(HEVC_MAIN10) !== '') return { kind: 'hls' };
    return {
      kind: 'unsupported',
      message:
        'Видео в Dolby Vision (HEVC 10 бит). Этот браузер не умеет HEVC — откройте на телевизоре, в приложении Madok или в Safari.',
    };
  }
  const p = profile ? ` (профиль ${profile})` : '';
  return {
    kind: 'unsupported',
    message: `Видео в Dolby Vision${p}: без поддержки Dolby Vision браузер покажет его с искажёнными цветами. Откройте на телевизоре с Dolby Vision или в Safari на устройстве Apple.`,
  };
}
