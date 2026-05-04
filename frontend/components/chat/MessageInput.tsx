'use client';

import * as React from 'react';
import { Paperclip, Send, Slash, X } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { contacts as contactsApi } from '@/lib/api';
import { useAuthStore } from '@/stores/auth';
import { useContactsStore } from '@/stores/contacts';
import { useTemplatesStore } from '@/stores/templates';
import { jidToPhone } from '@/lib/utils';
import type { Message, MessageTemplate } from '@/types/api';

export interface MessageInputProps {
	contactId: string;
	replyTo: Message | null;
	onClearReply: () => void;
}

// applyTemplate substitusi placeholder supaya agent tidak perlu edit manual.
// Supported: {name}, {phone}, {agent}, {agent_first}.
function applyTemplate(body: string, ctx: { name?: string; phone?: string; agent?: string }): string {
	return body
		.replace(/\{name\}/gi, ctx.name || '')
		.replace(/\{phone\}/gi, ctx.phone || '')
		.replace(/\{agent_first\}/gi, (ctx.agent || '').split(' ')[0] || '')
		.replace(/\{agent\}/gi, ctx.agent || '');
}

export function MessageInput({ contactId, replyTo, onClearReply }: MessageInputProps) {
	const [text, setText] = React.useState('');
	const [sending, setSending] = React.useState(false);
	const [composing, setComposing] = React.useState(false);
	const fileRef = React.useRef<HTMLInputElement>(null);
	const textRef = React.useRef<HTMLTextAreaElement>(null);
	const composeTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);

	const contact = useContactsStore((s) => s.byId[contactId]);
	const me = useAuthStore((s) => s.user);
	const templateItems = useTemplatesStore((s) => s.items);
	const loadTemplates = useTemplatesStore((s) => s.load);
	const matchTemplates = useTemplatesStore((s) => s.match);
	const templatesLoaded = useTemplatesStore((s) => s.loaded);

	// Load templates sekali saat komponen pertama kali dipakai.
	React.useEffect(() => {
		if (!templatesLoaded) void loadTemplates();
	}, [templatesLoaded, loadTemplates]);

	// Deteksi trigger "/xxx" di awal text → tampilkan suggestions.
	// Hanya aktif kalau pattern dari awal atau setelah spasi/newline.
	const slashMatch = React.useMemo(() => {
		const m = text.match(/(^|\s)\/([\w-]*)$/);
		return m ? m[2] : null;
	}, [text]);
	const suggestions = React.useMemo<MessageTemplate[]>(() => {
		if (slashMatch === null) return [];
		return matchTemplates(slashMatch);
	}, [slashMatch, matchTemplates, templateItems]);
	const [activeSugIdx, setActiveSugIdx] = React.useState(0);
	React.useEffect(() => {
		setActiveSugIdx(0);
	}, [slashMatch]);

	function insertTemplate(t: MessageTemplate) {
		const ctx = {
			name: contact?.name || contact?.push_name || (contact ? jidToPhone(contact.jid) : ''),
			phone: contact?.phone || undefined,
			agent: me?.full_name || '',
		};
		const body = applyTemplate(t.body, ctx);
		// Replace the trailing /<shortcut> token dengan body template.
		const next = text.replace(/(^|\s)\/([\w-]*)$/, (_, pre) => pre + body);
		setText(next);
		// Focus kembali ke textarea.
		setTimeout(() => textRef.current?.focus(), 0);
	}

	// Reset saat pindah contact
	React.useEffect(() => {
		setText('');
	}, [contactId]);

	// Typing indicator (debounce keystroke ke composing=true, idle 3s -> paused)
	function maybeStartTyping() {
		if (!composing) {
			setComposing(true);
			void contactsApi.typing(contactId, true);
		}
		if (composeTimer.current) clearTimeout(composeTimer.current);
		composeTimer.current = setTimeout(() => {
			setComposing(false);
			void contactsApi.typing(contactId, false);
		}, 3000);
	}

	React.useEffect(() => {
		return () => {
			if (composeTimer.current) clearTimeout(composeTimer.current);
			if (composing) void contactsApi.typing(contactId, false);
		};
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [contactId]);

	async function send() {
		const trimmed = text.trim();
		if (!trimmed || sending) return;
		setSending(true);
		try {
			await contactsApi.sendText(contactId, trimmed, replyTo?.id);
			setText('');
			onClearReply();
		} catch (e) {
			alert('Gagal kirim: ' + (e as Error).message);
		} finally {
			setSending(false);
		}
	}

	async function onPickFile(e: React.ChangeEvent<HTMLInputElement>) {
		const file = e.target.files?.[0];
		if (!file) return;
		setSending(true);
		try {
			await contactsApi.sendMedia(contactId, file, text.trim() || undefined, replyTo?.id);
			setText('');
			onClearReply();
		} catch (err) {
			alert('Gagal kirim media: ' + (err as Error).message);
		} finally {
			setSending(false);
			if (fileRef.current) fileRef.current.value = '';
		}
	}

	function onKeyDown(e: React.KeyboardEvent<HTMLTextAreaElement>) {
		// Template suggestion navigation — prioritas lebih tinggi dari Enter→send.
		if (suggestions.length > 0) {
			if (e.key === 'ArrowDown') {
				e.preventDefault();
				setActiveSugIdx((i) => (i + 1) % suggestions.length);
				return;
			}
			if (e.key === 'ArrowUp') {
				e.preventDefault();
				setActiveSugIdx((i) => (i - 1 + suggestions.length) % suggestions.length);
				return;
			}
			if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
				e.preventDefault();
				insertTemplate(suggestions[activeSugIdx]);
				return;
			}
			if (e.key === 'Escape') {
				e.preventDefault();
				setText(text.replace(/(^|\s)\/([\w-]*)$/, (_, pre) => pre));
				return;
			}
		}
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			void send();
		}
	}

	return (
		<div className="relative border-t border-wa-divider bg-wa-panel">
			{suggestions.length > 0 && (
				<div className="absolute bottom-full left-2 right-2 mb-1 max-h-60 overflow-y-auto rounded-md border border-wa-divider bg-white shadow-lg">
					<div className="flex items-center gap-1.5 border-b border-wa-divider/60 px-3 py-1.5 text-[11px] font-medium uppercase tracking-wide text-wa-subtext">
						<Slash className="h-3 w-3" /> Template pesan · Tab/Enter untuk pakai · ESC batal
					</div>
					{suggestions.map((t, i) => (
						<button
							key={t.id}
							onMouseDown={(e) => {
								e.preventDefault();
								insertTemplate(t);
							}}
							className={'flex w-full flex-col gap-0.5 px-3 py-2 text-left transition ' + (i === activeSugIdx ? 'bg-wa-accent/10' : 'hover:bg-wa-panel')}
						>
							<div className="flex items-center gap-2">
								<span className="rounded-full bg-wa-accent/10 px-1.5 py-0.5 font-mono text-[11px] text-wa-accent">/{t.shortcut}</span>
								<span className="truncate text-sm font-medium text-wa-text">{t.title}</span>
								{t.owner_id === null && <span className="rounded-full bg-emerald-50 px-1.5 py-0.5 text-[10px] text-emerald-700">Team</span>}
							</div>
							<div className="line-clamp-2 text-xs text-wa-subtext">{t.body}</div>
						</button>
					))}
				</div>
			)}
			{replyTo && (
				<div className="flex items-start gap-2 border-b border-wa-divider bg-white px-4 py-2">
					<div className="flex-1 rounded border-l-2 border-wa-accent bg-black/5 px-2 py-1">
						<div className="text-xs font-medium text-wa-accent">Reply ke {replyTo.is_from_me ? 'Anda' : 'mereka'}</div>
						<div className="line-clamp-2 text-xs text-wa-subtext">{replyTo.content || '[' + replyTo.message_type + ']'}</div>
					</div>
					<button onClick={onClearReply} className="rounded p-1 text-wa-subtext hover:bg-wa-divider" title="Batal reply">
						<X className="h-4 w-4" />
					</button>
				</div>
			)}

			<div className="flex items-end gap-2 px-3 py-2">
				<button onClick={() => fileRef.current?.click()} className="rounded p-2 text-wa-subtext hover:bg-wa-divider" title="Lampirkan file" disabled={sending}>
					<Paperclip className="h-5 w-5" />
				</button>
				<input ref={fileRef} type="file" accept="image/*,video/*,audio/*,application/pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.zip,.txt" className="hidden" onChange={onPickFile} />

				<textarea
					ref={textRef}
					value={text}
					onChange={(e) => {
						setText(e.target.value);
						maybeStartTyping();
					}}
					onKeyDown={onKeyDown}
					placeholder="Ketik pesan... (gunakan /shortcut untuk template)"
					rows={1}
					className="max-h-32 min-h-[40px] flex-1 resize-none rounded-lg border border-wa-divider bg-white px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-wa-accent/40"
					disabled={sending}
				/>

				<Button onClick={send} disabled={!text.trim() || sending} size="md">
					<Send className="h-4 w-4" />
				</Button>
			</div>
		</div>
	);
}
