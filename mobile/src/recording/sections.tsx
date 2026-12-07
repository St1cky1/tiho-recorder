import { Pressable, StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { formatClock } from '@/lib/recording';
import { colors, radius, type } from '@/theme';
import { Txt } from '@/ui/kit';

import { TaskRow } from '@/tasks/TaskRow';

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
  onEditDue,
  canJump,
}: {
  tasks: Task[];
  onPatch: (id: string, body: TaskPatch) => void;
  onJump: (seconds: number) => void;
  onEditDue: (task: Task) => void;
  canJump: boolean;
}) {
  const shown = visibleTasks(tasks);
  if (!shown.length) return <Txt style={type.small}>{t.card.noTasks}</Txt>;
  return (
    <View style={{ gap: 10 }}>
      {shown.map((task) => (
        <TaskRow
          key={task.id}
          task={task}
          onPatch={onPatch}
          onJump={canJump ? onJump : undefined}
          onEditDue={() => onEditDue(task)}
        />
      ))}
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
  segment: { flexDirection: 'row', gap: 12, paddingVertical: 8, paddingHorizontal: 8, borderRadius: radius.sm },
  segmentOn: { backgroundColor: colors.surface2 },
  segTime: { fontSize: 12, color: colors.mint, lineHeight: 22, minWidth: 40, fontVariant: ['tabular-nums'] },
});
