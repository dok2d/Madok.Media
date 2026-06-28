import { describe, it, expect } from 'vitest';
import { parseQuery, buildHash } from './url';

describe('url helpers', () => {
  it('parses a query string into a map', () => {
    expect(parseQuery('q=rock&sort=year')).toEqual({ q: 'rock', sort: 'year' });
    expect(parseQuery('')).toEqual({});
  });

  it('builds a hash dropping empty values', () => {
    expect(buildHash('/music/tracks', { sort: 'bpm', order: 'desc', q: '' })).toBe(
      '#/music/tracks?sort=bpm&order=desc',
    );
    expect(buildHash('/search', { q: 'pink', genre_id: undefined })).toBe('#/search?q=pink');
    expect(buildHash('/music/tracks', {})).toBe('#/music/tracks');
  });
});
