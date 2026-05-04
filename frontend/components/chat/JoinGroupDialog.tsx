'use client';

import * as React from 'react';

import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { Modal } from '@/components/ui/Modal';
import { groups as groupsApi } from '@/lib/api';
import { useContactsStore } from '@/stores/contacts';
import type { Contact } from '@/types/api';

export interface JoinGroupDialogProps {
	open: boolean;
	onClose: () => void;
	onJoined?: (c: Contact) => void;
}

// JoinGroupDialog: input link/code → POST /api/groups/join. Backend handle
// strip prefix `https://chat.whatsapp.com/` jika user paste full URL.
export function JoinGroupDialog({ open, onClose, onJoined }: JoinGroupDialogProps) {
	const upsert = useContactsStore((s) => s.upsert);
	const setActive = useContactsStore((s) => s.setActive);

	const [code, setCode] = React.useState('');
	const [submitting, setSubmitting] = React.useState(false);
	const [error, setError] = React.useState<string | null>(null);

	React.useEffect(() => {
		if (open) {
			setCode('');
			setError(null);
		}
	}, [open]);

	async function submit() {
		setError(null);
		const trimmed = code.trim();
		if (!trimmed) {
			setError('Masukkan kode atau link invite.');
			return;
		}
		setSubmitting(true);
		try {
			const c = await groupsApi.join(trimmed);
			upsert(c);
			setActive(c.id);
			onJoined?.(c);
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
			title="Gabung Group via Link"
			footer={
				<>
					<Button variant="ghost" onClick={onClose} disabled={submitting}>
						Batal
					</Button>
					<Button onClick={submit} disabled={submitting || !code.trim()}>
						{submitting ? 'Bergabung...' : 'Gabung'}
					</Button>
				</>
			}
		>
			<div className="space-y-3">
				<div>
					<label className="mb-1 block text-xs font-medium text-wa-subtext">Link atau Kode Invite</label>
					<Input
						value={code}
						onChange={(e) => setCode(e.target.value)}
						placeholder="https://chat.whatsapp.com/..."
						autoFocus
					/>
					<div className="mt-1 text-[11px] text-wa-subtext">Tempel link invite WhatsApp lengkap, atau hanya kode setelah <code>chat.whatsapp.com/</code>.</div>
				</div>
				{error && <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">{error}</div>}
			</div>
		</Modal>
	);
}
