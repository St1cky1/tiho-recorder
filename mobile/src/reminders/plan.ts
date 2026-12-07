import type { Task } from '@/tasks/model';

/** iOS держит не больше 64 запланированных уведомлений на приложение; берём ближайшие с запасом. */
export const MAX_REMINDERS = 60;

export type Reminder = {
  identifier: string;
  at: Date;
  title: string;
  body: string;
  data: { recordingId: string; taskId: string; t: number | null };
};

export const reminderId = (taskId: string) => `task-${taskId}`;
export const isReminderId = (id: string) => id.startsWith('task-');

/** Напоминания — принятые задачи со сроком в будущем, ближайшие первыми. */
export function planReminders(tasks: Task[], now: Date, body: (task: Task) => string): Reminder[] {
  return tasks
    .filter((x) => x.status === 'accepted' && x.due_at && Date.parse(x.due_at) > now.getTime())
    .sort((a, b) => Date.parse(a.due_at!) - Date.parse(b.due_at!))
    .slice(0, MAX_REMINDERS)
    .map((x) => ({
      identifier: reminderId(x.id),
      at: new Date(x.due_at!),
      title: x.text,
      body: body(x),
      data: { recordingId: x.recording_id, taskId: x.id, t: x.segment_start },
    }));
}
