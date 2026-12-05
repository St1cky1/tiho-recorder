import { router } from 'expo-router';
import { useRef, useState } from 'react';
import { FlatList, StyleSheet, useWindowDimensions, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { ApiError, call } from '@/api/client';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { colors, font, radius } from '@/theme';
import { Orb } from '@/ui/Orb';
import { Button, Txt } from '@/ui/kit';

type Chip = { icon: string; color: string; text: string; pos: object };

// Вымышленные примеры на карточках вокруг сферы.
const arts: Chip[][] = [
  [
    { icon: '✓', color: colors.mint, text: 'Позвонить мастеру', pos: { top: '18%', left: 24 } },
    { icon: '◷', color: colors.amber, text: 'Пт, 10:00', pos: { bottom: '14%', left: 36 } },
    { icon: '✦', color: colors.lilac, text: '2 идеи', pos: { top: '46%', right: 18 } },
  ],
  [
    { icon: '▶', color: colors.mint, text: '0:41 в записи', pos: { top: '20%', right: 26 } },
    { icon: '✓', color: colors.mint, text: 'Купить билеты до 20 дек', pos: { bottom: '16%', left: 22 } },
  ],
  [
    { icon: '◉', color: colors.sky, text: 'Свой сервер', pos: { top: '22%', left: 28 } },
    { icon: '✕', color: colors.coral, text: 'Без сторонних ИИ', pos: { bottom: '18%', right: 24 } },
  ],
];

export default function Onboarding() {
  const { api } = useSession();
  const { width } = useWindowDimensions();
  const list = useRef<FlatList<Chip[]>>(null);
  const [index, setIndex] = useState(0);
  const [busy, setBusy] = useState(false);
  const [closed, setClosed] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const last = index === arts.length - 1;
  const slide = t.onboarding.slides[index]!;

  const next = async () => {
    if (!last) {
      list.current?.scrollToIndex({ index: index + 1 });
      setIndex(index + 1);
      return;
    }
    // Заявку можно отправить, только если сервер их принимает; иначе — только код.
    setBusy(true);
    setError(null);
    try {
      const health = await call(api.GET('/api/v1/health'));
      if (health.registration_mode === 'approval') router.push('/request');
      else setClosed(true);
    } catch (e) {
      setError(e instanceof ApiError && e.code === 'network' ? t.errors.network : t.errors.server);
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.root}>
      <SafeAreaView edges={['top']} style={styles.artArea}>
        <FlatList
          ref={list}
          data={arts}
          horizontal
          pagingEnabled
          showsHorizontalScrollIndicator={false}
          keyExtractor={(_, i) => String(i)}
          getItemLayout={(_, i) => ({ length: width, offset: width * i, index: i })}
          onMomentumScrollEnd={(e) => setIndex(Math.round(e.nativeEvent.contentOffset.x / width))}
          renderItem={({ item }) => (
            <View style={[styles.art, { width }]} importantForAccessibility="no-hide-descendants">
              <Orb size={Math.min(170, width * 0.45)} />
              {item.map((c) => (
                <View key={c.text} style={[styles.chip, c.pos]}>
                  <Txt style={[styles.chipIcon, { color: c.color }]}>{c.icon}</Txt>
                  <Txt style={styles.chipText}>{c.text}</Txt>
                </View>
              ))}
            </View>
          )}
        />
      </SafeAreaView>

      <SafeAreaView edges={['bottom']} style={styles.panel}>
        <View style={styles.dots} accessibilityLabel={`${index + 1} / ${arts.length}`}>
          {arts.map((_, i) => (
            <View key={i} style={[styles.dot, i === index && styles.dotOn]} />
          ))}
        </View>
        <Txt style={styles.title} accessibilityRole="header">
          {closed ? t.onboarding.closedTitle : slide.title}
        </Txt>
        <Txt style={styles.text}>{closed ? t.onboarding.closedText : slide.text}</Txt>
        {error && <Txt style={styles.error}>{error}</Txt>}
        <View style={styles.buttons}>
          {!closed && (
            <Button
              testID="onboarding-next"
              variant="dark"
              title={last ? t.onboarding.start : t.onboarding.next}
              onPress={next}
              loading={busy}
            />
          )}
          <Button
            testID="onboarding-code"
            variant={closed ? 'dark' : 'onMint'}
            title={t.onboarding.haveCode}
            onPress={() => router.push('/code')}
          />
        </View>
      </SafeAreaView>
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: colors.bg },
  artArea: { flex: 1 },
  art: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  chip: {
    position: 'absolute',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    backgroundColor: colors.surface2,
    borderRadius: 12,
    paddingVertical: 8,
    paddingHorizontal: 11,
    shadowColor: '#000',
    shadowOpacity: 0.25,
    shadowRadius: 12,
    shadowOffset: { width: 0, height: 8 },
    elevation: 6,
  },
  chipIcon: { ...font(700), fontSize: 12 },
  chipText: { ...font(600), fontSize: 12 },
  panel: {
    backgroundColor: colors.mint,
    borderTopLeftRadius: radius.panel,
    borderTopRightRadius: radius.panel,
    paddingHorizontal: 24,
    paddingTop: 28,
  },
  dots: { flexDirection: 'row', gap: 6, marginBottom: 16 },
  dot: { width: 6, height: 6, borderRadius: 3, backgroundColor: 'rgba(14,42,34,0.3)' },
  dotOn: { width: 18, backgroundColor: colors.onMint },
  title: { ...font(800), fontSize: 24, lineHeight: 30, color: colors.onMint, marginBottom: 8 },
  text: { ...font(500), fontSize: 14, lineHeight: 21, color: colors.onMint, opacity: 0.8, minHeight: 63 },
  error: { ...font(700), fontSize: 13, color: '#7A1D22', marginTop: 8 },
  buttons: { gap: 4, marginTop: 18, marginBottom: 12 },
});
