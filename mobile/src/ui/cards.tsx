import { Alert, Pressable, StyleSheet, View } from 'react-native';

import type { RecordingSummary } from '@/feed/useRecent';
import { t } from '@/i18n/ru';
import { formatWhen } from '@/lib/dates';
import { formatClock } from '@/lib/recording';
import { colors, font, radius } from '@/theme';
import type { QueueItem } from '@/upload/types';

import { Txt } from './kit';

const catColors: Record<string, string> = {
  Мысли: colors.lilac,
  Работа: colors.mint,
  Личное: colors.amber,
  Встречи: colors.sky,
};

export function Category({ name }: { name: string }) {
  if (!name) return <View />;
  const c = catColors[name] ?? colors.muted;
  return (
    <View style={[styles.cat, { backgroundColor: c + '29' }]}>
      <Txt style={[styles.catText, { color: c }]}>{name}</Txt>
    </View>
  );
}

function Meta({ children }: { children: string }) {
  return <Txt style={styles.meta}>{children}</Txt>;
}

/** Полоска хода: доля 0..1. */
export function Progress({ value, label, color }: { value: number; label: string; color?: string }) {
  return (
    <View
      style={styles.processing}
      accessibilityRole="progressbar"
      accessibilityLabel={label}
      accessibilityValue={{ min: 0, max: 100, now: Math.round(value * 100) }}
    >
      <View style={styles.bar}>
        <View
          style={[styles.fill, { width: `${Math.max(4, value * 100)}%` }, color ? { backgroundColor: color } : null]}
        />
      </View>
      <Txt style={styles.status}>{label}</Txt>
    </View>
  );
}

function when(r: { recorded_at?: string | null; created_at: string; duration_seconds?: number | null }) {
  const at = formatWhen(r.recorded_at ?? r.created_at);
  return r.duration_seconds ? `${at} · ${formatClock(r.duration_seconds * 1000)}` : at;
}

// Пока сервер не прислал долю, показываем типичную точку этапа.
export const stageValue = { queued: 0.08, transcribing: 0.35, analyzing: 0.8 } as const;

export function RecordingCard({ r, onPress }: { r: RecordingSummary; onPress?: () => void }) {
  const accepted = r.task_counts?.accepted ?? 0;
  const suggested = r.task_counts?.suggested ?? 0;
  const tasks = accepted + suggested;
  const stage = r.status === 'queued' || r.status === 'transcribing' || r.status === 'analyzing' ? r.status : null;

  return (
    <Pressable
      style={({ pressed }) => [styles.card, pressed && { opacity: 0.85 }]}
      testID={`recording-${r.id}`}
      onPress={onPress}
      disabled={!onPress}
      accessibilityRole={onPress ? 'button' : undefined}
    >
      <View style={styles.top}>
        <Category name={r.status === 'ready' ? r.category : ''} />
        <Meta>{when(r)}</Meta>
      </View>
      {stage ? (
        <>
          <Txt style={[styles.title, { color: colors.muted }]} numberOfLines={1}>
            {r.title || t.feed.untitled}
          </Txt>
          <Progress value={r.progress ?? stageValue[stage]} label={t.feed[stage]} />
        </>
      ) : (
        <>
          <Txt style={styles.title} numberOfLines={2}>
            {r.title || t.feed.untitled}
          </Txt>
          {r.status === 'error' && (
            <Txt style={[styles.text, { color: colors.coral }]}>
              {t.feed.errors[r.error?.code ?? 'internal'] ?? t.feed.errors.internal}
            </Txt>
          )}
          {r.status === 'canceled' && <Txt style={styles.text}>{t.feed.canceled}</Txt>}
          {r.status === 'ready' && !!r.summary_preview && (
            <Txt style={styles.text} numberOfLines={2}>
              {r.summary_preview}
            </Txt>
          )}
          {r.status === 'ready' && tasks > 0 && (
            <Txt style={styles.foot}>
              <Txt style={styles.footNum}>{tasks}</Txt> {t.feed.tasks(tasks)}
            </Txt>
          )}
        </>
      )}
    </Pressable>
  );
}

export function QueueCard({
  item,
  sending,
  onRetry,
  onRemove,
}: {
  item: QueueItem;
  sending: boolean;
  onRetry: () => void;
  onRemove: () => void;
}) {
  const total = item.partsTotal ?? 0;
  const pct = total ? Math.round(((item.partsDone ?? 0) / total) * 100) : 0;
  const failed = item.status === 'failed';
  const label = failed
    ? (t.queue.errors[item.error ?? ''] ?? t.queue.failed)
    : sending
      ? t.queue.sending(pct)
      : item.error === 'network'
        ? t.queue.noNetwork
        : item.error
          ? t.queue.retrySoon
          : t.queue.waiting;

  const confirmRemove = () =>
    Alert.alert(t.queue.removeTitle, t.queue.removeText, [
      { text: t.common.cancel, style: 'cancel' },
      { text: t.queue.remove, style: 'destructive', onPress: onRemove },
    ]);

  return (
    <View style={styles.card} testID={`queue-${item.id}`}>
      <View style={styles.top}>
        <View />
        <Meta>
          {when({ recorded_at: item.recordedAt, created_at: item.createdAt, duration_seconds: item.durationSeconds })}
        </Meta>
      </View>
      <Txt style={[styles.title, { color: colors.muted }]} numberOfLines={1}>
        {item.filename.replace(/\.[a-z0-9]{1,5}$/i, '')}
      </Txt>
      <Progress value={sending || pct ? pct / 100 : 0} label={label} color={failed ? colors.coral : undefined} />
      {(failed || (!sending && !!item.error)) && (
        <View style={styles.actions}>
          <Pressable onPress={onRetry} accessibilityRole="button" hitSlop={8} testID={`queue-retry-${item.id}`}>
            <Txt style={[styles.action, { color: colors.mint }]}>{t.queue.retry}</Txt>
          </Pressable>
          <Pressable onPress={confirmRemove} accessibilityRole="button" hitSlop={8}>
            <Txt style={[styles.action, { color: colors.coral }]}>{t.queue.remove}</Txt>
          </Pressable>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  card: { backgroundColor: colors.surface2, borderRadius: radius.lg, padding: 14 },
  top: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 },
  cat: { paddingVertical: 4, paddingHorizontal: 10, borderRadius: 999 },
  catText: { ...font(700), fontSize: 12 },
  meta: { fontSize: 11, color: colors.muted },
  title: { ...font(700), fontSize: 15, lineHeight: 20, marginBottom: 6 },
  text: { fontSize: 13, lineHeight: 19, color: colors.muted, marginBottom: 8 },
  foot: { fontSize: 12, color: colors.muted },
  footNum: { ...font(600), fontSize: 12 },
  processing: { flexDirection: 'row', alignItems: 'center', gap: 12 },
  bar: { flex: 1, height: 6, borderRadius: 3, backgroundColor: colors.line, overflow: 'hidden' },
  fill: { height: '100%', borderRadius: 3, backgroundColor: colors.mint },
  status: { fontSize: 12, color: colors.muted },
  actions: { flexDirection: 'row', gap: 20, marginTop: 12 },
  action: { ...font(700), fontSize: 13 },
});
