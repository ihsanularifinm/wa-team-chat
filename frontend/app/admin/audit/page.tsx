'use client';

import * as React from 'react';
import { RefreshCw } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { auditLogs } from '@/lib/api';
import { roleLabel } from '@/types/api';
import type { AuditLog } from '@/types/api';

const PAGE = 50;

// Label aksi yang mudah dibaca. Aksi lain ditampilkan apa adanya.
const ACTION_LABEL: Record<string, string> = {
	'auth.login': 'Login',
	'auth.login_failed': 'Login gagal',
	'chat.claim': 'Ambil chat',
	'chat.release': 'Lepas chat',
	'chat.assign': 'Tugaskan chat',
	'chat.view': 'Buka chat (auditor)',
	'chat.tag_add': 'Tambah label chat',
	'chat.tag_remove': 'Hapus label chat',
	'user.create': 'Buat pengguna',
	'user.update': 'Ubah pengguna',
	'user.password_reset': 'Reset password',
	'user.delete': 'Hapus pengguna',
	'whatsapp.connect': 'Sambungkan WhatsApp',
	'whatsapp.logout': 'Logout WhatsApp',
	'tag.create': 'Buat label',
	'tag.delete': 'Hapus label',
	'template.create': 'Buat template',
	'template.update': 'Ubah template',
	'template.delete': 'Hapus template',
};

const FILTERS: { value: string; label: string }[] = [
	{ value: '', label: 'Semua aksi' },
	{ value: 'auth.', label: 'Login' },
	{ value: 'chat.', label: 'Chat' },
	{ value: 'user.', label: 'Pengguna' },
	{ value: 'whatsapp.', label: 'WhatsApp' },
];

function actionLabel(a: string): string {
	if (a.endsWith('.denied')) return (ACTION_LABEL[a.slice(0, -7)] ?? a.slice(0, -7)) + ' (ditolak)';
	return ACTION_LABEL[a] ?? a;
}

// dd/mm/yyyy HH:mm:ss WIB
function formatWIB(iso: string): string {
	const d = new Date(iso);
	if (isNaN(d.getTime())) return '';
	const parts = new Intl.DateTimeFormat('id-ID', { timeZone: 'Asia/Jakarta', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }).formatToParts(d);
	const g = (t: string) => parts.find((p) => p.type === t)?.value ?? '';
	return `${g('day')}/${g('month')}/${g('year')} ${g('hour')}:${g('minute')}:${g('second')}`;
}

export default function AuditLogPage() {
	const [items, setItems] = React.useState<AuditLog[]>([]);
	const [total, setTotal] = React.useState(0);
	const [offset, setOffset] = React.useState(0);
	const [action, setAction] = React.useState('');
	const [loading, setLoading] = React.useState(true);
	const [error, setError] = React.useState<string | null>(null);

	const load = React.useCallback(async () => {
		setLoading(true);
		setError(null);
		try {
			const res = await auditLogs.list({ action, limit: PAGE, offset });
			setItems(res.items);
			setTotal(res.total ?? 0);
		} catch (e) {
			setError((e as Error).message);
		} finally {
			setLoading(false);
		}
	}, [action, offset]);

	React.useEffect(() => {
		void load();
	}, [load]);

	return (
		<div className="space-y-6">
			<div className="flex items-start justify-between gap-4">
				<div>
					<h1 className="text-2xl font-semibold text-wa-text">Audit Log</h1>
					<p className="text-sm text-wa-subtext">Siapa melakukan apa dan kapan. Isi pesan tidak dicatat di sini.</p>
				</div>
				<div className="flex gap-2">
					<select
						value={action}
						onChange={(e) => {
							setOffset(0);
							setAction(e.target.value);
						}}
						className="h-10 rounded-md border border-wa-divider bg-white px-3 text-sm"
					>
						{FILTERS.map((f) => (
							<option key={f.value} value={f.value}>
								{f.label}
							</option>
						))}
					</select>
					<Button variant="secondary" onClick={() => void load()} disabled={loading}>
						<RefreshCw className="h-4 w-4" /> Muat ulang
					</Button>
				</div>
			</div>

			<div className="rounded-xl border border-wa-divider bg-white shadow-sm">
				{error && <div className="m-4 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">Gagal memuat audit log: {error}</div>}
				{loading && items.length === 0 ? (
					<div className="py-10 text-center text-sm text-wa-subtext">Memuat...</div>
				) : items.length === 0 ? (
					<div className="py-10 text-center text-sm text-wa-subtext">Belum ada catatan.</div>
				) : (
					<div className="overflow-x-auto">
						<table className="w-full text-sm">
							<thead>
								<tr className="border-b border-wa-divider text-left text-xs text-wa-subtext">
									<th className="px-4 py-3 font-medium">Waktu (WIB)</th>
									<th className="px-4 py-3 font-medium">Pelaku</th>
									<th className="px-4 py-3 font-medium">Aksi</th>
									<th className="px-4 py-3 font-medium">Objek</th>
									<th className="px-4 py-3 font-medium">IP</th>
								</tr>
							</thead>
							<tbody>
								{items.map((l) => (
									<tr key={l.id} className="border-b border-wa-divider/60">
										<td className="whitespace-nowrap px-4 py-2">{formatWIB(l.created_at)}</td>
										<td className="px-4 py-2">
											{l.actor_name ?? '-'}
											{l.actor_role && <span className="ml-1 text-xs text-wa-subtext">({roleLabel(l.actor_role)})</span>}
										</td>
										<td className={'px-4 py-2 ' + (l.action.endsWith('.denied') || l.action === 'auth.login_failed' ? 'text-red-700' : '')}>{actionLabel(l.action)}</td>
										<td className="px-4 py-2 text-xs text-wa-subtext">{l.entity_type ? `${l.entity_type} ${l.entity_id?.slice(0, 8) ?? ''}` : '-'}</td>
										<td className="px-4 py-2 text-xs text-wa-subtext">{l.ip ?? '-'}</td>
									</tr>
								))}
							</tbody>
						</table>
					</div>
				)}
				<div className="flex items-center justify-between border-t border-wa-divider px-4 py-3 text-xs text-wa-subtext">
					<span>
						{total === 0 ? 0 : offset + 1}–{Math.min(offset + PAGE, total)} dari {total}
					</span>
					<div className="flex gap-2">
						<Button size="sm" variant="secondary" disabled={offset === 0 || loading} onClick={() => setOffset(Math.max(0, offset - PAGE))}>
							Sebelumnya
						</Button>
						<Button size="sm" variant="secondary" disabled={offset + PAGE >= total || loading} onClick={() => setOffset(offset + PAGE)}>
							Berikutnya
						</Button>
					</div>
				</div>
			</div>
		</div>
	);
}
