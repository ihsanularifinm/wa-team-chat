'use client';

import * as React from 'react';
import { Check, CheckCheck, Clock, AlertCircle, FileText, Download, Phone, PhoneIncoming, PhoneMissed, PhoneOff, Smile, Star } from 'lucide-react';

import { messages as messagesApi } from '@/lib/api';
import { cn, withMediaAuth } from '@/lib/utils';
import { formatChatTime } from '@/lib/time';
import { useAuthStore } from '@/stores/auth';
import type { Message, MessageReaction } from '@/types/api';

// Quick-react emoji bar (WA Web default set).
const QUICK_EMOJIS = ['👍', '❤️', '😂', '😮', '😢', '🙏'];

// aggregateReactions: group reaksi per emoji untuk ditampilkan sebagai pill
// "emoji x2". Urut berdasarkan pertama kali emoji muncul.
function aggregateReactions(list: MessageReaction[] | null | undefined): Array<{ emoji: string; count: number; byMe: boolean }> {
	if (!list || list.length === 0) return [];
	const order: string[] = [];
	const map = new Map<string, { count: number; byMe: boolean }>();
	for (const r of list) {
		if (!r.emoji) continue;
		if (!map.has(r.emoji)) {
			order.push(r.emoji);
			map.set(r.emoji, { count: 0, byMe: false });
		}
		const cur = map.get(r.emoji)!;
		cur.count++;
		if (r.is_from_me) cur.byMe = true;
	}
	return order.map((e) => ({ emoji: e, ...map.get(e)! }));
}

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

// Map state call ke label + ikon untuk render bubble panggilan.
function callBubbleProps(state: string | null | undefined): { label: string; icon: React.ReactNode; color: string } {
	switch ((state || '').toLowerCase()) {
		case 'missed':
			return { label: 'Panggilan tidak terjawab', icon: <PhoneMissed className="h-4 w-4" />, color: 'text-red-600' };
		case 'rejected':
			return { label: 'Panggilan ditolak', icon: <PhoneOff className="h-4 w-4" />, color: 'text-orange-600' };
		case 'answered':
			return { label: 'Panggilan masuk', icon: <PhoneIncoming className="h-4 w-4" />, color: 'text-emerald-600' };
		case 'ringing':
			return { label: 'Panggilan masuk...', icon: <Phone className="h-4 w-4 animate-pulse" />, color: 'text-wa-accent' };
		default:
			return { label: 'Panggilan berakhir', icon: <Phone className="h-4 w-4" />, color: 'text-wa-subtext' };
	}
}

export function MessageBubble({ message, showSender, senderName }: MessageBubbleProps) {
	const isOut = message.is_from_me;
	// Bubble call: render khusus, tanpa media/quoted/reaction.
	if (message.message_type === 'call') {
		const cb = callBubbleProps(message.content);
		return (
			<div className={cn('flex animate-fade-in', isOut ? 'justify-end' : 'justify-start')}>
				<div className="flex items-center gap-2 rounded-lg bg-white/70 px-3 py-2 text-xs shadow-sm border border-wa-divider">
					<span className={cn('flex items-center gap-1.5 font-medium', cb.color)}>
						{cb.icon}
						{cb.label}
					</span>
					<span className="text-wa-subtext">·</span>
					<span className="text-wa-subtext">{formatChatTime(message.timestamp)}</span>
				</div>
			</div>
		);
	}
	const hasMedia = message.message_type !== 'text' && !!message.media_url;
	const text = hasMedia ? (message.message_type === 'document' ? (message.content && message.content.length > 50 ? message.content : null) : message.content) : message.content;

	const token = useAuthStore((s) => s.token);
	const [showReactBar, setShowReactBar] = React.useState(false);
	const [reacting, setReacting] = React.useState(false);
	const reactionAgg = React.useMemo(() => aggregateReactions(message.reactions), [message.reactions]);

	async function handleReact(emoji: string) {
		if (reacting) return;
		setReacting(true);
		try {
			// Toggle: kalau user sudah pilih emoji yang sama, kirim "" untuk hapus.
			const mineSameEmoji = reactionAgg.find((r) => r.byMe)?.emoji === emoji;
			await messagesApi.react(message.id, mineSameEmoji ? '' : emoji);
			setShowReactBar(false);
		} catch (err) {
			alert('Gagal kirim reaksi: ' + (err as Error).message);
		} finally {
			setReacting(false);
		}
	}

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
		<div className={cn('group flex animate-fade-in', isOut ? 'justify-end' : 'justify-start')} onMouseLeave={() => setShowReactBar(false)}>
			<div className={cn('relative max-w-[70%] rounded-lg px-3 py-2 shadow-sm', isOut ? 'bg-wa-bubble-out' : 'bg-wa-bubble-in')}>
				{/* Hover trigger: tombol smiley untuk buka quick react bar. */}
				<button type="button" onClick={() => setShowReactBar((v) => !v)} className={cn('absolute top-1/2 z-10 hidden -translate-y-1/2 rounded-full border border-wa-divider bg-white p-1 shadow hover:bg-wa-panel group-hover:flex', isOut ? '-left-9' : '-right-9')} title="Reaksi">
					<Smile className="h-4 w-4 text-wa-subtext" />
				</button>
				{showReactBar && (
					<div className={cn('absolute z-20 flex items-center gap-1 rounded-full border border-wa-divider bg-white px-2 py-1 shadow-lg', isOut ? '-left-2 -top-9 -translate-x-full' : '-right-2 -top-9 translate-x-full')}>
						{QUICK_EMOJIS.map((e) => (
							<button key={e} type="button" onClick={() => handleReact(e)} disabled={reacting} className="rounded-full p-1 text-lg transition hover:scale-125">
								{e}
							</button>
						))}
					</div>
				)}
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
					{message.starred && <Star className="h-3 w-3 fill-yellow-500 text-yellow-500" />}
					{outgoingSender && <span className="max-w-[120px] truncate">~ {outgoingSender}</span>}
					<span>{formatChatTime(message.timestamp)}</span>
					{isOut && <DeliveryIcon status={message.delivery_status} />}
				</div>

				{/* Reaction pills — ditempel ke bawah bubble (floating -mb-3). */}
				{reactionAgg.length > 0 && (
					<div className={cn('absolute -bottom-3 flex items-center gap-0.5 rounded-full border border-wa-divider bg-white px-1.5 py-0.5 text-xs shadow', isOut ? 'right-2' : 'left-2')}>
						{reactionAgg.map((r) => (
							<button key={r.emoji} type="button" onClick={() => handleReact(r.emoji)} className={cn('flex items-center gap-0.5 rounded-full px-1 transition', r.byMe ? 'bg-wa-accent/10' : 'hover:bg-wa-divider')} title={r.byMe ? 'Klik untuk hapus reaksimu' : 'Reaksi'}>
								<span>{r.emoji}</span>
								{r.count > 1 && <span className="text-[10px] text-wa-subtext">{r.count}</span>}
							</button>
						))}
					</div>
				)}
			</div>
		</div>
	);
}
