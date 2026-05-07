'use client';

import * as React from 'react';
import { AtSign, Briefcase, Clock, MapPin, Tag as TagIcon, X } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { contacts as contactsApi } from '@/lib/api';
import { jidToPhone } from '@/lib/utils';
import { formatRelative } from '@/lib/time';
import type { BusinessHoursConfig, BusinessProfile, Contact } from '@/types/api';

export interface ContactInfoPanelProps {
	contact: Contact;
	open: boolean;
	onClose: () => void;
}

// ContactInfoPanel: slide-over panel kanan untuk kontak DM (non-group, non-channel).
// Auto-fetch business profile saat dibuka — kalau kontak adalah business account,
// section khusus akan menampilkan alamat, email, kategori, dan jam operasional.
//
// Untuk group pakai GroupInfoPanel. Untuk channel cukup ChatPanel default.
export function ContactInfoPanel({ contact, open, onClose }: ContactInfoPanelProps) {
	const [profile, setProfile] = React.useState<BusinessProfile | null>(null);
	const [loadingProfile, setLoadingProfile] = React.useState(false);
	const [profileErr, setProfileErr] = React.useState<string | null>(null);

	React.useEffect(() => {
		if (!open) return;
		let cancelled = false;
		setLoadingProfile(true);
		setProfileErr(null);
		setProfile(null);
		(async () => {
			try {
				const data = await contactsApi.businessProfile(contact.id);
				if (!cancelled) setProfile(data || null);
			} catch (e) {
				if (!cancelled) setProfileErr((e as Error).message);
			} finally {
				if (!cancelled) setLoadingProfile(false);
			}
		})();
		return () => {
			cancelled = true;
		};
	}, [open, contact.id]);

	if (!open) return null;

	const display = contact.name?.trim() || contact.push_name?.trim() || contact.phone || jidToPhone(contact.jid);

	return (
		<>
			<button type="button" aria-label="Tutup" onClick={onClose} className="absolute inset-0 z-30 bg-black/30" />
			<aside className="absolute right-0 top-0 z-40 flex h-full w-[400px] flex-col bg-white shadow-2xl">
				{/* Header */}
				<div className="flex items-center gap-2 border-b border-wa-divider bg-wa-panel px-4 py-3">
					<button onClick={onClose} className="rounded p-1.5 text-wa-subtext hover:bg-wa-divider">
						<X className="h-5 w-5" />
					</button>
					<div className="text-sm font-medium">Info Kontak</div>
				</div>

				{/* Profile header */}
				<div className="flex flex-col items-center gap-2 border-b border-wa-divider bg-white px-4 py-6">
					<Avatar src={contact.avatar_url} name={display} size={96} />
					<div className="text-center">
						<div className="text-base font-semibold text-wa-text">{display}</div>
						<div className="text-xs text-wa-subtext">{jidToPhone(contact.jid)}</div>
					</div>
					{contact.last_seen_at && <div className="text-[11px] text-wa-subtext">terakhir aktif {formatRelative(contact.last_seen_at)}</div>}
				</div>

				{/* Tags */}
				{(contact.tags?.length ?? 0) > 0 && (
					<div className="border-b border-wa-divider bg-white px-4 py-3">
						<div className="mb-2 flex items-center gap-1 text-xs font-medium text-wa-subtext">
							<TagIcon className="h-3 w-3" /> Tags
						</div>
						<div className="flex flex-wrap gap-1">
							{contact.tags.map((t) => (
								<span key={t.id} className="rounded-full border px-2 py-0.5 text-xs" style={{ color: t.color, borderColor: t.color + '55', backgroundColor: t.color + '11' }}>
									{t.name}
								</span>
							))}
						</div>
					</div>
				)}

				{/* Business profile */}
				<div className="flex-1 overflow-y-auto bg-white px-4 py-3">
					{loadingProfile && <div className="text-xs text-wa-subtext">Memuat info bisnis...</div>}
					{profileErr && <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">{profileErr}</div>}

					{profile && <BusinessProfileBlock profile={profile} />}

					{!loadingProfile && !profile && !profileErr && <div className="text-xs text-wa-subtext italic">Bukan akun bisnis.</div>}
				</div>
			</aside>
		</>
	);
}

function BusinessProfileBlock({ profile }: { profile: BusinessProfile }) {
	const hasAddress = !!profile.address;
	const hasEmail = !!profile.email;
	const cats = profile.categories ?? [];
	const hours = profile.business_hours ?? [];

	return (
		<div className="space-y-3">
			<div className="flex items-center gap-1.5 text-xs font-medium text-emerald-700">
				<Briefcase className="h-3.5 w-3.5" /> Akun Bisnis
			</div>

			{cats.length > 0 && (
				<div>
					<div className="mb-1 text-[11px] uppercase tracking-wide text-wa-subtext">Kategori</div>
					<div className="flex flex-wrap gap-1">
						{cats.map((c) => (
							<span key={c.id} className="rounded-full bg-emerald-50 px-2 py-0.5 text-xs text-emerald-700">
								{c.name}
							</span>
						))}
					</div>
				</div>
			)}

			{hasAddress && (
				<div className="flex items-start gap-2 text-sm text-wa-text">
					<MapPin className="mt-0.5 h-4 w-4 shrink-0 text-wa-subtext" />
					<span className="break-words">{profile.address}</span>
				</div>
			)}

			{hasEmail && (
				<a href={'mailto:' + profile.email} className="flex items-center gap-2 text-sm text-wa-accent hover:underline">
					<AtSign className="h-4 w-4 text-wa-subtext" />
					{profile.email}
				</a>
			)}

			{hours.length > 0 && (
				<div>
					<div className="mb-1 flex items-center gap-1 text-[11px] uppercase tracking-wide text-wa-subtext">
						<Clock className="h-3 w-3" /> Jam Operasional
						{profile.business_hours_time_zone && <span className="text-wa-subtext normal-case">({profile.business_hours_time_zone})</span>}
					</div>
					<div className="space-y-0.5 rounded-md border border-wa-divider bg-wa-panel px-2 py-2">
						{hours.map((h, i) => (
							<HourRow key={i} cfg={h} />
						))}
					</div>
				</div>
			)}
		</div>
	);
}

function HourRow({ cfg }: { cfg: BusinessHoursConfig }) {
	const day = (cfg.day_of_week || '').replace(/^./, (s) => s.toUpperCase());
	let value: string;
	if (cfg.mode === 'open_24h') value = 'Buka 24 jam';
	else if (cfg.mode === 'appointment_only') value = 'Dengan janji';
	else if (cfg.mode === 'closed') value = 'Tutup';
	else if (cfg.open_time && cfg.close_time) value = formatHour(cfg.open_time) + ' – ' + formatHour(cfg.close_time);
	else value = cfg.mode || '-';
	return (
		<div className="flex items-center justify-between text-xs">
			<span className="text-wa-text">{day}</span>
			<span className="text-wa-subtext">{value}</span>
		</div>
	);
}

// formatHour: "0930" -> "09:30", "" tetap "".
function formatHour(s: string): string {
	if (!s || s.length < 3) return s;
	const padded = s.padStart(4, '0');
	return padded.slice(0, 2) + ':' + padded.slice(2, 4);
}
