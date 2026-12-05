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
