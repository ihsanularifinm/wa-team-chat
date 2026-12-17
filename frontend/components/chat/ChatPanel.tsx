'use client';

import * as React from 'react';
import { Archive, ArchiveRestore, Bell, BellOff, MessageSquare, MoreVertical, Pin, PinOff, UserCheck, UserMinus, Tag as TagIcon } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Badge } from '@/components/ui/Badge';
import { Button } from '@/components/ui/Button';
import { ContactInfoPanel } from '@/components/chat/ContactInfoPanel';
import { GroupInfoPanel } from '@/components/chat/GroupInfoPanel';
import { MessageBubble } from '@/components/chat/MessageBubble';
import { MessageInput } from '@/components/chat/MessageInput';
import { TagPills } from '@/components/chat/TagPills';
import { TypingIndicator } from '@/components/chat/TypingIndicator';
import { contacts as contactsApi } from '@/lib/api';
import { jidToPhone } from '@/lib/utils';
import { formatRelative } from '@/lib/time';
import { useAuthStore } from '@/stores/auth';
import { useContactsStore } from '@/stores/contacts';
import { useMessagesStore } from '@/stores/messages';
import { useTagsStore } from '@/stores/tags';
import { useWSStore } from '@/stores/ws';
import { canReply, isReadOnlyRole } from '@/types/api';
import type { Message } from '@/types/api';

// Stable reference untuk fallback. Selector zustand pakai Object.is compare,
// jadi mengembalikan literal `[]` setiap call akan trigger infinite re-render.
const EMPTY_MESSAGES: Message[] = [];

export function ChatPanel() {
	const me = useAuthStore((s) => s.user);

	const activeId = useContactsStore((s) => s.activeId);
	const contact = useContactsStore((s) => (s.activeId ? s.byId[s.activeId] : null));
	const clearUnread = useContactsStore((s) => s.clearUnread);
	const setActive = useContactsStore((s) => s.setActive);

	const messages = useMessagesStore((s) => (activeId ? s.byContact[activeId] || EMPTY_MESSAGES : EMPTY_MESSAGES));
	const loadMessages = useMessagesStore((s) => s.load);

	const tagsOrder = useTagsStore((s) => s.order);
	const tagsById = useTagsStore((s) => s.byId);
	const attachTagLocal = useContactsStore((s) => s.attachTag);
	const detachTagLocal = useContactsStore((s) => s.detachTag);

	const wsManager = useWSStore((s) => s.manager);

	const [replyTo, setReplyTo] = React.useState<Message | null>(null);
	const [typing, setTyping] = React.useState(false);
	const [showMenu, setShowMenu] = React.useState(false);
	const [showGroupInfo, setShowGroupInfo] = React.useState(false);
	const [showContactInfo, setShowContactInfo] = React.useState(false);
	const scrollRef = React.useRef<HTMLDivElement>(null);

	// Load messages saat contact berubah
	React.useEffect(() => {
		if (!activeId) return;
		void loadMessages(activeId);
		setReplyTo(null);
		setShowMenu(false);
		// Auto mark all as read setelah load
		void contactsApi.markAllRead(activeId).then(() => clearUnread(activeId));
	}, [activeId, loadMessages, clearUnread]);

	// Auto-scroll ke bawah saat messages berubah
	React.useEffect(() => {
		const el = scrollRef.current;
		if (el) el.scrollTop = el.scrollHeight;
	}, [messages.length, activeId]);

	// Subscribe chat_presence untuk active contact
	React.useEffect(() => {
		if (!wsManager || !contact) {
			setTyping(false);
			return;
		}
		const unsub = wsManager.on('chat_presence', (ev) => {
			if (ev.type !== 'chat_presence') return;
			if (ev.data.jid !== contact.jid) return;
			setTyping(ev.data.state === 'composing');
		});
		return unsub;
	}, [wsManager, contact]);

	// ESC menutup chat aktif (parity dengan WA Web). Skip kalau fokus ada di
	// input/textarea/contentEditable supaya draft pesan / search query tidak
	// hilang accidentally.
	React.useEffect(() => {
		if (!activeId) return;
		function onKey(e: KeyboardEvent) {
			if (e.key !== 'Escape') return;
			const tgt = e.target as HTMLElement | null;
			if (!tgt) return;
			const tag = tgt.tagName;
			if (tag === 'INPUT' || tag === 'TEXTAREA' || tgt.isContentEditable) return;
			setActive(null);
		}
		window.addEventListener('keydown', onKey);
		return () => window.removeEventListener('keydown', onKey);
	}, [activeId, setActive]);

	if (!contact) {
		return (
			<div className="flex h-full flex-1 flex-col items-center justify-center bg-wa-panel">
				<div className="text-center text-wa-subtext">
					<MessageSquare className="mx-auto h-16 w-16 opacity-50" />
					<p className="mt-4 text-sm">Pilih kontak untuk mulai chat</p>
				</div>
			</div>
		);
	}

	const display = contact.name?.trim() || contact.push_name?.trim() || contact.phone || jidToPhone(contact.jid);

	const isMineAssignment = !!me && contact.assigned_agent_id === me.id;
	const isUnassigned = !contact.assigned_agent_id;
	const isNewsletter = contact.is_newsletter;

	async function claim() {
		if (!contact) return;
		try {
			await contactsApi.claim(contact.id);
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function release() {
		if (!contact) return;
		try {
			await contactsApi.release(contact.id);
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function toggleTag(tagId: string) {
		if (!contact) return;
		const has = (contact.tags ?? []).some((t) => t.id === tagId);
		try {
			if (has) {
				await contactsApi.detachTag(contact.id, tagId);
				// Sinkron store lokal supaya tag pills & checkmark di menu langsung update.
				// Berlaku sama untuk DM maupun group — endpoint backend agnostic terhadap
				// contact type (UUID contact_id dipakai sebagai FK di contact_tags).
				detachTagLocal(contact.id, tagId);
			} else {
				await contactsApi.attachTag(contact.id, tagId);
				const tag = tagsById[tagId];
				if (tag) attachTagLocal(contact.id, tag);
			}
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function togglePin() {
		if (!contact) return;
		try {
			await contactsApi.pin(contact.id, !contact.is_pinned);
			setShowMenu(false);
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function toggleMute() {
		if (!contact) return;
		try {
			// Toggle: muted → unmute; unmuted → mute forever (WA app default 8h picker tidak ada → MVP: forever).
			if (contact.mute_until) {
				await contactsApi.mute(contact.id, null, false);
			} else {
				await contactsApi.mute(contact.id, null, true);
			}
			setShowMenu(false);
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function toggleArchive() {
		if (!contact) return;
		try {
			await contactsApi.archive(contact.id, !contact.is_archived);
			setShowMenu(false);
		} catch (e) {
			alert((e as Error).message);
		}
	}

	return (
		<div className="relative flex h-full flex-1 flex-col bg-wa-panel">
			{/* Header */}
			<div className="flex items-center gap-3 border-b border-wa-divider bg-white px-4 py-3 shadow-sm">
				<Avatar src={contact.avatar_url} name={display} isGroup={contact.is_group || isNewsletter} size={40} />
				<button
					onClick={() => {
						if (contact.is_group) setShowGroupInfo(true);
						else if (!isNewsletter) setShowContactInfo(true);
					}}
					className={'min-w-0 flex-1 text-left ' + (contact.is_group || !isNewsletter ? 'cursor-pointer hover:opacity-80' : 'cursor-default')}
					disabled={isNewsletter}
				>
					<div className="truncate text-sm font-medium text-wa-text">{display}</div>
					<div className="truncate text-xs text-wa-subtext">{typing ? 'mengetik...' : isNewsletter ? 'Channel' + (contact.newsletter_subscribers != null ? ' · ' + contact.newsletter_subscribers.toLocaleString('id-ID') + ' subscriber' : '') : contact.is_group ? 'Klik untuk lihat info group' : contact.last_seen_at ? 'last seen ' + formatRelative(contact.last_seen_at) : jidToPhone(contact.jid)}</div>
				</button>

				<div className="flex items-center gap-2">
					{isNewsletter ? null : isUnassigned ? (
						<Button size="sm" onClick={claim} className="gap-1">
							<UserCheck className="h-4 w-4" /> Claim
						</Button>
					) : isMineAssignment ? (
						<Button size="sm" variant="secondary" onClick={release} className="gap-1">
							<UserMinus className="h-4 w-4" /> Release
						</Button>
					) : (
						<Badge className="bg-yellow-100 text-yellow-800 border-yellow-200">Dipegang agent lain</Badge>
					)}

					<div className="relative">
						<button onClick={() => setShowMenu((v) => !v)} className="rounded p-2 text-wa-subtext hover:bg-wa-divider">
							<MoreVertical className="h-5 w-5" />
						</button>
						{showMenu && (
							<div className="absolute right-0 top-full z-10 mt-1 w-64 rounded-md border border-wa-divider bg-white p-2 shadow-lg">
								{/* Chat actions */}
								<button onClick={togglePin} className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel">
									{contact.is_pinned ? <PinOff className="h-4 w-4" /> : <Pin className="h-4 w-4" />}
									{contact.is_pinned ? 'Unpin chat' : 'Pin chat'}
								</button>
								<button onClick={toggleMute} className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel">
									{contact.mute_until ? <Bell className="h-4 w-4" /> : <BellOff className="h-4 w-4" />}
									{contact.mute_until ? 'Unmute notifications' : 'Mute notifications'}
								</button>
								<button onClick={toggleArchive} className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel">
									{contact.is_archived ? <ArchiveRestore className="h-4 w-4" /> : <Archive className="h-4 w-4" />}
									{contact.is_archived ? 'Unarchive chat' : 'Archive chat'}
								</button>
								<div className="my-1 border-t border-wa-divider" />
								<div className="mb-1 px-2 text-xs font-medium text-wa-subtext">
									<TagIcon className="mr-1 inline h-3 w-3" />
									Tags
								</div>
								{tagsOrder.length === 0 && <div className="px-2 py-2 text-xs text-wa-subtext">Belum ada tag. Buat di /admin.</div>}
								{tagsOrder.map((id) => {
									const t = tagsById[id];
									const has = (contact.tags ?? []).some((x) => x.id === t.id);
									return (
										<button key={t.id} onClick={() => void toggleTag(t.id)} className="flex w-full items-center justify-between rounded px-2 py-1.5 text-sm hover:bg-wa-panel">
											<span
												className="rounded-full border px-2 py-0.5 text-xs"
												style={{
													color: t.color,
													borderColor: t.color + '55',
													backgroundColor: t.color + '11',
												}}
											>
												{t.name}
											</span>
											{has && <span className="text-wa-accent">✓</span>}
										</button>
									);
								})}
							</div>
						)}
					</div>
				</div>
			</div>

			{/* Tag pills row */}
			{(contact.tags?.length ?? 0) > 0 && (
				<div className="border-b border-wa-divider bg-white px-4 py-1.5">
					<TagPills tags={contact.tags ?? []} max={20} />
				</div>
			)}

			{/* Messages area */}
			<div ref={scrollRef} className="flex-1 space-y-2 overflow-y-auto bg-wa-panel px-4 py-4">
				{messages.length === 0 ? (
					<div className="flex h-full items-center justify-center text-sm text-wa-subtext">Belum ada pesan.</div>
				) : (
					messages.map((m) => (
						<div key={m.id} onDoubleClick={() => setReplyTo(m)} title="Double-click untuk reply" className="cursor-pointer">
							<MessageBubble message={m} showSender={contact.is_group && !m.is_from_me} senderName={m.participant_pushname?.trim() || (m.participant_jid ? jidToPhone(m.participant_jid) : undefined)} />
						</div>
					))
				)}
				{typing && <TypingIndicator />}
			</div>

			{/* Input */}
			{isNewsletter ? (
				<div className="border-t border-wa-divider bg-wa-panel px-4 py-3 text-center text-xs text-wa-subtext">Channel ini bersifat hanya-baca. Anda tidak bisa mengirim pesan ke sini.</div>
			) : !canReply(me?.role, contact.assigned_agent_id, me?.id) ? (
				<div className="border-t border-wa-divider bg-wa-panel px-4 py-3 text-center text-xs text-wa-subtext">
					{isReadOnlyRole(me?.role)
						? 'Peran Anda hanya boleh membaca chat.'
						: contact.assigned_agent_id
							? 'Chat ini dipegang agen lain. Minta lead untuk menugaskan ulang bila perlu.'
							: 'Ambil alih chat ini dulu untuk membalas.'}
				</div>
			) : (
				<MessageInput contactId={contact.id} replyTo={replyTo} onClearReply={() => setReplyTo(null)} />
			)}

			{/* Group info slide-over */}
			{contact.is_group && <GroupInfoPanel contact={contact} open={showGroupInfo} onClose={() => setShowGroupInfo(false)} />}

			{/* Contact info slide-over (DM saja, di luar group/channel) */}
			{!contact.is_group && !isNewsletter && <ContactInfoPanel contact={contact} open={showContactInfo} onClose={() => setShowContactInfo(false)} />}
		</div>
	);
}
