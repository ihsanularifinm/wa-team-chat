'use client';

import { TagManager } from '@/components/admin/TagManager';

// /admin/tags — kelola label/tag global. Auth & WS guard delegated ke
// admin layout di parent.
export default function AdminTagsPage() {
	return (
		<div className="space-y-6">
			<div>
				<h1 className="text-2xl font-semibold text-wa-text">Tags / Labels</h1>
				<p className="text-sm text-wa-subtext">Kategorisasi kontak dengan label berwarna.</p>
			</div>

			<div className="max-w-3xl">
				<TagManager />
			</div>
		</div>
	);
}
