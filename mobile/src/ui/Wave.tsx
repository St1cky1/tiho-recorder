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
  /** Плеер: доля прослушанного 0..1 — до неё столбики цветные, дальше приглушённые. */
  played?: number;
  /** Плеер: столбики-метки (моменты задач) — жёлтые. */
  markers?: Set<number>;
};

const SILENCE = 0.04;

/** Сжать или растянуть волну сервера (до 80 точек) до `n` столбиков: берём максимум в каждом отрезке. */
export function resample(peaks: number[], n: number): number[] {
  if (!peaks.length) return Array<number>(n).fill(SILENCE);
  return Array.from({ length: n }, (_, i) => {
    const from = Math.floor((i * peaks.length) / n);
    const to = Math.max(from + 1, Math.floor(((i + 1) * peaks.length) / n));
    return Math.max(SILENCE, ...peaks.slice(from, to));
  });
}

// Волна из столбиков, как на экране «Editing» из Marvie.
export function Wave({ values, bars, height, color = colors.mint, dimTail = 0, played, markers }: Props) {
  const shown = values.slice(-bars);
  const padded = [...Array<number>(Math.max(0, bars - shown.length)).fill(SILENCE), ...shown];
  const playedBars = played === undefined ? bars : Math.round(played * bars);
  return (
    <View style={[styles.wave, { height }]} accessible={false} importantForAccessibility="no-hide-descendants">
      {padded.map((v, i) => {
        const marker = markers?.has(i);
        const dim = (dimTail > 0 && i >= bars - dimTail) || (!marker && i >= playedBars);
        return (
          <View
            key={i}
            style={[
              styles.bar,
              {
                height: Math.max(3, Math.round(v * height)),
                backgroundColor: marker ? colors.amber : dim ? colors.muted : color,
                opacity: dim ? 0.5 : 1,
              },
            ]}
          />
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  wave: { flexDirection: 'row', alignItems: 'center', gap: 2, alignSelf: 'stretch' },
  bar: { flex: 1, borderRadius: 2 },
});
