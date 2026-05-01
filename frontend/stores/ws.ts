'use client';

import { create } from 'zustand';

import { WSManager } from '@/lib/ws';
import type { WSEvent } from '@/types/api';

import { useContactsStore } from './contacts';
import { useMessagesStore } from './messages';
import { useTagsStore } from './tags';

interface WSState {
  manager: WSManager | null;
  connected: boolean;
  qrPng: string | null;
  waState: 'disconnected' | 'qr' | 'connecting' | 'connected';
  lastEvent: WSEvent | null;

  connect: (token: string) => void;
  disconnect: () => void;
}

function wsBaseURL(): string {
  if (typeof window === 'undefined') return '';
  // 1. Prefer explicit env (production) ; 2. derive from current origin.
  const env = process.env.NEXT_PUBLIC_WS_URL;
  if (env) return env;
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return proto + '//' + window.location.host;
}

export const useWSStore = create<WSState>((set, get) => ({
  manager: null,
  connected: false,
  qrPng: null,
  waState: 'disconnected',
  lastEvent: null,

  connect: (token) => {
    if (get().manager) return; // already connected/connecting
    const m = new WSManager({
      url: wsBaseURL(),
      token,
      onOpen: () => set({ connected: true }),
      onClose: () => set({ connected: false }),
      onError: () => set({ connected: false }),
    });

    m.subscribe((event) => {
      set({ lastEvent: event });
      handleEvent(event);
    });
    m.connect();
    set({ manager: m });
  },

  disconnect: () => {
    const m = get().manager;
    if (m) m.close();
    set({ manager: null, connected: false, qrPng: null });
  },
}));

// Central dispatch ke store-store relevan.
function handleEvent(event: WSEvent): void {
  const ws = useWSStore.setState;
  const contacts = useContactsStore.getState();
  const messages = useMessagesStore.getState();
  const tags = useTagsStore.getState();

  switch (event.type) {
    case 'qr':
      ws({ qrPng: event.data.qr_png, waState: 'qr' });
      break;
    case 'wa_connected':
      ws({ qrPng: null, waState: 'connected' });
      break;
    case 'wa_disconnected':
      ws({ waState: 'disconnected' });
      break;
    case 'wa_logged_out':
      ws({ qrPng: null, waState: 'disconnected' });
      break;

    case 'message_in': {
      const { message, contact } = event.data;
      contacts.upsert(contact);
      messages.append(message);
      // Bump unread kalau bukan contact aktif.
      contacts.bumpUnread(contact.id);
      break;
    }
    case 'message_out': {
      const { message, contact } = event.data;
      contacts.upsert(contact);
      messages.append(message);
      break;
    }
    case 'contact_updated':
      contacts.upsert(event.data);
      break;

    case 'read_receipt': {
      const { contact_id, agent_id, message_ids } = event.data;
      messages.markReadByIds(contact_id, agent_id, message_ids);
      // Kalau agent_id = current user, clear unread badge sidebar.
      // (komponen yang aware akan lakukan ini sendiri lewat selector.)
      break;
    }
    case 'delivery_status': {
      const { message_ids, status, timestamp } = event.data;
      messages.updateDelivery(message_ids, status, timestamp);
      break;
    }

    case 'contact_assigned': {
      const { contact_id, assigned_agent_id, assigned_at } = event.data;
      contacts.patch(contact_id, {
        assigned_agent_id: assigned_agent_id ?? null,
        assigned_at: assigned_at ?? null,
      });
      break;
    }

    case 'tag_changed': {
      if (event.data.action === 'create' && event.data.tag) {
        tags.upsert(event.data.tag);
      } else if (event.data.action === 'delete' && event.data.tag_id) {
        tags.remove(event.data.tag_id);
      }
      break;
    }

    case 'contact_tag_changed': {
      const { contact_id, tag_id, action } = event.data;
      const t = useTagsStore.getState().byId[tag_id];
      if (action === 'attach' && t) contacts.attachTag(contact_id, t);
      if (action === 'detach') contacts.detachTag(contact_id, tag_id);
      break;
    }

    default:
      // Lain (chat_presence, presence, history_synced) di-handle komponen
      // yang relevan via subscribe sendiri.
      break;
  }
}
