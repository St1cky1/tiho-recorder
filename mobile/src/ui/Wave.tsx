import { StyleSheet, View } from 'react-native';

import { colors } from '@/theme';

type Props = {
  /** Высоты 0..1; если их меньше `bars`, волна дополняется тишиной слева. */
  values: number[];
  bars: number;
  height: number;
  color?: string;
  /** Сколько последних столбиков приглушить (живая запись: «хвост» ещё не записан). */
  dimTail?: number;
};

// Волна из столбиков, как на экране «Editing» из Marvie.
export function Wave({ values, bars, height, color = colors.mint, dimTail = 0 }: Props) {
  const shown = values.slice(-bars);
  const padded = [...Array<number>(Math.max(0, bars - shown.length)).fill(0.04), ...shown];
  return (
    <View style={[styles.wave, { height }]} accessible={false} importantForAccessibility="no-hide-descendants">
      {padded.map((v, i) => (
        <View
          key={i}
          style={[
            styles.bar,
            {
              height: Math.max(3, Math.round(v * height)),
              backgroundColor: i >= bars - dimTail ? colors.muted : color,
              opacity: i >= bars - dimTail ? 0.5 : 1,
            },
          ]}
        />
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  wave: { flexDirection: 'row', alignItems: 'center', gap: 2, alignSelf: 'stretch' },
  bar: { flex: 1, borderRadius: 2 },
});
