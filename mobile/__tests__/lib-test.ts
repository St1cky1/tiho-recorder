import { normalizeServerUrl } from '@/config';
import { CODE_LENGTH, erase, fromPaste, isComplete, pressDigit, retryMinutes } from '@/lib/code';
import { formatToday, formatWhen } from '@/lib/dates';

describe('code input', () => {
  test('accepts digits up to 8', () => {
    let code = '';
    for (const d of '123456789') code = pressDigit(code, d);
    expect(code).toBe('12345678');
    expect(isComplete(code)).toBe(true);
    expect(code).toHaveLength(CODE_LENGTH);
  });

  test('ignores non-digits and erases', () => {
    expect(pressDigit('12', 'a')).toBe('12');
    expect(pressDigit('12', '10')).toBe('12');
    expect(erase('123')).toBe('12');
    expect(erase('')).toBe('');
  });

  test('paste keeps only digits', () => {
    expect(fromPaste('Код: 4821 0937!')).toBe('48210937');
    expect(fromPaste('1234-5678-9')).toBe('12345678');
  });

  test('retry minutes from Retry-After', () => {
    expect(retryMinutes(1)).toBe(1);
    expect(retryMinutes(61)).toBe(2);
    expect(retryMinutes(undefined)).toBe(5);
  });
});

describe('server url', () => {
  test.each([
    ['http://192.168.1.20:8080', 'http://192.168.1.20:8080'],
    [' HTTPS://Tiho.Example.com/ ', 'https://tiho.example.com'],
    ['http://localhost:8080/', 'http://localhost:8080'],
    ['http://[::1]:8080', 'http://[::1]:8080'],
  ])('%s → %s', (input, out) => expect(normalizeServerUrl(input)).toBe(out));

  test.each([
    'ftp://example.com',
    'http://user:pass@example.com',
    'http://example.com/api?token=1',
    'http://example.com:99999',
    'example.com',
    '',
  ])('rejects %s', (input) => expect(normalizeServerUrl(input)).toBeNull());
});

describe('dates (TZ=Europe/Berlin)', () => {
  const now = new Date('2026-12-04T12:00:00+01:00');
  test('today header', () => expect(formatToday(now)).toBe('Пятница, 4 декабря'));
  test('relative day', () => {
    expect(formatWhen('2026-12-04T09:14:00+01:00', now)).toBe('сегодня, 09:14');
    expect(formatWhen('2026-12-03T23:30:00+01:00', now)).toBe('вчера, 23:30');
    expect(formatWhen('2026-11-30T10:00:00+01:00', now)).toBe('30 ноября, 10:00');
    expect(formatWhen('2025-12-30T10:00:00+01:00', now)).toBe('30 декабря 2025 г., 10:00');
  });
});
