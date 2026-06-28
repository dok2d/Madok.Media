import { describe, it, expect } from 'vitest';
import { selectAudioTrack, nextChapterTime, prevChapterTime } from './tracks';
import { parseThumbnailVTT, thumbAt } from './thumbnails';

describe('audio track selection', () => {
  const tracks = [
    { index: 0, language: 'eng', is_default: true },
    { index: 1, language: 'rus' },
    { index: 2, language: 'jpn' },
  ];
  it('prefers language priority', () => {
    expect(selectAudioTrack(tracks, ['rus', 'eng'])).toBe(1);
    expect(selectAudioTrack(tracks, ['jpn'])).toBe(2);
  });
  it('falls back to default then first', () => {
    expect(selectAudioTrack(tracks, ['fra'])).toBe(0); // default
    expect(selectAudioTrack([{ index: 0, language: 'spa' }], ['fra'])).toBe(0); // first
    expect(selectAudioTrack([], ['eng'])).toBe(-1);
  });
});

describe('chapter navigation', () => {
  const chapters = [
    { index: 0, start_seconds: 0 },
    { index: 1, start_seconds: 60 },
    { index: 2, start_seconds: 120 },
  ];
  it('finds the next chapter start', () => {
    expect(nextChapterTime(chapters, 10)).toBe(60);
    expect(nextChapterTime(chapters, 119)).toBe(120);
    expect(nextChapterTime(chapters, 121)).toBeNull();
  });
  it('finds the previous chapter start', () => {
    expect(prevChapterTime(chapters, 130)).toBe(120);
    expect(prevChapterTime(chapters, 65)).toBe(60); // start of the current chapter
    expect(prevChapterTime(chapters, 30)).toBe(0);
    expect(prevChapterTime(chapters, 1)).toBeNull();
  });
});

describe('thumbnail VTT parsing', () => {
  const vtt = `WEBVTT

00:00:00.000 --> 00:00:01.000
/api/v1/video/thumbnails/movie/abc.jpg#xywh=0,0,160,90

00:00:01.000 --> 00:00:02.000
/api/v1/video/thumbnails/movie/abc.jpg#xywh=160,0,160,90
`;
  it('parses cues with sprite coordinates', () => {
    const cues = parseThumbnailVTT(vtt);
    expect(cues).toHaveLength(2);
    expect(cues[0]).toMatchObject({ start: 0, end: 1, x: 0, y: 0, w: 160, h: 90 });
    expect(cues[1].x).toBe(160);
    expect(cues[1].url).toContain('abc.jpg');
  });
  it('selects the cue for a given time', () => {
    const cues = parseThumbnailVTT(vtt);
    expect(thumbAt(cues, 1.5)?.x).toBe(160);
    expect(thumbAt(cues, 0.2)?.x).toBe(0);
  });
});
