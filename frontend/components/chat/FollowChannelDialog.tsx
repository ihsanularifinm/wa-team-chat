'use client';

import * as React from 'react';
import { CheckCircle2, Loader2, Users } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { Modal } from '@/components/ui/Modal';
import { newsletters as newslettersApi } from '@/lib/api';
import { useContactsStore } from '@/stores/contacts';
import type { Contact } from '@/types/api';

export interface FollowChannelDialogProps {
	open: boolean;
	onClose: () => void;
	onFollowed?: (c: Contact) => void;
}

// FollowChannelDialog: input link/kode invite WA Channel.
// Step 1: Preview → tampilkan nama, jumlah subscriber, verified.
// Step 2: Konfirmasi → POST /api/newsletters/follow.
//
// Backend handle strip prefix `https://whatsapp.com/channel/` jika full URL.
export function FollowChannelDialog({ open, onClose, onFollowed }: FollowChannelDialogProps) {
	const upsert = useContactsStore((s) => s.upsert);

	const [code, setCode] = React.useState('');
	const [preview, setPreview] = React.useState<Contact | null>(null);
	const [previewing, setPreviewing] = React.useState(false);
	const [submitting, setSubmitting] = React.useState(false);
	const [error, setError] = React.useState<string | null>(null);

	React.useEffect(() => {
		if (open) {
			setCode('');
			setPreview(null);
			setError(null);
		}
	}, [open]);

	async function doPreview() {
		setError(null);
		const trimmed = code.trim();
		if (!trimmed) {
			setError('Masukkan kode atau link invite.');
			return;
		}
		setPreviewing(true);
		try {
			const c = await newslettersApi.preview(trimmed);
			setPreview(c);
		} catch (e) {
			setError((e as Error).message);
		} finally {
			setPreviewing(false);
		}
	}

	async function doFollow() {
		setError(null);
		const trimmed = code.trim();
		setSubmitting(true);
		try {
			const res = await newslettersApi.follow({ invite: trimmed });
			// Backend bisa return Contact lengkap (FollowByInvite) — kalau yes, upsert.
			if (res && typeof res === 'object' && 'id' in res) {
				const c = res as Contact;
				upsert(c);
				onFollowed?.(c);
			}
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
			title="Follow Channel"
			footer={
				<>
					<Button variant="ghost" onClick={onClose} disabled={submitting || previewing}>
						Batal
					</Button>
					{!preview ? (
						<Button onClick={doPreview} disabled={previewing || !code.trim()}>
							{previewing ? 'Memeriksa...' : 'Periksa'}
						</Button>
					) : (
						<Button onClick={doFollow} disabled={submitting}>
							{submitting ? 'Mengikuti...' : 'Follow'}
						</Button>
					)}
				</>
			}
		>
			<div className="space-y-3">
				<div>
					<label className="mb-1 block text-xs font-medium text-wa-subtext">Link atau Kode Invite Channel</label>
					<Input
						value={code}
						onChange={(e) => {
							setCode(e.target.value);
							setPreview(null);
						}}
						placeholder="https://whatsapp.com/channel/..."
						autoFocus
						disabled={previewing || submitting}
					/>
					<div className="mt-1 text-[11px] text-wa-subtext">
						Tempel link invite WA Channel lengkap, atau hanya kode setelah <code>whatsapp.com/channel/</code>.
					</div>
				</div>

				{previewing && (
					<div className="flex items-center gap-2 rounded-md bg-wa-panel px-3 py-2 text-xs text-wa-subtext">
						<Loader2 className="h-3 w-3 animate-spin" /> Mengambil info channel...
					</div>
				)}

				{preview && (
					<div className="flex items-start gap-3 rounded-md border border-wa-divider bg-wa-panel px-3 py-3">
						<Avatar name={preview.name || preview.jid} size={48} />
						<div className="min-w-0 flex-1">
							<div className="flex items-center gap-1 truncate text-sm font-medium text-wa-text">
								{preview.name || preview.jid}
								{preview.newsletter_verified && <CheckCircle2 className="h-3.5 w-3.5 text-wa-accent" />}
							</div>
							{preview.newsletter_subscribers != null && (
								<div className="mt-0.5 flex items-center gap-1 text-xs text-wa-subtext">
									<Users className="h-3 w-3" /> {preview.newsletter_subscribers.toLocaleString('id-ID')} subscriber
								</div>
							)}
						</div>
					</div>
				)}

				{error && <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">{error}</div>}
			</div>
		</Modal>
	);
}
