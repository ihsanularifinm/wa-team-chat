'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';

import { useAuthStore } from '@/stores/auth';

// Index route: redirect ke /chat (kalau sudah login) atau /login.
// Render minimal "splash" supaya tidak ada flash.
export default function Home() {
  const router = useRouter();
  const token = useAuthStore((s) => s.token);

  useEffect(() => {
    if (token) {
      router.replace('/chat');
    } else {
      router.replace('/login');
    }
  }, [router, token]);

  return (
    <div className="flex h-screen w-screen items-center justify-center text-wa-subtext">
      <div className="animate-pulse">Loading...</div>
    </div>
  );
}
