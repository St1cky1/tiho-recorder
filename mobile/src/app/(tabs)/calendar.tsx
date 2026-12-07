import { router, useFocusEffect } from 'expo-router';
import { useCallback, useMemo, useRef, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, View } from 'react-native';

import { type Api, call } from '@/api/client';
import { useSession } from '@/auth/session';
import { addMonths, dayKey, gridRange } from '@/calendar/month';
import { t } from '@/i18n/ru';
import { formatDayTitle, formatTime } from '@/lib/dates';
import { formatClock } from '@/lib/recording';
import type { Task } from '@/tasks/model';
import { colors, font, radius, type } from '@/theme';
import { Screen, Title, Txt } from '@/ui/kit';
import { Month } from '@/ui/Month';

const PAGES = 10;

/** Принятые задачи со сроком в границах сетки месяца. */
async function fetchMonth(api: Api, year: number, month: number): Promise<Task[]> {
  const { from, to } = gridRange(year, month);
  const out: Task[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < PAGES; i++) {
    const page = await call(
      api.GET('/api/v1/tasks', {
        params: {
          query: { status: 'accepted', due_from: from.toISOString(), due_to: to.toISOString(), limit: 100, cursor },
        },
      }),
    );
    out.push(...page.items);
    if (!page.next_cursor) break;
    cursor = page.next_cursor;
  }
  return out;
}

const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate());

/** Месяц с точками и напоминания выбранного дня (экран 7 мудборда). */
export default function Calendar() {
  const { api } = useSession();
  const [selected, setSelected] = useState(() => startOfDay(new Date()));
  const [view, setView] = useState(() => ({ year: selected.getFullYear(), month: selected.getMonth() }));
  const [items, setItems] = useState<Task[]>([]);
  const [failed, setFailed] = useState(false);
  const seq = useRef(0);

  const reload = useCallback(() => {
    const my = ++seq.current;
    fetchMonth(api, view.year, view.month).then(
      (tasks) => {
        if (my !== seq.current) return;
        setItems(tasks);
        setFailed(false);
      },
      () => {
        if (my === seq.current) setFailed(true);
      },
    );
  }, [api, view.year, view.month]);

  useFocusEffect(reload);

  const byDay = useMemo(() => {
    const map = new Map<string, Task[]>();
    for (const task of [...items].sort((a, b) => Date.parse(a.due_at!) - Date.parse(b.due_at!))) {
      const key = dayKey(new Date(task.due_at!));
      map.set(key, [...(map.get(key) ?? []), task]);
    }
    return map;
  }, [items]);
  const marks = useMemo(() => new Set(byDay.keys()), [byDay]);
  const day = byDay.get(dayKey(selected)) ?? [];

  const select = (d: Date) => {
    setSelected(startOfDay(d));
    if (d.getMonth() !== view.month || d.getFullYear() !== view.year) {
      setView({ year: d.getFullYear(), month: d.getMonth() });
    }
  };

  const open = (task: Task) =>
    router.push({
      pathname: '/recording/[id]',
      params:
        task.segment_start != null
          ? { id: task.recording_id, t: String(task.segment_start) }
          : { id: task.recording_id },
    });

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.content}>
        <Title>{t.calendar.title}</Title>
        <Month
          year={view.year}
          month={view.month}
          selected={dayKey(selected)}
          marks={marks}
          onSelect={select}
          onPrev={() => setView(addMonths(view.year, view.month, -1))}
          onNext={() => setView(addMonths(view.year, view.month, 1))}
        />

        <Txt style={type.label} testID="day-title">
          {formatDayTitle(selected)}
        </Txt>
        {failed && <Txt style={type.small}>{t.calendar.loadFailed}</Txt>}
        {!failed && !day.length && <Txt style={type.small}>{t.calendar.empty}</Txt>}
        {day.map((task) => (
          <Pressable
            key={task.id}
            testID={`reminder-${task.id}`}
            onPress={() => open(task)}
            accessibilityRole="button"
            style={styles.reminder}
          >
            <Txt style={styles.time}>{task.due_has_time ? formatTime(task.due_at!) : t.calendar.allDay}</Txt>
            <View style={{ flex: 1, gap: 4 }}>
              <Txt style={styles.text}>{task.text}</Txt>
              <Txt style={type.small} numberOfLines={1}>
                {[
                  task.recording_title ? t.calendar.from(task.recording_title) : null,
                  task.segment_start != null ? t.card.jump(formatClock(task.segment_start * 1000)) : null,
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </Txt>
            </View>
          </Pressable>
        ))}
        <Txt style={styles.hint}>{t.calendar.hint}</Txt>
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { padding: 16, paddingTop: 20, paddingBottom: 120, gap: 14 },
  reminder: {
    flexDirection: 'row',
    gap: 14,
    backgroundColor: colors.surface2,
    borderRadius: radius.md,
    padding: 14,
    alignItems: 'flex-start',
  },
  time: { ...font(800), fontSize: 14, color: colors.amber, minWidth: 48, fontVariant: ['tabular-nums'] },
  text: { ...font(600), fontSize: 14, lineHeight: 20 },
  hint: { fontSize: 12, color: colors.muted, marginTop: 4 },
});
