'use client';

import * as React from 'react';
import { Loader2, Pencil, Plus, RefreshCw, Search, Trash2, KeyRound, ShieldCheck, ShieldAlert, User as UserIcon } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { Modal } from '@/components/ui/Modal';
import { ApiError, users as usersApi } from '@/lib/api';
import { cn } from '@/lib/utils';
import { useAuthStore } from '@/stores/auth';
import { ROLE_LABEL, ROLES } from '@/types/api';
import type { Role, User } from '@/types/api';

const PAGE_SIZE = 50;

// /admin/users — kelola akun (agent / admin / superadmin).
//
// Akses kontrol di backend (RequireAdmin + UserUseCase policy):
//   - Admin tidak melihat baris superadmin (di-filter di repo).
//   - Admin tidak boleh create/promote ke superadmin.
//   - Tidak boleh self-delete / self-deactivate.
//   - Tidak boleh hapus superadmin terakhir.
// UI di sini hanya cermin policy: tombol disabled + tooltip alasan, tapi
// keputusan akhir tetap server-side.
export default function AdminUsersPage() {
	const me = useAuthStore((s) => s.user);
	const isSuperAdmin = me?.role === 'superadmin';

	const [items, setItems] = React.useState<User[]>([]);
	const [total, setTotal] = React.useState(0);
	const [offset, setOffset] = React.useState(0);
	const [q, setQ] = React.useState('');
	const [qDebounced, setQDebounced] = React.useState('');
	const [loading, setLoading] = React.useState(false);
	const [error, setError] = React.useState<string | null>(null);

	// Dialog state — tunggal supaya tidak ada race antar modal.
	const [dialog, setDialog] = React.useState<
		| { kind: 'create' }
		| { kind: 'edit'; user: User }
		| { kind: 'reset'; user: User }
		| { kind: 'delete'; user: User }
		| null
	>(null);

	// Debounce search 300ms supaya tidak hit endpoint per keystroke.
	React.useEffect(() => {
		const t = setTimeout(() => {
			setQDebounced(q.trim());
			setOffset(0);
		}, 300);
		return () => clearTimeout(t);
	}, [q]);

	const refresh = React.useCallback(async () => {
		setLoading(true);
		setError(null);
		try {
			const res = await usersApi.list({ q: qDebounced || undefined, limit: PAGE_SIZE, offset });
			setItems(res.items);
			setTotal(res.total ?? res.items.length);
		} catch (e) {
			setError(e instanceof ApiError ? e.message : 'gagal memuat user');
		} finally {
			setLoading(false);
		}
	}, [qDebounced, offset]);

	React.useEffect(() => {
		void refresh();
	}, [refresh]);

	function closeDialog(reload = false) {
		setDialog(null);
		if (reload) void refresh();
	}

	const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));
	const currentPage = Math.floor(offset / PAGE_SIZE) + 1;

	return (
		<div className="space-y-6">
			<div className="flex flex-wrap items-center justify-between gap-3">
				<div>
					<h1 className="text-2xl font-semibold text-wa-text">Users</h1>
					<p className="text-sm text-wa-subtext">
						Kelola akun agent, admin{isSuperAdmin && ', dan superadmin'}.
					</p>
				</div>
				<div className="flex items-center gap-2">
					<Button variant="secondary" size="sm" onClick={() => void refresh()} disabled={loading}>
						{loading ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
						Refresh
					</Button>
					<Button size="sm" onClick={() => setDialog({ kind: 'create' })}>
						<Plus className="h-4 w-4" /> Tambah User
					</Button>
				</div>
			</div>

			{/* Search */}
			<div className="relative max-w-sm">
				<Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-wa-subtext" />
				<Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Cari username / nama..." className="pl-9" />
			</div>

			{error && (
				<div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">{error}</div>
			)}

			{/* Table */}
			<div className="overflow-x-auto rounded-xl border border-wa-divider bg-white shadow-sm">
				<table className="w-full text-sm">
					<thead className="bg-wa-panel/60 text-left text-xs uppercase tracking-wide text-wa-subtext">
						<tr>
							<th className="px-4 py-3 font-medium">Nama</th>
							<th className="px-4 py-3 font-medium">Username</th>
							<th className="px-4 py-3 font-medium">Role</th>
							<th className="px-4 py-3 font-medium">Status</th>
							<th className="px-4 py-3 font-medium">Dibuat</th>
							<th className="px-4 py-3 text-right font-medium">Aksi</th>
						</tr>
					</thead>
					<tbody className="divide-y divide-wa-divider">
						{items.length === 0 && !loading && (
							<tr>
								<td colSpan={6} className="px-4 py-12 text-center text-sm text-wa-subtext">
									Tidak ada user yang cocok.
								</td>
							</tr>
						)}
						{items.map((u) => {
							const isSelf = u.id === me?.id;
							const isSuperRow = u.role === 'superadmin';
							// Admin biasa harusnya tidak melihat baris superadmin (sudah di-filter
							// backend), tapi defensive di UI: kalau muncul, sembunyikan tombol.
							const canManage = isSuperAdmin || !isSuperRow;
							return (
								<tr key={u.id} className="hover:bg-wa-panel/30">
									<td className="px-4 py-3">
										<div className="flex items-center gap-2">
											<span className="inline-flex h-8 w-8 items-center justify-center rounded-full bg-wa-accent/10 text-xs font-semibold text-wa-accent">
												{initials(u.full_name)}
											</span>
											<span className="font-medium text-wa-text">{u.full_name}</span>
											{isSelf && (
												<span className="rounded-full border border-wa-divider bg-wa-panel px-1.5 py-0.5 text-[10px] font-medium uppercase text-wa-subtext">
													You
												</span>
											)}
										</div>
									</td>
									<td className="px-4 py-3 font-mono text-xs text-wa-subtext">{u.username}</td>
									<td className="px-4 py-3">
										<RoleBadge role={u.role} />
									</td>
									<td className="px-4 py-3">
										<span
											className={cn(
												'inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium',
												u.is_active ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-600',
											)}
										>
											{u.is_active ? 'Aktif' : 'Nonaktif'}
										</span>
									</td>
									<td className="px-4 py-3 text-xs text-wa-subtext">
										{new Date(u.created_at).toLocaleDateString()}
									</td>
									<td className="px-4 py-3">
										<div className="flex justify-end gap-1">
											<IconButton title="Edit" disabled={!canManage} onClick={() => setDialog({ kind: 'edit', user: u })}>
												<Pencil className="h-4 w-4" />
											</IconButton>
											<IconButton title="Reset password" disabled={!canManage} onClick={() => setDialog({ kind: 'reset', user: u })}>
												<KeyRound className="h-4 w-4" />
											</IconButton>
											<IconButton
												title={isSelf ? 'Tidak bisa hapus akun sendiri' : 'Hapus'}
												disabled={!canManage || isSelf}
												onClick={() => setDialog({ kind: 'delete', user: u })}
												danger
											>
												<Trash2 className="h-4 w-4" />
											</IconButton>
										</div>
									</td>
								</tr>
							);
						})}
					</tbody>
				</table>
			</div>

			{/* Pagination */}
			{total > PAGE_SIZE && (
				<div className="flex items-center justify-between">
					<div className="text-xs text-wa-subtext">
						Menampilkan {items.length} dari {total} user · Halaman {currentPage} / {totalPages}
					</div>
					<div className="flex gap-2">
						<Button
							variant="secondary"
							size="sm"
							disabled={offset === 0 || loading}
							onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
						>
							Sebelumnya
						</Button>
						<Button
							variant="secondary"
							size="sm"
							disabled={offset + PAGE_SIZE >= total || loading}
							onClick={() => setOffset(offset + PAGE_SIZE)}
						>
							Berikutnya
						</Button>
					</div>
				</div>
			)}

			{/* Dialogs */}
			{dialog?.kind === 'create' && (
				<CreateUserDialog allowSuperadmin={isSuperAdmin} onClose={(reload) => closeDialog(reload)} />
			)}
			{dialog?.kind === 'edit' && (
				<EditUserDialog user={dialog.user} allowSuperadmin={isSuperAdmin} isSelf={dialog.user.id === me?.id} onClose={(reload) => closeDialog(reload)} />
			)}
			{dialog?.kind === 'reset' && <ResetPasswordDialog user={dialog.user} onClose={(reload) => closeDialog(reload)} />}
			{dialog?.kind === 'delete' && <DeleteUserDialog user={dialog.user} onClose={(reload) => closeDialog(reload)} />}
		</div>
	);
}

// ---------- Sub components ----------

function IconButton({ children, danger, ...props }: { children: React.ReactNode; danger?: boolean } & React.ButtonHTMLAttributes<HTMLButtonElement>) {
	return (
		<button
			type="button"
			{...props}
			className={cn(
				'rounded p-2 transition disabled:cursor-not-allowed disabled:opacity-30',
				danger ? 'text-red-600 hover:bg-red-50' : 'text-wa-subtext hover:bg-wa-divider/60 hover:text-wa-text',
			)}
		>
			{children}
		</button>
	);
}

function RoleBadge({ role }: { role: Role }) {
	const map: Record<Role, { cls: string; icon: React.ReactNode; label: string }> = {
		superadmin: { cls: 'bg-purple-50 text-purple-700 ring-purple-200', icon: <ShieldAlert className="h-3 w-3" />, label: 'Superadmin' },
		admin: { cls: 'bg-indigo-50 text-indigo-700 ring-indigo-200', icon: <ShieldCheck className="h-3 w-3" />, label: 'Admin' },
		manager: { cls: 'bg-amber-50 text-amber-700 ring-amber-200', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.manager },
		lead: { cls: 'bg-sky-50 text-sky-700 ring-sky-200', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.lead },
		agent_l2: { cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.agent_l2 },
		agent_l1: { cls: 'bg-slate-50 text-slate-600 ring-slate-200', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.agent_l1 },
		qa: { cls: 'bg-pink-50 text-pink-700 ring-pink-200', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.qa },
		auditor: { cls: 'bg-gray-100 text-gray-700 ring-gray-300', icon: <UserIcon className="h-3 w-3" />, label: ROLE_LABEL.auditor },
	};
	const v = map[role] ?? map.agent_l1;
	return (
		<span className={cn('inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset', v.cls)}>
			{v.icon}
			{v.label}
		</span>
	);
}

// ---------- Dialogs ----------

interface CreateProps {
	allowSuperadmin: boolean;
	onClose: (reload?: boolean) => void;
}

function CreateUserDialog({ allowSuperadmin, onClose }: CreateProps) {
	const [username, setUsername] = React.useState('');
	const [password, setPassword] = React.useState('');
	const [fullName, setFullName] = React.useState('');
	const [role, setRole] = React.useState<Role>('agent_l1');
	const [busy, setBusy] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setBusy(true);
		setErr(null);
		try {
			await usersApi.create({ username: username.trim().toLowerCase(), password, full_name: fullName.trim(), role });
			onClose(true);
		} catch (e) {
			setErr(e instanceof ApiError ? e.message : 'gagal membuat user');
		} finally {
			setBusy(false);
		}
	}

	return (
		<Modal
			open
			onClose={() => onClose(false)}
			title="Tambah User"
			footer={
				<>
					<Button variant="ghost" size="sm" type="button" onClick={() => onClose(false)} disabled={busy}>
						Batal
					</Button>
					<Button size="sm" type="submit" form="create-user-form" disabled={busy}>
						{busy && <Loader2 className="h-4 w-4 animate-spin" />}
						Simpan
					</Button>
				</>
			}
		>
			<form id="create-user-form" onSubmit={submit} className="space-y-3">
				<Field label="Username" hint="Huruf kecil, tanpa spasi.">
					<Input value={username} onChange={(e) => setUsername(e.target.value)} required autoFocus />
				</Field>
				<Field label="Nama Lengkap">
					<Input value={fullName} onChange={(e) => setFullName(e.target.value)} required />
				</Field>
				<Field label="Password" hint="Minimal 6 karakter (validasi server).">
					<Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required />
				</Field>
				<Field label="Role">
					<RoleSelect value={role} onChange={setRole} allowSuperadmin={allowSuperadmin} />
				</Field>
				{err && <ErrorBox message={err} />}
			</form>
		</Modal>
	);
}

interface EditProps {
	user: User;
	allowSuperadmin: boolean;
	isSelf: boolean;
	onClose: (reload?: boolean) => void;
}

function EditUserDialog({ user, allowSuperadmin, isSelf, onClose }: EditProps) {
	const [fullName, setFullName] = React.useState(user.full_name);
	const [role, setRole] = React.useState<Role>(user.role);
	const [isActive, setIsActive] = React.useState(user.is_active);
	const [busy, setBusy] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setBusy(true);
		setErr(null);
		try {
			await usersApi.update(user.id, {
				full_name: fullName.trim() === user.full_name ? undefined : fullName.trim(),
				role: role === user.role ? undefined : role,
				is_active: isActive === user.is_active ? undefined : isActive,
			});
			onClose(true);
		} catch (e) {
			setErr(e instanceof ApiError ? e.message : 'gagal update user');
		} finally {
			setBusy(false);
		}
	}

	return (
		<Modal
			open
			onClose={() => onClose(false)}
			title={'Edit User: ' + user.username}
			footer={
				<>
					<Button variant="ghost" size="sm" type="button" onClick={() => onClose(false)} disabled={busy}>
						Batal
					</Button>
					<Button size="sm" type="submit" form="edit-user-form" disabled={busy}>
						{busy && <Loader2 className="h-4 w-4 animate-spin" />}
						Simpan
					</Button>
				</>
			}
		>
			<form id="edit-user-form" onSubmit={submit} className="space-y-3">
				<Field label="Nama Lengkap">
					<Input value={fullName} onChange={(e) => setFullName(e.target.value)} required />
				</Field>
				<Field label="Role">
					<RoleSelect value={role} onChange={setRole} allowSuperadmin={allowSuperadmin} />
				</Field>
				<Field label="Status">
					<label className="flex items-center gap-2 text-sm">
						<input
							type="checkbox"
							checked={isActive}
							onChange={(e) => setIsActive(e.target.checked)}
							disabled={isSelf}
							className="h-4 w-4 rounded border-wa-divider text-wa-accent focus:ring-wa-accent/40"
						/>
						<span>Akun aktif</span>
						{isSelf && <span className="text-xs text-wa-subtext">(tidak bisa nonaktifkan diri sendiri)</span>}
					</label>
				</Field>
				{err && <ErrorBox message={err} />}
			</form>
		</Modal>
	);
}

function ResetPasswordDialog({ user, onClose }: { user: User; onClose: (reload?: boolean) => void }) {
	const [pwd, setPwd] = React.useState('');
	const [busy, setBusy] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	async function submit(e: React.FormEvent) {
		e.preventDefault();
		setBusy(true);
		setErr(null);
		try {
			await usersApi.resetPassword(user.id, pwd);
			onClose(false);
			alert('Password berhasil di-reset.');
		} catch (e) {
			setErr(e instanceof ApiError ? e.message : 'gagal reset password');
		} finally {
			setBusy(false);
		}
	}

	return (
		<Modal
			open
			onClose={() => onClose(false)}
			title={'Reset Password: ' + user.username}
			footer={
				<>
					<Button variant="ghost" size="sm" type="button" onClick={() => onClose(false)} disabled={busy}>
						Batal
					</Button>
					<Button size="sm" type="submit" form="reset-pwd-form" disabled={busy || !pwd}>
						{busy && <Loader2 className="h-4 w-4 animate-spin" />}
						Reset
					</Button>
				</>
			}
		>
			<form id="reset-pwd-form" onSubmit={submit} className="space-y-3">
				<p className="text-sm text-wa-subtext">
					Set password baru untuk <span className="font-mono text-wa-text">{user.username}</span>. User akan tetap login pada session aktif sampai logout manual.
				</p>
				<Field label="Password Baru">
					<Input type="password" value={pwd} onChange={(e) => setPwd(e.target.value)} required autoFocus />
				</Field>
				{err && <ErrorBox message={err} />}
			</form>
		</Modal>
	);
}

function DeleteUserDialog({ user, onClose }: { user: User; onClose: (reload?: boolean) => void }) {
	const [busy, setBusy] = React.useState(false);
	const [err, setErr] = React.useState<string | null>(null);

	async function confirm() {
		setBusy(true);
		setErr(null);
		try {
			await usersApi.remove(user.id);
			onClose(true);
		} catch (e) {
			setErr(e instanceof ApiError ? e.message : 'gagal menghapus user');
			setBusy(false);
		}
	}

	return (
		<Modal
			open
			onClose={() => onClose(false)}
			title="Hapus User"
			footer={
				<>
					<Button variant="ghost" size="sm" type="button" onClick={() => onClose(false)} disabled={busy}>
						Batal
					</Button>
					<Button variant="danger" size="sm" type="button" onClick={confirm} disabled={busy}>
						{busy && <Loader2 className="h-4 w-4 animate-spin" />}
						Hapus
					</Button>
				</>
			}
		>
			<p className="text-sm text-wa-text">
				Yakin ingin menghapus user <span className="font-mono">{user.username}</span> ({user.full_name})?
			</p>
			<p className="mt-2 text-xs text-wa-subtext">
				Akun akan dihapus permanen. Pesan terkirim oleh user ini tetap tersimpan tapi tanpa nama agent.
			</p>
			{err && <div className="mt-3"><ErrorBox message={err} /></div>}
		</Modal>
	);
}

// ---------- Field wrapper ----------

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
	return (
		<label className="block">
			<div className="mb-1 text-xs font-medium uppercase tracking-wide text-wa-subtext">{label}</div>
			{children}
			{hint && <div className="mt-1 text-xs text-wa-subtext">{hint}</div>}
		</label>
	);
}

function RoleSelect({ value, onChange, allowSuperadmin }: { value: Role; onChange: (r: Role) => void; allowSuperadmin: boolean }) {
	return (
		<select
			value={value}
			onChange={(e) => onChange(e.target.value as Role)}
			className="h-10 w-full rounded-md border border-wa-divider bg-white px-3 text-sm text-wa-text focus:border-wa-accent focus:outline-none focus:ring-2 focus:ring-wa-accent/40"
		>
			{ROLES.filter((r) => r !== 'superadmin' || allowSuperadmin).map((r) => (
				<option key={r} value={r}>
					{ROLE_LABEL[r]}
				</option>
			))}
		</select>
	);
}

function ErrorBox({ message }: { message: string }) {
	return <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">{message}</div>;
}

function initials(name: string): string {
	const parts = name.trim().split(/\s+/);
	if (parts.length === 0) return '?';
	if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
	return (parts[0][0] + parts[1][0]).toUpperCase();
}
