// Код приглашения: 8 цифр, на экране — две группы по 4, в запросе — без пробела.
export const CODE_LENGTH = 8;

export function pressDigit(code: string, digit: string): string {
  if (!/^[0-9]$/.test(digit) || code.length >= CODE_LENGTH) return code;
  return code + digit;
}

export function erase(code: string): string {
  return code.slice(0, -1);
}

/** Вставка из буфера или автозаполнение из SMS: оставляем только цифры. */
export function fromPaste(text: string): string {
  return text.replace(/\D/g, '').slice(0, CODE_LENGTH);
}

export const isComplete = (code: string) => code.length === CODE_LENGTH;

/** Сколько минут ждать после 429: Retry-After в секундах, округляем вверх. */
export function retryMinutes(retryAfterSeconds: number | undefined): number {
  return Math.max(1, Math.ceil((retryAfterSeconds ?? 300) / 60));
}
