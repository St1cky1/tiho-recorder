import { Pressable, StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { formatDue } from '@/lib/dates';
import { formatClock } from '@/lib/recording';
import { colors, font, radius } from '@/theme';
import { Icon } from '@/ui/icons';
import { Txt } from '@/ui/kit';

import type { Task, TaskPatch } from './model';

const at = (s: number) => formatClock(s * 1000);

/**
 * Задача: кружок «выполнено», текст, «ПРЕДЛОЖЕНО», «▶ 0:41», срок, полоска справа (жёлтая — есть срок).
 * Предложенную можно принять или отклонить; у принятой срок меняется тапом.
 */
export function TaskRow({
  task,
  onPatch,
  onJump,
  onEditDue,
}: {
  task: Task;
  onPatch: (id: string, body: TaskPatch) => void;
  /** Нет — «▶» не показывается (копия ещё не готова). */
  onJump?: (seconds: number) => void;
  onEditDue?: () => void;
}) {
  const suggested = task.status === 'suggested';
  const done = task.status === 'done';
  const accent = task.due_at ? colors.amber : colors.mint;
  const canEditDue = !!onEditDue && task.status === 'accepted';
  const due = task.due_at ? formatDue(task.due_at, task.due_has_time) : null;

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
          {task.segment_start != null && onJump && (
            <Pressable
              testID={`task-jump-${task.id}`}
              onPress={() => onJump(task.segment_start!)}
              accessibilityRole="button"
              accessibilityLabel={t.card.jumpLabel(at(task.segment_start))}
              hitSlop={8}
            >
              <Txt style={styles.jump}>{t.card.jump(at(task.segment_start))}</Txt>
            </Pressable>
          )}
          {canEditDue ? (
            <Pressable
              testID={`task-due-${task.id}`}
              onPress={onEditDue}
              accessibilityRole="button"
              accessibilityLabel={due ? t.tasks.dueLabel(due) : t.tasks.addDue}
              hitSlop={8}
            >
              <View style={styles.duePill}>
                <Txt style={[styles.metaText, due && { color: colors.text }]}>{due ?? t.tasks.addDue}</Txt>
              </View>
            </Pressable>
          ) : (
            !!due && <Txt style={styles.metaText}>· {due}</Txt>
          )}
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

const styles = StyleSheet.create({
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
  duePill: { backgroundColor: colors.surface, borderRadius: 999, paddingVertical: 3, paddingHorizontal: 9 },
  suggest: { ...font(700), fontSize: 11, color: colors.amber },
  jump: { ...font(600), fontSize: 12, color: colors.mint },
  actions: { flexDirection: 'row', gap: 8, marginTop: 10 },
  pill: { paddingVertical: 7, paddingHorizontal: 14, borderRadius: 999 },
  pillText: { ...font(700), fontSize: 13 },
});
