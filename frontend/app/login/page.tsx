'use client';

import { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { MessageSquare, Loader2 } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { useAuthStore } from '@/stores/auth';

export default function LoginPage() {
  const router = useRouter();
  const { token, login, loading, error } = useAuthStore();

  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');

  // Sudah login → langsung ke /chat
  useEffect(() => {
    if (token) router.replace('/chat');
  }, [token, router]);

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    const ok = await login(username.trim(), password);
    if (ok) router.replace('/chat');
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-gradient-to-br from-wa-panel to-white p-4">
      <div className="w-full max-w-md rounded-xl bg-white p-8 shadow-md animate-fade-in">
        <div className="mb-6 flex items-center gap-3">
          <div className="grid h-12 w-12 place-items-center rounded-full bg-wa-accent text-white">
            <MessageSquare className="h-6 w-6" />
          </div>
          <div>
            <h1 className="text-xl font-semibold text-wa-text">WA Team Chat</h1>
            <p className="text-sm text-wa-subtext">Login untuk masuk ke inbox tim</p>
          </div>
        </div>

        <form onSubmit={onSubmit} className="space-y-4">
          <div>
            <label className="mb-1 block text-sm font-medium text-wa-text">Username</label>
            <Input
              autoFocus
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="admin"
              required
              autoComplete="username"
            />
          </div>
          <div>
            <label className="mb-1 block text-sm font-medium text-wa-text">Password</label>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="•••••••"
              required
              autoComplete="current-password"
            />
          </div>

          {error && (
            <div className="rounded-md bg-red-50 px-3 py-2 text-sm text-red-700 border border-red-200">
              {error}
            </div>
          )}

          <Button type="submit" disabled={loading} className="w-full" size="lg">
            {loading ? (
              <>
                <Loader2 className="h-4 w-4 animate-spin" />
                Masuk...
              </>
            ) : (
              'Masuk'
            )}
          </Button>
        </form>

        <p className="mt-6 text-center text-xs text-wa-subtext">
          Default kredensial dev: <span className="font-mono">admin / admin123</span>
        </p>
      </div>
    </div>
  );
}
