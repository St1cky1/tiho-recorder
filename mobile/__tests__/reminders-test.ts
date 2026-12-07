import { waitFor } from '@testing-library/react-native';
import { Alert } from 'react-native';

import { fakeServer } from '../test/fakeServer';

// Модуль напоминаний держит состояние (сеанс, «уже спрашивали»), поэтому каждый тест — со свежими модулями.
type N = {
  __scheduled: Map<
    string,
    { identifier: string; content: { title: string; body: string; data: unknown }; trigger: { date: Date } }
  >;
  getPermissionsAsync: jest.Mock;
  requestPermissionsAsync: jest.Mock;
  scheduleNotificationAsync: jest.Mock;
};

const R1 = '00000000-0000-4000-8000-0000000000a1';
const future = (h: number) => new Date(Date.now() + h * 3_600_000).toISOString();
const task = (id: string, over: Record<string, unknown> = {}) => ({
  id: `00000000-0000-4000-8000-0000000000${id}`,
  recording_id: R1,
  recording_title: 'Ремонт кухни',
  text: `Задача ${id}`,
  evidence: '',
  due_hint: '',
  due_at: future(24),
  due_has_time: true,
  segment_start: 12,
  status: 'accepted',
  created_at: '2026-12-07T08:00:00Z',
  ...over,
});

function load(tasks: unknown[]) {
  jest.resetModules();
  const server = fakeServer({
    'GET /api/v1/tasks': () => ({ status: 200, body: { items: tasks, next_cursor: null } }),
  });
  const { createApi } = require('@/api/client') as typeof import('@/api/client');
  const api = createApi({
    baseUrl: 'http://api.test',
    getToken: () => 'tok',
    onSessionEnded: () => undefined,
    fetch: server.fetch as unknown as typeof fetch,
  });
  const R = require('@/reminders') as typeof import('@/reminders');
  const notif = require('expo-notifications') as N;
  return { R, notif, api, server };
}

afterEach(() => jest.restoreAllMocks());

test('sign-in schedules accepted tasks; stale reminders go, other notifications stay', async () => {
  const { R, notif, api, server } = load([task('01'), task('02', { due_at: future(48) })]);
  notif.__scheduled.set('task-stale', {
    identifier: 'task-stale',
    content: { title: '', body: '', data: {} },
    trigger: { date: new Date() },
  });
  notif.__scheduled.set('other', {
    identifier: 'other',
    content: { title: '', body: '', data: {} },
    trigger: { date: new Date() },
  });

  R.bindReminders(api);

  await waitFor(() => expect(notif.__scheduled.has('task-00000000-0000-4000-8000-000000000002')).toBe(true));
  expect([...notif.__scheduled.keys()].sort()).toEqual([
    'other',
    'task-00000000-0000-4000-8000-000000000001',
    'task-00000000-0000-4000-8000-000000000002',
  ]);
  const r = notif.__scheduled.get('task-00000000-0000-4000-8000-000000000001')!;
  expect(r.content).toEqual({
    title: 'Задача 01',
    body: 'из «Ремонт кухни»',
    data: { recordingId: R1, taskId: '00000000-0000-4000-8000-000000000001', t: 12 },
  });
  // Сервер спрошен только о принятых задачах со сроком от «сейчас».
  const q = server.log[0]!.url!.searchParams;
  expect(q.get('status')).toBe('accepted');
  expect(Date.parse(q.get('due_from')!)).toBeLessThanOrEqual(Date.now());

  R.bindReminders(null); // выход
  await waitFor(() => expect([...notif.__scheduled.keys()]).toEqual(['other']));
});

test('without permission nothing is fetched or scheduled', async () => {
  const { R, notif, api, server } = load([task('01')]);
  notif.getPermissionsAsync.mockResolvedValue({ granted: false, canAskAgain: true, status: 'undetermined' });
  R.bindReminders(api);
  await waitFor(() => expect(notif.getPermissionsAsync).toHaveBeenCalled());
  await new Promise((r) => setTimeout(r, 20));
  expect(server.log).toHaveLength(0);
  expect(notif.scheduleNotificationAsync).not.toHaveBeenCalled();
});

test('accepting a task with a due asks once per run, with an explanation first', async () => {
  const { R, notif, api } = load([task('01')]);
  notif.getPermissionsAsync.mockResolvedValue({ granted: false, canAskAgain: true, status: 'undetermined' });
  const alert = jest.spyOn(Alert, 'alert').mockImplementation((_t, _m, buttons) => buttons?.[1]?.onPress?.());
  R.bindReminders(api);

  await R.afterTaskChange({ status: 'accepted', due_at: future(5) });
  expect(alert).toHaveBeenCalledWith('Напоминать о задачах?', expect.any(String), expect.any(Array));
  expect(notif.requestPermissionsAsync).toHaveBeenCalledTimes(1);

  await R.afterTaskChange({ status: 'accepted', due_at: future(6) });
  expect(alert).toHaveBeenCalledTimes(1);

  // Без срока, со сроком в прошлом или не принята — не спрашиваем.
  await R.afterTaskChange({ status: 'suggested', due_at: future(5) });
  await R.afterTaskChange({ status: 'accepted', due_at: null });
  await R.afterTaskChange({ status: 'accepted', due_at: new Date(Date.now() - 60_000).toISOString() });
  expect(alert).toHaveBeenCalledTimes(1);
});

test('«Не сейчас» does not open the system prompt', async () => {
  const { R, notif, api } = load([]);
  notif.getPermissionsAsync.mockResolvedValue({ granted: false, canAskAgain: true, status: 'undetermined' });
  jest.spyOn(Alert, 'alert').mockImplementation((_t, _m, buttons) => buttons?.[0]?.onPress?.());
  R.bindReminders(api);
  await R.afterTaskChange({ status: 'accepted', due_at: future(5) });
  expect(notif.requestPermissionsAsync).not.toHaveBeenCalled();
});
