import { useState } from 'react';
import { type LayoutChangeEvent, Pressable, StyleSheet, View } from 'react-native';

import { t } from '@/i18n/ru';
import { formatClock } from '@/lib/recording';
import { colors, radius } from '@/theme';
import { Icon } from '@/ui/icons';
import { Txt } from '@/ui/kit';
import { resample, Wave } from '@/ui/Wave';

import type { Playback } from './usePlayback';

const BARS = 48;

/** Волна записи с прослушанной частью и жёлтыми метками задач; тап по волне — перемотка. */
export function Player({ pb, peaks, marks }: { pb: Playback; peaks: number[]; marks: number[] }) {
  const [width, setWidth] = useState(0);
  const duration = pb.duration;
  const values = resample(peaks, BARS);
  const markers = new Set(duration > 0 ? marks.map((s) => Math.min(BARS - 1, Math.floor((s / duration) * BARS))) : []);
  const played = duration > 0 ? Math.min(1, pb.position / duration) : 0;
  const cur = formatClock(pb.position * 1000);
  const total = formatClock(duration * 1000);

  return (
    <View style={styles.card}>
      <Pressable
        testID="player-wave"
        onLayout={(e: LayoutChangeEvent) => setWidth(e.nativeEvent.layout.width)}
        onPress={(e) => width > 0 && duration > 0 && void pb.seek((e.nativeEvent.locationX / width) * duration)}
        disabled={!pb.ready}
        accessibilityRole="adjustable"
        accessibilityLabel={t.card.seek}
        accessibilityValue={{ text: t.card.position(cur, total) }}
        accessibilityActions={[{ name: 'increment' }, { name: 'decrement' }]}
        onAccessibilityAction={(e) => void pb.seek(pb.position + (e.nativeEvent.actionName === 'increment' ? 10 : -10))}
      >
        <Wave values={values} bars={BARS} height={56} played={played} markers={markers} />
      </Pressable>
      <View style={styles.row}>
        <Txt style={styles.time}>{cur}</Txt>
        <Pressable
          testID="player-toggle"
          onPress={() => void pb.toggle()}
          disabled={!pb.ready}
          accessibilityRole="button"
          accessibilityLabel={pb.playing ? t.card.pause : t.card.play}
          style={({ pressed }) => [styles.play, { opacity: !pb.ready ? 0.4 : pressed ? 0.8 : 1 }]}
        >
          <Icon name={pb.playing ? 'pause' : 'play'} size={16} color={colors.onMint} />
        </Pressable>
        <Txt style={[styles.time, { textAlign: 'right' }]}>{total}</Txt>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  card: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 14 },
  row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', marginTop: 10 },
  time: { fontSize: 12, color: colors.muted, fontVariant: ['tabular-nums'], minWidth: 44 },
  play: {
    width: 40,
    height: 40,
    borderRadius: 20,
    backgroundColor: colors.mint,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
