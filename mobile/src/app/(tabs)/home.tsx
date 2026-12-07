import * as DocumentPicker from 'expo-document-picker';
import { router } from 'expo-router';
import { useState } from 'react';
import { ActivityIndicator, Alert, Pressable, RefreshControl, ScrollView, StyleSheet, View } from 'react-native';

import { useSession } from '@/auth/session';
import { useRecent } from '@/feed/useRecent';
import { t } from '@/i18n/ru';
import { formatToday } from '@/lib/dates';
import { limits } from '@/lib/limits';
import { colors, font, radius, type } from '@/theme';
import { QueueCard, RecordingCard } from '@/ui/cards';
import { Icon } from '@/ui/icons';
import { Orb } from '@/ui/Orb';
import { Screen, Title, Txt } from '@/ui/kit';
import { audioType, enqueue, uploadQueue, useUploadQueue } from '@/upload/runtime';

export default function Home() {
  const { state } = useSession();
  const me = state.status === 'signedIn' ? state.me : undefined;
  const queue = useUploadQueue();
  const recent = useRecent();
  const [picking, setPicking] = useState(false);

  const pick = async () => {
    if (!me || picking) return;
    setPicking(true);
    try {
      const res = await DocumentPicker.getDocumentAsync({ type: 'audio/*', copyToCacheDirectory: true });
      const file = res.canceled ? undefined : res.assets[0];
      if (!file) return;
      const contentType = audioType(file.name, file.mimeType);
      if (!contentType) return Alert.alert(t.home.notAudio);
      if (file.size && file.size > limits.maxUploadBytes) {
        return Alert.alert(t.home.tooBig(Math.floor(limits.maxUploadBytes / 1024 / 1024)));
      }
      await enqueue({
        sourceUri: file.uri,
        userId: me.id,
        filename: file.name,
        contentType,
        source: 'import',
        recordedAt: file.lastModified ? new Date(file.lastModified) : new Date(),
      });
    } catch {
      Alert.alert(t.home.pickFailed);
    } finally {
      setPicking(false);
    }
  };

  const pending = [...queue.items].sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  const items = recent.items ?? [];
  const empty = recent.items !== null && !items.length && !pending.length;

  return (
    <Screen>
      <ScrollView
        contentContainerStyle={styles.content}
        refreshControl={
          <RefreshControl
            refreshing={recent.refreshing}
            onRefresh={() => {
              void uploadQueue.kick({ now: true });
              void recent.refresh();
            }}
            tintColor={colors.muted}
          />
        }
      >
        <View>
          <Txt style={[type.small, { marginBottom: 4 }]}>{formatToday(new Date())}</Txt>
          <Title>{me?.display_name ? t.home.hello(me.display_name) : t.tabs.home}</Title>
        </View>

        <Pressable
          testID="home-record"
          accessibilityRole="button"
          accessibilityLabel={t.home.heroTitle}
          onPress={() => router.push('/record')}
          style={({ pressed }) => [styles.hero, pressed && { opacity: 0.9 }]}
        >
          <Orb size={64} mic />
          <View style={{ flex: 1 }}>
            <Txt style={styles.heroTitle}>{t.home.heroTitle}</Txt>
            <Txt style={[type.small, { fontSize: 12, lineHeight: 17 }]}>{t.home.heroText}</Txt>
          </View>
        </Pressable>

        <Pressable
          testID="home-upload"
          accessibilityRole="button"
          accessibilityState={{ busy: picking }}
          onPress={() => void pick()}
          style={({ pressed }) => [styles.upload, pressed && { opacity: 0.8 }]}
        >
          {picking ? (
            <ActivityIndicator size="small" color={colors.mint} />
          ) : (
            <Icon name="upload" size={18} color={colors.mint} strokeWidth={2} />
          )}
          <Txt style={styles.uploadText}>{t.home.upload}</Txt>
          <Txt style={[type.small, { marginLeft: 'auto', fontSize: 12 }]}>{t.home.uploadFormats}</Txt>
        </Pressable>

        <View style={styles.section}>
          <Txt style={type.label}>{t.home.recent}</Txt>
          <Pressable
            testID="home-all"
            onPress={() => router.push('/archive')}
            accessibilityRole="button"
            hitSlop={10}
            style={styles.allLink}
          >
            <Txt style={[type.label, { color: colors.mint }]}>{t.home.all}</Txt>
            <Icon name="chevron" size={14} color={colors.mint} strokeWidth={2.2} />
          </Pressable>
        </View>
        {pending.map((i) => (
          <QueueCard
            key={i.id}
            item={i}
            sending={queue.sendingId === i.id}
            onRetry={() => void uploadQueue.retry(i.id)}
            onRemove={() => void uploadQueue.discard(i.id)}
          />
        ))}
        {items.map((r) => (
          <RecordingCard
            key={r.id}
            r={r}
            onPress={() => router.push({ pathname: '/recording/[id]', params: { id: r.id } })}
          />
        ))}
        {recent.failed && <Txt style={[type.small, { textAlign: 'center' }]}>{t.home.loadFailed}</Txt>}
        {empty && (
          <View style={styles.empty}>
            <Txt style={[type.small, { textAlign: 'center' }]}>{t.home.empty}</Txt>
          </View>
        )}
      </ScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { padding: 16, paddingTop: 20, paddingBottom: 48, gap: 14 },
  hero: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    padding: 18,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 16,
  },
  heroTitle: { ...font(700), fontSize: 16, marginBottom: 4 },
  upload: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderStyle: 'dashed',
    borderColor: colors.line,
    borderRadius: radius.lg,
    paddingVertical: 14,
    paddingHorizontal: 14,
  },
  uploadText: { ...font(600), fontSize: 13 },
  empty: { backgroundColor: colors.surface, borderRadius: radius.lg, padding: 24 },
  section: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  allLink: { flexDirection: 'row', alignItems: 'center', gap: 2 },
});
