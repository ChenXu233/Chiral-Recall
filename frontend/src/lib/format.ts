/** 全站统一的数字 / 时间格式化。组件里不要再各写一份。 */

const intlCache = new Map<string, Intl.NumberFormat>();

function numberFormat(currency: string, digits: number): Intl.NumberFormat {
  const key = `${currency}:${digits}`;
  let fmt = intlCache.get(key);
  if (!fmt) {
    fmt = new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency: currency || 'USD',
      minimumFractionDigits: digits,
      maximumFractionDigits: digits,
    });
    intlCache.set(key, fmt);
  }
  return fmt;
}

/** 12345 → 12.3k，1.2e6 → 1.2M。用于 token 数。 */
export function formatTokens(value: number | null | undefined): string {
  const n = value ?? 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return `${Math.round(n)}`;
}

/** 0.342 → 34%。null 显示破折号，不假装是 0。 */
export function formatPercent(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  return `${Math.round(value * 100)}%`;
}

/** 金额：0 显示两位，极小的值多给几位精度，避免一律显示 $0.00。 */
export function formatMoney(value: number | null | undefined, currency = 'USD'): string {
  const n = value ?? 0;
  const digits = n === 0 ? 2 : n < 0.01 ? 6 : 4;
  return numberFormat(currency, digits).format(n);
}

/** 每 1M token 的费率，按金额格式但固定两位起。 */
export function formatRate(value: number | null | undefined, currency = 'USD'): string {
  return numberFormat(currency, 4).format(value ?? 0);
}

/** 相对时间。界面只关心「多久之前」，不需要绝对时间。 */
export function formatAgo(value: string | null | undefined): string {
  if (!value) return '';
  const then = new Date(value).getTime();
  if (Number.isNaN(then)) return '';
  const seconds = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (seconds < 60) return `${seconds} 秒前`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} 小时前`;
  return `${Math.floor(seconds / 86400)} 天前`;
}

/** 秒 → 1.5h / 3m / 40s，用于 TTL 区间。 */
export function formatDuration(seconds: number): string {
  if (seconds >= 3600) return `${(seconds / 3600).toFixed(1)}h`;
  if (seconds >= 60) return `${Math.round(seconds / 60)}m`;
  return `${seconds}s`;
}

export function formatInt(value: number | null | undefined): string {
  return (value ?? 0).toLocaleString('en-US');
}
