'use client';

import * as React from 'react';
import { CircleDot, Plus, X } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Modal } from '@/components/ui/Modal';
import { statuses as statusesApi } from '@/lib/api';
import { jidToPhone, withMediaAuth } from '@/lib/utils';
import { formatRelative } from '@/lib/time';
import { useAuthStore } from '@/stores/auth';
import type { Status } from '@/types/api';

export interface StatusPanelProps {
	open: boolean;
	onClose: () => void;
}

const BG_COLORS: Array<{ label: string; value: string }> = [
	{ label: 'Emerald', value: '#ff10B981' },
	{ label: 'Blue', value: '#ff3B82F6' },
	{ label: 'Red', value: '#ffEF4444' },
	{ label: 'Purple', value: '#ff8B5CF6' },
	{ label: 'Orange', value: '#ffF97316' },
	{ label: 'None', value: '' },
];

// StatusPanel modal untuk lihat feed status WA + compose status teks baru.
// Pilih warna background untuk status teks dengan background color (WA style).
export function StatusPanel({ open, onClose }: StatusPanelProps) {
	const [items, setItems] = React.useState<Status[]>([]);
	const [loading, setLoading] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	const [composeOpen, setComposeOpen] = React.useState(false);
	const [composeText, setComposeText] = React.useState('');
	const [bgColor, setBgColor] = React.useState(BG_COLORS[0].value);
	const [posting, setPosting] = React.useState(false);

	React.useEffect(() => {
		if (!open) return;
		let cancelled = false;
		(async () => {
			setLoading(true);
			setErr(null);
			try {
				const data = await statusesApi.list(200);
				if (!cancelled) setItems(data.items);
			} catch (e) {
				if (!cancelled) setErr((e as Error).message);
			} finally {
				if (!cancelled) setLoading(false);
			}
		})();
		return () => {
			cancelled = true;
		};
	}, [open]);

	async function postStatus() {
		const text = composeText.trim();
		if (!text) return;
		setPosting(true);
		try {
			const s = await statusesApi.post(text, bgColor || undefined);
			setItems((prev) => [s, ...prev]);
			setComposeText('');
			setComposeOpen(false);
		} catch (e) {
			alert('Gagal post status: ' + (e as Error).message);
		} finally {
			setPosting(false);
		}
	}

	// Group by sender utk UI mirip WA feed.
	const grouped = React.useMemo(() => {
		const map = new Map<string, Status[]>();
		for (const s of items) {
			const arr = map.get(s.sender_jid) || [];
			arr.push(s);
			map.set(s.sender_jid, arr);
		}
		return Array.from(map.entries());
	}, [items]);

	return (
		<Modal open={open} onClose={onClose} title="Status" className="max-w-xl">
			<div className="flex items-center justify-between pb-3">
				<div className="text-sm text-wa-subtext">Feed status 24 jam terakhir</div>
				<Button size="sm" onClick={() => setComposeOpen(true)}>
					<Plus className="h-4 w-4" /> Tulis Status
				</Button>
			</div>

			{loading && <div className="py-6 text-center text-xs text-wa-subtext">Memuat...</div>}
			{err && <div className="rounded-md bg-red-50 px-3 py-2 text-xs text-red-700">{err}</div>}

			{!loading && !err && grouped.length === 0 && (
				<div className="py-12 text-center text-sm text-wa-subtext">
					<CircleDot className="mx-auto mb-2 h-8 w-8 opacity-40" />
					Belum ada status aktif.
				</div>
			)}

			<div className="max-h-[60vh] space-y-4 overflow-y-auto pr-1">
				{grouped.map(([senderJID, arr]) => {
					const first = arr[0];
					const name = first.sender_name || jidToPhone(senderJID);
					return (
						<div key={senderJID}>
							<div className="mb-1 flex items-center gap-2">
								<Avatar name={name} size={32} />
								<div className="min-w-0 flex-1">
									<div className="truncate text-sm font-medium text-wa-text">{first.is_from_me ? 'Status Saya' : name}</div>
									<div className="text-[11px] text-wa-subtext">
										{arr.length} update · {formatRelative(first.posted_at)}
									</div>
								</div>
							</div>
							<div className="flex gap-2 overflow-x-auto pb-2">
								{arr.map((s) => (
									<StatusCard key={s.id} status={s} />
								))}
							</div>
						</div>
					);
				})}
			</div>

			<Modal
				open={composeOpen}
				onClose={() => setComposeOpen(false)}
				title="Tulis Status"
				className="max-w-md"
				footer={
					<>
						<Button variant="ghost" onClick={() => setComposeOpen(false)} disabled={posting}>
							Batal
						</Button>
						<Button onClick={postStatus} disabled={posting || !composeText.trim()}>
							{posting ? 'Posting...' : 'Post Status'}
						</Button>
					</>
				}
			>
				<div className="space-y-3">
					<div className="min-h-[200px] rounded-lg p-4 text-center text-xl font-semibold text-white shadow-inner" style={{ backgroundColor: colorFromARGB(bgColor) || '#10B981' }}>
						<textarea value={composeText} onChange={(e) => setComposeText(e.target.value)} placeholder="Ketik status..." rows={5} maxLength={700} className="h-full w-full resize-none bg-transparent text-center text-xl font-semibold text-white placeholder-white/70 outline-none" autoFocus />
					</div>
					<div className="flex flex-wrap gap-2">
						{BG_COLORS.map((c) => (
							<button key={c.label} onClick={() => setBgColor(c.value)} className={'h-8 w-8 rounded-full border-2 transition ' + (bgColor === c.value ? 'border-wa-accent' : 'border-transparent')} style={{ backgroundColor: colorFromARGB(c.value) || '#fff' }} title={c.label}>
								{c.value === '' && <X className="mx-auto h-4 w-4 text-wa-subtext" />}
							</button>
						))}
					</div>
					<div className="text-[11px] text-wa-subtext">{composeText.length}/700 karakter</div>
				</div>
			</Modal>
		</Modal>
	);
}

function StatusCard({ status }: { status: Status }) {
	const token = useAuthStore((s) => s.token);
	if (status.message_type === 'image' || status.message_type === 'video') {
		return (
			<div className="shrink-0 w-32 h-48 rounded-md border border-wa-divider bg-black overflow-hidden relative">
				{status.media_url && (status.message_type === 'video' ? <video src={withMediaAuth(status.media_url, token)} className="h-full w-full object-cover" muted /> : <img src={withMediaAuth(status.media_url, token)} alt="status" className="h-full w-full object-cover" />)}
				{status.content && <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/80 to-transparent p-2 text-[11px] text-white">{status.content}</div>}
			</div>
		);
	}
	const bg = colorFromARGB(status.background_color) || '#10B981';
	return (
		<div className="shrink-0 w-32 h-48 rounded-md flex items-center justify-center p-3 text-center text-sm font-semibold text-white" style={{ backgroundColor: bg }}>
			<span className="line-clamp-6">{status.content || '(kosong)'}</span>
		</div>
	);
}

// colorFromARGB: backend simpan string "#aarrggbb" atau "" (null). UI CSS
// butuh "#rrggbbaa". Kalau kosong return "".
function colorFromARGB(argb?: string | null): string {
	if (!argb) return '';
	const hex = argb.replace(/^#/, '');
	if (hex.length === 8) {
		const aa = hex.slice(0, 2);
		const rgb = hex.slice(2);
		return '#' + rgb + aa;
	}
	if (hex.length === 6) return '#' + hex;
	return '';
}
