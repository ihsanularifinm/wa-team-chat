'use client';

import { create } from 'zustand';

import { tags as tagsApi } from '@/lib/api';
import type { Tag } from '@/types/api';

interface TagsState {
  byId: Record<string, Tag>;
  order: string[];
  loading: boolean;
  error: string | null;

  load: () => Promise<void>;
  upsert: (tag: Tag) => void;
  remove: (id: string) => void;
}

export const useTagsStore = create<TagsState>((set, get) => ({
  byId: {},
  order: [],
  loading: false,
  error: null,

  load: async () => {
    set({ loading: true, error: null });
    try {
      const res = await tagsApi.list();
      const byId: Record<string, Tag> = {};
      const order: string[] = [];
      for (const t of res.items) {
        byId[t.id] = t;
        order.push(t.id);
      }
      set({ byId, order, loading: false });
    } catch (e) {
      set({ loading: false, error: (e as Error).message });
    }
  },

  upsert: (tag) => {
    const { byId, order } = get();
    const exists = !!byId[tag.id];
    set({
      byId: { ...byId, [tag.id]: tag },
      order: exists ? order : [...order, tag.id],
    });
  },

  remove: (id) => {
    const { byId, order } = get();
    if (!byId[id]) return;
    const next = { ...byId };
    delete next[id];
    set({ byId: next, order: order.filter((x) => x !== id) });
  },
}));
