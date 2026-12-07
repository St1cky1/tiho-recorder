import * as DocumentPicker from 'expo-document-picker';
import { act, fireEvent, renderRouter, screen, waitFor } from 'expo-router/testing-library';
import * as SecureStore from 'expo-secure-store';
import { Alert } from 'react-native';

import { POLL_MS } from '@/feed/useRecent';

import { fakeServer, me } from '../test/fakeServer';
import { FakeUploads, item } from '../test/fakeUploads';
import * as mem from '../test/memoryFiles';

jest.mock('expo-localization', () => ({ getCalendars: () => [{ timeZone: 'Europe/Berlin' }] }));
jest.mock('expo-document-picker', () => ({ getDocumentAsync: jest.fn() }));

const store = (SecureStore as unknown as { __store: Map<string, string> }).__store;
const pickMock = DocumentPicker.getDocumentAsync as jest.Mock;

const rec = (over: Record<string, unknown>) => ({
  id: '00000000-0000-4000-8000-0000000000c1',
  title: 'Планы на поездку',
  category: 'Личное',
  status: 'ready',
  favorite: false,
  created_at: '2026-12-07T08:14:00Z',
  recorded_at: '2026-12-07T08:10:00Z',
  updated_at: '2026-12-07T08:15:00Z',
  duration_seconds: 222,
  version: 3,
  audio_ready: true,
  peaks: [],
  summary_preview: 'Хочется поехать в конце января, посмотреть билеты.',
  task_counts: { suggested: 2, accepted: 1 },
  ...over,
});

/** Api: загрузки — FakeUploads, остальное — маршруты теста. */
function serve(routes: Parameters<typeof fakeServer>[0]) {
  const uploads = new FakeUploads();
  const rest = fakeServer({ 'GET /api/v1/me': () => ({ status: 200, body: me }), ...routes });
  mem.partSender.current = uploads.sender();
  globalThis.fetch = (async (req: Request) =>
    new URL(req.url).pathname.startsWith('/api/v1/uploads')
      ? uploads.fetch(req)
      : rest.fetch(req)) as unknown as typeof fetch;
  return { uploads, rest };
}

afterEach(() => jest.useRealTimers());

beforeEach(() => {
  store.clear();
  store.set('tiho.session.token', 'tok');
  store.set('tiho.session.me', JSON.stringify(me));
  mem.reset();
  pickMock.mockReset();
});

test('feed: processing and ready recordings; polls while something is processing', async () => {
  let calls = 0;
  const { rest } = serve({
    'GET /api/v1/recordings': () => ({
      status: 200,
      body: {
        items: [
          rec({
            id: '00000000-0000-4000-8000-0000000000c2',
            title: 'Тихо 2026-12-07 12-05',
            category: '',
            status: ++calls < 3 ? 'transcribing' : 'ready',
            progress: null,
            summary_preview: 'Готово: созвон в пятницу.',
            task_counts: { suggested: 0, accepted: 0 },
          }),
          rec({}),
        ],
        next_cursor: null,
        server_time: '2026-12-07T12:06:00Z',
      },
    }),
  });

  jest.useFakeTimers({ advanceTimers: true }); // время идёт само, а опрос можно промотать
  await renderRouter('./src/app');
  await screen.findByText('Планы на поездку');
  expect(screen.getByText('Распознаём речь')).toBeTruthy();
  expect(screen.getByText('Личное')).toBeTruthy();
  expect(screen.getByText('3 задачи', { exact: false })).toBeTruthy();
  expect(screen.getByText('Хочется поехать в конце января, посмотреть билеты.')).toBeTruthy();

  await act(() => jest.advanceTimersByTimeAsync(POLL_MS * 2));
  await screen.findByText('Готово: созвон в пятницу.');
  expect(screen.queryByText('Распознаём речь')).toBeNull();
  const polls = rest.log.filter((r) => r.path === '/api/v1/recordings').length;
  expect(polls).toBe(3);
  // всё готово — больше не опрашиваем
  await act(() => jest.advanceTimersByTimeAsync(POLL_MS * 3));
  expect(rest.log.filter((r) => r.path === '/api/v1/recordings').length).toBe(polls);
});

test('import: picked audio goes through the queue, then the feed reloads', async () => {
  const { uploads, rest } = serve({
    'GET /api/v1/recordings': () => ({
      status: 200,
      body: { items: [], next_cursor: null, server_time: '2026-12-07T12:00:00Z' },
    }),
  });
  const uri = 'file:///cache/DocumentPicker/talk.mp3';
  mem.files.set(uri, 7 << 20);
  pickMock.mockResolvedValue({
    canceled: false,
    assets: [
      {
        uri,
        name: 'Созвон с Петей.mp3',
        size: 7 << 20,
        mimeType: 'audio/mpeg',
        lastModified: Date.parse('2026-12-06T18:00:00Z'),
      },
    ],
  });

  await renderRouter('./src/app');
  await screen.findByText('Здесь появятся выжимки твоих записей.');
  await fireEvent.press(screen.getByTestId('home-upload'));

  await waitFor(() => expect(uploads.log).toContain('POST /api/v1/uploads/:id/complete'));
  const created = [...uploads.uploads.values()][0]!;
  expect(created).toMatchObject({ bytes: 7 << 20, status: 'completed', sha256: 'ab'.repeat(32) });
  expect(mem.store.items.size).toBe(0);
  expect(mem.files.size).toBe(0); // файл удалён с телефона после отправки
  await waitFor(() => expect(rest.log.filter((r) => r.path === '/api/v1/recordings').length).toBe(2));
});

test('import: not audio and too big files are refused before the queue', async () => {
  serve({
    'GET /api/v1/recordings': () => ({ status: 200, body: { items: [], next_cursor: null, server_time: 'x' } }),
  });
  const alert = jest.spyOn(Alert, 'alert').mockImplementation(() => undefined);
  await renderRouter('./src/app');
  await screen.findByText('Здесь появятся выжимки твоих записей.');

  pickMock.mockResolvedValueOnce({
    canceled: false,
    assets: [{ uri: 'file:///x.pdf', name: 'отчёт.pdf', size: 10, mimeType: 'application/pdf' }],
  });
  await fireEvent.press(screen.getByTestId('home-upload'));
  await waitFor(() => expect(alert).toHaveBeenCalledWith('Это не аудиофайл. Подойдут mp3, m4a, ogg, wav и другие.'));

  pickMock.mockResolvedValueOnce({
    canceled: false,
    assets: [{ uri: 'file:///x.wav', name: 'длинная.wav', size: 101 << 20 }],
  });
  await fireEvent.press(screen.getByTestId('home-upload'));
  await waitFor(() => expect(alert).toHaveBeenCalledWith('Файл больше 100 МБ — такой не загрузить.'));
  expect(mem.store.items.size).toBe(0);
  alert.mockRestore();
});

test('queue card: failed recording shows the reason; retry sends it', async () => {
  const { uploads } = serve({
    'GET /api/v1/recordings': () => ({ status: 200, body: { items: [], next_cursor: null, server_time: 'x' } }),
  });
  const failed = item({ id: 'q1', userId: me.id, bytes: 1 << 20, status: 'failed', error: 'unsupported_media' });
  await mem.store.save(failed);
  mem.files.set('q1/audio.m4a', 1 << 20);

  await renderRouter('./src/app');
  await screen.findByText('Такой формат не поддерживается');
  expect(screen.getByText('Тихо 2026-12-07 10-00')).toBeTruthy();

  await fireEvent.press(screen.getByTestId('queue-retry-q1'));
  await waitFor(() => expect(mem.store.items.size).toBe(0));
  expect(uploads.log).toContain('POST /api/v1/uploads/:id/complete');
  expect(screen.queryByText('Такой формат не поддерживается')).toBeNull();
});
