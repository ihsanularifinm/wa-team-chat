'use client';

import * as React from 'react';
import { Camera, Check, Copy, LogOut, RefreshCw, Trash, UserMinus, UserPlus, Users, X } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { groups as groupsApi, type GroupInfoResponse, type GroupParticipant } from '@/lib/api';
import { jidToPhone } from '@/lib/utils';
import { useContactsStore } from '@/stores/contacts';
import type { Contact } from '@/types/api';

export interface GroupInfoPanelProps {
	contact: Contact;
	open: boolean;
	onClose: () => void;
}

// GroupInfoPanel: slide-over panel kanan untuk kelola group.
// Berisi avatar/nama/deskripsi (inline edit), invite link (copy/reset),
// member list dengan promote/demote/kick, dan tombol leave group.
//
// Realtime info di-fetch dari endpoint `/api/groups/{id}/info` (panggil
// whatsmeow GetGroupInfo). UI me-render Participants apa adanya.
export function GroupInfoPanel({ contact, open, onClose }: GroupInfoPanelProps) {
	const patchContact = useContactsStore((s) => s.patch);
	const setActive = useContactsStore((s) => s.setActive);

	const [info, setInfo] = React.useState<GroupInfoResponse | null>(null);
	const [loading, setLoading] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	const [name, setName] = React.useState(contact.name || '');
	const [editingName, setEditingName] = React.useState(false);
	const [topic, setTopic] = React.useState('');
	const [editingTopic, setEditingTopic] = React.useState(false);

	const [inviteLink, setInviteLink] = React.useState<string | null>(null);
	const [inviteLoading, setInviteLoading] = React.useState(false);
	const [copied, setCopied] = React.useState(false);

	const [showAdd, setShowAdd] = React.useState(false);
	const [addPhones, setAddPhones] = React.useState('');
	const [busyAction, setBusyAction] = React.useState(false);
	const photoInputRef = React.useRef<HTMLInputElement>(null);

	// Re-load saat kontak berubah / panel dibuka.
	React.useEffect(() => {
		if (!open || !contact.is_group) return;
		let cancelled = false;
		(async () => {
			setLoading(true);
			setErr(null);
			try {
				const data = await groupsApi.info(contact.id);
				if (cancelled) return;
				setInfo(data);
				setName(data.Name || contact.name || '');
				setTopic(data.Topic || '');
			} catch (e) {
				if (cancelled) return;
				setErr((e as Error).message);
			} finally {
				if (!cancelled) setLoading(false);
			}
		})();
		return () => {
			cancelled = true;
		};
	}, [open, contact.id, contact.is_group, contact.name]);

	// Cek apakah kita admin di group ini. Logic: cari participant dengan
	// JID yang user-part-nya match own JID (kita simpan di Contact.Phone untuk
	// own DM, tapi here we don't have own JID — fallback ke flag lain).
	// MVP: kalau OwnerJID match contact (we created it) atau IsAdmin di list,
	// anggap admin. Karena UI ini dipakai semua agent yang share account WA,
	// keputusan admin ditentukan di server (action akan fail kalau bukan admin).
	const meAdmin = React.useMemo(() => {
		if (!info) return false;
		// Tanpa ownJID kita tidak tau pasti — biarkan tombol-tombol selalu muncul,
		// server akan menolak kalau memang bukan admin.
		return true;
	}, [info]);

	async function saveName() {
		const trimmed = name.trim();
		if (!trimmed || trimmed === (info?.Name || contact.name)) {
			setEditingName(false);
			return;
		}
		setBusyAction(true);
		try {
			await groupsApi.rename(contact.id, trimmed);
			patchContact(contact.id, { name: trimmed });
			setEditingName(false);
			setInfo((prev) => (prev ? { ...prev, Name: trimmed } : prev));
		} catch (e) {
			alert('Gagal rename: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	async function saveTopic() {
		setBusyAction(true);
		try {
			await groupsApi.editTopic(contact.id, topic);
			setInfo((prev) => (prev ? { ...prev, Topic: topic } : prev));
			setEditingTopic(false);
		} catch (e) {
			alert('Gagal update deskripsi: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	async function loadInviteLink(reset = false) {
		setInviteLoading(true);
		try {
			const r = await groupsApi.inviteLink(contact.id, reset);
			setInviteLink(r.link);
		} catch (e) {
			alert('Gagal ambil invite link: ' + (e as Error).message);
		} finally {
			setInviteLoading(false);
		}
	}

	async function copyLink() {
		if (!inviteLink) return;
		const fullUrl = inviteLink.startsWith('http') ? inviteLink : 'https://chat.whatsapp.com/' + inviteLink;
		try {
			await navigator.clipboard.writeText(fullUrl);
			setCopied(true);
			setTimeout(() => setCopied(false), 2000);
		} catch {
			// fallback: tampilkan di prompt supaya user bisa Ctrl+C manual
			window.prompt('Copy link:', fullUrl);
		}
	}

	async function uploadPhoto(file: File) {
		setBusyAction(true);
		try {
			await groupsApi.setPhoto(contact.id, file);
			// Avatar URL akan di-update via OnPicture event handler di backend.
		} catch (e) {
			alert('Gagal upload foto: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	async function leaveGroup() {
		if (!confirm('Yakin keluar dari group ini? Pesan history tetap tersimpan, tapi kamu tidak bisa kirim/terima pesan baru sampai bergabung lagi.')) return;
		setBusyAction(true);
		try {
			await groupsApi.leave(contact.id);
			onClose();
			setActive(null);
		} catch (e) {
			alert('Gagal keluar: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	async function addMembers() {
		const phones = addPhones
			.split(/[\s,;]+/)
			.map((s) => s.trim().replace(/^\+/, ''))
			.filter(Boolean);
		if (phones.length === 0) return;
		setBusyAction(true);
		try {
			await groupsApi.addMembers(contact.id, phones);
			setAddPhones('');
			setShowAdd(false);
			// Refresh info
			const data = await groupsApi.info(contact.id);
			setInfo(data);
		} catch (e) {
			alert('Gagal tambah member: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	async function memberAction(p: GroupParticipant, action: 'promote' | 'demote' | 'remove') {
		// Convert JID → phone (user part).
		const phone = (p.JID || '').split('@')[0];
		if (!phone) return;
		const verb = action === 'promote' ? 'jadikan admin' : action === 'demote' ? 'cabut admin' : 'kick dari group';
		if (!confirm('Yakin ' + verb + ' ' + (p.DisplayName || phoneFmt(phone)) + '?')) return;
		setBusyAction(true);
		try {
			if (action === 'promote') await groupsApi.promoteMembers(contact.id, [phone]);
			else if (action === 'demote') await groupsApi.demoteMembers(contact.id, [phone]);
			else await groupsApi.removeMembers(contact.id, [phone]);
			const data = await groupsApi.info(contact.id);
			setInfo(data);
		} catch (e) {
			alert('Gagal: ' + (e as Error).message);
		} finally {
			setBusyAction(false);
		}
	}

	if (!open) return null;

	return (
		<>
			<button type="button" aria-label="Tutup" onClick={onClose} className="absolute inset-0 z-30 bg-black/30" />
			<aside className="absolute right-0 top-0 z-40 flex h-full w-[400px] flex-col bg-white shadow-2xl">
				<header className="flex items-center justify-between border-b border-wa-divider px-4 py-3">
					<div className="text-sm font-semibold text-wa-text">Info Group</div>
					<button onClick={onClose} className="rounded p-1 text-wa-subtext hover:bg-wa-divider/60">
						<X className="h-4 w-4" />
					</button>
				</header>

				<div className="flex-1 overflow-y-auto">
					<div className="flex flex-col items-center gap-2 border-b border-wa-divider px-4 py-6">
						<div className="relative">
							<Avatar src={contact.avatar_url} name={contact.name || contact.jid} isGroup size={96} />
							<button
								onClick={() => photoInputRef.current?.click()}
								className="absolute bottom-0 right-0 rounded-full bg-wa-accent p-1.5 text-white shadow hover:bg-wa-accent-dark disabled:opacity-50"
								disabled={busyAction}
								title="Ganti foto group"
							>
								<Camera className="h-3.5 w-3.5" />
							</button>
							<input
								ref={photoInputRef}
								type="file"
								accept="image/*"
								className="hidden"
								onChange={(e) => {
									const f = e.target.files?.[0];
									if (f) void uploadPhoto(f);
									if (e.target) e.target.value = '';
								}}
							/>
						</div>

						{editingName ? (
							<div className="flex w-full items-center gap-1">
								<Input value={name} onChange={(e) => setName(e.target.value)} maxLength={25} autoFocus />
								<button onClick={saveName} disabled={busyAction} className="rounded p-1.5 text-emerald-600 hover:bg-wa-divider/60">
									<Check className="h-4 w-4" />
								</button>
								<button onClick={() => { setName(info?.Name || contact.name || ''); setEditingName(false); }} className="rounded p-1.5 text-wa-subtext hover:bg-wa-divider/60">
									<X className="h-4 w-4" />
								</button>
							</div>
						) : (
							<button onClick={() => setEditingName(true)} className="text-base font-semibold text-wa-text hover:underline">
								{info?.Name || contact.name || 'Tanpa Nama'}
							</button>
						)}
						<div className="text-xs text-wa-subtext">{info?.ParticipantCount ?? '...'} anggota</div>
					</div>

					<section className="border-b border-wa-divider px-4 py-3">
						<div className="mb-1 text-xs font-medium text-wa-subtext">Deskripsi</div>
						{editingTopic ? (
							<div className="space-y-2">
								<textarea value={topic} onChange={(e) => setTopic(e.target.value)} rows={3} className="w-full resize-none rounded-md border border-wa-divider bg-white px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-wa-accent/40" />
								<div className="flex gap-2">
									<Button size="sm" onClick={saveTopic} disabled={busyAction}>Simpan</Button>
									<Button size="sm" variant="ghost" onClick={() => { setTopic(info?.Topic || ''); setEditingTopic(false); }}>Batal</Button>
								</div>
							</div>
						) : (
							<button onClick={() => setEditingTopic(true)} className="block w-full text-left text-sm text-wa-text hover:bg-wa-panel rounded px-2 py-1">
								{info?.Topic || <span className="text-wa-subtext italic">Klik untuk tambah deskripsi</span>}
							</button>
						)}
					</section>

					<section className="border-b border-wa-divider px-4 py-3">
						<div className="mb-2 flex items-center justify-between">
							<div className="text-xs font-medium text-wa-subtext">Link Invite</div>
							{inviteLink && (
								<button onClick={() => loadInviteLink(true)} disabled={inviteLoading} className="text-xs text-wa-accent hover:underline">
									Reset
								</button>
							)}
						</div>
						{inviteLink ? (
							<div className="flex items-center gap-2 rounded-md border border-wa-divider bg-wa-panel px-2 py-1.5">
								<div className="min-w-0 flex-1 truncate font-mono text-xs">{inviteLink.startsWith('http') ? inviteLink : 'https://chat.whatsapp.com/' + inviteLink}</div>
								<button onClick={copyLink} className="rounded p-1 text-wa-subtext hover:bg-white" title="Copy">
									{copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
								</button>
							</div>
						) : (
							<Button size="sm" variant="secondary" onClick={() => loadInviteLink(false)} disabled={inviteLoading}>
								<RefreshCw className={'h-3.5 w-3.5 ' + (inviteLoading ? 'animate-spin' : '')} /> {inviteLoading ? 'Memuat...' : 'Tampilkan Link'}
							</Button>
						)}
					</section>

					<section className="px-4 py-3">
						<div className="mb-2 flex items-center justify-between">
							<div className="text-xs font-medium text-wa-subtext flex items-center gap-1.5"><Users className="h-3.5 w-3.5" /> Anggota ({info?.ParticipantCount ?? 0})</div>
							{meAdmin && (
								<button onClick={() => setShowAdd((v) => !v)} className="text-xs text-wa-accent hover:underline">
									<UserPlus className="mr-0.5 inline h-3 w-3" /> Tambah
								</button>
							)}
						</div>
						{showAdd && (
							<div className="mb-3 space-y-2 rounded-md border border-wa-divider bg-wa-panel p-2">
								<Input value={addPhones} onChange={(e) => setAddPhones(e.target.value)} placeholder="+62 812..., +62 856..." />
								<div className="flex gap-2">
									<Button size="sm" onClick={addMembers} disabled={busyAction || !addPhones.trim()}>Tambah</Button>
									<Button size="sm" variant="ghost" onClick={() => { setAddPhones(''); setShowAdd(false); }}>Batal</Button>
								</div>
								<div className="text-[11px] text-wa-subtext">Pisahkan beberapa nomor dengan koma atau spasi.</div>
							</div>
						)}

						{loading ? (
							<div className="py-4 text-center text-xs text-wa-subtext">Memuat...</div>
						) : err ? (
							<div className="rounded-md bg-red-50 px-2 py-1.5 text-xs text-red-700">{err}</div>
						) : (
							<ul className="divide-y divide-wa-divider/40">
								{(info?.Participants || []).map((p) => {
									const phone = (p.JID || '').split('@')[0];
									const isAdmin = p.IsAdmin || p.IsSuperAdmin;
									return (
										<li key={p.JID} className="flex items-center gap-3 py-2">
											<Avatar name={p.DisplayName || phone} size={36} />
											<div className="min-w-0 flex-1">
												<div className="truncate text-sm font-medium text-wa-text flex items-center gap-1">
													{p.DisplayName || phoneFmt(phone)}
													{isAdmin && <span className="rounded-full bg-emerald-100 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-700">{p.IsSuperAdmin ? 'Owner' : 'Admin'}</span>}
												</div>
												<div className="truncate text-xs text-wa-subtext">{phoneFmt(phone)}</div>
											</div>
											{meAdmin && !p.IsSuperAdmin && (
												<div className="flex gap-1">
													{!isAdmin ? (
														<button onClick={() => memberAction(p, 'promote')} disabled={busyAction} className="rounded p-1 text-emerald-600 hover:bg-wa-divider/60" title="Jadikan admin">
															<UserPlus className="h-4 w-4" />
														</button>
													) : (
														<button onClick={() => memberAction(p, 'demote')} disabled={busyAction} className="rounded p-1 text-amber-600 hover:bg-wa-divider/60" title="Cabut admin">
															<UserMinus className="h-4 w-4" />
														</button>
													)}
													<button onClick={() => memberAction(p, 'remove')} disabled={busyAction} className="rounded p-1 text-red-600 hover:bg-wa-divider/60" title="Keluarkan">
														<Trash className="h-4 w-4" />
													</button>
												</div>
											)}
										</li>
									);
								})}
							</ul>
						)}
					</section>
				</div>

				<footer className="border-t border-wa-divider px-4 py-3">
					<Button variant="danger" className="w-full" onClick={leaveGroup} disabled={busyAction}>
						<LogOut className="h-4 w-4" /> Keluar dari Group
					</Button>
				</footer>
			</aside>
		</>
	);
}

function phoneFmt(phone: string): string {
	if (!phone) return '';
	return jidToPhone(phone + '@s.whatsapp.net');
}
