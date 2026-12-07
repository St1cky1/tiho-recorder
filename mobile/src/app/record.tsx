import {
  AudioQuality,
  IOSOutputFormat,
  type RecordingOptions,
  requestRecordingPermissionsAsync,
  setAudioModeAsync,
  useAudioRecorder,
  useAudioRecorderState,
} from 'expo-audio';
import { File } from 'expo-file-system';
import * as Haptics from 'expo-haptics';
import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, Animated, BackHandler, Linking, Pressable, StyleSheet, View } from 'react-native';
import Svg, { Path, Rect } from 'react-native-svg';

import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { limits } from '@/lib/limits';
import { formatClock, levelFromDb, recordingFilename } from '@/lib/recording';
import { colors, font, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Button, Screen, Title, Txt } from '@/ui/kit';
import { Wave } from '@/ui/Wave';
import { enqueue } from '@/upload/runtime';

// Речь: AAC 64 кбит/с, моно, M4A — 45 минут ≈ 21 МБ. Файл сразу в Documents (кэш система может стереть).
const VOICE: RecordingOptions = {
  extension: '.m4a',
  sampleRate: 44100,
  numberOfChannels: 1,
  bitRate: 64000,
  isMeteringEnabled: true,
  directory: 'document',
  android: { outputFormat: 'mpeg4', audioEncoder: 'aac' },
  ios: {
    outputFormat: IOSOutputFormat.MPEG4AAC,
    audioQuality: AudioQuality.HIGH,
    linearPCMBitDepth: 16,
    linearPCMIsBigEndian: false,
    linearPCMIsFloat: false,
  },
  web: { mimeType: 'audio/webm', bitsPerSecond: 64000 },
};

const BARS = 56;
const MIN_SECONDS = 1;
const CONFIRM_DISCARD_AFTER_MS = 3_000;

type Phase = 'starting' | 'denied' | 'failed' | 'recording' | 'paused' | 'saving';

export default function Record() {
  const { state: session } = useSession();
  const userId = session.status === 'signedIn' ? session.me?.id : undefined;
  const recorder = useAudioRecorder(VOICE);
  const rec = useAudioRecorderState(recorder, 250);
  const [phase, setPhase] = useState<Phase>('starting');
  const [levels, setLevels] = useState<number[]>([]);
  const [recordedAt, setRecordedAt] = useState<Date | null>(null);
  // Сохранение уже идёт: опрос, кнопка и предел длины могут сработать одновременно.
  const closing = useRef(false);

  // Старт сразу при открытии: «нажми и говори».
  useEffect(() => {
    let alive = true;
    (async () => {
      const perm = await requestRecordingPermissionsAsync();
      if (!alive) return;
      if (!perm.granted) return setPhase('denied');
      await setAudioModeAsync({
        allowsRecording: true,
        playsInSilentMode: true,
        allowsBackgroundRecording: true,
        interruptionMode: 'doNotMix',
      });
      await recorder.prepareToRecordAsync();
      if (!alive) return;
      recorder.record();
      setRecordedAt(new Date());
      setPhase('recording');
      void Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(() => undefined);
    })().catch(() => alive && setPhase('failed'));
    return () => {
      alive = false;
    };
  }, [recorder]);

  const resetAudioMode = () =>
    setAudioModeAsync({ allowsRecording: false, allowsBackgroundRecording: false }).catch(() => undefined);

  const finish = useCallback(async () => {
    if (closing.current || !recordedAt || !userId) return;
    closing.current = true;
    setPhase('saving');
    const durationMs = recorder.getStatus().durationMillis;
    try {
      await recorder.stop();
    } catch {
      // запись уже остановлена системой — файл всё равно есть
    }
    await resetAudioMode();
    const uri = recorder.uri;
    void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success).catch(() => undefined);
    if (uri && durationMs >= MIN_SECONDS * 1000) {
      // Не вышло поставить в очередь (нет места) — файл остаётся в Documents, но экран закрываем.
      await enqueue({
        sourceUri: uri,
        userId,
        filename: recordingFilename(recordedAt),
        contentType: 'audio/mp4',
        source: 'app_recording',
        recordedAt,
        durationSeconds: Math.round(durationMs / 100) / 10,
      }).catch(() => undefined);
    } else if (uri) {
      deleteQuietly(uri);
    }
    router.back();
  }, [recordedAt, userId, recorder]);

  const discard = useCallback(async () => {
    if (closing.current) return;
    closing.current = true;
    setPhase('saving');
    try {
      await recorder.stop();
    } catch {
      // не начиналась
    }
    await resetAudioMode();
    if (recorder.uri) deleteQuietly(recorder.uri);
    router.back();
  }, [recorder]);

  const cancel = useCallback(() => {
    if (phase !== 'recording' && phase !== 'paused') return void router.back();
    if (recorder.getStatus().durationMillis < CONFIRM_DISCARD_AFTER_MS) return void discard();
    Alert.alert(t.record.discardTitle, t.record.discardText, [
      { text: t.record.keep, style: 'cancel' },
      { text: t.record.discard, style: 'destructive', onPress: () => void discard() },
    ]);
  }, [phase, recorder, discard]);

  // Android «Назад» — как «Отмена».
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      cancel();
      return true;
    });
    return () => sub.remove();
  }, [cancel]);

  // Опрос записи каждые 100 мс: столбик волны; предел длины (из /health) — сохраняем сами; система сбросила
  // аудио (iOS) — сохраняем, что успели; звонок остановил запись — показываем паузу.
  const limitMs = limits.maxDurationSeconds * 1000;
  useEffect(() => {
    if (phase !== 'recording' && phase !== 'paused') return;
    const id = setInterval(() => {
      const st = recorder.getStatus();
      if (st.mediaServicesDidReset || st.durationMillis >= limitMs) return void finish();
      if (phase !== 'recording') return;
      if (!st.isRecording && st.durationMillis > 0) return setPhase('paused');
      setLevels((l) => [...l.slice(-(BARS - 1)), levelFromDb(st.metering)]);
    }, 100);
    return () => clearInterval(id);
  }, [phase, recorder, limitMs, finish]);

  const togglePause = () => {
    if (phase === 'recording') {
      recorder.pause();
      setPhase('paused');
    } else if (phase === 'paused') {
      recorder.record();
      setPhase('recording');
    }
  };

  if (phase === 'denied' || phase === 'failed') {
    return (
      <Screen edges={['top', 'bottom']} style={styles.screen}>
        <CloseButton onPress={() => router.back()} />
        <View style={styles.center}>
          <Title>{phase === 'denied' ? t.record.deniedTitle : t.record.live}</Title>
          <Txt style={[type.small, styles.centerText]}>
            {phase === 'denied' ? t.record.deniedText : t.record.failed}
          </Txt>
        </View>
        {phase === 'denied' && <Button title={t.record.openSettings} onPress={() => void Linking.openSettings()} />}
      </Screen>
    );
  }

  const leftMs = limitMs - rec.durationMillis;
  return (
    <Screen edges={['top', 'bottom']} style={styles.screen}>
      <Pressable onPress={cancel} accessibilityRole="button" hitSlop={12} style={styles.cancel} testID="record-cancel">
        <Icon name="close" size={18} color={colors.muted} />
        <Txt style={[type.small, { marginLeft: 6 }]}>{t.record.cancel}</Txt>
      </Pressable>

      <View style={styles.body}>
        <LiveLabel paused={phase === 'paused'} />
        <Txt style={styles.timer} testID="record-timer" accessibilityRole="timer">
          {formatClock(rec.durationMillis)}
        </Txt>
        <View style={{ marginTop: 20 }}>
          <Wave values={levels} bars={BARS} height={120} dimTail={phase === 'paused' ? 0 : 6} />
        </View>
        <Txt style={[type.small, styles.centerText]}>
          {leftMs > 0 && leftMs <= 60_000 ? t.record.limitSoon : t.record.hint}
        </Txt>
      </View>

      <View style={styles.controls}>
        <RoundButton
          testID="record-pause"
          label={phase === 'paused' ? t.record.resume : t.record.pause}
          onPress={togglePause}
          disabled={phase !== 'recording' && phase !== 'paused'}
        >
          {phase === 'paused' ? <PlayIcon /> : <PauseIcon />}
        </RoundButton>
        <RoundButton
          testID="record-stop"
          label={t.record.stop}
          onPress={() => void finish()}
          disabled={phase !== 'recording' && phase !== 'paused'}
          big
        >
          <Svg width={26} height={26} viewBox="0 0 24 24">
            <Rect x={6} y={6} width={12} height={12} rx={3} fill="#fff" />
          </Svg>
        </RoundButton>
        <View style={styles.round} />
      </View>
      {phase === 'saving' && <Txt style={[type.small, styles.saving]}>{t.record.saving}</Txt>}
    </Screen>
  );
}

function deleteQuietly(uri: string) {
  try {
    const f = new File(uri);
    if (f.exists) f.delete();
  } catch {
    // не страшно: файл в папке записи, его заменит следующая
  }
}

function LiveLabel({ paused }: { paused: boolean }) {
  const [opacity] = useState(() => new Animated.Value(1));
  useEffect(() => {
    if (paused) return;
    const blink = Animated.loop(
      Animated.sequence([
        Animated.timing(opacity, { toValue: 0.2, duration: 600, useNativeDriver: true }),
        Animated.timing(opacity, { toValue: 1, duration: 600, useNativeDriver: true }),
      ]),
    );
    blink.start();
    return () => blink.stop();
  }, [paused, opacity]);
  return (
    <View style={styles.live} accessibilityLiveRegion="polite">
      <Animated.View style={[styles.liveDot, { opacity: paused ? 1 : opacity }, paused && styles.liveDotPaused]} />
      <Txt testID="record-state" style={[styles.liveText, paused && { color: colors.muted }]}>
        {paused ? t.record.paused : t.record.live}
      </Txt>
    </View>
  );
}

function RoundButton({
  children,
  label,
  onPress,
  disabled,
  big,
  testID,
}: {
  children: React.ReactNode;
  label: string;
  onPress: () => void;
  disabled?: boolean;
  big?: boolean;
  testID?: string;
}) {
  return (
    <Pressable
      testID={testID}
      onPress={onPress}
      disabled={disabled}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled: !!disabled }}
      style={({ pressed }) => [styles.round, big && styles.stop, { opacity: disabled ? 0.4 : pressed ? 0.8 : 1 }]}
    >
      {children}
    </Pressable>
  );
}

function CloseButton({ onPress }: { onPress: () => void }) {
  return (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={t.record.close}
      hitSlop={12}
      style={styles.cancel}
    >
      <Icon name="close" color={colors.muted} />
    </Pressable>
  );
}

const PauseIcon = () => (
  <Svg width={20} height={20} viewBox="0 0 24 24">
    <Rect x={6} y={5} width={4} height={14} rx={1} fill={colors.text} />
    <Rect x={14} y={5} width={4} height={14} rx={1} fill={colors.text} />
  </Svg>
);

const PlayIcon = () => (
  <Svg width={20} height={20} viewBox="0 0 24 24">
    <Path d="M7 4v16l13-8z" fill={colors.text} />
  </Svg>
);

const styles = StyleSheet.create({
  screen: { paddingHorizontal: 20 },
  cancel: { flexDirection: 'row', alignItems: 'center', paddingVertical: 10, alignSelf: 'flex-start' },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  centerText: { textAlign: 'center', marginTop: 16 },
  body: { flex: 1, justifyContent: 'center' },
  live: { flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 6 },
  liveDot: { width: 8, height: 8, borderRadius: 4, backgroundColor: colors.coral },
  liveDotPaused: { backgroundColor: colors.muted },
  liveText: { ...font(700), fontSize: 13, color: colors.coral },
  timer: {
    ...font(800),
    fontSize: 48,
    lineHeight: 58,
    textAlign: 'center',
    letterSpacing: -1,
    fontVariant: ['tabular-nums'],
  },
  controls: { flexDirection: 'row', justifyContent: 'center', alignItems: 'center', gap: 28, paddingBottom: 24 },
  round: {
    width: 56,
    height: 56,
    borderRadius: 28,
    backgroundColor: colors.surface2,
    alignItems: 'center',
    justifyContent: 'center',
  },
  stop: {
    width: 76,
    height: 76,
    borderRadius: 38,
    backgroundColor: colors.coral,
    shadowColor: colors.coral,
    shadowOpacity: 0.35,
    shadowRadius: 15,
    shadowOffset: { width: 0, height: 12 },
  },
  saving: { textAlign: 'center', marginBottom: 8 },
});
