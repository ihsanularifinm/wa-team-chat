'use client';

import * as React from 'react';
import { Plus, X } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { Modal } from '@/components/ui/Modal';
import { groups as groupsApi } from '@/lib/api';
import { jidToPhone } from '@/lib/utils';
import { useContactsStore } from '@/stores/contacts';
import type { Contact } from '@/types/api';

export interface CreateGroupDialogProps {
	open: boolean;
	onClose: () => void;
	onCreated?: (c: Contact) => void;
}

// CreateGroupDialog: form pilih DM contacts (multi-select) + nama group →
// POST /api/groups. Setelah berhasil, sidebar akan auto-update via WS event
// `group_joined` / `group_created`. Kita juga panggil `onCreated` supaya
// caller bisa langsung navigasi ke group baru.
export function CreateGroupDialog({ open, onClose, onCreated }: CreateGroupDialogProps) {
	const allContacts = useContactsStore((s) => s.byId);
	const order = useContactsStore((s) => s.order);
	const upsertContact = useContactsStore((s) => s.upsert);

	const [name, setName] = React.useState('');
	const [search, setSearch] = React.useState('');
	const [selected, setSelected] = React.useState<Record<string, boolean>>({});
	const [submitting, setSubmitting] = React.useState(false);
	const [error, setError] = React.useState<string | null>(null);

	// Reset state saat dialog dibuka.
	React.useEffect(() => {
		if (open) {
			setName('');
			setSearch('');
			setSelected({});
			setError(null);
		}
	}, [open]);

	// Hanya DM contact yang bisa di-add ke group (group baru).
	const dmList = React.useMemo(() => {
		const q = search.trim().toLowerCase();
		return order
			.map((id) => allContacts[id])
			.filter((c): c is Contact => Boolean(c) && !c.is_group)
			.filter((c) => {
				if (!q) return true;
				const display = (c.name || c.push_name || c.phone || c.jid).toLowerCase();
				return display.includes(q) || (c.phone || '').toLowerCase().includes(q);
			});
	}, [order, allContacts, search]);

	const selectedCount = Object.values(selected).filter(Boolean).length;

	function toggle(id: string) {
		setSelected((prev) => ({ ...prev, [id]: !prev[id] }));
	}

	async function submit() {
		setError(null);
		const trimmed = name.trim();
		if (!trimmed) {
			setError('Nama group wajib diisi.');
			return;
		}
		const phones: string[] = [];
		for (const id of Object.keys(selected)) {
			if (!selected[id]) continue;
			const c = allContacts[id];
			if (!c) continue;
			// Pakai phone kalau ada; fallback parse user-part dari JID.
			const phone = c.phone || c.jid.split('@')[0];
			if (phone) phones.push(phone);
		}
		if (phones.length === 0) {
			setError('Pilih minimal 1 kontak.');
			return;
		}
		setSubmitting(true);
		try {
			const created = await groupsApi.create(trimmed, phones);
			upsertContact(created);
			onCreated?.(created);
			onClose();
		} catch (e) {
			setError((e as Error).message);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<Modal
			open={open}
			onClose={onClose}
			title="Buat Group Baru"
			className="max-w-lg"
			footer={
				<>
					<Button variant="ghost" onClick={onClose} disabled={submitting}>
						Batal
					</Button>
					<Button onClick={submit} disabled={submitting || !name.trim() || selectedCount === 0}>
						{submitting ? 'Membuat...' : `Buat (${selectedCount})`}
					</Button>
				</>
			}
		>
			<div className="space-y-4">
				<div>
					<label className="mb-1 block text-xs font-medium text-wa-subtext">Nama Group</label>
					<Input
						value={name}
						onChange={(e) => setName(e.target.value)}
						placeholder="Misal: Tim Sales"
						maxLength={25}
						autoFocus
					/>
					<div className="mt-0.5 text-[11px] text-wa-subtext">{name.length}/25 karakter</div>
				</div>

				<div>
					<label className="mb-1 block text-xs font-medium text-wa-subtext">Tambahkan Anggota ({selectedCount} dipilih)</label>
					<Input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Cari kontak..." />
				</div>

				<div className="max-h-72 overflow-y-auto rounded-md border border-wa-divider">
					{dmList.length === 0 ? (
						<div className="p-4 text-center text-xs text-wa-subtext">Tidak ada kontak.</div>
					) : (
						dmList.map((c) => {
							const display = c.name?.trim() || c.push_name?.trim() || c.phone || jidToPhone(c.jid);
							const checked = !!selected[c.id];
							return (
								<button
									key={c.id}
									type="button"
									onClick={() => toggle(c.id)}
									className={
										'flex w-full items-center gap-3 border-b border-wa-divider/60 px-3 py-2 text-left transition ' +
										(checked ? 'bg-wa-accent/10' : 'hover:bg-wa-panel')
									}
								>
									<Avatar src={c.avatar_url} name={display} size={32} />
									<div className="min-w-0 flex-1">
										<div className="truncate text-sm font-medium text-wa-text">{display}</div>
										<div className="truncate text-xs text-wa-subtext">{c.phone ? '+' + c.phone : jidToPhone(c.jid)}</div>
									</div>
									<div className={'grid h-5 w-5 place-items-center rounded-full border ' + (checked ? 'border-wa-accent bg-wa-accent text-white' : 'border-wa-divider')}>
										{checked && <Plus className="h-3 w-3 rotate-45" />}
									</div>
								</button>
							);
						})
					)}
				</div>

				{error && (
					<div className="flex items-start gap-2 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
						<X className="mt-0.5 h-3 w-3 shrink-0" />
						{error}
					</div>
				)}
			</div>
		</Modal>
	);
}
