import type { Schemas } from '@/api/client';

export type Task = Schemas['Task'];
export type TaskPatch = { status?: Task['status']; due_at?: string | null; due_has_time?: boolean };
export type TaskFilter = 'all' | 'suggested' | 'accepted';

/** «Все» — кроме отклонённых; «Предложено» и «Принято» — ровно этот статус. */
export function matches(task: Task, filter: TaskFilter): boolean {
  if (filter === 'all') return task.status !== 'dismissed';
  return task.status === filter;
}

export type TaskGroup = { recordingId: string; title: string; createdAt: string; tasks: Task[] };

/**
 * Группы по записям в порядке первого появления (список уже «новые сверху»). Внутри группы выполненные — в
 * конце, остальные в исходном порядке.
 */
export function groupByRecording(tasks: Task[]): TaskGroup[] {
  const groups = new Map<string, TaskGroup>();
  for (const task of tasks) {
    let g = groups.get(task.recording_id);
    if (!g) {
      g = { recordingId: task.recording_id, title: task.recording_title ?? '', createdAt: task.created_at, tasks: [] };
      groups.set(task.recording_id, g);
    }
    g.tasks.push(task);
  }
  for (const g of groups.values()) {
    g.tasks = [...g.tasks.filter((x) => x.status !== 'done'), ...g.tasks.filter((x) => x.status === 'done')];
  }
  return [...groups.values()];
}

/** Срок из выбранного дня (локального) и времени; без времени — 09:00 и `due_has_time=false`, как у сервера. */
export function dueOn(day: Date, time: { h: number; m: number } | null): { due_at: string; due_has_time: boolean } {
  const at = new Date(day.getFullYear(), day.getMonth(), day.getDate(), time?.h ?? 9, time?.m ?? 0);
  return { due_at: at.toISOString(), due_has_time: time !== null };
}
