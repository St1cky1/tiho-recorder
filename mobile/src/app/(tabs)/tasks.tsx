import { router, useFocusEffect } from 'expo-router';
import { useCallback, useRef, useState } from 'react';
import { ActivityIndicator, Alert, Pressable, RefreshControl, SectionList, StyleSheet, View } from 'react-native';

import { call } from '@/api/client';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { formatDay } from '@/lib/dates';
import { afterTaskChange } from '@/reminders';
import { DueSheet } from '@/tasks/DueSheet';
import { groupByRecording, matches, type Task, type TaskFilter, type TaskPatch } from '@/tasks/model';
import { TaskRow } from '@/tasks/TaskRow';
import { colors, font, radius, type } from '@/theme';
import { Icon } from '@/ui/icons';
import { Screen, Title, Txt } from '@/ui/kit';

const PAGE = 50;
const FILTERS: [TaskFilter, string][] = [
  ['all', t.tasks.all],
  ['suggested', t.tasks.suggested],
  ['accepted', t.tasks.accepted],
];

/** Задачи из всех записей, по группам-записям (экран 6 мудборда). */
export default function Tasks() {
  const { api } = useSession();
  const [filter, setFilter] = useState<TaskFilter>('all');
  const [items, setItems] = useState<Task[] | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [dueTask, setDueTask] = useState<Task | null>(null);
  const seq = useRef(0);

  const fetchPage = useCallback(
    (after: string | null) =>
      call(
        api.GET('/api/v1/tasks', {
          params: {
            query: { limit: PAGE, cursor: after ?? undefined, status: filter === 'all' ? undefined : filter },
          },
        }),
      ),
    [api, filter],
  );

  const reload = useCallback(() => {
    const my = ++seq.current;
    return fetchPage(null).then(
      (page) => {
        if (my !== seq.current) return;
        setItems(page.items);
        setCursor(page.next_cursor ?? null);
        setFailed(false);
      },
      () => {
        if (my === seq.current) setFailed(true);
      },
    );
  }, [fetchPage]);

  // При каждом возврате на вкладку: задачи могли измениться в карточке записи.
  useFocusEffect(
    useCallback(() => {
      void reload();
    }, [reload]),
  );

  const loadMore = async () => {
    if (!cursor || loadingMore) return;
    const my = seq.current;
    setLoadingMore(true);
    try {
      const page = await fetchPage(cursor);
      if (my !== seq.current) return;
      setItems((prev) => {
        const seen = new Set(prev?.map((x) => x.id));
        return [...(prev ?? []), ...page.items.filter((x) => !seen.has(x.id))];
      });
      setCursor(page.next_cursor ?? null);
    } catch {
      // следующая попытка — при следующей прокрутке к концу
    } finally {
      setLoadingMore(false);
    }
  };

  const patch = async (id: string, body: TaskPatch) => {
    try {
      const task = await call(api.PATCH('/api/v1/tasks/{task_id}', { params: { path: { task_id: id } }, body }));
      setItems((prev) => prev?.map((x) => (x.id === task.id ? task : x)) ?? prev);
      void afterTaskChange(task);
    } catch {
      Alert.alert(t.card.actionFailed);
    }
  };

  const open = (recordingId: string, at?: number) =>
    router.push({
      pathname: '/recording/[id]',
      params: at != null ? { id: recordingId, t: String(at) } : { id: recordingId },
    });

  const shown = (items ?? []).filter((x) => matches(x, filter));
  const sections = groupByRecording(shown).map((g) => ({ ...g, key: g.recordingId, data: g.tasks }));

  return (
    <Screen>
      <View style={styles.head}>
        <Title>{t.tasks.title}</Title>
        <View style={styles.tabs} accessibilityRole="tablist">
          {FILTERS.map(([key, label]) => (
            <Pressable
              key={key}
              testID={`filter-${key}`}
              onPress={() => {
                if (key === filter) return;
                setItems(null);
                setFilter(key);
              }}
              accessibilityRole="tab"
              accessibilityState={{ selected: filter === key }}
              style={[styles.tab, filter === key && styles.tabOn]}
            >
              <Txt style={[styles.tabText, filter === key && { color: colors.text }]}>{label}</Txt>
            </Pressable>
          ))}
        </View>
      </View>

      {items === null && !failed && <ActivityIndicator color={colors.muted} style={{ marginTop: 32 }} />}
      {items === null && failed && <Txt style={[type.small, styles.center]}>{t.tasks.loadFailed}</Txt>}
      {items !== null && (
        <SectionList
          testID="tasks-list"
          sections={sections}
          keyExtractor={(x) => x.id}
          contentContainerStyle={styles.list}
          stickySectionHeadersEnabled={false}
          renderSectionHeader={({ section }) => (
            <Pressable
              testID={`group-${section.recordingId}`}
              onPress={() => open(section.recordingId)}
              accessibilityRole="button"
              accessibilityLabel={t.tasks.openRecording(section.title || t.tasks.untitled)}
              style={styles.group}
            >
              <Txt style={styles.groupTitle} numberOfLines={1}>
                {section.title || t.tasks.untitled}
              </Txt>
              <View style={styles.groupWhen}>
                <Txt style={type.small}>{formatDay(section.createdAt)}</Txt>
                <Icon name="chevron" size={14} color={colors.muted} />
              </View>
            </Pressable>
          )}
          renderItem={({ item }) => (
            <View style={{ marginBottom: 10 }}>
              <TaskRow
                task={item}
                onPatch={(id, body) => void patch(id, body)}
                onJump={(s) => open(item.recording_id, s)}
                onEditDue={() => setDueTask(item)}
              />
            </View>
          )}
          ListEmptyComponent={
            <Txt style={[type.small, styles.center]}>{filter === 'all' ? t.tasks.empty : t.tasks.emptyFilter}</Txt>
          }
          ListFooterComponent={loadingMore ? <ActivityIndicator color={colors.muted} /> : undefined}
          onEndReached={() => void loadMore()}
          onEndReachedThreshold={0.5}
          refreshControl={
            <RefreshControl
              refreshing={refreshing}
              tintColor={colors.muted}
              onRefresh={() => {
                setRefreshing(true);
                void reload().finally(() => setRefreshing(false));
              }}
            />
          }
        />
      )}

      <DueSheet task={dueTask} onClose={() => setDueTask(null)} onSave={(task, body) => void patch(task.id, body)} />
    </Screen>
  );
}

const styles = StyleSheet.create({
  head: { paddingHorizontal: 16, paddingTop: 20, gap: 14 },
  tabs: { flexDirection: 'row', backgroundColor: colors.surface, borderRadius: radius.md, padding: 4 },
  tab: { flex: 1, paddingVertical: 9, borderRadius: radius.sm, alignItems: 'center' },
  tabOn: { backgroundColor: colors.surface2 },
  tabText: { ...font(700), fontSize: 13, color: colors.muted },
  list: { padding: 16, paddingBottom: 120 },
  group: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 12,
    paddingTop: 8,
    paddingBottom: 10,
  },
  groupTitle: { ...font(700), fontSize: 15, flex: 1 },
  groupWhen: { flexDirection: 'row', alignItems: 'center', gap: 4 },
  center: { textAlign: 'center', marginTop: 24, paddingHorizontal: 24 },
});
