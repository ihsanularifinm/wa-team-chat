'use client';

import { create } from 'zustand';
import { persist, createJSONStorage } from 'zustand/middleware';

import { auth as authApi, ApiError, setApiToken } from '@/lib/api';
import type { User } from '@/types/api';

interface AuthState {
  token: string | null;
  expiresAt: string | null;
  user: User | null;
  loading: boolean;
  error: string | null;

  login: (username: string, password: string) => Promise<boolean>;
  logout: () => void;
  hydrate: () => Promise<void>;
}

export const useAuthStore = create<AuthState>()(
  persist(
    (set, get) => ({
      token: null,
      expiresAt: null,
      user: null,
      loading: false,
      error: null,

      login: async (username, password) => {
        set({ loading: true, error: null });
        try {
          const res = await authApi.login(username, password);
          setApiToken(res.token);
          set({
            token: res.token,
            expiresAt: res.expires_at,
            user: res.user,
            loading: false,
            error: null,
          });
          return true;
        } catch (e) {
          const msg = e instanceof ApiError ? e.message : 'login gagal';
          set({ loading: false, error: msg });
          return false;
        }
      },

      logout: () => {
        setApiToken(null);
        set({ token: null, expiresAt: null, user: null, error: null });
      },

      hydrate: async () => {
        const tok = get().token;
        if (!tok) return;
        setApiToken(tok);
        // Verify token still valid; clear kalau expired/invalid.
        try {
          const me = await authApi.me();
          set({ user: me });
        } catch {
          setApiToken(null);
          set({ token: null, expiresAt: null, user: null });
        }
      },
    }),
    {
      name: 'wa-team-chat:auth',
      storage: createJSONStorage(() => localStorage),
      partialize: (s) => ({ token: s.token, expiresAt: s.expiresAt, user: s.user }),
      onRehydrateStorage: () => (state) => {
        if (state?.token) setApiToken(state.token);
      },
    },
  ),
);
