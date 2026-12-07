import * as Notifications from 'expo-notifications';
import { AndroidImportance } from 'expo-notifications';
import { Alert, Platform } from 'react-native';

import { type Api, call } from '@/api/client';
import { t } from '@/i18n/ru';
import type { Task } from '@/tasks/model';

import { isReminderId, planReminders } from './plan';

// Напоминания — локальные уведомления на телефоне: сервер о них не знает, текст задачи никуда не уходит.
// Расписание каждый раз пересобирается целиком из принятых задач со сроком — так оно не расходится с сервером
// после правок на другом устройстве, удаления записи или выхода.

const CHANNEL = 'reminders';
const PAGES = 5;

Notifications.setNotificationHandler({
  handleNotification: async () => ({
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: true,
    shouldSetBadge: false,
  }),
});

let api: Api | null = null;
let chain: Promise<void> = Promise.resolve();
let askedThisRun = false;

/** Связывает напоминания с сеансом; `null` — выход: всё запланированное снимается. */
export function bindReminders(next: Api | null) {
  api = next;
  enqueue(next ? () => sync(next) : clear);
}

/** Задачи изменились (приняли, отклонили, выполнили, сменили срок, запись ушла в корзину) — пересобрать. */
export function remindersChanged() {
  const current = api;
  if (current) enqueue(() => sync(current));
}

/**
 * Принятая задача со сроком впереди: если уведомления ещё не разрешены, объясняем зачем и спрашиваем систему.
 * Спрашиваем не чаще раза за запуск — «Не сейчас» значит не сейчас.
 */
export async function afterTaskChange(task: Pick<Task, 'status' | 'due_at'>) {
  if (task.status === 'accepted' && task.due_at && Date.parse(task.due_at) > Date.now()) await askPermission();
  remindersChanged();
}

async function askPermission() {
  const perm = await Notifications.getPermissionsAsync().catch(() => null);
  if (!perm || perm.granted || !perm.canAskAgain || askedThisRun) return;
  askedThisRun = true;
  const ok = await new Promise<boolean>((resolve) =>
    Alert.alert(t.reminders.askTitle, t.reminders.askText, [
      { text: t.reminders.notNow, style: 'cancel', onPress: () => resolve(false) },
      { text: t.reminders.allow, onPress: () => resolve(true) },
    ]),
  );
  if (ok) await Notifications.requestPermissionsAsync().catch(() => undefined);
}

function enqueue(job: () => Promise<void>) {
  chain = chain.then(job).catch(() => {
    // нет сети или уведомления недоступны — пересоберём при следующем поводе
  });
}

async function fetchAccepted(client: Api): Promise<Task[]> {
  const out: Task[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < PAGES; i++) {
    const page = await call(
      client.GET('/api/v1/tasks', {
        params: { query: { status: 'accepted', due_from: new Date().toISOString(), limit: 100, cursor } },
      }),
    );
    out.push(...page.items);
    if (!page.next_cursor) break;
    cursor = page.next_cursor;
  }
  return out;
}

async function sync(client: Api) {
  const perm = await Notifications.getPermissionsAsync();
  if (!perm.granted) return;
  const tasks = await fetchAccepted(client);
  if (api !== client) return; // вышли, пока загружали
  if (Platform.OS === 'android') {
    await Notifications.setNotificationChannelAsync(CHANNEL, {
      name: t.reminders.channel,
      importance: AndroidImportance.HIGH,
    });
  }
  const plan = planReminders(tasks, new Date(), (x) =>
    x.recording_title ? t.reminders.from(x.recording_title) : t.reminders.fallback,
  );
  const keep = new Set(plan.map((r) => r.identifier));
  const scheduled = await Notifications.getAllScheduledNotificationsAsync();
  for (const n of scheduled) {
    if (isReminderId(n.identifier) && !keep.has(n.identifier)) {
      await Notifications.cancelScheduledNotificationAsync(n.identifier);
    }
  }
  // Тот же identifier заменяет прежнее уведомление: сменившийся срок или текст обновятся.
  for (const r of plan) {
    await Notifications.scheduleNotificationAsync({
      identifier: r.identifier,
      content: { title: r.title, body: r.body, data: r.data },
      trigger: { type: Notifications.SchedulableTriggerInputTypes.DATE, date: r.at, channelId: CHANNEL },
    });
  }
}

async function clear() {
  const scheduled = await Notifications.getAllScheduledNotificationsAsync();
  for (const n of scheduled) {
    if (isReminderId(n.identifier)) await Notifications.cancelScheduledNotificationAsync(n.identifier);
  }
}
