import { t } from '@/i18n/ru';

// Даты в интерфейсе: «Пятница, 4 декабря». Без внешних библиотек — Intl в Hermes есть.
const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export function formatToday(d: Date, locale = 'ru-RU'): string {
  return capitalize(d.toLocaleDateString(locale, { weekday: 'long', day: 'numeric', month: 'long' }));
}

/** «сегодня, 09:14», «вчера, 18:30», «3 декабря, 10:00», для прошлых лет — с годом. */
export function formatWhen(iso: string, now = new Date(), locale = 'ru-RU'): string {
  const d = new Date(iso);
  const time = d.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(now) - day(d)) / 86_400_000);
  if (diff === 0) return t.when.today(time);
  if (diff === 1) return t.when.yesterday(time);
  const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'long' };
  if (d.getFullYear() !== now.getFullYear()) opts.year = 'numeric';
  return `${d.toLocaleDateString(locale, opts)}, ${time}`;
}

/** Срок задачи: «20 декабря», «завтра, 10:00», «пт, 10:00» на этой неделе. */
export function formatDue(iso: string, hasTime: boolean, now = new Date(), locale = 'ru-RU'): string {
  const d = new Date(iso);
  const time = d.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(d) - day(now)) / 86_400_000);
  let date: string;
  if (diff === 0) date = t.due.today;
  else if (diff === 1) date = t.due.tomorrow;
  else if (diff > 1 && diff < 7) date = d.toLocaleDateString(locale, { weekday: 'short' }).toLowerCase();
  else {
    const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'long' };
    if (d.getFullYear() !== now.getFullYear()) opts.year = 'numeric';
    date = d.toLocaleDateString(locale, opts);
  }
  return hasTime ? `${date}, ${time}` : date;
}

/** День без времени: «сегодня», «вчера», «3 декабря» (с годом для прошлых лет). */
export function formatDay(iso: string, now = new Date(), locale = 'ru-RU'): string {
  const d = new Date(iso);
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(now) - day(d)) / 86_400_000);
  if (diff === 0) return t.due.today;
  if (diff === 1) return t.due.yesterday;
  const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'long' };
  if (d.getFullYear() !== now.getFullYear()) opts.year = 'numeric';
  return d.toLocaleDateString(locale, opts);
}

/** «Пятница, 4 декабря» для выбранного дня календаря. */
export const formatDayTitle = (d: Date, locale = 'ru-RU') => formatToday(d, locale);

/** «10:00» по местному времени. */
export const formatTime = (iso: string, locale = 'ru-RU') =>
  new Date(iso).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
