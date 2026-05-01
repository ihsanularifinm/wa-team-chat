'use client';

import * as React from 'react';
import { Loader2, RefreshCw, Wifi, WifiOff, LogOut } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { whatsapp as waApi } from '@/lib/api';
import { useWSStore } from '@/stores/ws';
import type { WAStatus } from '@/types/api';

export function QRPanel() {
  const qrPng = useWSStore((s) => s.qrPng);
  const wsState = useWSStore((s) => s.waState);

  const [status, setStatus] = React.useState<WAStatus | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);

  const refreshStatus = React.useCallback(async () => {
    try {
      const s = await waApi.status();
      setStatus(s);
      setError(null);
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);

  React.useEffect(() => {
    void refreshStatus();
    const int = setInterval(() => void refreshStatus(), 5000);
    return () => clearInterval(int);
  }, [refreshStatus]);

  // Sync ke WS state
  React.useEffect(() => {
    if (wsState === 'connected') void refreshStatus();
  }, [wsState, refreshStatus]);

  async function connect() {
    setLoading(true);
    setError(null);
    try {
      await waApi.connect();
      await refreshStatus();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }

  async function logout() {
    if (!confirm('Yakin logout WhatsApp? QR perlu di-scan ulang.')) return;
    setLoading(true);
    try {
      await waApi.logout();
      await refreshStatus();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }

  const effectiveState = wsState !== 'disconnected' ? wsState : status?.state || 'disconnected';
  const connected = effectiveState === 'connected';

  return (
    <div className="rounded-xl border border-wa-divider bg-white p-6 shadow-sm">
      <div className="mb-4 flex items-center justify-between">
        <div className="flex items-center gap-3">
          {connected ? (
            <Wifi className="h-5 w-5 text-wa-accent" />
          ) : (
            <WifiOff className="h-5 w-5 text-wa-subtext" />
          )}
          <div>
            <h2 className="font-medium">Koneksi WhatsApp</h2>
            <p className="text-xs text-wa-subtext">
              State: <span className="font-mono">{effectiveState}</span>
              {status?.jid && ' · ' + status.jid}
            </p>
          </div>
        </div>
        <Button size="sm" variant="ghost" onClick={() => void refreshStatus()} title="Refresh">
          <RefreshCw className="h-4 w-4" />
        </Button>
      </div>

      {error && (
        <div className="mb-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">
          {error}
        </div>
      )}

      {/* QR display */}
      {effectiveState === 'qr' && qrPng && (
        <div className="flex flex-col items-center gap-2">
          <p className="text-sm text-wa-subtext">Scan QR ini di HP (WhatsApp → Linked Devices)</p>
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={qrPng}
            alt="WhatsApp QR"
            className="h-64 w-64 rounded border border-wa-divider"
          />
        </div>
      )}

      {effectiveState === 'connecting' && (
        <div className="flex items-center justify-center gap-2 py-8 text-wa-subtext">
          <Loader2 className="h-4 w-4 animate-spin" />
          Menyambung...
        </div>
      )}

      {effectiveState === 'connected' && (
        <div className="rounded-md bg-wa-accent/10 px-3 py-3 text-sm text-wa-accent">
          ✓ WhatsApp terhubung sebagai <span className="font-medium">{status?.push_name}</span>
        </div>
      )}

      {/* Actions */}
      <div className="mt-4 flex gap-2">
        {!connected && (
          <Button onClick={connect} disabled={loading}>
            {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : 'Connect / Refresh QR'}
          </Button>
        )}
        {connected && (
          <Button variant="danger" onClick={logout} disabled={loading} className="gap-2">
            <LogOut className="h-4 w-4" />
            Logout WhatsApp
          </Button>
        )}
      </div>
    </div>
  );
}
