'use client';

import * as React from 'react';
import { Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { Modal } from '@/components/ui/Modal';
import { routeRules as api } from '@/lib/api';
import type { GroupOption, RouteKind, RouteLog, RouteRule, RouteRuleInput } from '@/types/api';

// Format tanggal Indonesia dd/mm/yyyy HH:mm (WIB).
function formatDateTime(iso: string): string {
	const d = new Date(iso);
	if (isNaN(d.getTime())) return '';
	const parts = new Intl.DateTimeFormat('id-ID', {
		timeZone: 'Asia/Jakarta',
		day: '2-digit',
		month: '2-digit',
		year: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
	}).formatToParts(d);
	const get = (t: string) => parts.find((p) => p.type === t)?.value ?? '';
	return `${get('day')}/${get('month')}/${get('year')} ${get('hour')}:${get('minute')}`;
}

// "6281234567890@s.whatsapp.net" -> "+6281234567890"
function formatJID(jid: string, groups: GroupOption[]): string {
	const g = groups.find((x) => x.jid === jid);
	if (g) return g.name;
	const [user, server] = jid.split('@');
	if (server === 's.whatsapp.net' || server === 'c.us') return '+' + user;
	return jid;
}

const EMPTY: RouteRuleInput = {
	name: '',
	kind: 'redirect',
	match_phone: '',
	match_text: '',
	target_jid: '',
	mask_personal: false,
	is_active: true,
	note: '',
};

const KIND_LABEL: Record<RouteKind, string> = {
	redirect: 'Alihkan ke grup',
	copy: 'Salin ke grup',
};

export function RouteManager() {
	const [rules, setRules] = React.useState<RouteRule[]>([]);
	const [groups, setGroups] = React.useState<GroupOption[]>([]);
	const [groupsError, setGroupsError] = React.useState<string | null>(null);
	const [logs, setLogs] = React.useState<RouteLog[]>([]);
	const [loading, setLoading] = React.useState(true);
	const [error, setError] = React.useState<string | null>(null);

	const [editing, setEditing] = React.useState<RouteRule | null>(null);
	const [formOpen, setFormOpen] = React.useState(false);
	const [form, setForm] = React.useState<RouteRuleInput>(EMPTY);
	const [saving, setSaving] = React.useState(false);
	const [formError, setFormError] = React.useState<string | null>(null);

	const load = React.useCallback(async () => {
		setLoading(true);
		setError(null);
		try {
			const [r, l] = await Promise.all([api.list(), api.logs(50)]);
			setRules(r.items);
			setLogs(l.items);
		} catch (e) {
			setError((e as Error).message);
		} finally {
			setLoading(false);
		}
		try {
			const g = await api.groups();
			setGroups(g.items);
			setGroupsError(null);
		} catch (e) {
			setGroupsError((e as Error).message);
		}
	}, []);

	React.useEffect(() => {
		void load();
	}, [load]);

	function openCreate() {
		setEditing(null);
		setForm(EMPTY);
		setFormError(null);
		setFormOpen(true);
	}

	function openEdit(r: RouteRule) {
		setEditing(r);
		setForm({
			name: r.name,
			kind: r.kind,
			match_phone: r.match_phone ?? '',
			match_text: r.match_text ?? '',
			target_jid: r.target_jid,
			mask_personal: r.mask_personal,
			is_active: r.is_active,
			note: r.note ?? '',
		});
		setFormError(null);
		setFormOpen(true);
	}

	async function save() {
		setSaving(true);
		setFormError(null);
		const payload: RouteRuleInput = {
			...form,
			match_phone: form.match_phone?.trim() || null,
			match_text: form.kind === 'copy' ? form.match_text?.trim() || null : null,
			note: form.note?.trim() || null,
		};
		try {
			if (editing) await api.update(editing.id, payload);
			else await api.create(payload);
			setFormOpen(false);
			await load();
		} catch (e) {
			setFormError((e as Error).message);
		} finally {
			setSaving(false);
		}
	}

	async function toggleActive(r: RouteRule) {
		try {
			await api.update(r.id, {
				name: r.name,
				kind: r.kind,
				match_phone: r.match_phone ?? null,
				match_text: r.match_text ?? null,
				target_jid: r.target_jid,
				mask_personal: r.mask_personal,
				is_active: !r.is_active,
				note: r.note ?? null,
			});
			await load();
		} catch (e) {
			alert((e as Error).message);
		}
	}

	async function remove(r: RouteRule) {
		if (!confirm('Hapus aturan "' + r.name + '"? Kiriman berikutnya tidak lagi dialihkan atau disalin.')) return;
		try {
			await api.remove(r.id);
			await load();
		} catch (e) {
			alert((e as Error).message);
		}
	}

	const set = <K extends keyof RouteRuleInput>(k: K, v: RouteRuleInput[K]) => setForm((f) => ({ ...f, [k]: v }));

	return (
		<div className="space-y-6">
			<div className="rounded-xl border border-wa-divider bg-white p-6 shadow-sm">
				<div className="mb-4 flex items-start justify-between gap-4">
					<div>
						<h2 className="font-medium">Aturan</h2>
						<p className="mt-1 text-xs text-wa-subtext">
							Berlaku untuk pesan yang dikirim aplikasi lain lewat API WAHA. Aplikasi pengirim tidak tahu pesannya dialihkan atau disalin.
						</p>
					</div>
					<div className="flex shrink-0 gap-2">
						<Button variant="secondary" onClick={() => void load()} disabled={loading}>
							<RefreshCw className="h-4 w-4" /> Muat ulang
						</Button>
						<Button onClick={openCreate}>
							<Plus className="h-4 w-4" /> Tambah aturan
						</Button>
					</div>
				</div>

				{error && <div className="mb-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">Gagal memuat aturan: {error}</div>}

				{loading && rules.length === 0 ? (
					<div className="py-6 text-center text-sm text-wa-subtext">Memuat aturan...</div>
				) : rules.length === 0 ? (
					<div className="py-6 text-center text-sm text-wa-subtext">Belum ada aturan. Semua pesan dikirim ke nomor tujuan aslinya.</div>
				) : (
					<div className="overflow-x-auto">
						<table className="w-full text-sm">
							<thead>
								<tr className="border-b border-wa-divider text-left text-xs text-wa-subtext">
									<th className="py-2 pr-3 font-medium">Nama</th>
									<th className="py-2 pr-3 font-medium">Jenis</th>
									<th className="py-2 pr-3 font-medium">Syarat</th>
									<th className="py-2 pr-3 font-medium">Grup tujuan</th>
									<th className="py-2 pr-3 font-medium">Status</th>
									<th className="py-2 font-medium" />
								</tr>
							</thead>
							<tbody>
								{rules.map((r) => (
									<tr key={r.id} className="border-b border-wa-divider/60 align-top">
										<td className="py-2 pr-3">
											<div className="font-medium text-wa-text">{r.name}</div>
											{r.note && <div className="text-xs text-wa-subtext">{r.note}</div>}
										</td>
										<td className="py-2 pr-3">{KIND_LABEL[r.kind]}</td>
										<td className="py-2 pr-3 text-xs">
											{r.match_phone && <div>Nomor: +{r.match_phone}</div>}
											{r.match_text && <div>Teks memuat: {r.match_text.split('|').join(' / ')}</div>}
											{r.mask_personal && <div className="text-amber-700">Data pribadi disembunyikan</div>}
										</td>
										<td className="py-2 pr-3">{r.target_name || formatJID(r.target_jid, groups)}</td>
										<td className="py-2 pr-3">
											<button
												type="button"
												onClick={() => void toggleActive(r)}
												className={'rounded-full px-2 py-0.5 text-xs font-medium ' + (r.is_active ? 'bg-emerald-50 text-emerald-700' : 'bg-gray-100 text-gray-600')}
												title={r.is_active ? 'Klik untuk menonaktifkan' : 'Klik untuk mengaktifkan'}
											>
												{r.is_active ? 'Aktif' : 'Nonaktif'}
											</button>
										</td>
										<td className="py-2 text-right whitespace-nowrap">
											<button type="button" onClick={() => openEdit(r)} className="rounded p-1.5 text-wa-subtext hover:bg-wa-divider/60" title="Ubah">
												<Pencil className="h-4 w-4" />
											</button>
											<button type="button" onClick={() => void remove(r)} className="rounded p-1.5 text-wa-subtext hover:bg-red-50 hover:text-red-600" title="Hapus">
												<Trash2 className="h-4 w-4" />
											</button>
										</td>
									</tr>
								))}
							</tbody>
						</table>
					</div>
				)}
			</div>

			<div className="rounded-xl border border-wa-divider bg-white p-6 shadow-sm">
				<h2 className="mb-1 font-medium">Riwayat pengalihan</h2>
				<p className="mb-4 text-xs text-wa-subtext">50 pesan terakhir yang dialihkan atau disalin ke grup.</p>
				{logs.length === 0 ? (
					<div className="py-6 text-center text-sm text-wa-subtext">Belum ada pesan yang dialihkan atau disalin.</div>
				) : (
					<div className="overflow-x-auto">
						<table className="w-full text-sm">
							<thead>
								<tr className="border-b border-wa-divider text-left text-xs text-wa-subtext">
									<th className="py-2 pr-3 font-medium">Waktu</th>
									<th className="py-2 pr-3 font-medium">Aturan</th>
									<th className="py-2 pr-3 font-medium">Tujuan asli</th>
									<th className="py-2 pr-3 font-medium">Dikirim ke</th>
									<th className="py-2 font-medium">Hasil</th>
								</tr>
							</thead>
							<tbody>
								{logs.map((l) => (
									<tr key={l.id} className="border-b border-wa-divider/60 align-top">
										<td className="py-2 pr-3 whitespace-nowrap">{formatDateTime(l.created_at)}</td>
										<td className="py-2 pr-3">
											{l.rule_name}
											<div className="text-xs text-wa-subtext">{KIND_LABEL[l.action]}</div>
										</td>
										<td className="py-2 pr-3">{formatJID(l.original_jid, groups)}</td>
										<td className="py-2 pr-3">{formatJID(l.target_jid, groups)}</td>
										<td className="py-2">
											{l.status === 'sent' ? <span className="text-emerald-700">Terkirim</span> : <span className="text-red-700" title={l.error}>Gagal</span>}
											{l.masked && <div className="text-xs text-wa-subtext">data pribadi disembunyikan</div>}
										</td>
									</tr>
								))}
							</tbody>
						</table>
					</div>
				)}
			</div>

			<Modal
				open={formOpen}
				onClose={() => setFormOpen(false)}
				title={editing ? 'Ubah aturan' : 'Tambah aturan'}
				className="max-w-lg"
				footer={
					<>
						<Button variant="secondary" onClick={() => setFormOpen(false)} disabled={saving}>
							Batal
						</Button>
						<Button onClick={() => void save()} disabled={saving || !form.name.trim() || !form.target_jid}>
							{saving ? 'Menyimpan...' : 'Simpan'}
						</Button>
					</>
				}
			>
				<div className="space-y-4 text-sm">
					<label className="block">
						<span className="mb-1 block text-xs font-medium text-wa-subtext">Nama aturan</span>
						<Input value={form.name} onChange={(e) => set('name', e.target.value)} placeholder="mis. Grup wali kelas 7A" />
					</label>

					<fieldset>
						<legend className="mb-1 text-xs font-medium text-wa-subtext">Jenis</legend>
						<div className="space-y-1">
							<label className="flex items-start gap-2">
								<input type="radio" checked={form.kind === 'redirect'} onChange={() => set('kind', 'redirect')} className="mt-1" />
								<span>
									<b>Alihkan ke grup.</b> Pesan ke nomor alias dikirim ke grup, bukan ke nomor itu.
								</span>
							</label>
							<label className="flex items-start gap-2">
								<input type="radio" checked={form.kind === 'copy'} onChange={() => set('kind', 'copy')} className="mt-1" />
								<span>
									<b>Salin ke grup.</b> Pesan tetap ke nomor tujuan, salinannya dikirim juga ke grup pemantau.
								</span>
							</label>
						</div>
					</fieldset>

					<label className="block">
						<span className="mb-1 block text-xs font-medium text-wa-subtext">{form.kind === 'redirect' ? 'Nomor alias (wajib)' : 'Nomor tujuan (opsional)'}</span>
						<Input value={form.match_phone ?? ''} onChange={(e) => set('match_phone', e.target.value)} placeholder="6281234567890" inputMode="tel" />
						<span className="mt-1 block text-xs text-wa-subtext">
							{form.kind === 'redirect'
								? 'Nomor yang diisi di aplikasi sekolah sebagai tujuan. Pakai kode negara 62, tanpa 0 di depan.'
								: 'Kosongkan bila salinan berlaku untuk semua nomor yang teksnya cocok.'}
						</span>
					</label>

					{form.kind === 'copy' && (
						<label className="block">
							<span className="mb-1 block text-xs font-medium text-wa-subtext">Teks memuat (opsional)</span>
							<Input value={form.match_text ?? ''} onChange={(e) => set('match_text', e.target.value)} placeholder="Surat Peringatan|Rekap" />
							<span className="mt-1 block text-xs text-wa-subtext">Pisahkan beberapa kata dengan tanda |. Huruf besar dan kecil dianggap sama. Isi nomor, teks, atau keduanya.</span>
						</label>
					)}

					<label className="block">
						<span className="mb-1 block text-xs font-medium text-wa-subtext">Grup tujuan</span>
						{groups.length > 0 ? (
							<select value={form.target_jid} onChange={(e) => set('target_jid', e.target.value)} className="w-full rounded-md border border-wa-divider bg-white px-3 py-2">
								<option value="">Pilih grup...</option>
								{groups.map((g) => (
									<option key={g.jid} value={g.jid}>
										{g.name}
									</option>
								))}
								{form.target_jid && !groups.some((g) => g.jid === form.target_jid) && <option value={form.target_jid}>{form.target_jid}</option>}
							</select>
						) : (
							<Input value={form.target_jid} onChange={(e) => set('target_jid', e.target.value)} placeholder="120363...@g.us" />
						)}
						{groupsError && <span className="mt-1 block text-xs text-amber-700">Daftar grup belum bisa diambil (WhatsApp belum tersambung?). Isi ID grup secara manual.</span>}
					</label>

					<label className="flex items-start gap-2">
						<input type="checkbox" checked={form.mask_personal} onChange={(e) => set('mask_personal', e.target.checked)} className="mt-1" />
						<span>
							Sembunyikan data pribadi sebelum dikirim ke grup
							<span className="block text-xs text-wa-subtext">NIK, NISN, alamat, tanggal lahir, nomor HP, dan email diganti &quot;[disembunyikan]&quot;.</span>
						</span>
					</label>

					<label className="flex items-center gap-2">
						<input type="checkbox" checked={form.is_active} onChange={(e) => set('is_active', e.target.checked)} />
						<span>Aktif</span>
					</label>

					<label className="block">
						<span className="mb-1 block text-xs font-medium text-wa-subtext">Catatan (opsional)</span>
						<Input value={form.note ?? ''} onChange={(e) => set('note', e.target.value)} placeholder="mis. disetujui kepala sekolah" />
					</label>

					{formError && <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-red-700">{formError}</div>}
				</div>
			</Modal>
		</div>
	);
}
