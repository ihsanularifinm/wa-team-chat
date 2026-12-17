'use client';

import * as React from 'react';

import { canViewAuditLog, isAdminOrAbove, roleLabel } from '@/types/api';
import { CircleDot, LogOut, Megaphone, Plus, Search, Settings, UserPlus, Users, X } from 'lucide-react';
import { useRouter } from 'next/navigation';

import { Avatar } from '@/components/ui/Avatar';
import { Badge } from '@/components/ui/Badge';
import { ContactItem } from '@/components/chat/ContactItem';
import { CreateGroupDialog } from '@/components/chat/CreateGroupDialog';
import { Input } from '@/components/ui/Input';
import { JoinGroupDialog } from '@/components/chat/JoinGroupDialog';
import { FollowChannelDialog } from '@/components/chat/FollowChannelDialog';
import { StatusPanel } from '@/components/chat/StatusPanel';
import { useAuthStore } from '@/stores/auth';
import { useContactsStore } from '@/stores/contacts';
import { useTagsStore } from '@/stores/tags';
import { cn } from '@/lib/utils';

const TABS: Array<{ id: 'mine' | 'unassigned' | 'all' | 'newsletters'; label: string }> = [
	{ id: 'mine', label: 'Saya' },
	{ id: 'unassigned', label: 'Belum di-claim' },
	{ id: 'all', label: 'Semua' },
	{ id: 'newsletters', label: 'Channels' },
];

export function Sidebar() {
	const router = useRouter();
	const user = useAuthStore((s) => s.user);
	const logout = useAuthStore((s) => s.logout);

	const filter = useContactsStore((s) => s.filter);
	const setFilter = useContactsStore((s) => s.setFilter);
	const search = useContactsStore((s) => s.search);
	const setSearch = useContactsStore((s) => s.setSearch);
	const tagFilter = useContactsStore((s) => s.tagFilter);
	const setTagFilter = useContactsStore((s) => s.setTagFilter);
	const order = useContactsStore((s) => s.order);
	const byId = useContactsStore((s) => s.byId);
	const activeId = useContactsStore((s) => s.activeId);
	const setActive = useContactsStore((s) => s.setActive);
	const load = useContactsStore((s) => s.load);

	const tagsOrder = useTagsStore((s) => s.order);
	const tagsById = useTagsStore((s) => s.byId);

	// Group dialogs + status panel
	const [showCreateGroup, setShowCreateGroup] = React.useState(false);
	const [showJoinGroup, setShowJoinGroup] = React.useState(false);
	const [showFollowChannel, setShowFollowChannel] = React.useState(false);
	const [showGroupMenu, setShowGroupMenu] = React.useState(false);
	const [showStatus, setShowStatus] = React.useState(false);

	// Debounce search → reload
	const [searchInput, setSearchInput] = React.useState(search);
	React.useEffect(() => {
		setSearchInput(search);
	}, [search]);
	React.useEffect(() => {
		const t = setTimeout(() => {
			if (searchInput !== search) {
				setSearch(searchInput);
				void load();
			}
		}, 350);
		return () => clearTimeout(t);
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [searchInput]);

	function toggleTag(name: string) {
		setTagFilter(tagFilter.includes(name) ? tagFilter.filter((x) => x !== name) : [...tagFilter, name]);
	}

	function handleLogout() {
		logout();
		router.replace('/login');
	}

	return (
		<aside className="flex h-full w-[360px] shrink-0 flex-col border-r border-wa-divider bg-white">
			{/* Header */}
			<div className="flex items-center gap-3 border-b border-wa-divider bg-wa-panel px-4 py-3">
				<Avatar name={user?.full_name} size={36} />
				<div className="min-w-0 flex-1">
					<div className="truncate text-sm font-medium">{user?.full_name || 'Anonim'}</div>
					<div className="truncate text-xs text-wa-subtext">{roleLabel(user?.role)}</div>
				</div>
				<button onClick={() => setShowStatus(true)} className="rounded p-2 text-wa-subtext hover:bg-wa-divider" title="Status">
					<CircleDot className="h-5 w-5" />
				</button>
				<div className="relative">
					<button onClick={() => setShowGroupMenu((v) => !v)} className="rounded p-2 text-wa-subtext hover:bg-wa-divider" title="Group baru">
						<Plus className="h-5 w-5" />
					</button>
					{showGroupMenu && (
						<>
							<button type="button" aria-label="close" onClick={() => setShowGroupMenu(false)} className="fixed inset-0 z-10 cursor-default" />
							<div className="absolute right-0 top-full z-20 mt-1 w-52 rounded-md border border-wa-divider bg-white p-1 shadow-lg">
								<button
									onClick={() => {
										setShowGroupMenu(false);
										setShowCreateGroup(true);
									}}
									className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel"
								>
									<Users className="h-4 w-4" /> Buat Group Baru
								</button>
								<button
									onClick={() => {
										setShowGroupMenu(false);
										setShowJoinGroup(true);
									}}
									className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel"
								>
									<UserPlus className="h-4 w-4" /> Gabung via Link
								</button>
								<button
									onClick={() => {
										setShowGroupMenu(false);
										setShowFollowChannel(true);
									}}
									className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-sm text-wa-text hover:bg-wa-panel"
								>
									<Megaphone className="h-4 w-4" /> Follow Channel
								</button>
							</div>
						</>
					)}
				</div>
				{(isAdminOrAbove(user?.role) || canViewAuditLog(user?.role)) && (
					<button onClick={() => router.push(isAdminOrAbove(user?.role) ? '/admin' : '/admin/audit')} className="rounded p-2 text-wa-subtext hover:bg-wa-divider" title="Admin">
						<Settings className="h-5 w-5" />
					</button>
				)}
				<button onClick={handleLogout} className="rounded p-2 text-wa-subtext hover:bg-wa-divider" title="Logout">
					<LogOut className="h-5 w-5" />
				</button>
			</div>

			<CreateGroupDialog open={showCreateGroup} onClose={() => setShowCreateGroup(false)} onCreated={(c) => setActive(c.id)} />
			<JoinGroupDialog open={showJoinGroup} onClose={() => setShowJoinGroup(false)} onJoined={(c) => setActive(c.id)} />
			<FollowChannelDialog
				open={showFollowChannel}
				onClose={() => setShowFollowChannel(false)}
				onFollowed={(c) => {
					setFilter('newsletters');
					setActive(c.id);
				}}
			/>
			<StatusPanel open={showStatus} onClose={() => setShowStatus(false)} />

			{/* Search */}
			<div className="px-3 py-2">
				<div className="relative">
					<Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-wa-subtext" />
					<Input value={searchInput} onChange={(e) => setSearchInput(e.target.value)} placeholder="Cari nama / nomor..." className="pl-9" />
				</div>
			</div>

			{/* Filter tabs */}
			<div className="flex gap-1 border-b border-wa-divider px-3 pb-2">
				{TABS.map((t) => (
					<button key={t.id} onClick={() => setFilter(t.id)} className={cn('rounded-full px-3 py-1 text-xs font-medium transition', filter === t.id ? 'bg-wa-accent text-white' : 'bg-wa-panel text-wa-subtext hover:bg-wa-divider')}>
						{t.label}
					</button>
				))}
			</div>

			{/* Tag filter chips */}
			{tagsOrder.length > 0 && (
				<div className="flex flex-wrap gap-1 border-b border-wa-divider px-3 py-2">
					{tagsOrder.map((id) => {
						const t = tagsById[id];
						const active = tagFilter.includes(t.name);
						return (
							<button
								key={t.id}
								onClick={() => toggleTag(t.name)}
								className={cn('rounded-full border px-2 py-0.5 text-xs font-medium transition', active ? 'opacity-100' : 'opacity-60 hover:opacity-100')}
								style={{
									backgroundColor: active ? t.color + '33' : t.color + '11',
									borderColor: t.color + (active ? '99' : '44'),
									color: t.color,
								}}
							>
								{t.name}
							</button>
						);
					})}
					{tagFilter.length > 0 && (
						<button onClick={() => setTagFilter([])} className="ml-auto inline-flex items-center gap-1 text-xs text-wa-subtext hover:text-wa-text" title="Clear tag filter">
							<X className="h-3 w-3" /> Clear
						</button>
					)}
				</div>
			)}

			{/* Contact list */}
			<div className="flex-1 overflow-y-auto">
				{order.length === 0 ? (
					<div className="p-6 text-center text-sm text-wa-subtext">
						Tidak ada kontak.
						{filter === 'mine' && <div className="mt-1 text-xs">Coba tab "Belum di-claim".</div>}
					</div>
				) : (
					order.map((id) => {
						const c = byId[id];
						if (!c) return null;
						return <ContactItem key={c.id} contact={c} active={activeId === c.id} onClick={() => setActive(c.id)} />;
					})
				)}
			</div>

			{/* Footer */}
			<div className="border-t border-wa-divider px-3 py-2 text-xs text-wa-subtext">
				<Badge className="mr-2">{order.length}</Badge>
				kontak ditampilkan
			</div>
		</aside>
	);
}
