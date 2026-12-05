import * as SecureStore from 'expo-secure-store';
import { fireEvent, renderRouter, screen, waitFor } from 'expo-router/testing-library';

import { fakeServer, me } from '../test/fakeServer';

jest.mock('expo-localization', () => ({ getCalendars: () => [{ timeZone: 'Europe/Berlin' }] }));

const store = (SecureStore as unknown as { __store: Map<string, string> }).__store;
const session = {
  session_id: '00000000-0000-4000-8000-0000000000bb',
  token: 'tok-secret',
  expires_at: '2027-01-01T00:00:00Z',
  user: me,
};

async function typeCode(code: string) {
  for (const d of code) await fireEvent.press(screen.getByTestId(`key-${d}`));
}

beforeEach(() => store.clear());

test('onboarding → code: wrong code, then sign in and land on home', async () => {
  let attempts = 0;
  const server = fakeServer({
    'POST /api/v1/auth/sessions': () =>
      ++attempts === 1
        ? { status: 403, body: { error: { code: 'code_invalid', message: 'x' } } }
        : { status: 201, body: session },
    'GET /api/v1/me': () => ({ status: 200, body: me }),
  });
  globalThis.fetch = server.fetch as unknown as typeof fetch;

  const app = await renderRouter('./src/app');
  await screen.findByText('Наговори — остальное сделаем мы');
  expect(app.getPathname()).toBe('/onboarding');

  await fireEvent.press(screen.getByTestId('onboarding-code'));
  await screen.findByText('Код приглашения.');

  await typeCode('48210937');
  await screen.findByText('Код не подошёл. Проверь цифры или попроси новый.');
  expect(screen.getByLabelText('Введено 0 из 8 цифр')).toBeTruthy();

  await typeCode('48210938');
  await screen.findByText('Привет, Маша.');
  expect(app.getPathname()).toBe('/home');

  const login = server.log.filter((r) => r.path === '/api/v1/auth/sessions');
  expect(login.map((r) => r.body)).toEqual([
    expect.objectContaining({ code: '48210937', client: 'native' }),
    expect.objectContaining({ code: '48210938', client: 'native' }),
  ]);
  expect(login[0]!.headers.has('Authorization')).toBe(false);
  expect(store.get('tiho.session.token')).toBe('tok-secret');

  // Профиль обновляется с токеном в заголовке; пояс совпадает — PATCH не нужен.
  await waitFor(() => expect(server.log.some((r) => r.path === '/api/v1/me')).toBe(true));
  const meReq = server.log.find((r) => r.path === '/api/v1/me')!;
  expect(meReq.headers.get('Authorization')).toBe('Bearer tok-secret');
  expect(server.log.some((r) => r.method === 'PATCH')).toBe(false);
});

test('revoked session on start → back to code screen, token wiped', async () => {
  store.set('tiho.session.token', 'tok-old');
  store.set('tiho.session.me', JSON.stringify(me));
  store.set('tiho.onboarded', '1');
  const server = fakeServer({
    'GET /api/v1/me': () => ({ status: 401, body: { error: { code: 'session_revoked', message: 'x' } } }),
  });
  globalThis.fetch = server.fetch as unknown as typeof fetch;

  const app = await renderRouter('./src/app');
  await screen.findByText('Сеанс завершён. Введи новый код.');
  expect(app.getPathname()).toBe('/code');
  expect(store.has('tiho.session.token')).toBe(false);
});

test('offline start with a saved session opens home from cache', async () => {
  store.set('tiho.session.token', 'tok-old');
  store.set('tiho.session.me', JSON.stringify(me));
  globalThis.fetch = jest.fn(async () => {
    throw new TypeError('Network request failed');
  }) as unknown as typeof fetch;

  const app = await renderRouter('./src/app');
  await screen.findByText('Привет, Маша.');
  expect(app.getPathname()).toBe('/home');
  expect(store.get('tiho.session.token')).toBe('tok-old');
});

test('request access → waiting → approved → home', async () => {
  const reg = { registration_id: '00000000-0000-4000-8000-0000000000aa', poll_secret: 'poll-1', status: 'pending' };
  const server = fakeServer({
    'GET /api/v1/health': () => ({
      status: 200,
      body: {
        status: 'ok',
        api_version: '1',
        registration_mode: 'approval',
        max_upload_bytes: 1,
        max_duration_seconds: 1,
      },
    }),
    'POST /api/v1/auth/registrations': () => ({ status: 201, body: reg }),
    [`GET /api/v1/auth/registrations/${reg.registration_id}`]: () => ({
      status: 200,
      body: { status: 'approved', session },
    }),
    'GET /api/v1/me': () => ({ status: 200, body: me }),
  });
  globalThis.fetch = server.fetch as unknown as typeof fetch;

  const app = await renderRouter('./src/app');
  await screen.findByTestId('onboarding-next');
  await fireEvent.press(screen.getByTestId('onboarding-next'));
  await fireEvent.press(screen.getByTestId('onboarding-next'));
  await screen.findByText('Начать');
  await fireEvent.press(screen.getByTestId('onboarding-next'));

  await screen.findByText('Запросить доступ.');
  await fireEvent.changeText(screen.getByTestId('request-name'), '  Маша ');
  await fireEvent.changeText(screen.getByTestId('request-note'), 'Подруга Саши');
  await fireEvent.press(screen.getByTestId('request-submit'));

  await screen.findByText('Привет, Маша.');
  expect(app.getPathname()).toBe('/home');
  const sent = server.log.find((r) => r.path === '/api/v1/auth/registrations')!;
  expect(sent.body).toEqual(expect.objectContaining({ display_name: 'Маша', note: 'Подруга Саши' }));
  const poll = server.log.find((r) => r.path.startsWith('/api/v1/auth/registrations/'))!;
  expect(poll.headers.get('X-Poll-Secret')).toBe('poll-1');
  expect(store.has('tiho.registration')).toBe(false);
});

test('closed registration: only the code path', async () => {
  globalThis.fetch = fakeServer({
    'GET /api/v1/health': () => ({
      status: 200,
      body: {
        status: 'ok',
        api_version: '1',
        registration_mode: 'closed',
        max_upload_bytes: 1,
        max_duration_seconds: 1,
      },
    }),
  }).fetch as unknown as typeof fetch;

  await renderRouter('./src/app');
  await screen.findByTestId('onboarding-next');
  for (let i = 0; i < 3; i++) await fireEvent.press(screen.getByTestId('onboarding-next'));
  await screen.findByText('Вход по приглашению');
  expect(screen.queryByTestId('onboarding-next')).toBeNull();
});
