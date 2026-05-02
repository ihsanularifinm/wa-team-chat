'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';

import { useAuthStore } from '@/stores/auth';
import { isAdminOrAbove } from '@/types/api';

// Index route: route based on session.
//   - no token              -> /login
//   - token + admin/super   -> /admin (landing dashboard)
//   - token + agent         -> /chat
export default function Home() {
	const router = useRouter();
	const token = useAuthStore((s) => s.token);
	const user = useAuthStore((s) => s.user);

	useEffect(() => {
		if (!token) {
			router.replace('/login');
			return;
		}
		if (isAdminOrAbove(user?.role)) {
			router.replace('/admin');
		} else {
			router.replace('/chat');
		}
	}, [router, token, user]);

	return (
		<div className="flex h-screen w-screen items-center justify-center text-wa-subtext">
			<div className="animate-pulse">Loading...</div>
		</div>
	);
}
