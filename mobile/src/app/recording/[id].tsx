import { router, useLocalSearchParams } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import { ActivityIndicator, Alert, Pressable, ScrollView, Share, StyleSheet, TextInput, View } from 'react-native';

import { ApiError, type Schemas } from '@/api/client';
import { useSession } from '@/auth/session';
import { t } from '@/i18n/ru';
import { formatWhen } from '@/lib/dates';
import { formatClock } from '@/lib/recording';
import { Player } from '@/recording/Player';
import { Summary, Tasks, Transcript, visibleTasks } from '@/recording/sections';
import { usePlayback } from '@/recording/usePlayback';
import { isBusy, type RecordingDetail, type Task, useRecording } from '@/recording/useRecording';
import { afterTaskChange, remindersChanged } from '@/reminders';
import { DueSheet } from '@/tasks/DueSheet';
import { colors, font, radius, type } from '@/theme';
import { Category, Progress, stageValue } from '@/ui/cards';
import { Icon } from '@/ui/icons';
import { Button, Screen, Txt } from '@/ui/kit';
import { Sheet, type SheetItem } from '@/ui/Sheet';

type Tab = 'summary' | 'tasks' | 'text';
type Panel = null | 'more' | 'rename' | 'category' | 'models';

const back = () => (router.canGoBack() ? router.back() : router.replace('/home'));

export default function RecordingScreen() {
  // t — секунда записи: «▶ 0:41» из задач, календаря или напоминания открывает карточку на этом моменте.
  const { id, t: at } = useLocalSearchParams<{ id: string; t?: string }>();
  const startAt = at != null && Number.isFinite(Number(at)) ? Math.max(0, Number(at)) : null;
  const { state, actions } = useRecording(id);

  return (
    <Screen edges={['top']}>
      {state.kind !== 'ready' && (
        <View style={styles.header}>
          <BackButton />
        </View>
      )}
      {state.kind === 'loading' && <ActivityIndicator color={colors.muted} style={{ marginTop: 40 }} />}
      {state.kind === 'failed' && (
        <View style={styles.center}>
          <Txt style={[type.small, { textAlign: 'center' }]}>
            {state.code === 'not_found' ? t.card.notFound : t.card.loadFailed}
          </Txt>
        </View>
      )}
      {state.kind === 'ready' && <Card rec={state.rec} actions={actions} startAt={startAt} />}
    </Screen>
  );
}

function BackButton() {
  return (
    <Pressable onPress={back} accessibilityRole="button" accessibilityLabel={t.card.back} hitSlop={12}>
      <Icon name="back" color={colors.muted} />
    </Pressable>
  );
}

function Card({
  rec,
  actions,
  startAt,
}: {
  rec: RecordingDetail;
  actions: ReturnType<typeof useRecording>['actions'];
  startAt: number | null;
}) {
  const { state: session } = useSession();
  const categories = session.status === 'signedIn' ? (session.me?.categories ?? []) : [];
  const pb = usePlayback(rec);
  const [tab, setTab] = useState<Tab>(startAt != null ? 'tasks' : 'summary');
  const [dueTask, setDueTask] = useState<Task | null>(null);
  const started = useRef(false);

  // Открыли на моменте задачи — включаем запись с него, как только готов плеер (один раз).
  useEffect(() => {
    if (startAt == null || !pb.ready || started.current) return;
    started.current = true;
    void pb.jump(startAt);
  }, [startAt, pb]);
  const [panel, setPanel] = useState<Panel>(null);
  const [favorite, setFavorite] = useState<boolean | null>(null); // ждём ответа сервера
  const [models, setModels] = useState<Schemas['ModelPreset'][]>([]);
  const [title, setTitle] = useState(rec.title);

  const fail = (e: unknown) => {
    if (e instanceof ApiError && e.code === 'not_ready') return Alert.alert(t.card.notReady);
    Alert.alert(t.card.actionFailed);
  };
  const run = (p: Promise<unknown>) => p.catch(fail);
  const patchTask = (taskId: string, body: Parameters<typeof actions.patchTask>[1]) =>
    actions.patchTask(taskId, body).then((task) => afterTaskChange(task), fail);
  // Запись ушла в корзину, вернулась или удалена — её задачи пропали из напоминаний или вернулись.
  const changed = <T,>(p: Promise<T>) => p.then((v) => (remindersChanged(), v));

  const fav = favorite ?? rec.favorite;
  const toggleFavorite = async () => {
    setFavorite(!fav);
    try {
      await actions.patch({ favorite: !fav });
    } catch (e) {
      fail(e);
    } finally {
      setFavorite(null);
    }
  };

  const share = async (section: 'summary' | 'all') => {
    try {
      const text = await actions.exportText(section);
      await Share.share({ message: text, title: rec.title });
    } catch (e) {
      fail(e);
    }
  };

  const openModels = async () => {
    try {
      // Панель «Ещё» ещё закрывается — iOS не покажет новую поверх уходящей.
      const [res] = await Promise.all([actions.models(), new Promise((r) => setTimeout(r, 350))]);
      setModels(res.items);
      setPanel('models');
    } catch (e) {
      fail(e);
    }
  };

  // Название не изменилось — просто закрыть панель.
  const saveTitle = () => {
    const next = title.trim();
    if (!next) return;
    setPanel(null);
    if (next !== rec.title) void run(actions.patch({ title: next }));
  };

  const trashed = !!rec.deleted_at;
  const processing = rec.status === 'queued' || rec.status === 'transcribing' || rec.status === 'analyzing';
  const hasTranscript = !!rec.transcript || rec.segments.length > 0;
  const more: SheetItem[] = trashed
    ? [
        { label: t.card.restore, onPress: () => void run(changed(actions.restore())), testID: 'action-restore' },
        {
          label: t.card.deleteForever,
          tone: 'danger',
          testID: 'action-delete',
          onPress: () =>
            Alert.alert(t.card.deleteTitle, t.card.deleteText, [
              { text: t.common.cancel, style: 'cancel' },
              {
                text: t.card.delete,
                style: 'destructive',
                onPress: () => void changed(actions.remove()).then(back, fail),
              },
            ]),
        },
      ]
    : [
        {
          label: t.card.rename,
          testID: 'action-rename',
          onPress: () => {
            setTitle(rec.title);
            setTimeout(() => setPanel('rename'), 350); // после закрытия этой панели
          },
        },
        {
          label: t.card.category,
          testID: 'action-category',
          onPress: () => setTimeout(() => setPanel('category'), 350),
        },
        ...(hasTranscript && !isBusy(rec)
          ? [{ label: t.card.otherModel, testID: 'action-models', onPress: () => void openModels() }]
          : []),
        ...(rec.analysis
          ? [
              { label: t.card.share, testID: 'action-share', onPress: () => void share('summary') },
              { label: t.card.shareAll, onPress: () => void share('all') },
            ]
          : []),
        ...(processing ? [{ label: t.card.cancelProcessing, onPress: () => void run(actions.cancel()) }] : []),
        {
          label: t.card.trash,
          tone: 'danger' as const,
          testID: 'action-trash',
          onPress: () => void changed(actions.trash()).then(back, fail),
        },
      ];

  const tasks = visibleTasks(rec.tasks);
  const marks = tasks.flatMap((x) => (x.segment_start != null ? [x.segment_start] : []));
  const when = formatWhen(rec.recorded_at ?? rec.created_at);
  const length = rec.duration_seconds ? ` · ${formatClock(rec.duration_seconds * 1000)}` : '';

  return (
    <>
      <View style={styles.header}>
        <BackButton />
        <View style={styles.tools}>
          <Pressable
            testID="card-favorite"
            onPress={() => void toggleFavorite()}
            accessibilityRole="button"
            accessibilityLabel={fav ? t.card.unfavorite : t.card.favorite}
            accessibilityState={{ selected: fav }}
            hitSlop={10}
          >
            <Icon name="star" filled={fav} color={fav ? colors.amber : colors.muted} />
          </Pressable>
          <Pressable
            testID="card-more"
            onPress={() => setPanel('more')}
            accessibilityRole="button"
            accessibilityLabel={t.card.more}
            hitSlop={10}
          >
            <Icon name="more" color={colors.muted} />
          </Pressable>
        </View>
      </View>

      <ScrollView contentContainerStyle={styles.content}>
        {trashed && (
          <View style={styles.banner}>
            <Txt style={[type.small, { flex: 1 }]}>{t.card.inTrash}</Txt>
            <Pressable onPress={() => void run(changed(actions.restore()))} accessibilityRole="button" hitSlop={8}>
              <Txt style={styles.link}>{t.card.restore}</Txt>
            </Pressable>
          </View>
        )}

        <View style={{ gap: 8 }}>
          {!!rec.category && (
            <Pressable
              onPress={() => !trashed && setPanel('category')}
              accessibilityRole="button"
              accessibilityLabel={`${t.card.category}: ${rec.category}`}
              style={{ alignSelf: 'flex-start' }}
            >
              <Category name={rec.category} />
            </Pressable>
          )}
          <Pressable
            onPress={() => {
              if (trashed) return;
              setTitle(rec.title);
              setPanel('rename');
            }}
            accessibilityRole="button"
            accessibilityHint={t.card.rename}
          >
            <Txt style={styles.title} testID="card-title">
              {rec.title || t.feed.untitled}
            </Txt>
          </Pressable>
          <Txt style={type.small}>
            {when}
            {length}
          </Txt>
        </View>

        {rec.audio_ready && <Player pb={pb} peaks={rec.peaks} marks={marks} />}

        <Status rec={rec} onRetry={() => void run(actions.retry())} />

        <View style={styles.tabs} accessibilityRole="tablist">
          {(
            [
              ['summary', t.card.tabSummary],
              ['tasks', t.card.tabTasks(tasks.length)],
              ['text', t.card.tabText],
            ] as const
          ).map(([key, label]) => (
            <Pressable
              key={key}
              testID={`tab-${key}`}
              onPress={() => setTab(key)}
              accessibilityRole="tab"
              accessibilityState={{ selected: tab === key }}
              style={[styles.tab, tab === key && styles.tabOn]}
            >
              <Txt style={[styles.tabText, tab === key && { color: colors.text }]}>{label}</Txt>
            </Pressable>
          ))}
        </View>

        {tab === 'summary' && <Summary rec={rec} />}
        {tab === 'tasks' && (
          <Tasks
            tasks={rec.tasks}
            onPatch={(taskId, body) => void patchTask(taskId, body)}
            onJump={(s) => void pb.jump(s)}
            onEditDue={setDueTask}
            canJump={pb.ready}
          />
        )}
        {tab === 'text' && (
          <Transcript rec={rec} position={pb.position} onJump={(s) => void pb.jump(s)} canJump={pb.ready} />
        )}
      </ScrollView>

      <Sheet visible={panel === 'more'} onClose={() => setPanel(null)} items={more} />
      <DueSheet
        task={dueTask}
        onClose={() => setDueTask(null)}
        onSave={(task, body) => void patchTask(task.id, body)}
      />
      <Sheet
        visible={panel === 'category'}
        onClose={() => setPanel(null)}
        title={t.card.category}
        items={categories.map((c) => ({
          label: c,
          selected: c === rec.category,
          onPress: () => void run(actions.patch({ category: c })),
        }))}
      />
      <Sheet
        visible={panel === 'models'}
        onClose={() => setPanel(null)}
        title={t.card.otherModel}
        items={models.map((m) => ({
          label: m.title,
          hint: m.available ? m.description : t.card.modelBusy,
          disabled: !m.available,
          selected: m.id === rec.analysis?.model_preset,
          onPress: () => void run(actions.reanalyze(m.id)),
        }))}
      />
      <Sheet visible={panel === 'rename'} onClose={() => setPanel(null)} title={t.card.renameTitle}>
        <View style={{ padding: 12, gap: 12 }}>
          <TextInput
            testID="rename-input"
            value={title}
            onChangeText={setTitle}
            maxLength={180}
            autoFocus
            selectTextOnFocus
            style={styles.input}
            placeholderTextColor={colors.muted}
            returnKeyType="done"
            onSubmitEditing={saveTitle}
          />
          <Button testID="rename-save" title={t.card.save} disabled={!title.trim()} onPress={saveTitle} />
        </View>
      </Sheet>
    </>
  );
}

function Status({ rec, onRetry }: { rec: RecordingDetail; onRetry: () => void }) {
  const stage =
    rec.status === 'queued' || rec.status === 'transcribing' || rec.status === 'analyzing' ? rec.status : null;
  if (stage) return <Progress value={rec.progress ?? stageValue[stage]} label={t.feed[stage]} />;
  if (rec.pending_model_preset) return <Txt style={type.small}>{t.card.reanalyzing}</Txt>;
  if (rec.status !== 'error' && rec.status !== 'canceled') return null;
  const text =
    rec.status === 'canceled'
      ? t.feed.canceled
      : (t.feed.errors[rec.error?.code ?? 'internal'] ?? t.feed.errors.internal);
  return (
    <View style={styles.banner}>
      <Txt style={[type.small, { flex: 1, color: rec.status === 'error' ? colors.coral : colors.muted }]}>{text}</Txt>
      {!rec.deleted_at && (
        <Pressable onPress={onRetry} accessibilityRole="button" hitSlop={8} testID="card-retry">
          <Txt style={styles.link}>{t.common.retry}</Txt>
        </Pressable>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    paddingHorizontal: 16,
    paddingTop: 8,
    paddingBottom: 4,
  },
  tools: { flexDirection: 'row', gap: 20 },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center', padding: 24 },
  content: { padding: 16, paddingTop: 12, paddingBottom: 48, gap: 16 },
  title: { ...font(800), fontSize: 21, lineHeight: 28, letterSpacing: -0.3 },
  banner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    backgroundColor: colors.surface,
    borderRadius: radius.md,
    padding: 12,
  },
  link: { ...font(700), fontSize: 13, color: colors.mint },
  tabs: { flexDirection: 'row', backgroundColor: colors.surface, borderRadius: 12, padding: 4 },
  tab: { flex: 1, alignItems: 'center', paddingVertical: 8, borderRadius: 9 },
  tabOn: { backgroundColor: colors.surface2 },
  tabText: { ...font(700), fontSize: 12, color: colors.muted },
  input: {
    ...font(600),
    fontSize: 16,
    color: colors.text,
    backgroundColor: colors.surface2,
    borderRadius: radius.md,
    paddingHorizontal: 14,
    paddingVertical: 12,
  },
});
