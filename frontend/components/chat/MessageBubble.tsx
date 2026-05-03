'use client';

import * as React from 'react';
import { Check, CheckCheck, Clock, AlertCircle, FileText, Download } from 'lucide-react';

import { cn, withMediaAuth } from '@/lib/utils';
import { formatChatTime } from '@/lib/time';
import { useAuthStore } from '@/stores/auth';
import type { Message } from '@/types/api';

export interface MessageBubbleProps {
	message: Message;
	// showSender: tampilkan label pengirim di header bubble (hanya untuk incoming
	// group). Caller pass true + senderName yang sudah di-format.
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

// MediaPreview: render image/video/audio/document. URL di-wrap dengan
// withMediaAuth supaya <img>/<video> dst. bisa load file dari backend yang
// di-proteksi JWT (query param `?access_token=`).
function MediaPreview({ message, token }: { message: Message; token: string | null }) {
	const url = withMediaAuth(message.media_url, token);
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

	const token = useAuthStore((s) => s.token);

	// Label pengirim:
	// - Outgoing (agent kita)  : dipindah ke FOOTER, rata kiri barisan jam+check
	//                            (font kecil, warna subtext sama dengan jam).
	//                            Tetap tampil di group & DM supaya tim shared-inbox
	//                            tahu siapa agent yang reply.
	// - Incoming GROUP         : header atas, format "PushName · +62 812-..."
	//                            (di-compose caller via formatGroupSender).
	// - Incoming DM            : tidak ada label (WA Web default).
	const outgoingSender = isOut ? message.sender_name || message.sender_username || null : null;
	const incomingHeader = !isOut && showSender ? senderName || null : null;

	return (
		<div className={cn('flex animate-fade-in', isOut ? 'justify-end' : 'justify-start')}>
			<div className={cn('relative max-w-[70%] rounded-lg px-3 py-2 shadow-sm', isOut ? 'bg-wa-bubble-out' : 'bg-wa-bubble-in')}>
				{incomingHeader && <div className="mb-0.5 max-w-full truncate text-xs font-medium text-wa-accent">{incomingHeader}</div>}

				<QuotedPreview message={message} />

				{hasMedia && (
					<div className="mb-1">
						<MediaPreview message={message} token={token} />
					</div>
				)}

				{text && <div className="whitespace-pre-wrap break-words text-sm">{text}</div>}

				{/* Footer: [nama agent (outgoing)] [jam] [delivery check]
				    semua rata kanan, gaya WhatsApp Web. Nama di paling kiri karena
				    flex natural order. Font sama (text-[10px] text-wa-subtext). */}
				<div className="mt-1 flex items-center justify-end gap-1.5 text-[10px] text-wa-subtext">
					{outgoingSender && <span className="max-w-[120px] truncate">~ {outgoingSender}</span>}
					<span>{formatChatTime(message.timestamp)}</span>
					{isOut && <DeliveryIcon status={message.delivery_status} />}
				</div>
			</div>
		</div>
	);
}
