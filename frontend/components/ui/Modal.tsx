'use client';

import * as React from 'react';
import { X } from 'lucide-react';

import { cn } from '@/lib/utils';

interface ModalProps {
	open: boolean;
	onClose: () => void;
	title?: React.ReactNode;
	children: React.ReactNode;
	footer?: React.ReactNode;
	// Lebar maksimal (Tailwind class). Default max-w-md.
	className?: string;
}

// Modal sederhana berbasis fixed overlay, tanpa portal supaya stylinginline
// dengan layout aktif. Cocok untuk dialog form admin (create/edit user).
//
// Behavior:
// - Klik backdrop atau tombol X → memanggil onClose.
// - ESC juga menutup (listener dipasang saat open=true).
// - Body scroll di-lock saat modal terbuka supaya halaman tidak ikut scroll.
export function Modal({ open, onClose, title, children, footer, className }: ModalProps) {
	React.useEffect(() => {
		if (!open) return;
		const onKey = (e: KeyboardEvent) => {
			if (e.key === 'Escape') onClose();
		};
		document.addEventListener('keydown', onKey);
		const prev = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		return () => {
			document.removeEventListener('keydown', onKey);
			document.body.style.overflow = prev;
		};
	}, [open, onClose]);

	if (!open) return null;

	return (
		<div className="fixed inset-0 z-50 flex items-center justify-center">
			{/* Backdrop */}
			<button
				type="button"
				aria-label="Tutup"
				onClick={onClose}
				className="absolute inset-0 bg-black/40 backdrop-blur-[1px]"
			/>
			<div
				role="dialog"
				aria-modal="true"
				className={cn(
					'relative w-full max-w-md rounded-xl border border-wa-divider bg-white shadow-xl',
					className,
				)}
			>
				{(title || true) && (
					<div className="flex items-center justify-between border-b border-wa-divider px-5 py-3">
						<div className="text-base font-semibold text-wa-text">{title}</div>
						<button
							type="button"
							onClick={onClose}
							className="rounded p-1 text-wa-subtext hover:bg-wa-divider/60"
							aria-label="Close"
						>
							<X className="h-4 w-4" />
						</button>
					</div>
				)}
				<div className="px-5 py-4">{children}</div>
				{footer && <div className="flex items-center justify-end gap-2 border-t border-wa-divider px-5 py-3">{footer}</div>}
			</div>
		</div>
	);
}
