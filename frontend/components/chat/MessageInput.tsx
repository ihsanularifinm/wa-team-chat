'use client';

import * as React from 'react';
import { Paperclip, Send, X } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { contacts as contactsApi } from '@/lib/api';
import type { Message } from '@/types/api';

export interface MessageInputProps {
  contactId: string;
  replyTo: Message | null;
  onClearReply: () => void;
}

export function MessageInput({ contactId, replyTo, onClearReply }: MessageInputProps) {
  const [text, setText] = React.useState('');
  const [sending, setSending] = React.useState(false);
  const [composing, setComposing] = React.useState(false);
  const fileRef = React.useRef<HTMLInputElement>(null);
  const composeTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);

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
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      void send();
    }
  }

  return (
    <div className="border-t border-wa-divider bg-wa-panel">
      {replyTo && (
        <div className="flex items-start gap-2 border-b border-wa-divider bg-white px-4 py-2">
          <div className="flex-1 rounded border-l-2 border-wa-accent bg-black/5 px-2 py-1">
            <div className="text-xs font-medium text-wa-accent">
              Reply ke {replyTo.is_from_me ? 'Anda' : 'mereka'}
            </div>
            <div className="line-clamp-2 text-xs text-wa-subtext">
              {replyTo.content || '[' + replyTo.message_type + ']'}
            </div>
          </div>
          <button
            onClick={onClearReply}
            className="rounded p-1 text-wa-subtext hover:bg-wa-divider"
            title="Batal reply"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      )}

      <div className="flex items-end gap-2 px-3 py-2">
        <button
          onClick={() => fileRef.current?.click()}
          className="rounded p-2 text-wa-subtext hover:bg-wa-divider"
          title="Lampirkan file"
          disabled={sending}
        >
          <Paperclip className="h-5 w-5" />
        </button>
        <input
          ref={fileRef}
          type="file"
          accept="image/*,video/*,audio/*,application/pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.zip,.txt"
          className="hidden"
          onChange={onPickFile}
        />

        <textarea
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            maybeStartTyping();
          }}
          onKeyDown={onKeyDown}
          placeholder="Ketik pesan..."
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
