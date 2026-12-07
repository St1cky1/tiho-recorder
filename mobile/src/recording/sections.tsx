import { Pressable, StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { formatDue } from '@/lib/dates';
import { formatClock } from '@/lib/recording';
import { colors, font, radius, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Txt } from '@/ui/kit';

import type { RecordingDetail, Task, TaskPatch } from './useRecording';

const at = (s: number) => formatClock(s * 1000);

export function Summary({ rec }: { rec: RecordingDetail }) {
  const a = rec.analysis;
  if (!a) return <Txt style={type.small}>{t.card.noSummary}</Txt>;
  return (
    <View style={{ gap: 14 }}>
      {!!a.summary && <Txt style={styles.body}>{a.summary}</Txt>}
      <Bullets title={t.card.keyPoints} items={a.key_points} />
      <Bullets title={t.card.ideas} items={a.ideas} />
      <Bullets title={t.card.unclear} items={a.uncertainties} />
      <Txt style={styles.note}>{t.card.model(a.model)}</Txt>
    </View>
  );
}

function Bullets({ title, items }: { title: string; items: string[] }) {
  if (!items.length) return null;
  return (
    <View style={{ gap: 6 }}>
      <Txt style={type.label}>{title}</Txt>
      {items.map((s, i) => (
        <View key={i} style={styles.bullet}>
          <Txt style={styles.dot}>•</Txt>
          <Txt style={[styles.body, styles.muted, { flex: 1 }]}>{s}</Txt>
        </View>
      ))}
    </View>
  );
}

/** Задачи из записи; отклонённые скрыты. */
export function visibleTasks(tasks: Task[]) {
  return tasks.filter((x) => x.status !== 'dismissed');
}

export function Tasks({
  tasks,
  onPatch,
  onJump,
  canJump,
}: {
  tasks: Task[];
  onPatch: (id: string, body: TaskPatch) => void;
  onJump: (seconds: number) => void;
  canJump: boolean;
}) {
  const shown = visibleTasks(tasks);
  if (!shown.length) return <Txt style={type.small}>{t.card.noTasks}</Txt>;
  return (
    <View style={{ gap: 10 }}>
      {shown.map((task) => (
        <TaskRow key={task.id} task={task} onPatch={onPatch} onJump={onJump} canJump={canJump} />
      ))}
    </View>
  );
}

function TaskRow({
  task,
  onPatch,
  onJump,
  canJump,
}: {
  task: Task;
  onPatch: (id: string, body: TaskPatch) => void;
  onJump: (seconds: number) => void;
  canJump: boolean;
}) {
  const suggested = task.status === 'suggested';
  const done = task.status === 'done';
  const accent = task.due_at ? colors.amber : colors.mint;

  return (
    <View style={styles.task} testID={`task-${task.id}`}>
      <Pressable
        testID={`task-check-${task.id}`}
        disabled={suggested}
        onPress={() => onPatch(task.id, { status: done ? 'accepted' : 'done' })}
        accessibilityRole="checkbox"
        accessibilityState={{ checked: done, disabled: suggested }}
        accessibilityLabel={done ? t.card.markOpen : t.card.markDone}
        hitSlop={10}
        style={[styles.check, done && styles.checkDone, suggested && { opacity: 0.4 }]}
      >
        {done && <Icon name="check" size={12} color={colors.onMint} strokeWidth={3} />}
      </Pressable>
      <View style={{ flex: 1 }}>
        <Txt style={[styles.taskText, done && styles.taskDone]}>{task.text}</Txt>
        <View style={styles.meta}>
          {suggested && <Txt style={styles.suggest}>{t.card.suggested}</Txt>}
          {task.segment_start != null && canJump && (
            <Pressable
              onPress={() => onJump(task.segment_start!)}
              accessibilityRole="button"
              accessibilityLabel={t.card.jumpLabel(at(task.segment_start))}
              hitSlop={8}
            >
              <Txt style={styles.jump}>{t.card.jump(at(task.segment_start))}</Txt>
            </Pressable>
          )}
          {!!task.due_at && <Txt style={styles.metaText}>· {formatDue(task.due_at, task.due_has_time)}</Txt>}
          {done && <Txt style={styles.metaText}>{t.card.done}</Txt>}
        </View>
        {suggested && (
          <View style={styles.actions}>
            <Pressable
              testID={`task-accept-${task.id}`}
              onPress={() => onPatch(task.id, { status: 'accepted' })}
              accessibilityRole="button"
              style={[styles.pill, { backgroundColor: colors.mint }]}
            >
              <Txt style={[styles.pillText, { color: colors.onMint }]}>{t.card.accept}</Txt>
            </Pressable>
            <Pressable
              testID={`task-dismiss-${task.id}`}
              onPress={() => onPatch(task.id, { status: 'dismissed' })}
              accessibilityRole="button"
              style={[styles.pill, { backgroundColor: colors.surface }]}
            >
              <Txt style={styles.pillText}>{t.card.dismiss}</Txt>
            </Pressable>
          </View>
        )}
      </View>
      <View style={[styles.accent, { backgroundColor: accent }]} />
    </View>
  );
}

export function Transcript({
  rec,
  position,
  onJump,
  canJump,
}: {
  rec: RecordingDetail;
  position: number;
  onJump: (seconds: number) => void;
  canJump: boolean;
}) {
  if (!rec.segments.length) {
    return rec.transcript ? (
      <Txt style={styles.body}>{rec.transcript}</Txt>
    ) : (
      <Txt style={type.small}>{t.card.noText}</Txt>
    );
  }
  return (
    <View style={{ gap: 4 }}>
      {rec.segments.map((s, i) => {
        const current = canJump && position >= s.start && position < s.end;
        return (
          <Pressable
            key={i}
            testID={`segment-${i}`}
            disabled={!canJump}
            onPress={() => onJump(s.start)}
            accessibilityRole={canJump ? 'button' : 'text'}
            accessibilityLabel={canJump ? `${t.card.jumpLabel(at(s.start))}. ${s.text}` : undefined}
            style={[styles.segment, current && styles.segmentOn]}
          >
            <Txt style={styles.segTime}>{at(s.start)}</Txt>
            <Txt style={[styles.body, { flex: 1 }]}>{s.text}</Txt>
          </Pressable>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  body: { fontSize: 14, lineHeight: 22 },
  muted: { color: colors.muted },
  note: { fontSize: 11, color: colors.muted },
  bullet: { flexDirection: 'row', gap: 8 },
  dot: { color: colors.mint, fontSize: 14, lineHeight: 22 },
  task: {
    flexDirection: 'row',
    gap: 12,
    alignItems: 'flex-start',
    backgroundColor: colors.surface2,
    borderRadius: radius.md,
    paddingVertical: 12,
    paddingLeft: 14,
    paddingRight: 18,
  },
  accent: { position: 'absolute', right: 0, top: 12, bottom: 12, width: 3, borderRadius: 3 },
  check: {
    width: 22,
    height: 22,
    borderRadius: 11,
    borderWidth: 2,
    borderColor: colors.muted,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 1,
  },
  checkDone: { backgroundColor: colors.mint, borderColor: colors.mint },
  taskText: { ...font(600), fontSize: 14, lineHeight: 20 },
  taskDone: { color: colors.muted, textDecorationLine: 'line-through' },
  meta: { flexDirection: 'row', flexWrap: 'wrap', gap: 8, marginTop: 6, alignItems: 'center' },
  metaText: { fontSize: 12, color: colors.muted },
  suggest: { ...font(700), fontSize: 11, color: colors.amber },
  jump: { ...font(600), fontSize: 12, color: colors.mint },
  actions: { flexDirection: 'row', gap: 8, marginTop: 10 },
  pill: { paddingVertical: 7, paddingHorizontal: 14, borderRadius: 999 },
  pillText: { ...font(700), fontSize: 13 },
  segment: { flexDirection: 'row', gap: 12, paddingVertical: 8, paddingHorizontal: 8, borderRadius: radius.sm },
  segmentOn: { backgroundColor: colors.surface2 },
  segTime: { fontSize: 12, color: colors.mint, lineHeight: 22, minWidth: 40, fontVariant: ['tabular-nums'] },
});
