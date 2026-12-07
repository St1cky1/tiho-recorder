import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  TextInput,
  View,
} from 'react-native';

import { call } from '@/api/client';
import { useSession } from '@/auth/session';
import type { RecordingSummary } from '@/feed/useRecent';
import { t } from '@/i18n/ru';
import { colors, font, radius, type } from '@/theme';
import { RecordingCard } from '@/ui/cards';
import { Icon } from '@/ui/icons';
import { Screen, Title, Txt } from '@/ui/kit';

type Filter = { kind: 'all' } | { kind: 'favorites' } | { kind: 'trash' } | { kind: 'category'; name: string };

const PAGE = 30;
const SEARCH_DELAY_MS = 350;

export default function Archive() {
  const { api, state } = useSession();
  const categories = state.status === 'signedIn' ? (state.me?.categories ?? []) : [];
  const [q, setQ] = useState('');
  const [query, setQuery] = useState(''); // q после паузы в наборе
  const [filter, setFilter] = useState<Filter>({ kind: 'all' });
  const [items, setItems] = useState<RecordingSummary[] | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const seq = useRef(0);

  useEffect(() => {
    const id = setTimeout(() => setQuery(q.trim()), SEARCH_DELAY_MS);
    return () => clearTimeout(id);
  }, [q]);

  const fetchPage = useCallback(
    (after: string | null) =>
      call(
        api.GET('/api/v1/recordings', {
          params: {
            query: {
              limit: PAGE,
              cursor: after ?? undefined,
              q: query || undefined,
              favorite: filter.kind === 'favorites' ? true : undefined,
              trash: filter.kind === 'trash' ? true : undefined,
              category: filter.kind === 'category' ? filter.name : undefined,
            },
          },
        }),
      ),
    [api, query, filter],
  );

  // Первая страница для текущих поиска и фильтра; ответ устаревшего запроса отбрасывается.
  const reload = useCallback(() => {
    const n = ++seq.current;
    return fetchPage(null).then(
      (page) => {
        if (n !== seq.current) return;
        setItems(page.items);
        setCursor(page.next_cursor ?? null);
        setFailed(false);
      },
      () => {
        if (n === seq.current) setFailed(true);
      },
    );
  }, [fetchPage]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const more = async () => {
    if (!cursor || loadingMore) return;
    const n = seq.current;
    setLoadingMore(true);
    try {
      const page = await fetchPage(cursor);
      if (n !== seq.current) return; // фильтр сменился, пока грузили
      setItems((prev) => [...(prev ?? []), ...page.items.filter((r) => !prev?.some((p) => p.id === r.id))]);
      setCursor(page.next_cursor ?? null);
    } catch {
      setFailed(true);
    } finally {
      setLoadingMore(false);
    }
  };

  const chips: { key: string; label: string; f: Filter }[] = [
    { key: 'all', label: t.archive.all, f: { kind: 'all' } },
    { key: 'favorites', label: t.archive.favorites, f: { kind: 'favorites' } },
    ...categories.map((c) => ({ key: `c-${c}`, label: c, f: { kind: 'category', name: c } as Filter })),
    { key: 'trash', label: t.archive.trash, f: { kind: 'trash' } },
  ];
  const sameFilter = (a: Filter, b: Filter) =>
    a.kind === b.kind && (a.kind !== 'category' || (b.kind === 'category' && a.name === b.name));

  const empty = query ? t.archive.nothing : filter.kind === 'trash' ? t.archive.trashEmpty : t.archive.empty;

  return (
    <Screen edges={['top']}>
      <View style={styles.head}>
        <Pressable
          onPress={() => (router.canGoBack() ? router.back() : router.replace('/home'))}
          accessibilityRole="button"
          accessibilityLabel={t.card.back}
          hitSlop={12}
        >
          <Icon name="back" color={colors.muted} />
        </Pressable>
        <Title>{t.archive.title}</Title>
        <View style={styles.search}>
          <Icon name="search" size={18} color={colors.muted} />
          <TextInput
            testID="archive-search"
            value={q}
            onChangeText={setQ}
            placeholder={t.archive.search}
            placeholderTextColor={colors.muted}
            style={styles.input}
            returnKeyType="search"
            clearButtonMode="while-editing"
            maxLength={200}
            accessibilityLabel={t.archive.search}
          />
        </View>
        <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.chips}>
          {chips.map((c) => {
            const on = sameFilter(c.f, filter);
            return (
              <Pressable
                key={c.key}
                testID={`chip-${c.key}`}
                onPress={() => setFilter(c.f)}
                accessibilityRole="button"
                accessibilityState={{ selected: on }}
                style={[styles.chip, on && styles.chipOn]}
              >
                <Txt style={[styles.chipText, on && { color: colors.onMint }]}>{c.label}</Txt>
              </Pressable>
            );
          })}
        </ScrollView>
      </View>
      <FlatList
        testID="archive-list"
        data={items ?? []}
        keyExtractor={(r) => r.id}
        renderItem={({ item }) => (
          <RecordingCard
            r={item}
            onPress={() => router.push({ pathname: '/recording/[id]', params: { id: item.id } })}
          />
        )}
        contentContainerStyle={styles.list}
        ItemSeparatorComponent={() => <View style={{ height: 12 }} />}
        onEndReachedThreshold={0.5}
        onEndReached={() => void more()}
        refreshControl={
          <RefreshControl
            refreshing={refreshing}
            tintColor={colors.muted}
            onRefresh={async () => {
              setRefreshing(true);
              await reload();
              setRefreshing(false);
            }}
          />
        }
        ListEmptyComponent={
          items === null ? (
            failed ? (
              <Txt style={[type.small, styles.center]}>{t.home.loadFailed}</Txt>
            ) : (
              <ActivityIndicator color={colors.muted} style={{ marginTop: 24 }} />
            )
          ) : (
            <Txt style={[type.small, styles.center]}>{empty}</Txt>
          )
        }
        ListFooterComponent={
          loadingMore ? <ActivityIndicator color={colors.muted} style={{ margin: 16 }} /> : undefined
        }
      />
    </Screen>
  );
}

const styles = StyleSheet.create({
  head: { paddingHorizontal: 16, paddingTop: 8, gap: 12 },
  search: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    backgroundColor: colors.surface,
    borderRadius: radius.md,
    paddingHorizontal: 12,
  },
  input: { ...font(500), flex: 1, fontSize: 15, color: colors.text, paddingVertical: 11 },
  chips: { gap: 8, paddingVertical: 4 },
  chip: { paddingVertical: 7, paddingHorizontal: 14, borderRadius: 999, backgroundColor: colors.surface },
  chipOn: { backgroundColor: colors.mint },
  chipText: { ...font(700), fontSize: 13, color: colors.muted },
  list: { padding: 16, paddingBottom: 48 },
  center: { textAlign: 'center', marginTop: 24 },
});
