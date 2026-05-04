'use client';

import { create } from 'zustand';

import { templates as templatesApi } from '@/lib/api';
import type { MessageTemplate } from '@/types/api';

interface TemplatesState {
	items: MessageTemplate[];
	loading: boolean;
	error: string | null;
	loaded: boolean;

	load: () => Promise<void>;
	upsert: (t: MessageTemplate) => void;
	remove: (id: string) => void;
	// Fuzzy match shortcut query (tanpa leading "/"); return list suggestions.
	match: (q: string) => MessageTemplate[];
}

export const useTemplatesStore = create<TemplatesState>((set, get) => ({
	items: [],
	loading: false,
	error: null,
	loaded: false,

	load: async () => {
		set({ loading: true, error: null });
		try {
			const res = await templatesApi.list();
			set({ items: res.items ?? [], loading: false, loaded: true });
		} catch (e) {
			set({ loading: false, error: (e as Error).message });
		}
	},

	upsert: (t) => {
		const items = get().items;
		const idx = items.findIndex((x) => x.id === t.id);
		if (idx === -1) set({ items: [t, ...items] });
		else {
			const next = [...items];
			next[idx] = t;
			set({ items: next });
		}
	},

	remove: (id) => set({ items: get().items.filter((t) => t.id !== id) }),

	match: (q) => {
		const ql = q.toLowerCase();
		if (!ql) return get().items.slice(0, 8);
		return get()
			.items.filter((t) => t.shortcut.toLowerCase().startsWith(ql) || t.title.toLowerCase().includes(ql))
			.slice(0, 8);
	},
}));
