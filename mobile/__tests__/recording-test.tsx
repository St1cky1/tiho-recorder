import * as Audio from 'expo-audio';
import { act, fireEvent, renderRouter, screen, waitFor } from 'expo-router/testing-library';
import * as SecureStore from 'expo-secure-store';
import { Alert, Share } from 'react-native';

import { POLL_MS } from '@/recording/useRecording';

import { fakeServer, type Handler, me } from '../test/fakeServer';

jest.mock('expo-localization', () => ({ getCalendars: () => [{ timeZone: 'Europe/Berlin' }] }));

const store = (SecureStore as unknown as { __store: Map<string, string> }).__store;
const audio = Audio as unknown as {
  __player: { play: jest.Mock; pause: jest.Mock; seekTo: jest.Mock };
  useAudioPlayer: jest.Mock;
};

const ID = '00000000-0000-4000-8000-0000000000d1';
const T1 = '00000000-0000-4000-8000-0000000000e1';
const T2 = '00000000-0000-4000-8000-0000000000e2';

const task = (over: Record<string, unknown>) => ({
  id: T1,
  recording_id: ID,
  text: 'Купить билеты до 20 декабря',
  evidence: 'нужно купить билеты',
  due_hint: 'до 20 декабря',
  due_at: '2026-12-20T08:00:00Z',
  due_has_time: false,
  segment_start: 4,
  status: 'suggested',
  created_at: '2026-12-07T08:15:00Z',
  ...over,
});

function detail(over: Record<string, unknown> = {}) {
  return {
    id: ID,
    title: 'Планы на поездку',
    category: 'Личное',
    status: 'ready',
    progress: null,
    favorite: false,
    source: 'app_recording',
    filename: 'Тихо 2026-12-07 09-10.m4a',
    bytes: 1000,
    duration_seconds: 222,
    recorded_at: '2026-12-07T08:10:00Z',
    created_at: '2026-12-07T08:14:00Z',
    updated_at: '2026-12-07T08:15:00Z',
    deleted_at: null,
    version: 1,
    audio_ready: true,
    peaks: [0.2, 0.6, 0.4, 0.9],
    summary_preview: 'Поездка в конце января.',
    task_counts: { suggested: 1, accepted: 1 },
    error: null,
    transcript: 'Нужно купить билеты. И позвонить маме.',
    language: 'ru',
    segments: [
      { start: 0, end: 4, text: 'Нужно купить билеты до двадцатого.', speaker: null },
      { start: 4, end: 9, text: 'И позвонить маме в пятницу.', speaker: null },
    ],
    analysis: {
      title: 'Планы на поездку',
      category: 'Личное',
      summary: 'Поездка в конце января на неделю.',
      key_points: ['Даты: последняя неделя января'],
      ideas: ['Взять плёночный фотоаппарат'],
      uncertainties: ['Неясно, едет ли Аня'],
      model: 'qwen3-4b',
      model_preset: 'fast',
      created_at: '2026-12-07T08:15:00Z',
    },
    tasks: [
      task({}),
      task({ id: T2, text: 'Позвонить маме', status: 'accepted', due_at: null, due_hint: '', segment_start: 6 }),
    ],
    pending_model_preset: null,
    ...over,
  };
}

const summary = (d: ReturnType<typeof detail>) => {
  const { transcript: _t, segments: _s, analysis: _a, tasks: _k, language: _l, pending_model_preset: _p, ...rest } = d;
  return rest;
};

function serve(routes: Record<string, Handler> = {}, rec = detail()) {
  const server = fakeServer({
    'GET /api/v1/me': () => ({ status: 200, body: me }),
    'GET /api/v1/recordings': () => ({
      status: 200,
      body: { items: [summary(rec)], next_cursor: null, server_time: '2026-12-07T09:00:00Z' },
    }),
    [`GET /api/v1/recordings/${ID}`]: () => ({ status: 200, body: rec }),
    ...routes,
  });
  globalThis.fetch = server.fetch as unknown as typeof fetch;
  return server;
}

async function openCard() {
  const app = await renderRouter('./src/app', { initialUrl: `/recording/${ID}` });
  await screen.findByTestId('card-title');
  return app;
}

beforeEach(() => {
  store.clear();
  store.set('tiho.session.token', 'tok');
  store.set('tiho.session.me', JSON.stringify(me));
  jest.clearAllMocks();
});
afterEach(() => jest.useRealTimers());

test('feed card opens the recording: summary, player with the token in a header', async () => {
  serve();
  const app = await renderRouter('./src/app');
  await fireEvent.press(await screen.findByTestId(`recording-${ID}`));
  await screen.findByText('Поездка в конце января на неделю.');
  expect(app.getPathname()).toBe(`/recording/${ID}`);
  expect(screen.getByText('Даты: последняя неделя января')).toBeTruthy();
  expect(screen.getByText('Взять плёночный фотоаппарат')).toBeTruthy();
  expect(screen.getByText('Неясно, едет ли Аня')).toBeTruthy();
  expect(screen.getByText('Задачи · 2')).toBeTruthy();

  // Плеер: адрес без токена, токен — в заголовке.
  const source = audio.useAudioPlayer.mock.calls.at(-1)![0];
  expect(source).toEqual({
    uri: `http://localhost:8080/api/v1/recordings/${ID}/audio`,
    headers: { Authorization: 'Bearer tok' },
  });
  await fireEvent.press(screen.getByTestId('player-toggle'));
  expect(audio.__player.play).toHaveBeenCalled();
});

test('tasks: accept a suggestion, jump to its moment, mark done', async () => {
  const server = serve({
    [`PATCH /api/v1/tasks/${T1}`]: ({ body }) => ({ status: 200, body: task({ ...(body as object) }) }),
    [`PATCH /api/v1/tasks/${T2}`]: ({ body }) => ({
      status: 200,
      body: task({ id: T2, text: 'Позвонить маме', due_at: null, segment_start: 6, ...(body as object) }),
    }),
  });
  await openCard();
  await fireEvent.press(screen.getByTestId('tab-tasks'));
  expect(screen.getByText('ПРЕДЛОЖЕНО')).toBeTruthy();
  expect(screen.getByText('· 20 декабря')).toBeTruthy();

  await fireEvent.press(screen.getByLabelText('Слушать с 00:04'));
  expect(audio.__player.seekTo).toHaveBeenCalledWith(4);
  expect(audio.__player.play).toHaveBeenCalled();

  await fireEvent.press(screen.getByTestId(`task-accept-${T1}`));
  await waitFor(() => expect(screen.queryByText('ПРЕДЛОЖЕНО')).toBeNull());
  expect(server.log.find((r) => r.method === 'PATCH')!.body).toEqual({ status: 'accepted' });

  await fireEvent.press(screen.getByTestId(`task-check-${T2}`));
  await screen.findByText('Готово');
  expect(server.log.filter((r) => r.method === 'PATCH').at(-1)!.body).toEqual({ status: 'done' });
});

test('transcript: tap on a fragment seeks the player there', async () => {
  serve();
  await openCard();
  await fireEvent.press(screen.getByTestId('tab-text'));
  await fireEvent.press(screen.getByTestId('segment-1'));
  expect(audio.__player.seekTo).toHaveBeenCalledWith(4);
});

test('favorite: saved on the server; a failure puts the star back', async () => {
  let fail = false;
  const server = serve({
    [`PATCH /api/v1/recordings/${ID}`]: ({ body }) =>
      fail
        ? { status: 500, body: { error: { code: 'internal', message: 'x' } } }
        : { status: 200, body: detail(body as Record<string, unknown>) },
  });
  const alert = jest.spyOn(Alert, 'alert').mockImplementation(() => undefined);
  await openCard();

  await fireEvent.press(screen.getByTestId('card-favorite'));
  await waitFor(() => expect(screen.getByLabelText('Убрать из избранного')).toBeTruthy());
  expect(server.log.find((r) => r.method === 'PATCH')!.body).toEqual({ favorite: true });

  fail = true;
  await fireEvent.press(screen.getByTestId('card-favorite'));
  await waitFor(() => expect(alert).toHaveBeenCalledWith('Не получилось. Проверь связь и попробуй ещё раз.'));
  expect(screen.getByLabelText('Убрать из избранного')).toBeTruthy();
  alert.mockRestore();
});

test('rename and category from the "more" panel', async () => {
  let rec = detail();
  const server = serve(
    {
      [`PATCH /api/v1/recordings/${ID}`]: ({ body }) => {
        rec = { ...rec, ...(body as object) };
        return { status: 200, body: rec };
      },
    },
    rec,
  );
  await openCard();
  await fireEvent.press(screen.getByTestId('card-more'));
  await fireEvent.press(screen.getByTestId('action-rename'));
  const input = await screen.findByTestId('rename-input');
  await fireEvent.changeText(input, '  Лиссабон в январе ');
  await fireEvent.press(screen.getByTestId('rename-save'));
  await screen.findByText('Лиссабон в январе');
  expect(server.log.find((r) => r.method === 'PATCH')!.body).toEqual({ title: 'Лиссабон в январе' });

  await fireEvent.press(screen.getByLabelText('Категория: Личное'));
  await fireEvent.press(screen.getByText('Встречи'));
  await screen.findByLabelText('Категория: Встречи');
  expect(server.log.filter((r) => r.method === 'PATCH').at(-1)!.body).toEqual({ category: 'Встречи' });
});

test('processing card polls until the summary is ready', async () => {
  let calls = 0;
  serve({
    [`GET /api/v1/recordings/${ID}`]: () => ({
      status: 200,
      body: ++calls < 3 ? detail({ status: 'analyzing', analysis: null, tasks: [], audio_ready: true }) : detail(),
    }),
  });
  jest.useFakeTimers({ advanceTimers: true });
  await openCard();
  expect(screen.getByText('Готовим итог')).toBeTruthy();
  expect(screen.getByText('Итога пока нет.')).toBeTruthy();
  await act(() => jest.advanceTimersByTimeAsync(POLL_MS * 2));
  await screen.findByText('Поездка в конце января на неделю.');
  expect(screen.queryByText('Готовим итог')).toBeNull();
  const polls = calls;
  await act(() => jest.advanceTimersByTimeAsync(POLL_MS * 3));
  expect(calls).toBe(polls);
});

test('failed processing: reason and retry', async () => {
  const server = serve(
    {
      [`POST /api/v1/recordings/${ID}/retry`]: () => ({
        status: 200,
        body: detail({ status: 'analyzing', analysis: null, error: null }),
      }),
    },
    detail({ status: 'error', analysis: null, tasks: [], error: { code: 'analysis_failed', message: 'x' } }),
  );
  await openCard();
  expect(screen.getByText('Расшифровка готова, итог не получился')).toBeTruthy();
  await fireEvent.press(screen.getByTestId('card-retry'));
  await screen.findByText('Готовим итог');
  expect(server.log.some((r) => r.method === 'POST' && r.path.endsWith('/retry'))).toBe(true);
});

test('share summary as text; trash returns to the previous screen', async () => {
  const server = serve({
    [`GET /api/v1/recordings/${ID}/export`]: ({ url }) => ({
      status: 200,
      body: `export:${url.searchParams.get('section')}:${url.searchParams.get('format')}`,
    }),
    [`POST /api/v1/recordings/${ID}/trash`]: () => ({
      status: 200,
      body: detail({ deleted_at: '2026-12-07T10:00:00Z' }),
    }),
  });
  const share = jest.spyOn(Share, 'share').mockResolvedValue({ action: 'sharedAction', activityType: undefined });
  const app = await renderRouter('./src/app');
  await fireEvent.press(await screen.findByTestId(`recording-${ID}`));
  await screen.findByTestId('card-title');

  await fireEvent.press(screen.getByTestId('card-more'));
  await fireEvent.press(screen.getByTestId('action-share'));
  // fakeServer отдаёт JSON-строку; клиент читает тело как текст
  await waitFor(() =>
    expect(share).toHaveBeenCalledWith({ message: '"export:summary:txt"', title: 'Планы на поездку' }),
  );

  await fireEvent.press(screen.getByTestId('card-more'));
  await fireEvent.press(screen.getByTestId('action-trash'));
  await waitFor(() => expect(app.getPathname()).toBe('/home'));
  expect(server.log.some((r) => r.path.endsWith('/trash'))).toBe(true);
  share.mockRestore();
});

test('"All" on home opens the archive', async () => {
  serve();
  const app = await renderRouter('./src/app');
  await fireEvent.press(await screen.findByTestId('home-all'));
  await screen.findByText('Все записи.');
  expect(app.getPathname()).toBe('/archive');
});

test('archive: next page, search, category and trash filters', async () => {
  const page = (n: number, cursor: string | null) => ({
    status: 200,
    body: {
      items: [summary(detail({ id: `00000000-0000-4000-8000-00000000f00${n}`, title: `Запись ${n}` }))],
      next_cursor: cursor,
      server_time: 'x',
    },
  });
  const server = serve({
    'GET /api/v1/recordings': ({ url }) => (url.searchParams.get('cursor') ? page(2, null) : page(1, 'c2')),
  });
  await renderRouter('./src/app', { initialUrl: '/archive' });
  await screen.findByText('Запись 1');

  await fireEvent(screen.getByTestId('archive-list'), 'onEndReached');
  await screen.findByText('Запись 2');
  expect(server.log.at(-1)!.url?.searchParams.get('cursor')).toBe('c2');

  const last = () => server.log.filter((r) => r.path === '/api/v1/recordings').at(-1)!.url!.searchParams;
  await fireEvent.changeText(screen.getByTestId('archive-search'), ' билеты ');
  await waitFor(() => expect(last().get('q')).toBe('билеты')); // после паузы в наборе, без пробелов
  expect(last().get('cursor')).toBeNull();

  await fireEvent.press(screen.getByTestId('chip-c-Работа'));
  await waitFor(() => expect(last().get('category')).toBe('Работа'));
  expect(last().get('q')).toBe('билеты');

  await fireEvent.press(screen.getByTestId('chip-trash'));
  await waitFor(() => expect(last().get('trash')).toBe('true'));
  expect(last().get('category')).toBeNull();
});
