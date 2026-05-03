'use client';

import * as React from 'react';
import Link from 'next/link';
import { Loader2, MessageSquare, RefreshCw, Send, Users as UsersIcon, Wifi, WifiOff } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { admin as adminApi, ApiError } from '@/lib/api';
import { cn } from '@/lib/utils';
import { useWSStore } from '@/stores/ws';
import type { AdminStats, WAState } from '@/types/api';

// Dashboard menampilkan ringkasan metrics utama:
// - total_users        : seluruh akun user (filter superadmin sesuai role caller)
// - total_contacts     : kontak yang sudah pernah berinteraksi
// - messages_today     : pesan masuk + keluar sejak 00:00 server time
// - whatsapp_state     : state real-time client whatsmeow
//
// Data di-fetch dari GET /api/admin/stats (admin only). Polling setiap 30 detik
// + auto-refresh ketika WS state WhatsApp berubah supaya panel selalu up-to-date.
export default function AdminDashboardPage() {
	const [stats, setStats] = React.useState<AdminStats | null>(null);
	const [loading, setLoading] = React.useState(false);
	const [error, setError] = React.useState<string | null>(null);
	const wsState = useWSStore((s) => s.waState);

	const refresh = React.useCallback(async () => {
		setLoading(true);
		setError(null);
		try {
			const s = await adminApi.stats();
			setStats(s);
		} catch (e) {
			setError(e instanceof ApiError ? e.message : 'gagal memuat stats');
		} finally {
			setLoading(false);
		}
	}, []);

	React.useEffect(() => {
		void refresh();
		const t = setInterval(() => void refresh(), 30_000);
		return () => clearInterval(t);
	}, [refresh]);

	// Re-fetch saat state WhatsApp berubah supaya kartu langsung update.
	React.useEffect(() => {
		void refresh();
	}, [wsState, refresh]);

	// State live dari WS lebih akurat daripada snapshot stats.whatsapp_state.
	const liveWA: WAState = (wsState !== 'disconnected' ? wsState : (stats?.whatsapp_state as WAState)) || 'disconnected';

	return (
		<div className="space-y-6">
			<div className="flex items-center justify-between">
				<div>
					<h1 className="text-2xl font-semibold text-wa-text">Dashboard</h1>
					<p className="text-sm text-wa-subtext">Ringkasan aktivitas inbox & sistem.</p>
				</div>
				<Button variant="secondary" size="sm" onClick={() => void refresh()} disabled={loading}>
					{loading ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
					Refresh
				</Button>
			</div>

			{error && <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">{error}</div>}

			<div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
				<StatCard icon={<UsersIcon className="h-5 w-5" />} label="Total Users" value={formatNumber(stats?.total_users)} tone="indigo" hint="Akun aktif & non-aktif" />
				<StatCard icon={<MessageSquare className="h-5 w-5" />} label="Total Contacts" value={formatNumber(stats?.total_contacts)} tone="emerald" hint="Pengirim yang pernah masuk" />
				<StatCard icon={<Send className="h-5 w-5" />} label="Messages Today" value={formatNumber(stats?.messages_today)} tone="amber" hint="Sejak 00:00 server time" />
				<StatCard icon={liveWA === 'connected' ? <Wifi className="h-5 w-5" /> : <WifiOff className="h-5 w-5" />} label="WhatsApp" value={waLabel(liveWA)} tone={liveWA === 'connected' ? 'emerald' : liveWA === 'qr' || liveWA === 'connecting' ? 'amber' : 'slate'} hint={stats?.server_time ? 'Server: ' + new Date(stats.server_time).toLocaleString() : ' '} />
			</div>

			<div className="rounded-xl border border-wa-divider bg-white p-6 shadow-sm">
				<h2 className="font-medium text-wa-text">Quick Actions</h2>
				<p className="mb-4 text-xs text-wa-subtext">Shortcut ke menu yang paling sering dipakai.</p>
				<div className="flex flex-wrap gap-2">
					<Link href="/admin/users" className="inline-flex items-center gap-2 rounded-md border border-wa-divider bg-white px-3 py-2 text-sm text-wa-text hover:bg-wa-panel">
						<UsersIcon className="h-4 w-4" /> Kelola Users
					</Link>
					<Link href="/admin/whatsapp" className="inline-flex items-center gap-2 rounded-md border border-wa-divider bg-white px-3 py-2 text-sm text-wa-text hover:bg-wa-panel">
						<MessageSquare className="h-4 w-4" /> Sambungkan WhatsApp
					</Link>
					<Link href="/chat" className="inline-flex items-center gap-2 rounded-md bg-wa-accent px-3 py-2 text-sm font-medium text-white hover:bg-wa-accent-dark">
						<Send className="h-4 w-4" /> Buka Inbox
					</Link>
				</div>
			</div>
		</div>
	);
}

// ---------- Helpers ----------

type Tone = 'indigo' | 'emerald' | 'amber' | 'slate';

const TONE_CLASSES: Record<Tone, string> = {
	indigo: 'bg-indigo-50 text-indigo-600 ring-indigo-100',
	emerald: 'bg-emerald-50 text-emerald-600 ring-emerald-100',
	amber: 'bg-amber-50 text-amber-600 ring-amber-100',
	slate: 'bg-slate-50 text-slate-600 ring-slate-100',
};

function StatCard({ icon, label, value, hint, tone }: { icon: React.ReactNode; label: string; value: string; hint?: string; tone: Tone }) {
	return (
		<div className="rounded-xl border border-wa-divider bg-white p-5 shadow-sm">
			<div className="flex items-center justify-between">
				<div className="text-xs font-medium uppercase tracking-wide text-wa-subtext">{label}</div>
				<span className={cn('inline-flex h-9 w-9 items-center justify-center rounded-full ring-1 ring-inset', TONE_CLASSES[tone])}>{icon}</span>
			</div>
			<div className="mt-2 text-2xl font-semibold text-wa-text">{value}</div>
			{hint && <div className="mt-1 truncate text-xs text-wa-subtext">{hint}</div>}
		</div>
	);
}

function formatNumber(n?: number): string {
	if (n === undefined || n === null) return '—';
	return new Intl.NumberFormat('id-ID').format(n);
}

function waLabel(state: WAState): string {
	switch (state) {
		case 'connected':
			return 'Connected';
		case 'qr':
			return 'Need QR';
		case 'connecting':
			return 'Connecting…';
		default:
			return 'Disconnected';
	}
}
