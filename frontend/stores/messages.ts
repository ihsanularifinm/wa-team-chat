'use client';

import { create } from 'zustand';

import { contacts as contactsApi } from '@/lib/api';
import type { DeliveryStatus, Message, MessageReaction } from '@/types/api';

interface MessagesState {
	byContact: Record<string, Message[]>;
	loading: Record<string, boolean>;
	error: Record<string, string | null>;

	load: (contactId: string) => Promise<void>;
	append: (msg: Message) => void;
	patchByIds: (ids: string[], partial: Partial<Message>) => void;
	markReadByIds: (contactId: string, agentId: string, ids: string[]) => void;
	updateDelivery: (ids: string[], status: DeliveryStatus, ts: string) => void;
	patchByWAID: (waId: string, partial: Partial<Message>) => void;
	applyReaction: (messageId: string, reactorJid: string, emoji: string, isFromMe: boolean, reactionId?: string, reactedAt?: string) => void;
}

export const useMessagesStore = create<MessagesState>((set, get) => ({
	byContact: {},
	loading: {},
	error: {},

	load: async (contactId) => {
		set((s) => ({ loading: { ...s.loading, [contactId]: true } }));
		try {
			const res = await contactsApi.messages(contactId, 50, 0);
			// Backend mengirim DESC (terbaru dulu); UI render bottom-up jadi reverse.
			const list = [...res.items].reverse();
			set((s) => ({
				byContact: { ...s.byContact, [contactId]: list },
				loading: { ...s.loading, [contactId]: false },
				error: { ...s.error, [contactId]: null },
			}));
		} catch (e) {
			set((s) => ({
				loading: { ...s.loading, [contactId]: false },
				error: { ...s.error, [contactId]: (e as Error).message },
			}));
		}
	},

	append: (msg) => {
		const { byContact } = get();
		const list = byContact[msg.contact_id] || [];
		// Dedup by ID
		if (list.some((m) => m.id === msg.id)) return;
		set({ byContact: { ...byContact, [msg.contact_id]: [...list, msg] } });
	},

	patchByIds: (ids, partial) => {
		const { byContact } = get();
		const idSet = new Set(ids);
		const next: Record<string, Message[]> = {};
		let changed = false;
		for (const [cid, list] of Object.entries(byContact)) {
			let listChanged = false;
			const newList = list.map((m) => {
				if (idSet.has(m.id)) {
					listChanged = true;
					return { ...m, ...partial };
				}
				return m;
			});
			next[cid] = listChanged ? newList : list;
			if (listChanged) changed = true;
		}
		if (changed) set({ byContact: next });
	},

	markReadByIds: (contactId, agentId, ids) => {
		const { byContact } = get();
		const list = byContact[contactId];
		if (!list) return;
		const idSet = new Set(ids);
		const newList = list.map((m) => {
			if (!idSet.has(m.id)) return m;
			if (m.read_by.includes(agentId)) return m;
			return { ...m, read_by: [...m.read_by, agentId] };
		});
		set({ byContact: { ...byContact, [contactId]: newList } });
	},

	applyReaction: (messageId, reactorJid, emoji, isFromMe, reactionId, reactedAt) => {
		const { byContact } = get();
		const next: Record<string, Message[]> = {};
		let changed = false;
		const stamp = reactedAt || new Date().toISOString();
		for (const [cid, list] of Object.entries(byContact)) {
			let listChanged = false;
			const newList = list.map((m) => {
				if (m.id !== messageId) return m;
				listChanged = true;
				const existing = (m.reactions ?? []).filter((r) => r.reactor_jid !== reactorJid);
				if (emoji === '') {
					// delete reaksi
					return { ...m, reactions: existing };
				}
				const rec: MessageReaction = {
					id: reactionId ?? 'local-' + messageId + '-' + reactorJid,
					message_id: messageId,
					reactor_jid: reactorJid,
					is_from_me: isFromMe,
					emoji,
					reacted_at: stamp,
				};
				return { ...m, reactions: [...existing, rec] };
			});
			next[cid] = listChanged ? newList : list;
			if (listChanged) changed = true;
		}
		if (changed) set({ byContact: next });
	},

	patchByWAID: (waId, partial) => {
		const { byContact } = get();
		const next: Record<string, Message[]> = {};
		let changed = false;
		for (const [cid, list] of Object.entries(byContact)) {
			let listChanged = false;
			const newList = list.map((m) => {
				if (m.wa_message_id !== waId) return m;
				listChanged = true;
				return { ...m, ...partial };
			});
			next[cid] = listChanged ? newList : list;
			if (listChanged) changed = true;
		}
		if (changed) set({ byContact: next });
	},

	updateDelivery: (ids, status, ts) => {
		const { byContact } = get();
		const idSet = new Set(ids);
		const next: Record<string, Message[]> = {};
		let changed = false;
		for (const [cid, list] of Object.entries(byContact)) {
			let listChanged = false;
			const newList = list.map((m) => {
				if (!idSet.has(m.id)) return m;
				listChanged = true;
				const patch: Partial<Message> = { delivery_status: status };
				if (status === 'delivered' && !m.delivered_at) patch.delivered_at = ts;
				if (status === 'read' && !m.read_at) patch.read_at = ts;
				return { ...m, ...patch };
			});
			next[cid] = listChanged ? newList : list;
			if (listChanged) changed = true;
		}
		if (changed) set({ byContact: next });
	},
}));
