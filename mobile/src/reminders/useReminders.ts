import * as Notifications from 'expo-notifications';
import { router } from 'expo-router';
import { useEffect, useRef } from 'react';
import { AppState } from 'react-native';

import { useSession } from '@/auth/session';

import { bindReminders, remindersChanged } from '.';
import { isReminderId } from './plan';

/**
 * Напоминания в корне приложения: после входа и при каждом возврате в приложение расписание пересобирается,
 * при выходе — снимается. Тап по напоминанию открывает запись на моменте задачи.
 */
export function useReminders() {
  const { state, api } = useSession();
  const signedIn = state.status === 'signedIn';
  const handled = useRef(new Set<string>());

  useEffect(() => {
    if (state.status === 'loading') return;
    bindReminders(signedIn ? api : null);
  }, [signedIn, api, state.status]);

  useEffect(() => {
    if (!signedIn) return;
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'active') remindersChanged();
    });
    return () => sub.remove();
  }, [signedIn]);

  useEffect(() => {
    if (!signedIn) return;
    const open = (res: Notifications.NotificationResponse | null) => {
      const req = res?.notification.request;
      if (!req || !isReminderId(req.identifier) || handled.current.has(req.identifier + res.notification.date)) return;
      handled.current.add(req.identifier + res.notification.date);
      const data = req.content.data as { recordingId?: string; t?: number | null };
      if (!data.recordingId) return;
      router.push({
        pathname: '/recording/[id]',
        params: data.t != null ? { id: data.recordingId, t: String(data.t) } : { id: data.recordingId },
      });
    };
    open(Notifications.getLastNotificationResponse()); // приложение открыли тапом по уведомлению
    const sub = Notifications.addNotificationResponseReceivedListener(open);
    return () => sub.remove();
  }, [signedIn]);
}
