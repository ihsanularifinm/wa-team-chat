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

// withMediaAuth menambahkan query param `?access_token=<jwt>` ke URL media
// supaya request dari tag <img>/<video>/<audio>/<a> (yang tidak bisa set
// header Authorization) tetap lolos middleware JWTAuth di backend.
//
// - Hanya append ke URL yang di-serve backend (path diawali `/api/` atau
//   absolute ke backend host). Eksternal URL http(s) dibiarkan apa adanya.
// - Kalau token kosong (user belum login), return URL asli — biar request
//   tetap jalan & backend balikin 401 (lebih informatif drip timeline).
// - Aman dipanggil dengan undefined → return undefined.
export function withMediaAuth(url: string | undefined | null, token: string | null): string | undefined {
	if (!url) return undefined;
	if (!token) return url;
	// Eksternal (non-api) tidak perlu token kita.
	const isBackendResource = url.startsWith('/api/') || url.includes('/api/media/');
	if (!isBackendResource) return url;
	const sep = url.includes('?') ? '&' : '?';
	return url + sep + 'access_token=' + encodeURIComponent(token);
}

// formatGroupSender menggabungkan pushname + phone untuk label pengirim di
// incoming bubble group. WA Web style: "John Doe · +62 812-3456-7890".
// - Kalau pushname ada + phone ada → "PushName · +62 ...".
// - Kalau hanya pushname → "PushName".
// - Kalau hanya phone → "+62 ...".
// - Kalau tidak ada keduanya → undefined (caller bisa treat sebagai "no label").
export function formatGroupSender(pushname?: string | null, jid?: string | null): string | undefined {
	const name = pushname?.trim() || '';
	const phone = jid ? jidToPhone(jid) : '';
	if (name && phone) return name + ' · ' + phone;
	if (name) return name;
	if (phone) return phone;
	return undefined;
}
