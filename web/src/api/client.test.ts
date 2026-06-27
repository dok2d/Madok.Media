import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { api, ApiError } from './client';

describe('api client', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn());
    window.location.hash = '#/music';
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function mockResponse(status: number, body: unknown) {
    (fetch as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({
      ok: status >= 200 && status < 300,
      status,
      statusText: 'x',
      text: async () => (body === null ? '' : JSON.stringify(body)),
    });
  }

  it('returns parsed JSON on success', async () => {
    mockResponse(200, { data: [{ id: '1' }], total: 1 });
    const res = await api.get<{ total: number }>('/tracks');
    expect(res.total).toBe(1);
  });

  it('sends credentials and JSON body on POST', async () => {
    mockResponse(200, { status: 'ok' });
    await api.post('/favorites/tracks/1');
    const call = (fetch as unknown as ReturnType<typeof vi.fn>).mock.calls[0];
    expect(call[1].credentials).toBe('include');
    expect(call[1].method).toBe('POST');
  });

  it('normalises error responses into ApiError', async () => {
    mockResponse(404, { error: { code: 'not_found', message: 'missing' } });
    await expect(api.get('/tracks/x')).rejects.toMatchObject({ code: 'not_found', status: 404 });
  });

  it('redirects to /login on 401 by default', async () => {
    mockResponse(401, { error: { code: 'unauthorized', message: 'no' } });
    await expect(api.get('/auth/me')).rejects.toBeInstanceOf(ApiError);
    expect(window.location.hash).toBe('#/login');
  });

  it('does not redirect on 401 when redirectOn401=false', async () => {
    mockResponse(401, { error: { code: 'unauthorized', message: 'no' } });
    await expect(api.get('/auth/me', undefined, false)).rejects.toBeInstanceOf(ApiError);
    expect(window.location.hash).toBe('#/music');
  });
});
