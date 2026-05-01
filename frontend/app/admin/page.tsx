'use client';

import * as React from 'react';
import { useRouter } from 'next/navigation';
import { ArrowLeft } from 'lucide-react';

import { QRPanel } from '@/components/admin/QRPanel';
import { TagManager } from '@/components/admin/TagManager';
import { Button } from '@/components/ui/Button';
import { useAuthStore } from '@/stores/auth';
import { useWSStore } from '@/stores/ws';

export default function AdminPage() {
  const router = useRouter();
  const token = useAuthStore((s) => s.token);
  const user = useAuthStore((s) => s.user);
  const wsConnect = useWSStore((s) => s.connect);
  const wsDisconnect = useWSStore((s) => s.disconnect);

  // Auth + role guard
  React.useEffect(() => {
    if (!token) {
      router.replace('/login');
      return;
    }
    if (user && user.role !== 'admin') {
      router.replace('/chat');
    }
  }, [token, user, router]);

  // Reuse WS untuk QR events
  React.useEffect(() => {
    if (!token) return;
    wsConnect(token);
    return () => {
      // Jangan disconnect WS waktu pindah ke /chat lagi.
      // Tapi kalau leave admin to login, /chat akan reuse.
      wsDisconnect();
    };
  }, [token, wsConnect, wsDisconnect]);

  if (!token || (user && user.role !== 'admin')) return null;

  return (
    <div className="min-h-screen bg-wa-panel">
      <div className="mx-auto max-w-4xl px-6 py-8">
        <div className="mb-6 flex items-center gap-3">
          <Button variant="ghost" size="sm" onClick={() => router.push('/chat')}>
            <ArrowLeft className="h-4 w-4" />
            Kembali ke chat
          </Button>
          <h1 className="text-xl font-semibold text-wa-text">Admin Panel</h1>
        </div>

        <div className="grid gap-6 md:grid-cols-2">
          <QRPanel />
          <TagManager />
        </div>
      </div>
    </div>
  );
}
