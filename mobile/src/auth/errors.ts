import { ApiError } from '@/api/client';
import { t } from '@/i18n/ru';
import { retryMinutes } from '@/lib/code';

// Решения — по `error.code` контракта; тексты — свои, на языке интерфейса.
export function codeErrorText(e: unknown): string {
  if (!(e instanceof ApiError)) return t.errors.server;
  switch (e.code) {
    case 'code_invalid':
    case 'validation_error':
      return t.code.invalid;
    case 'user_blocked':
      return t.code.blocked;
    case 'rate_limited':
      return t.code.rateLimited(retryMinutes(e.retryAfter));
    default:
      return commonErrorText(e);
  }
}

export function requestErrorText(e: unknown): string {
  if (e instanceof ApiError && e.code === 'registration_closed') return t.request.closed;
  if (e instanceof ApiError && e.code === 'rate_limited') return t.request.rateLimited;
  return commonErrorText(e);
}

export function commonErrorText(e: unknown): string {
  return e instanceof ApiError && e.code === 'network' ? t.errors.network : t.errors.server;
}
