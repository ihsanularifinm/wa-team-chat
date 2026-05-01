'use client';

import * as React from 'react';
import { useRouter } from 'next/navigation';

import { ChatPanel } from '@/components/chat/ChatPanel';
import { Sidebar } from '@/components/chat/Sidebar';
import { useAuthStore } from '@/stores/auth';
import { useContactsStore } from '@/stores/contacts';
import { useTagsStore } from '@/stores/tags';
import { useWSStore } from '@/stores/ws';

export default function ChatPage() {
  const router = useRouter();
  const token = useAuthStore((s) => s.token);
  const hydrate = useAuthStore((s) => s.hydrate);

  const loadContacts = useContactsStore((s) => s.load);
  const loadTags = useTagsStore((s) => s.load);

  const wsConnect = useWSStore((s) => s.connect);
  const wsDisconnect = useWSStore((s) => s.disconnect);

  // Auth gate
  React.useEffect(() => {
    if (!token) {
      router.replace('/login');
      return;
    }
    void hydrate();
  }, [token, hydrate, router]);

  // Initial data load + WS
  React.useEffect(() => {
    if (!token) return;
    void loadTags();
    void loadContacts();
    wsConnect(token);
    return () => {
      wsDisconnect();
    };
  }, [token, loadTags, loadContacts, wsConnect, wsDisconnect]);

  if (!token) return null;

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-wa-panel">
      <Sidebar />
      <ChatPanel />
    </div>
  );
}
