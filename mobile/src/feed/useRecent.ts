import { useFocusEffect } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';

import { ApiError, call, type Schemas } from '@/api/client';
import { useSession } from '@/auth/session';
import { onRecordingSent } from '@/upload/runtime';

export type RecordingSummary = Schemas['RecordingSummary'];

const LIMIT = 20;
export const POLL_MS = 4_000;

export const isProcessing = (r: RecordingSummary) =>
  r.status === 'queued' || r.status === 'transcribing' || r.status === 'analyzing';

/**
 * Последние записи для главной. Обновляются при входе на экран, после отправки записи и, пока что-то
 * обрабатывается, — раз в несколько секунд (push-уведомлений пока нет).
 */
export function useRecent() {
  const { api } = useSession();
  const [items, setItems] = useState<RecordingSummary[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [focused, setFocused] = useState(false);

  const load = useCallback(async () => {
    try {
      const page = await call(api.GET('/api/v1/recordings', { params: { query: { limit: LIMIT } } }));
      setItems(page.items);
      setFailed(false);
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 401) setFailed(true);
    }
  }, [api]);

  useFocusEffect(
    useCallback(() => {
      setFocused(true);
      void load();
      return () => setFocused(false);
    }, [load]),
  );

  useEffect(() => onRecordingSent(() => void load()), [load]);

  const busy = focused && !!items?.some(isProcessing);
  useEffect(() => {
    if (!busy) return;
    const id = setInterval(() => void load(), POLL_MS);
    return () => clearInterval(id);
  }, [busy, load]);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    await load();
    setRefreshing(false);
  }, [load]);

  return { items, failed, refreshing, refresh };
}
