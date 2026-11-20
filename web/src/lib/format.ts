import type { Locale } from '../i18n';

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B';
  }
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, idx);
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)} ${units[idx]}`;
}

export function formatPercent(numerator: number, denominator: number): string {
  if (!Number.isFinite(denominator) || denominator <= 0) {
    return '0%';
  }
  const pct = Math.max(0, Math.min(100, (numerator / denominator) * 100));
  return `${pct >= 99.95 ? '100' : pct.toFixed(1)}%`;
}

export function formatDateTime(iso: string, locale: Locale): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return new Intl.DateTimeFormat(locale === 'zh-Hans' ? 'zh-CN' : 'en-US', {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(date);
}

export function formatRelativeTime(iso: string, locale: Locale): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  const diffSec = Math.round((date.getTime() - Date.now()) / 1000);
  const abs = Math.abs(diffSec);
  const rtf = new Intl.RelativeTimeFormat(locale === 'zh-Hans' ? 'zh-CN' : 'en-US', {
    numeric: 'auto',
  });
  if (abs < 60) {
    return rtf.format(diffSec, 'second');
  }
  if (abs < 3600) {
    return rtf.format(Math.round(diffSec / 60), 'minute');
  }
  if (abs < 86400) {
    return rtf.format(Math.round(diffSec / 3600), 'hour');
  }
  return rtf.format(Math.round(diffSec / 86400), 'day');
}

export function shortHash(hash: string): string {
  if (!hash || hash.length <= 12) {
    return hash;
  }
  return `${hash.slice(0, 8)}…${hash.slice(-4)}`;
}

export type FileKind = 'image' | 'video' | 'audio' | 'text' | 'pdf' | 'binary';

export function classifyFileKind(filePath: string): FileKind {
  const dot = filePath.lastIndexOf('.');
  if (dot < 0) {
    return 'binary';
  }
  const ext = filePath.slice(dot + 1).toLowerCase();
  if (['jpg', 'jpeg', 'png', 'webp', 'gif', 'bmp', 'avif'].includes(ext)) {
    return 'image';
  }
  if (['mp4', 'mov', 'webm', 'mkv', '3gp'].includes(ext)) {
    return 'video';
  }
  if (['mp3', 'm4a', 'wav', 'ogg', 'flac', 'aac'].includes(ext)) {
    return 'audio';
  }
  if (['txt', 'md', 'json', 'log', 'csv', 'xml', 'yaml', 'yml', 'vcf', 'ics'].includes(ext)) {
    return 'text';
  }
  if (ext === 'pdf') {
    return 'pdf';
  }
  return 'binary';
}
