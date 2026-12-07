import { setAudioModeAsync, useAudioPlayer, useAudioPlayerStatus } from 'expo-audio';
import { useMemo } from 'react';

import { useSession } from '@/auth/session';
import { sessionToken } from '@/auth/token';

import type { RecordingDetail } from './useRecording';

/**
 * Плеер копии для прослушивания (`/recordings/{id}/audio`, AAC с Range). Токен — только в заголовке запроса,
 * не в адресе. Пока копии нет (`audio_ready=false`), плеер пустой.
 */
export function usePlayback(rec: Pick<RecordingDetail, 'id' | 'audio_ready' | 'version' | 'duration_seconds'>) {
  const { serverUrl } = useSession();
  const ready = rec.audio_ready;
  const source = useMemo(
    () =>
      ready
        ? {
            uri: `${serverUrl}/api/v1/recordings/${rec.id}/audio`,
            headers: { Authorization: `Bearer ${sessionToken.get() ?? ''}` },
          }
        : null,
    // version: после переобработки копия могла смениться
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [serverUrl, rec.id, ready, rec.version],
  );
  const player = useAudioPlayer(source, { updateInterval: 250 });
  const status = useAudioPlayerStatus(player);
  const duration = status.duration > 0 ? status.duration : (rec.duration_seconds ?? 0);

  const prepare = () =>
    setAudioModeAsync({ playsInSilentMode: true, allowsRecording: false, interruptionMode: 'duckOthers' }).catch(
      () => undefined,
    );

  return {
    ready,
    playing: status.playing,
    position: status.currentTime,
    duration,
    async toggle() {
      if (!ready) return;
      if (status.playing) return player.pause();
      await prepare();
      if (status.didJustFinish || (duration > 0 && status.currentTime >= duration - 0.25)) await player.seekTo(0);
      player.play();
    },
    async seek(seconds: number) {
      if (!ready) return;
      await player.seekTo(Math.max(0, Math.min(seconds, duration || seconds)));
    },
    /** Перейти к моменту и слушать: «▶ 0:41» у задачи, тап по фрагменту текста. */
    async jump(seconds: number) {
      if (!ready) return;
      await prepare();
      await player.seekTo(Math.max(0, seconds));
      player.play();
    },
  };
}

export type Playback = ReturnType<typeof usePlayback>;
