'use client';

import * as React from 'react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { LayoutDashboard, Users, MessageSquare, Tag, MessageCircle, LogOut, Split, ScrollText } from 'lucide-react';

import { cn } from '@/lib/utils';
import { useAuthStore } from '@/stores/auth';
import { useWSStore } from '@/stores/ws';
import { canViewAuditLog, isAdminOrAbove, roleLabel } from '@/types/api';

interface NavItem {
	href: string;
	label: string;
	icon: React.ComponentType<{ className?: string }>;
	// allow: siapa yang boleh membuka menu ini; bawaan admin/superadmin.
	allow?: (role?: string | null) => boolean;
}

const NAV: NavItem[] = [
	{ href: '/admin', label: 'Dashboard', icon: LayoutDashboard },
	{ href: '/admin/users', label: 'Users', icon: Users },
	{ href: '/admin/whatsapp', label: 'WhatsApp', icon: MessageSquare },
	{ href: '/admin/tags', label: 'Tags', icon: Tag },
	{ href: '/admin/routes', label: 'Rute Grup', icon: Split },
	{ href: '/admin/audit', label: 'Audit Log', icon: ScrollText, allow: canViewAuditLog },
];

export default function AdminLayout({ children }: { children: React.ReactNode }) {
	const router = useRouter();
	const pathname = usePathname();
	const token = useAuthStore((s) => s.token);
	const user = useAuthStore((s) => s.user);
	const logout = useAuthStore((s) => s.logout);
	const wsConnect = useWSStore((s) => s.connect);
	const wsDisconnect = useWSStore((s) => s.disconnect);

	// Auth + role guard. Agent biasa tidak boleh akses /admin sama sekali.
	React.useEffect(() => {
		if (!token) {
			router.replace('/login');
			return;
		}
		if (user && !isAdminOrAbove(user.role)) {
			// Manager dan auditor hanya boleh membuka audit log.
			const item = NAV.find((n) => n.href !== '/admin' && pathname?.startsWith(n.href));
			if (!item?.allow?.(user.role)) router.replace(canViewAuditLog(user.role) ? '/admin/audit' : '/chat');
		}
	}, [token, user, router]);

	// WS subscribe (untuk QR events di sub-page WhatsApp).
	React.useEffect(() => {
		if (!token) return;
		wsConnect(token);
		return () => {
			wsDisconnect();
		};
	}, [token, wsConnect, wsDisconnect]);

	const canOpen = (n: NavItem) => (n.allow ? n.allow(user?.role) : isAdminOrAbove(user?.role));
	if (!token || (user && !isAdminOrAbove(user.role) && !canViewAuditLog(user.role))) return null;

	function handleLogout() {
		wsDisconnect();
		logout();
		router.replace('/login');
	}

	return (
		<div className="flex min-h-screen bg-wa-panel">
			{/* Sidebar */}
			<aside className="flex w-60 flex-col border-r border-wa-divider bg-white">
				<div className="border-b border-wa-divider px-4 py-4">
					<div className="text-base font-semibold text-wa-text">WA Team Chat</div>
					<div className="mt-0.5 text-xs text-wa-subtext">
						{user?.full_name}
						<span className="ml-1 inline-flex items-center rounded-full border border-wa-accent/30 bg-wa-accent/10 px-1.5 py-0.5 text-[10px] font-medium uppercase text-wa-accent">
							{roleLabel(user?.role)}
						</span>
					</div>
				</div>

				<nav className="flex-1 space-y-0.5 px-2 py-3">
					{NAV.filter(canOpen).map((item) => {
						const Icon = item.icon;
						const active = item.href === '/admin' ? pathname === '/admin' : pathname?.startsWith(item.href);
						return (
							<Link
								key={item.href}
								href={item.href}
								className={cn(
									'flex items-center gap-3 rounded-md px-3 py-2 text-sm transition',
									active ? 'bg-wa-accent text-white' : 'text-wa-text hover:bg-wa-divider/60',
								)}
							>
								<Icon className="h-4 w-4" />
								<span>{item.label}</span>
							</Link>
						);
					})}
				</nav>

				<div className="space-y-1 border-t border-wa-divider px-2 py-3">
					<Link
						href="/chat"
						className="flex items-center gap-3 rounded-md px-3 py-2 text-sm text-wa-text hover:bg-wa-divider/60"
					>
						<MessageCircle className="h-4 w-4" />
						<span>Buka Inbox</span>
					</Link>
					<button
						type="button"
						onClick={handleLogout}
						className="flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm text-red-600 hover:bg-red-50"
					>
						<LogOut className="h-4 w-4" />
						<span>Logout</span>
					</button>
				</div>
			</aside>

			{/* Main content */}
			<main className="flex-1 overflow-y-auto">
				<div className="mx-auto max-w-6xl px-6 py-6">{children}</div>
			</main>
		</div>
	);
}
