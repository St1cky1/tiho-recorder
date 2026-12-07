import * as Network from 'expo-network';
import { useEffect } from 'react';
import { AppState } from 'react-native';

import { call } from '@/api/client';
import { useSession } from '@/auth/session';
import { setLimits } from '@/lib/limits';

import { registerUploadTask } from './background';
import { uploadQueue } from './runtime';

/** Связывает очередь с сеансом и будит её: вход, появление сети, возврат в приложение. */
export function useUploadDriver() {
  const { state, api } = useSession();
  const userId = state.status === 'signedIn' ? state.me?.id : undefined;

  useEffect(() => {
    if (!userId) {
      uploadQueue.setContext(null);
      return;
    }
    uploadQueue.setContext({ api, userId });
    void registerUploadTask();
    call(api.GET('/api/v1/health'))
      .then((h) => setLimits(h.max_upload_bytes, h.max_duration_seconds))
      .catch(() => undefined);

    const net = Network.addNetworkStateListener((s) => {
      if (s.isConnected) void uploadQueue.kick({ now: true });
    });
    const app = AppState.addEventListener('change', (s) => {
      if (s === 'active') void uploadQueue.kick({ now: true });
    });
    return () => {
      net.remove();
      app.remove();
    };
  }, [api, userId]);
}
