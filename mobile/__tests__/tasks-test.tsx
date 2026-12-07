import * as Audio from 'expo-audio';
import * as Notifications from 'expo-notifications';
import { act, fireEvent, renderRouter, screen, waitFor } from 'expo-router/testing-library';
import * as SecureStore from 'expo-secure-store';

import { fakeServer, type Handler, type Logged, me } from '../test/fakeServer';

jest.mock('expo-localization', () => ({ getCalendars: () => [{ timeZone: 'Europe/Berlin' }] }));

const store = (SecureStore as unknown as { __store: Map<string, string> }).__store;
const audio = Audio as unknown as { __player: { play: jest.Mock; seekTo: jest.Mock } };
const notif = Notifications as unknown as {
  __scheduled: Map<string, unknown>;
  __respond: (r: unknown) => void;
};

const R1 = '00000000-0000-4000-8000-0000000000a1';
const R2 = '00000000-0000-4000-8000-0000000000a2';
const A1 = '00000000-0000-4000-8000-0000000000b1';
const A2 = '00000000-0000-4000-8000-0000000000b2';
const B1 = '00000000-0000-4000-8000-0000000000b3';

type T = Record<string, unknown> & { id: string; status: string; due_at: string | null };

const task = (over: Partial<T> & { id: string }): T => ({
  recording_id: R1,
  recording_title: 'Планы на поездку',
  text: 'Забронировать билеты',
  evidence: '',
  due_hint: '',
  due_at: null,
  due_has_time: false,
  segment_start: null,
  status: 'accepted',
  created_at: '2026-12-07T08:15:00Z',
  ...over,
});

function detail(id: string, title: string) {
  return {
    id,
    title,
    category: 'Личное',
    status: 'ready',
    progress: null,
    favorite: false,
    source: 'app_recording',
    filename: 'Тихо 2026-12-07 09-10.m4a',
    bytes: 1000,
    duration_seconds: 120,
    recorded_at: '2026-12-07T08:10:00Z',
    created_at: '2026-12-07T08:14:00Z',
    updated_at: '2026-12-07T08:15:00Z',
    deleted_at: null,
    version: 1,
    audio_ready: true,
    peaks: [0.2, 0.6],
    summary_preview: '',
    task_counts: { suggested: 0, accepted: 0 },
    error: null,
    transcript: 'Текст.',
    language: 'ru',
    segments: [],
    analysis: null,
    tasks: [],
    pending_model_preset: null,
  };
}

/** Сервер задач: список с фильтрами контракта и правка задачи. */
function serve(initial: T[], routes: Record<string, Handler> = {}) {
  const tasks = new Map(initial.map((x) => [x.id, { ...x }]));
  const patches: Handler = ({ url, body }) => {
    const id = url.pathname.split('/').pop()!;
    const next = { ...tasks.get(id)!, ...(body as object) } as T;
    tasks.set(id, next);
    return { status: 200, body: next };
  };
  const server = fakeServer({
    'GET /api/v1/me': () => ({ status: 200, body: me }),
    'GET /api/v1/tasks': ({ url }) => {
      const q = url.searchParams;
      const items = [...tasks.values()].filter(
        (x) =>
          (!q.get('status') || x.status === q.get('status')) &&
          (!q.get('due_from') || (x.due_at && x.due_at >= q.get('due_from')!)) &&
          (!q.get('due_to') || (x.due_at && x.due_at < q.get('due_to')!)),
      );
      return { status: 200, body: { items, next_cursor: null } };
    },
    [`PATCH /api/v1/tasks/${A1}`]: patches,
    [`PATCH /api/v1/tasks/${A2}`]: patches,
    [`PATCH /api/v1/tasks/${B1}`]: patches,
    [`GET /api/v1/recordings/${R1}`]: () => ({ status: 200, body: detail(R1, 'Планы на поездку') }),
    [`GET /api/v1/recordings/${R2}`]: () => ({ status: 200, body: detail(R2, 'Ремонт кухни') }),
    ...routes,
  });
  globalThis.fetch = server.fetch as unknown as typeof fetch;
  return server;
}

const taskQueries = (log: Logged[]) =>
  log.filter((r) => r.method === 'GET' && r.path === '/api/v1/tasks').map((r) => r.url!.searchParams);

const sample = () => [
  task({ id: A1, status: 'suggested', due_at: '2026-12-20T08:00:00Z', segment_start: 41 }),
  task({ id: A2, text: 'Позвонить маме' }),
  task({ id: B1, recording_id: R2, recording_title: 'Ремонт кухни', text: 'Выбрать плитку', status: 'done' }),
];

beforeEach(() => {
  jest.useFakeTimers({ now: new Date('2026-12-07T10:00:00Z'), advanceTimers: true });
  store.clear();
  store.set('tiho.session.token', 'tok');
  store.set('tiho.session.me', JSON.stringify(me));
  notif.__scheduled.clear();
  jest.clearAllMocks();
});
afterEach(() => jest.useRealTimers());

test('tasks are grouped by recording; filters ask the server; accepting schedules a reminder', async () => {
  const server = serve(sample());
  await renderRouter('./src/app', { initialUrl: '/tasks' });

  expect(await screen.findByText('Забронировать билеты')).toBeVisible();
  expect(screen.getByText('Позвонить маме')).toBeVisible();
  expect(screen.getByText('Выбрать плитку')).toBeVisible();
  expect(screen.getByLabelText('Открыть запись «Планы на поездку»')).toBeVisible();
  expect(screen.getByLabelText('Открыть запись «Ремонт кухни»')).toBeVisible();

  await fireEvent.press(screen.getByTestId('filter-suggested'));
  await waitFor(() => expect(screen.queryByText('Позвонить маме')).toBeNull());
  expect(taskQueries(server.log).some((q) => q.get('status') === 'suggested')).toBe(true);

  await fireEvent.press(screen.getByTestId(`task-accept-${A1}`));
  await waitFor(() => expect(screen.queryByText('Забронировать билеты')).toBeNull()); // уже не «предложено»
  expect(server.log.find((r) => r.method === 'PATCH')!.body).toEqual({ status: 'accepted' });
  await waitFor(() => expect(notif.__scheduled.has(`task-${A1}`)).toBe(true));
});

test('«▶ 0:41» opens the recording on that moment and plays it', async () => {
  serve(sample());
  await renderRouter('./src/app', { initialUrl: '/tasks' });
  await fireEvent.press(await screen.findByTestId(`task-jump-${A1}`));

  expect(await screen.findByTestId('card-title')).toHaveTextContent('Планы на поездку');
  await waitFor(() => expect(audio.__player.seekTo).toHaveBeenCalledWith(41));
  expect(audio.__player.play).toHaveBeenCalled();
  expect(screen.getByTestId('tab-tasks')).toBeSelected();
});

test('group header opens the recording', async () => {
  serve(sample());
  await renderRouter('./src/app', { initialUrl: '/tasks' });
  await fireEvent.press(await screen.findByLabelText('Открыть запись «Ремонт кухни»'));
  expect(await screen.findByTestId('card-title')).toHaveTextContent('Ремонт кухни');
  expect(audio.__player.seekTo).not.toHaveBeenCalled();
});

test('due of an accepted task: pick a day and time, then clear it', async () => {
  const server = serve(sample());
  await renderRouter('./src/app', { initialUrl: '/tasks' });

  await fireEvent.press(await screen.findByTestId(`task-due-${A2}`));
  expect(screen.getByTestId('month-title')).toHaveTextContent('Декабрь 2026');
  await fireEvent.press(screen.getByTestId('day-2026-12-21'));
  await fireEvent.press(screen.getByTestId('due-time-18:00'));
  await fireEvent.press(screen.getByTestId('due-save'));

  await waitFor(() =>
    expect(server.log.filter((r) => r.method === 'PATCH').at(-1)!.body).toEqual({
      due_at: new Date(2026, 11, 21, 18, 0).toISOString(),
      due_has_time: true,
    }),
  );
  await waitFor(() => expect(notif.__scheduled.has(`task-${A2}`)).toBe(true));

  await fireEvent.press(await screen.findByTestId(`task-due-${A2}`));
  await fireEvent.press(screen.getByTestId('due-clear'));
  await waitFor(() =>
    expect(server.log.filter((r) => r.method === 'PATCH').at(-1)!.body).toEqual({
      due_at: null,
      due_has_time: false,
    }),
  );
  await waitFor(() => expect(notif.__scheduled.has(`task-${A2}`)).toBe(false));
});

test('calendar: month with dots, reminders of the chosen day, next month asks its own range', async () => {
  const C1 = task({
    id: A1,
    text: 'Позвонить мастеру',
    due_at: new Date(2026, 11, 7, 10, 0).toISOString(),
    due_has_time: true,
  });
  const C2 = task({
    id: A2,
    recording_id: R2,
    recording_title: 'Ремонт кухни',
    text: 'Забрать посылку',
    due_at: new Date(2026, 11, 20, 9, 0).toISOString(),
    segment_start: 12,
  });
  const suggested = task({ id: B1, status: 'suggested', text: 'Не напоминать', due_at: C1.due_at });
  const server = serve([C1, C2, suggested]);
  await renderRouter('./src/app', { initialUrl: '/calendar' });

  expect(await screen.findByText('Позвонить мастеру')).toBeVisible();
  expect(screen.getByTestId('month-title')).toHaveTextContent('Декабрь 2026');
  expect(screen.getByTestId('day-title')).toHaveTextContent('Понедельник, 7 декабря');
  expect(screen.getByText('10:00')).toBeVisible();
  expect(screen.queryByText('Не напоминать')).toBeNull();

  const q = taskQueries(server.log).find((x) => x.get('due_from'))!;
  expect(q.get('status')).toBe('accepted');
  expect(q.get('due_from')).toBe(new Date(2026, 10, 30).toISOString());
  expect(q.get('due_to')).toBe(new Date(2027, 0, 4).toISOString());

  expect(screen.getByTestId('day-2026-12-20').props.accessibilityLabel).toMatch(/есть напоминания/);
  expect(screen.getByTestId('day-2026-12-19').props.accessibilityLabel).not.toMatch(/есть напоминания/);

  await fireEvent.press(screen.getByTestId('day-2026-12-20'));
  expect(await screen.findByText('Забрать посылку')).toBeVisible();
  expect(screen.getByText('весь день')).toBeVisible();
  expect(screen.getByText('из «Ремонт кухни» · ▶\uFE0E 00:12')).toBeVisible();

  await fireEvent.press(screen.getByTestId('month-next'));
  expect(screen.getByTestId('month-title')).toHaveTextContent('Январь 2027');
  await waitFor(() =>
    expect(taskQueries(server.log).at(-1)!.get('due_from')).toBe(new Date(2026, 11, 28).toISOString()),
  );

  await fireEvent.press(screen.getByTestId('month-prev'));
  await fireEvent.press(await screen.findByTestId(`reminder-${A2}`));
  expect(await screen.findByTestId('card-title')).toHaveTextContent('Ремонт кухни');
  await waitFor(() => expect(audio.__player.seekTo).toHaveBeenCalledWith(12));
});

test('tapping a reminder notification opens its recording on the moment', async () => {
  serve(sample());
  await renderRouter('./src/app', { initialUrl: '/calendar' });
  await screen.findByTestId('month-title');

  await act(async () =>
    notif.__respond({
      notification: {
        date: 1,
        request: { identifier: `task-${A2}`, content: { data: { recordingId: R2, taskId: A2, t: 7 } } },
      },
    }),
  );
  expect(await screen.findByTestId('card-title')).toHaveTextContent('Ремонт кухни');
  await waitFor(() => expect(audio.__player.seekTo).toHaveBeenCalledWith(7));
});
