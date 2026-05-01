'use client';

import * as React from 'react';
import { MessageSquare, MoreVertical, UserCheck, UserMinus, Tag as TagIcon } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Badge } from '@/components/ui/Badge';
import { Button } from '@/components/ui/Button';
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
import type { Message } from '@/types/api';

export function ChatPanel() {
  const me = useAuthStore((s) => s.user);

  const activeId = useContactsStore((s) => s.activeId);
  const contact = useContactsStore((s) =>
    s.activeId ? s.byId[s.activeId] : null,
  );
  const clearUnread = useContactsStore((s) => s.clearUnread);

  const messages = useMessagesStore((s) =>
    activeId ? s.byContact[activeId] || [] : [],
  );
  const loadMessages = useMessagesStore((s) => s.load);

  const tagsOrder = useTagsStore((s) => s.order);
  const tagsById = useTagsStore((s) => s.byId);

  const wsManager = useWSStore((s) => s.manager);

  const [replyTo, setReplyTo] = React.useState<Message | null>(null);
  const [typing, setTyping] = React.useState(false);
  const [showMenu, setShowMenu] = React.useState(false);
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

  const display =
    contact.name?.trim() ||
    contact.push_name?.trim() ||
    contact.phone ||
    jidToPhone(contact.jid);

  const isMineAssignment = !!me && contact.assigned_agent_id === me.id;
  const isUnassigned = !contact.assigned_agent_id;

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
    const has = contact.tags.some((t) => t.id === tagId);
    try {
      if (has) await contactsApi.detachTag(contact.id, tagId);
      else await contactsApi.attachTag(contact.id, tagId);
    } catch (e) {
      alert((e as Error).message);
    }
  }

  return (
    <div className="flex h-full flex-1 flex-col bg-wa-panel">
      {/* Header */}
      <div className="flex items-center gap-3 border-b border-wa-divider bg-white px-4 py-3 shadow-sm">
        <Avatar src={contact.avatar_url} name={display} isGroup={contact.is_group} size={40} />
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-medium text-wa-text">{display}</div>
          <div className="truncate text-xs text-wa-subtext">
            {typing
              ? 'mengetik...'
              : contact.last_seen_at
                ? 'last seen ' + formatRelative(contact.last_seen_at)
                : jidToPhone(contact.jid)}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {isUnassigned ? (
            <Button size="sm" onClick={claim} className="gap-1">
              <UserCheck className="h-4 w-4" /> Claim
            </Button>
          ) : isMineAssignment ? (
            <Button size="sm" variant="secondary" onClick={release} className="gap-1">
              <UserMinus className="h-4 w-4" /> Release
            </Button>
          ) : (
            <Badge className="bg-yellow-100 text-yellow-800 border-yellow-200">
              Dipegang agent lain
            </Badge>
          )}

          <div className="relative">
            <button
              onClick={() => setShowMenu((v) => !v)}
              className="rounded p-2 text-wa-subtext hover:bg-wa-divider"
            >
              <MoreVertical className="h-5 w-5" />
            </button>
            {showMenu && (
              <div className="absolute right-0 top-full z-10 mt-1 w-64 rounded-md border border-wa-divider bg-white p-2 shadow-lg">
                <div className="mb-1 px-2 text-xs font-medium text-wa-subtext">
                  <TagIcon className="mr-1 inline h-3 w-3" />
                  Tags
                </div>
                {tagsOrder.length === 0 && (
                  <div className="px-2 py-2 text-xs text-wa-subtext">
                    Belum ada tag. Buat di /admin.
                  </div>
                )}
                {tagsOrder.map((id) => {
                  const t = tagsById[id];
                  const has = contact.tags.some((x) => x.id === t.id);
                  return (
                    <button
                      key={t.id}
                      onClick={() => void toggleTag(t.id)}
                      className="flex w-full items-center justify-between rounded px-2 py-1.5 text-sm hover:bg-wa-panel"
                    >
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
      {contact.tags.length > 0 && (
        <div className="border-b border-wa-divider bg-white px-4 py-1.5">
          <TagPills tags={contact.tags} max={20} />
        </div>
      )}

      {/* Messages area */}
      <div
        ref={scrollRef}
        className="flex-1 space-y-2 overflow-y-auto bg-wa-panel px-4 py-4"
      >
        {messages.length === 0 ? (
          <div className="flex h-full items-center justify-center text-sm text-wa-subtext">
            Belum ada pesan.
          </div>
        ) : (
          messages.map((m) => (
            <div
              key={m.id}
              onDoubleClick={() => setReplyTo(m)}
              title="Double-click untuk reply"
              className="cursor-pointer"
            >
              <MessageBubble
                message={m}
                showSender={contact.is_group && !m.is_from_me}
                senderName={m.participant_jid ? jidToPhone(m.participant_jid) : undefined}
              />
            </div>
          ))
        )}
        {typing && <TypingIndicator />}
      </div>

      {/* Input */}
      <MessageInput
        contactId={contact.id}
        replyTo={replyTo}
        onClearReply={() => setReplyTo(null)}
      />
    </div>
  );
}
