'use client';

import { create } from 'zustand';

import { contacts as contactsApi, newsletters as newslettersApi, type ListContactsParams } from '@/lib/api';
import type { Contact, Tag } from '@/types/api';

type Filter = 'all' | 'mine' | 'unassigned' | 'newsletters';

// Pastikan field array tidak pernah null. Backend lama / event WS lawas
// kadang kirim `tags: null`; normalisasi di sini supaya komponen aman pakai
// `.length` / `.map`.
function normalize(c: Contact): Contact {
	return { ...c, tags: c.tags ?? [] };
}

interface ContactsState {
	byId: Record<string, Contact>;
	order: string[]; // urutan ID sesuai server (last_seen DESC)
	total: number;
	loading: boolean;
	error: string | null;

	// UI state untuk filter sidebar
	filter: Filter;
	search: string;
	tagFilter: string[]; // nama tag

	// Active selected contact (chat panel)
	activeId: string | null;

	// Actions
	load: (params?: Partial<ListContactsParams>) => Promise<void>;
	setFilter: (f: Filter) => void;
	setSearch: (s: string) => void;
	setTagFilter: (t: string[]) => void;
	setActive: (id: string | null) => void;

	upsert: (c: Contact) => void;
	patch: (id: string, partial: Partial<Contact>) => void;
	patchByJID: (jid: string, partial: Partial<Contact>) => void;
	findIdByJID: (jid: string) => string | null;
	attachTag: (contactId: string, tag: Tag) => void;
	detachTag: (contactId: string, tagId: string) => void;
	bumpUnread: (contactId: string) => void;
	clearUnread: (contactId: string) => void;
}

export const useContactsStore = create<ContactsState>((set, get) => ({
	byId: {},
	order: [],
	total: 0,
	loading: false,
	error: null,

	filter: 'all',
	search: '',
	tagFilter: [],
	activeId: null,

	load: async (params) => {
		const state = get();
		set({ loading: true, error: null });
		try {
			// Filter 'newsletters' pakai endpoint terpisah karena backend
			// /api/contacts default-nya exclude is_newsletter=true.
			if (state.filter === 'newsletters') {
				const res = await newslettersApi.list();
				const byId: Record<string, Contact> = {};
				const order: string[] = [];
				for (const c of res.items) {
					byId[c.id] = normalize(c);
					order.push(c.id);
				}
				set({ byId, order, total: res.items.length, loading: false });
				return;
			}
			const merged: ListContactsParams = {
				filter: state.filter,
				q: state.search || undefined,
				tags: state.tagFilter.length > 0 ? state.tagFilter : undefined,
				limit: 100,
				offset: 0,
				...params,
			};
			const res = await contactsApi.list(merged);
			const byId: Record<string, Contact> = {};
			const order: string[] = [];
			for (const c of res.items) {
				byId[c.id] = normalize(c);
				order.push(c.id);
			}
			set({ byId, order, total: res.total ?? res.items.length, loading: false });
		} catch (e) {
			set({ loading: false, error: (e as Error).message });
		}
	},

	setFilter: (filter) => {
		set({ filter });
		void get().load();
	},
	setSearch: (search) => {
		set({ search });
		// Caller di-debounce di komponen
	},
	setTagFilter: (tagFilter) => {
		set({ tagFilter });
		void get().load();
	},
	setActive: (activeId) => set({ activeId }),

	upsert: (c) => {
		const { byId, order } = get();
		const incoming = normalize(c);
		const next = { ...byId, [c.id]: { ...byId[c.id], ...incoming } };
		let nextOrder = order;
		if (!byId[c.id]) {
			nextOrder = [c.id, ...order];
		} else {
			// Pindahkan ke depan kalau aktivitas baru
			nextOrder = [c.id, ...order.filter((id) => id !== c.id)];
		}
		set({ byId: next, order: nextOrder });
	},

	patch: (id, partial) => {
		const { byId } = get();
		if (!byId[id]) return;
		set({ byId: { ...byId, [id]: { ...byId[id], ...partial } } });
	},

	patchByJID: (jid, partial) => {
		const { byId } = get();
		const id = Object.keys(byId).find((k) => byId[k].jid === jid);
		if (!id) return;
		set({ byId: { ...byId, [id]: { ...byId[id], ...partial } } });
	},

	findIdByJID: (jid) => {
		const { byId } = get();
		return Object.keys(byId).find((k) => byId[k].jid === jid) ?? null;
	},

	attachTag: (contactId, tag) => {
		const { byId } = get();
		const c = byId[contactId];
		if (!c) return;
		const cur = c.tags ?? [];
		if (cur.some((t) => t.id === tag.id)) return;
		set({ byId: { ...byId, [contactId]: { ...c, tags: [...cur, tag] } } });
	},

	detachTag: (contactId, tagId) => {
		const { byId } = get();
		const c = byId[contactId];
		if (!c) return;
		const cur = c.tags ?? [];
		set({
			byId: { ...byId, [contactId]: { ...c, tags: cur.filter((t) => t.id !== tagId) } },
		});
	},

	bumpUnread: (contactId) => {
		const { byId, activeId } = get();
		const c = byId[contactId];
		if (!c) return;
		// Kalau contact sedang aktif, tidak perlu naikkan badge.
		if (activeId === contactId) return;
		set({
			byId: {
				...byId,
				[contactId]: { ...c, unread_count_for_me: (c.unread_count_for_me || 0) + 1 },
			},
		});
	},

	clearUnread: (contactId) => {
		const { byId } = get();
		const c = byId[contactId];
		if (!c || c.unread_count_for_me === 0) return;
		set({ byId: { ...byId, [contactId]: { ...c, unread_count_for_me: 0 } } });
	},
}));
