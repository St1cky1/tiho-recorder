import { ApiError, call, createApi } from '@/api/client';
import { pollRegistration } from '@/auth/registration';
import { syncTimezone } from '@/auth/session';

import { fakeServer, me } from '../test/fakeServer';

function setup(routes: Parameters<typeof fakeServer>[0], token: string | null = 'tok-1') {
  const server = fakeServer(routes);
  const onSessionEnded = jest.fn();
  const api = createApi({
    baseUrl: 'http://localhost:8080/',
    getToken: () => token,
    onSessionEnded,
    fetch: server.fetch as unknown as typeof fetch,
  });
  return { api, onSessionEnded, ...server };
}

describe('api client', () => {
  test('sends token only in Authorization header', async () => {
    const { api, log } = setup({ 'GET /api/v1/me': () => ({ status: 200, body: me }) });
    await expect(call(api.GET('/api/v1/me'))).resolves.toEqual(me);
    expect(log[0]!.headers.get('Authorization')).toBe('Bearer tok-1');
    expect(log[0]!.path).toBe('/api/v1/me');
  });

  test('no Authorization without token', async () => {
    const { api, log } = setup({ 'GET /api/v1/health': () => ({ status: 200, body: { status: 'ok' } }) }, null);
    await call(api.GET('/api/v1/health'));
    expect(log[0]!.headers.has('Authorization')).toBe(false);
  });

  test('401 ends the session with the contract code', async () => {
    const { api, onSessionEnded } = setup({
      'GET /api/v1/me': () => ({ status: 401, body: { error: { code: 'session_revoked', message: 'x' } } }),
    });
    await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({ status: 401, code: 'session_revoked' });
    expect(onSessionEnded).toHaveBeenCalledWith('session_revoked');
  });

  test('401 without token (wrong code flow) does not end anything', async () => {
    const { api, onSessionEnded } = setup(
      { 'GET /api/v1/me': () => ({ status: 401, body: { error: { code: 'unauthenticated', message: 'x' } } }) },
      null,
    );
    await expect(call(api.GET('/api/v1/me'))).rejects.toBeInstanceOf(ApiError);
    expect(onSessionEnded).not.toHaveBeenCalled();
  });

  test('429 carries Retry-After', async () => {
    const { api } = setup({
      'POST /api/v1/auth/sessions': () => ({
        status: 429,
        body: { error: { code: 'rate_limited', message: 'x' } },
        headers: { 'Retry-After': '120' },
      }),
    });
    await expect(
      call(api.POST('/api/v1/auth/sessions', { body: { code: '12345678', client: 'native' } })),
    ).rejects.toMatchObject({ code: 'rate_limited', retryAfter: 120 });
  });

  test('non-JSON 502 becomes internal', async () => {
    const api = createApi({
      baseUrl: 'http://x',
      getToken: () => null,
      onSessionEnded: jest.fn(),
      fetch: (async () => new Response('<html>bad gateway</html>', { status: 502 })) as unknown as typeof fetch,
    });
    await expect(call(api.GET('/api/v1/health'))).rejects.toMatchObject({ status: 502, code: 'internal' });
  });

  test('response that fails instanceof Response (RN networking) still parses', async () => {
    // Ответ сетевого слоя RN не проходит `instanceof Response` в openapi-fetch.
    const foreign = (status: number, body: unknown) => {
      const text = JSON.stringify(body);
      return {
        status,
        ok: status >= 200 && status < 300,
        headers: new Headers({ 'Content-Type': 'application/json', 'Content-Length': String(text.length) }),
        text: async () => text,
        json: async () => JSON.parse(text),
        clone() {
          return foreign(status, body);
        },
      };
    };
    const api = createApi({
      baseUrl: 'http://x',
      getToken: () => 'tok',
      onSessionEnded: jest.fn(),
      fetch: (async () => foreign(403, { error: { code: 'code_invalid', message: 'x' } })) as unknown as typeof fetch,
    });
    await expect(
      call(api.POST('/api/v1/auth/sessions', { body: { code: '12345678', client: 'native' } })),
    ).rejects.toMatchObject({ status: 403, code: 'code_invalid' });
  });

  test('unexpected client error is not reported as network', async () => {
    const api = createApi({
      baseUrl: 'http://x',
      getToken: () => null,
      onSessionEnded: jest.fn(),
      fetch: (async () => {
        throw new Error('bug');
      }) as unknown as typeof fetch,
    });
    const warn = jest.spyOn(console, 'warn').mockImplementation(() => undefined);
    await expect(call(api.GET('/api/v1/health'))).rejects.toMatchObject({ code: 'client' });
    warn.mockRestore();
  });

  test('network failure and timeout become network', async () => {
    const down = createApi({
      baseUrl: 'http://x',
      getToken: () => null,
      onSessionEnded: jest.fn(),
      fetch: (async () => {
        throw new TypeError('Network request failed');
      }) as unknown as typeof fetch,
    });
    await expect(call(down.GET('/api/v1/health'))).rejects.toMatchObject({ code: 'network' });

    const slow = createApi({
      baseUrl: 'http://x',
      getToken: () => null,
      onSessionEnded: jest.fn(),
      timeoutMs: 20,
      // Сервер молчит и отмену не замечает: срок всё равно соблюдается.
      fetch: (() => new Promise(() => undefined)) as unknown as typeof fetch,
    });
    await expect(call(slow.GET('/api/v1/health'))).rejects.toMatchObject({ code: 'network' });
  });
});

describe('registration polling', () => {
  const reg = { id: '00000000-0000-4000-8000-0000000000aa', pollSecret: 'secret-1' };
  const session = {
    session_id: '00000000-0000-4000-8000-0000000000bb',
    token: 'tok-2',
    expires_at: '2027-01-01T00:00:00Z',
    user: me,
  };

  test.each([
    [{ status: 200, body: { status: 'pending' } }, { kind: 'pending' }],
    [{ status: 200, body: { status: 'rejected' } }, { kind: 'rejected' }],
    [
      { status: 200, body: { status: 'approved', session } },
      { kind: 'approved', session },
    ],
    [{ status: 200, body: { status: 'approved' } }, { kind: 'lost' }],
    [{ status: 404, body: { error: { code: 'not_found', message: 'x' } } }, { kind: 'gone' }],
  ])('%j → %j', async (res, outcome) => {
    const { api, log } = setup({ [`GET /api/v1/auth/registrations/${reg.id}`]: () => res }, null);
    await expect(pollRegistration(api, reg)).resolves.toEqual(outcome);
    expect(log[0]!.headers.get('X-Poll-Secret')).toBe('secret-1');
  });

  test('network error propagates (screen retries)', async () => {
    const api = createApi({
      baseUrl: 'http://x',
      getToken: () => null,
      onSessionEnded: jest.fn(),
      fetch: (async () => {
        throw new TypeError('offline');
      }) as unknown as typeof fetch,
    });
    await expect(pollRegistration(api, reg)).rejects.toMatchObject({ code: 'network' });
  });
});

describe('timezone sync', () => {
  test('patches only when the phone zone differs', async () => {
    const { api, log } = setup({
      'PATCH /api/v1/me': ({ body }) => ({ status: 200, body: { ...me, ...(body as object) } }),
    });
    await expect(syncTimezone(api, me, 'Europe/Berlin')).resolves.toBe(me);
    await expect(syncTimezone(api, me, null)).resolves.toBe(me);
    expect(log).toHaveLength(0);
    const updated = await syncTimezone(api, me, 'Europe/Lisbon');
    expect(updated.timezone).toBe('Europe/Lisbon');
    expect(log[0]!.body).toEqual({ timezone: 'Europe/Lisbon' });
  });
});
