import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

// cn = class names helper untuk gabung Tailwind classes dengan smart merge
// (mis. cn('px-2', condition && 'px-4') -> 'px-4').
export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}

// initialsOf mengambil 2 huruf pertama dari nama untuk fallback avatar.
export function initialsOf(name?: string | null, fallback: string = '?'): string {
  if (!name) return fallback;
  const trimmed = name.trim();
  if (!trimmed) return fallback;
  const parts = trimmed.split(/\s+/);
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}

// jidToPhone: konversi "628123@s.whatsapp.net" -> "+62 812-3...".
export function jidToPhone(jid: string): string {
  const local = jid.split('@')[0] || '';
  // Hanya tampilkan kalau pure digit
  if (!/^\d+$/.test(local)) return jid;
  if (local.length < 6) return '+' + local;
  return '+' + local.slice(0, 2) + ' ' + local.slice(2, 5) + '-' + local.slice(5);
}

// resolveMediaURL: backend serve di /api/media/<path>; frontend rewrite forward
// ke backend. Tapi MediaURL yang disimpan di DB sudah dalam bentuk
// "/api/media/2026-05-01/file.jpg" — return as-is.
export function resolveMediaURL(url?: string | null): string | undefined {
  if (!url) return undefined;
  // Untuk URL absolut http(s) biarkan
  if (/^https?:\/\//.test(url)) return url;
  return url;
}
