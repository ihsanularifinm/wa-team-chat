'use client';

import { QRPanel } from '@/components/admin/QRPanel';

// /admin/whatsapp — pindahan dari /admin lama yang masih jadi single-page.
// Hanya membungkus QRPanel; auth & WS subscription sudah ditangani admin
// layout di parent (../layout.tsx) supaya logika tidak ter-duplicate.
export default function AdminWhatsAppPage() {
	return (
		<div className="space-y-6">
			<div>
				<h1 className="text-2xl font-semibold text-wa-text">WhatsApp Session</h1>
				<p className="text-sm text-wa-subtext">Sambungkan / putus session WhatsApp gateway.</p>
			</div>

			<div className="max-w-2xl">
				<QRPanel />
			</div>
		</div>
	);
}
