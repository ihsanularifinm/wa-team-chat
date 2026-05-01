// Tipis WebSocket manager dengan auto-reconnect (exponential backoff).

import type { WSEvent, WSEventType } from '@/types/api';

type Listener = (event: WSEvent) => void;

export interface WSManagerOptions {
  url: string;
  token: string;
  onOpen?: () => void;
  onClose?: () => void;
  onError?: (err: Event) => void;
}

export class WSManager {
  private url: string;
  private token: string;
  private socket: WebSocket | null = null;
  private listeners = new Set<Listener>();
  private typeListeners = new Map<WSEventType, Set<Listener>>();
  private reconnectAttempts = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private explicitlyClosed = false;
  private readonly opts: WSManagerOptions;

  constructor(opts: WSManagerOptions) {
    this.opts = opts;
    this.url = opts.url;
    this.token = opts.token;
  }

  connect(): void {
    this.explicitlyClosed = false;
    this.openSocket();
  }

  close(): void {
    this.explicitlyClosed = true;
    if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
    if (this.socket) {
      this.socket.close();
      this.socket = null;
    }
  }

  /** Tambah listener generic (semua event). Returns cleanup fn. */
  subscribe(fn: Listener): () => void {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  }

  /** Tambah listener untuk satu type saja. Returns cleanup fn. */
  on(type: WSEventType, fn: Listener): () => void {
    let set = this.typeListeners.get(type);
    if (!set) {
      set = new Set();
      this.typeListeners.set(type, set);
    }
    set.add(fn);
    return () => {
      set!.delete(fn);
    };
  }

  send(payload: unknown): void {
    if (this.socket && this.socket.readyState === WebSocket.OPEN) {
      this.socket.send(typeof payload === 'string' ? payload : JSON.stringify(payload));
    }
  }

  private openSocket(): void {
    const url = this.url + '/api/ws?token=' + encodeURIComponent(this.token);
    const sock = new WebSocket(url);
    this.socket = sock;

    sock.addEventListener('open', () => {
      this.reconnectAttempts = 0;
      this.opts.onOpen?.();
    });

    sock.addEventListener('message', (ev) => {
      try {
        const parsed = JSON.parse(ev.data) as WSEvent;
        this.dispatch(parsed);
      } catch (e) {
        console.warn('[ws] failed to parse', e);
      }
    });

    sock.addEventListener('error', (ev) => {
      this.opts.onError?.(ev);
    });

    sock.addEventListener('close', () => {
      this.opts.onClose?.();
      this.socket = null;
      if (!this.explicitlyClosed) this.scheduleReconnect();
    });
  }

  private scheduleReconnect(): void {
    this.reconnectAttempts += 1;
    // Exponential backoff: 1s, 2s, 4s, 8s, max 30s
    const delay = Math.min(30_000, 1000 * Math.pow(2, this.reconnectAttempts - 1));
    this.reconnectTimer = setTimeout(() => this.openSocket(), delay);
  }

  private dispatch(event: WSEvent): void {
    for (const fn of this.listeners) {
      try {
        fn(event);
      } catch (e) {
        console.error('[ws] listener error', e);
      }
    }
    const set = this.typeListeners.get(event.type);
    if (set) {
      for (const fn of set) {
        try {
          fn(event);
        } catch (e) {
          console.error('[ws] type listener error', e);
        }
      }
    }
  }
}
