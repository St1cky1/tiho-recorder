import { Pressable, StyleSheet, View } from 'react-native';

import { dayKey, monthGrid } from '@/calendar/month';
import { t } from '@/i18n/ru';
import { colors, font, radius } from '@/theme';

import { Icon } from './icons';
import { Txt } from './kit';

/** Месяц с понедельника: сегодня — мятный, выбранный день — обводка, дни с напоминаниями — жёлтая точка. */
export function Month({
  year,
  month,
  selected,
  marks,
  onSelect,
  onPrev,
  onNext,
}: {
  year: number;
  month: number;
  selected: string | null;
  marks?: Set<string>;
  onSelect: (day: Date) => void;
  onPrev: () => void;
  onNext: () => void;
}) {
  const today = dayKey(new Date());
  return (
    <View style={styles.cal}>
      <View style={styles.head}>
        <Txt style={styles.title} testID="month-title">
          {t.calendar.month(month, year)}
        </Txt>
        <View style={{ flexDirection: 'row', gap: 18 }}>
          <Pressable
            testID="month-prev"
            onPress={onPrev}
            accessibilityRole="button"
            accessibilityLabel={t.calendar.prev}
            hitSlop={10}
          >
            <Icon name="back" size={18} color={colors.muted} />
          </Pressable>
          <Pressable
            testID="month-next"
            onPress={onNext}
            accessibilityRole="button"
            accessibilityLabel={t.calendar.next}
            hitSlop={10}
          >
            <Icon name="chevron" size={18} color={colors.muted} />
          </Pressable>
        </View>
      </View>
      <View style={styles.row}>
        {t.calendar.weekdays.map((w) => (
          <Txt key={w} style={styles.wd}>
            {w}
          </Txt>
        ))}
      </View>
      {monthGrid(year, month).map((week) => (
        <View key={dayKey(week[0]!)} style={styles.row}>
          {week.map((d) => {
            const key = dayKey(d);
            const outside = d.getMonth() !== month;
            const isToday = key === today;
            const isSelected = key === selected;
            const marked = marks?.has(key);
            return (
              <Pressable
                key={key}
                testID={`day-${key}`}
                onPress={() => onSelect(d)}
                accessibilityRole="button"
                accessibilityState={{ selected: isSelected }}
                accessibilityLabel={`${t.calendar.dayLabel(d)}${marked ? `, ${t.calendar.hasReminders}` : ''}`}
                style={styles.cell}
              >
                <View style={[styles.day, isToday && styles.today, isSelected && !isToday && styles.selected]}>
                  <Txt
                    style={[
                      styles.num,
                      outside && { color: colors.muted, opacity: 0.5 },
                      isToday && { color: colors.onMint, ...font(800) },
                    ]}
                  >
                    {d.getDate()}
                  </Txt>
                </View>
                <View style={[styles.dot, !marked && { opacity: 0 }]} />
              </Pressable>
            );
          })}
        </View>
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  cal: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 12, gap: 2 },
  head: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    marginBottom: 8,
    paddingHorizontal: 4,
  },
  title: { ...font(700), fontSize: 15 },
  row: { flexDirection: 'row' },
  wd: { flex: 1, textAlign: 'center', fontSize: 10, color: colors.muted, ...font(700), paddingVertical: 4 },
  cell: { flex: 1, alignItems: 'center', paddingVertical: 2 },
  day: { width: 34, height: 30, borderRadius: 9, alignItems: 'center', justifyContent: 'center' },
  today: { backgroundColor: colors.mint },
  selected: { borderWidth: 1.5, borderColor: colors.mint },
  num: { fontSize: 13, fontVariant: ['tabular-nums'] },
  dot: { width: 4, height: 4, borderRadius: 2, backgroundColor: colors.amber, marginTop: 2 },
});
