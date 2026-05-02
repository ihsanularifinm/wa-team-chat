'use client';

import * as React from 'react';
import { Check, CheckCheck, Clock, AlertCircle, FileText, Download } from 'lucide-react';

import { cn } from '@/lib/utils';
import { formatChatTime } from '@/lib/time';
import type { Message } from '@/types/api';

export interface MessageBubbleProps {
	message: Message;
	showSender?: boolean;
	senderName?: string;
}

function DeliveryIcon({ status }: { status: Message['delivery_status'] }) {
	switch (status) {
		case 'pending':
			return <Clock className="h-3.5 w-3.5 text-wa-subtext" />;
		case 'sent':
			return <Check className="h-3.5 w-3.5 text-wa-subtext" />;
		case 'delivered':
			return <CheckCheck className="h-3.5 w-3.5 text-wa-subtext" />;
		case 'read':
		case 'played':
			return <CheckCheck className="h-3.5 w-3.5 text-wa-link" />;
		case 'failed':
			return <AlertCircle className="h-3.5 w-3.5 text-red-500" />;
		default:
			return null;
	}
}

function MediaPreview({ message }: { message: Message }) {
	const url = message.media_url;
	if (!url) return null;

	switch (message.message_type) {
		case 'image':
			return (
				<a href={url} target="_blank" rel="noreferrer">
					<img src={url} alt={message.content || 'image'} className="max-h-72 max-w-xs rounded object-cover" />
				</a>
			);
		case 'video':
			return (
				<video controls className="max-h-72 max-w-xs rounded">
					<source src={url} type={message.media_mime || undefined} />
				</video>
			);
		case 'audio':
			return (
				<audio controls className="w-64">
					<source src={url} type={message.media_mime || undefined} />
				</audio>
			);
		case 'document':
			return (
				<a href={url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-2 rounded bg-black/5 px-3 py-2 text-sm hover:bg-black/10">
					<FileText className="h-4 w-4" />
					<span className="max-w-[200px] truncate">{message.content || 'Dokumen'}</span>
					<Download className="ml-1 h-4 w-4" />
				</a>
			);
		default:
			return null;
	}
}

function QuotedPreview({ message }: { message: Message }) {
	if (!message.quoted_id) return null;
	const label = message.quoted_is_from_me ? 'Anda' : 'Mereka';
	const content = message.quoted_content || (message.quoted_message_type ? '[' + message.quoted_message_type + ']' : '');
	return (
		<div className="mb-1.5 rounded border-l-2 border-wa-accent bg-black/5 px-2 py-1 text-xs">
			<div className="font-medium text-wa-accent">{label}</div>
			<div className="line-clamp-2 text-wa-subtext">{content}</div>
		</div>
	);
}

export function MessageBubble({ message, showSender, senderName }: MessageBubbleProps) {
	const isOut = message.is_from_me;
	const hasMedia = message.message_type !== 'text' && !!message.media_url;
	const text = hasMedia ? (message.message_type === 'document' ? (message.content && message.content.length > 50 ? message.content : null) : message.content) : message.content;

	// Label pengirim di header bubble (mirror WhatsApp Web "~ Name"):
	// - Outgoing  : nama agen yang membalas (shared inbox attribution),
	//               tampil di SEMUA chat (group & DM) supaya tim tahu siapa yang reply.
	//               Warna emerald supaya kontras dengan bg hijau muda.
	// - Incoming  : hanya kalau group (caller pass showSender + senderName).
	//               Warna accent (biru/teal WhatsApp). DM tidak ada label.
	const outgoingSender = isOut ? message.sender_name || message.sender_username || null : null;
	const incomingSender = !isOut && showSender ? (senderName ?? null) : null;
	const headerLabel = outgoingSender ?? incomingSender;

	return (
		<div className={cn('flex animate-fade-in', isOut ? 'justify-end' : 'justify-start')}>
			<div className={cn('relative max-w-[70%] rounded-lg px-3 py-2 shadow-sm', isOut ? 'bg-wa-bubble-out' : 'bg-wa-bubble-in')}>
				{headerLabel && <div className={cn('mb-0.5 max-w-full truncate text-xs font-medium', isOut ? 'text-emerald-700' : 'text-wa-accent')}>~ {headerLabel}</div>}

				<QuotedPreview message={message} />

				{hasMedia && (
					<div className="mb-1">
						<MediaPreview message={message} />
					</div>
				)}

				{text && <div className="whitespace-pre-wrap break-words text-sm">{text}</div>}

				{/* Footer: timestamp + delivery icon, kanan-rapat (gaya WhatsApp Web). */}
				<div className="ml-2 mt-1 flex items-center justify-end gap-1 text-[10px] text-wa-subtext">
					<span>{formatChatTime(message.timestamp)}</span>
					{isOut && <DeliveryIcon status={message.delivery_status} />}
				</div>
			</div>
		</div>
	);
}
