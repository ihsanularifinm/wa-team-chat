'use client';

import * as React from 'react';
import { Archive, BellOff, CheckCheck, FileText, Headphones, Image as ImageIcon, Pin, Stamp, Users, Video } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { TagPills } from '@/components/chat/TagPills';
import { cn, jidToPhone } from '@/lib/utils';
import { formatRelative } from '@/lib/time';
import type { Contact, MessageType } from '@/types/api';

export interface ContactItemProps {
	contact: Contact;
	active: boolean;
	onClick: () => void;
}

// Map message_type → icon kecil untuk preview (WhatsApp style).
function typeIconFor(t?: MessageType | null): React.ReactNode | null {
	switch (t) {
		case 'image':
			return <ImageIcon className="h-3.5 w-3.5" />;
		case 'video':
			return <Video className="h-3.5 w-3.5" />;
		case 'audio':
			return <Headphones className="h-3.5 w-3.5" />;
		case 'document':
			return <FileText className="h-3.5 w-3.5" />;
		case 'sticker':
			return <Stamp className="h-3.5 w-3.5" />;
		default:
			return null;
	}
}

// typeFallbackLabel dipakai saat content pesan kosong (mis. media tanpa caption).
function typeFallbackLabel(t?: MessageType | null): string {
	switch (t) {
		case 'image':
			return 'Foto';
		case 'video':
			return 'Video';
		case 'audio':
			return 'Audio';
		case 'document':
			return 'Dokumen';
		case 'sticker':
			return 'Stiker';
		default:
			return '';
	}
}

export function ContactItem({ contact, active, onClick }: ContactItemProps) {
	const display = contact.name?.trim() || contact.push_name?.trim() || contact.phone || jidToPhone(contact.jid);

	// Build last-message preview ala WA Web:
	// - Outgoing     : "✓✓ <content>"
	// - Group in     : "<Nama>: <content>"
	// - DM in        : "<content>"
	// - Content null : pakai label type ("Foto", "Video", ...)
	const lm = {
		preview: contact.last_message_preview,
		type: contact.last_message_type,
		fromMe: contact.last_message_from_me,
		sender: contact.last_message_sender_name,
	};
	const hasLastMessage = !!(lm.preview || lm.type);
	const previewText = lm.preview?.trim() || typeFallbackLabel(lm.type);
	const icon = typeIconFor(lm.type);
	const subLabel = lm.fromMe ? null : contact.is_group ? lm.sender?.trim() || null : null;

	// Fallback kalau belum ada pesan sama sekali (kontak baru dari hist sync/dll).
	const fallbackSubtext = contact.is_group ? 'Group' : contact.last_seen_at ? 'Online ' + formatRelative(contact.last_seen_at) : jidToPhone(contact.jid);

	return (
		<button type="button" onClick={onClick} className={cn('flex w-full items-center gap-3 px-3 py-3 text-left border-b border-wa-divider/60 transition', active ? 'bg-wa-divider' : 'hover:bg-wa-panel')}>
			<Avatar src={contact.avatar_url} name={display} isGroup={contact.is_group} size={48} />
			<div className="min-w-0 flex-1">
				<div className="flex items-center justify-between gap-2">
					<span className="truncate text-sm font-medium text-wa-text">
						{contact.is_group && <Users className="mr-1 inline h-3.5 w-3.5 align-text-bottom text-wa-subtext" />}
						{display}
					</span>
					<span className="flex shrink-0 items-center gap-1 text-xs text-wa-subtext">
						{contact.mute_until && <BellOff className="h-3 w-3" />}
						{contact.is_pinned && <Pin className="h-3 w-3 text-emerald-600" />}
						{formatRelative(contact.last_message_at || contact.updated_at)}
					</span>
				</div>
				<div className="mt-0.5 flex items-center justify-between gap-2">
					<span className="flex min-w-0 flex-1 items-center gap-1 truncate text-xs text-wa-subtext">
						{contact.is_archived && <Archive className="inline h-3 w-3 shrink-0 text-amber-600" />}
						{hasLastMessage ? (
							<>
								{lm.fromMe && <CheckCheck className="inline h-3.5 w-3.5 shrink-0 text-wa-subtext" />}
								{subLabel && <span className="shrink-0 font-medium text-wa-text/80">{subLabel}:</span>}
								{icon && <span className="shrink-0 text-wa-subtext">{icon}</span>}
								<span className="min-w-0 truncate">{previewText || fallbackSubtext}</span>
							</>
						) : (
							<span className="truncate">{fallbackSubtext}</span>
						)}
					</span>
					{contact.unread_count_for_me > 0 && (
						<span className="grid h-5 min-w-[20px] shrink-0 place-items-center rounded-full bg-wa-accent px-1.5 text-[10px] font-semibold text-white">
							{contact.mention_unread_count_for_me > 0 && <span className="mr-0.5">@</span>}
							{contact.unread_count_for_me > 99 ? '99+' : contact.unread_count_for_me}
						</span>
					)}
				</div>
				{(contact.tags?.length ?? 0) > 0 && (
					<div className="mt-1.5">
						<TagPills tags={contact.tags ?? []} max={3} />
					</div>
				)}
			</div>
		</button>
	);
}
