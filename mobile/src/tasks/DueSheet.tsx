import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';

import { addMonths, dayKey } from '@/calendar/month';
import { t } from '@/i18n/ru';
import { colors, font } from '@/theme';
import { Button, Txt } from '@/ui/kit';
import { Month } from '@/ui/Month';
import { Sheet } from '@/ui/Sheet';

import { dueOn, type Task, type TaskPatch } from './model';

const TIMES = [null, 9, 12, 15, 18, 21] as const;

/** Срок задачи: день в календаре и время (или «без времени»); «Убрать срок» снимает напоминание. */
export function DueSheet({
  task,
  onClose,
  onSave,
}: {
  task: Task | null;
  onClose: () => void;
  onSave: (task: Task, patch: TaskPatch) => void;
}) {
  return (
    <Sheet visible={!!task} onClose={onClose} title={t.tasks.dueTitle}>
      {task && <DueForm key={task.id} task={task} onClose={onClose} onSave={onSave} />}
    </Sheet>
  );
}

function DueForm({
  task,
  onClose,
  onSave,
}: {
  task: Task;
  onClose: () => void;
  onSave: (task: Task, patch: TaskPatch) => void;
}) {
  const initial = task.due_at ? new Date(task.due_at) : new Date();
  const [day, setDay] = useState(new Date(initial.getFullYear(), initial.getMonth(), initial.getDate()));
  const [view, setView] = useState({ year: day.getFullYear(), month: day.getMonth() });
  const [time, setTime] = useState<{ h: number; m: number } | null>(
    task.due_at && task.due_has_time ? { h: initial.getHours(), m: initial.getMinutes() } : null,
  );
  const presets: ({ h: number; m: number } | null)[] = TIMES.map((h) => (h === null ? null : { h, m: 0 }));
  if (time && !presets.some((p) => p && p.h === time.h && p.m === time.m)) presets.push(time); // время из записи

  const save = (patch: TaskPatch) => {
    onClose();
    onSave(task, patch);
  };

  return (
    <View style={{ gap: 14 }}>
      <Month
        year={view.year}
        month={view.month}
        selected={dayKey(day)}
        onSelect={(d) => {
          setDay(d);
          setView({ year: d.getFullYear(), month: d.getMonth() });
        }}
        onPrev={() => setView(addMonths(view.year, view.month, -1))}
        onNext={() => setView(addMonths(view.year, view.month, 1))}
      />
      <View style={styles.times}>
        {presets.map((p) => {
          const label = p ? `${String(p.h).padStart(2, '0')}:${String(p.m).padStart(2, '0')}` : t.tasks.noTime;
          const on = p === null ? time === null : time?.h === p.h && time?.m === p.m;
          return (
            <Pressable
              key={label}
              testID={`due-time-${p ? label : 'none'}`}
              onPress={() => setTime(p)}
              accessibilityRole="button"
              accessibilityState={{ selected: on }}
              style={[styles.chip, on && styles.chipOn]}
            >
              <Txt style={[styles.chipText, on && { color: colors.onMint }]}>{label}</Txt>
            </Pressable>
          );
        })}
      </View>
      <Button title={t.tasks.saveDue} testID="due-save" onPress={() => save(dueOn(day, time))} />
      {!!task.due_at && (
        <Button
          title={t.tasks.clearDue}
          variant="ghost"
          testID="due-clear"
          onPress={() => save({ due_at: null, due_has_time: false })}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  times: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  chip: { paddingVertical: 8, paddingHorizontal: 14, borderRadius: 999, backgroundColor: colors.surface2 },
  chipOn: { backgroundColor: colors.mint },
  chipText: { ...font(700), fontSize: 13 },
});
