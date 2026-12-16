'use client';

import { RouteManager } from '@/components/admin/RouteManager';

// /admin/routes — aturan rute grup untuk pesan yang dikirim aplikasi lain
// lewat API kompatibel WAHA. Auth & role guard ada di admin layout.
export default function AdminRoutesPage() {
	return (
		<div className="space-y-6">
			<div>
				<h1 className="text-2xl font-semibold text-wa-text">Rute Grup</h1>
				<p className="text-sm text-wa-subtext">Alihkan pesan ke grup, atau kirim salinannya ke grup pemantau.</p>
			</div>
			<RouteManager />
		</div>
	);
}
