import { useFocusEffect } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';

import { ApiError, call, type Schemas } from '@/api/client';
import { useSession } from '@/auth/session';
import type { TaskPatch } from '@/tasks/model';

export type RecordingDetail = Schemas['RecordingDetail'];
export type { Task, TaskPatch } from '@/tasks/model';

export const POLL_MS = 4_000;

/** Идёт распознавание, разбор или переразбор — карточку стоит опрашивать. */
export const isBusy = (r: RecordingDetail) =>
  r.status === 'queued' || r.status === 'transcribing' || r.status === 'analyzing' || !!r.pending_model_preset;

type Load = { kind: 'loading' } | { kind: 'failed'; code: string } | { kind: 'ready'; rec: RecordingDetail };

/**
 * Запись целиком и действия с ней. Каждый ответ сервера — новое состояние карточки; пока идёт обработка,
 * карточка обновляется раз в несколько секунд (только когда экран открыт).
 */
export function useRecording(id: string) {
  const { api } = useSession();
  const [state, setState] = useState<Load>({ kind: 'loading' });
  const [focused, setFocused] = useState(false);
  // Номер запроса: ответ старого опроса не должен затереть свежее состояние после действия.
  const seq = useRef(0);

  const apply = useCallback((rec: RecordingDetail) => setState({ kind: 'ready', rec }), []);

  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const rec = await call(api.GET('/api/v1/recordings/{recording_id}', { params: { path: { recording_id: id } } }));
      if (n === seq.current) apply(rec);
    } catch (e) {
      if (n !== seq.current) return;
      const code = e instanceof ApiError ? e.code : 'client';
      // Сбой опроса при уже показанной карточке не прячет её.
      setState((s) => (s.kind === 'ready' && code !== 'not_found' ? s : { kind: 'failed', code }));
    }
  }, [api, id, apply]);

  useFocusEffect(
    useCallback(() => {
      setFocused(true);
      void load();
      return () => setFocused(false);
    }, [load]),
  );

  const busy = focused && state.kind === 'ready' && isBusy(state.rec);
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(() => void load(), POLL_MS);
    return () => clearInterval(t);
  }, [busy, load]);

  /** Действие, которое возвращает новую запись. Ошибка — наружу (экран покажет её), состояние не меняется. */
  const act = useCallback(
    async (req: () => Promise<RecordingDetail>) => {
      seq.current++;
      apply(await req());
    },
    [apply],
  );

  const path = { params: { path: { recording_id: id } } };
  const actions = {
    patch: (body: { title?: string; category?: string; favorite?: boolean }) =>
      act(() => call(api.PATCH('/api/v1/recordings/{recording_id}', { ...path, body }))),
    trash: () => act(() => call(api.POST('/api/v1/recordings/{recording_id}/trash', path))),
    restore: () => act(() => call(api.POST('/api/v1/recordings/{recording_id}/restore', path))),
    retry: () => act(() => call(api.POST('/api/v1/recordings/{recording_id}/retry', path))),
    cancel: () => act(() => call(api.POST('/api/v1/recordings/{recording_id}/cancel', path))),
    reanalyze: (preset: string) =>
      act(() =>
        call(api.POST('/api/v1/recordings/{recording_id}/reanalyze', { ...path, body: { model_preset: preset } })),
      ),
    remove: () => call(api.DELETE('/api/v1/recordings/{recording_id}', path)),
    exportText: (section: 'summary' | 'all') =>
      call(
        api.GET('/api/v1/recordings/{recording_id}/export', {
          params: { path: { recording_id: id }, query: { section, format: 'txt' } },
          parseAs: 'text',
        }),
      ) as Promise<string>,
    models: () => call(api.GET('/api/v1/models')),
    patchTask: async (taskId: string, body: TaskPatch) => {
      const task = await call(api.PATCH('/api/v1/tasks/{task_id}', { params: { path: { task_id: taskId } }, body }));
      seq.current++;
      setState((s) =>
        s.kind === 'ready'
          ? { kind: 'ready', rec: { ...s.rec, tasks: s.rec.tasks.map((x) => (x.id === task.id ? task : x)) } }
          : s,
      );
      return task;
    },
  };

  return { state, reload: load, actions };
}
