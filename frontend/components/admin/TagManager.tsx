'use client';

import * as React from 'react';
import { Plus, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui/Button';
import { Input } from '@/components/ui/Input';
import { tags as tagsApi } from '@/lib/api';
import { useTagsStore } from '@/stores/tags';

const PRESET_COLORS = [
  '#9CA3AF', // gray
  '#EF4444', // red
  '#F59E0B', // amber
  '#10B981', // emerald
  '#3B82F6', // blue
  '#8B5CF6', // violet
  '#EC4899', // pink
];

export function TagManager() {
  const order = useTagsStore((s) => s.order);
  const byId = useTagsStore((s) => s.byId);
  const load = useTagsStore((s) => s.load);

  const [name, setName] = React.useState('');
  const [color, setColor] = React.useState(PRESET_COLORS[3]);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);

  React.useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    const trimmed = name.trim();
    if (!trimmed) return;
    setBusy(true);
    setError(null);
    try {
      await tagsApi.create(trimmed, color);
      setName('');
      // Hub akan broadcast tag_changed → store auto upsert.
      // Tapi kalau WS belum connect, fallback reload manual:
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function remove(id: string, label: string) {
    if (!confirm('Hapus tag "' + label + '"? Akan terlepas dari semua kontak.')) return;
    try {
      await tagsApi.remove(id);
      await load();
    } catch (e) {
      alert((e as Error).message);
    }
  }

  return (
    <div className="rounded-xl border border-wa-divider bg-white p-6 shadow-sm">
      <h2 className="mb-1 font-medium">Tags / Labels</h2>
      <p className="mb-4 text-xs text-wa-subtext">
        Buat label untuk kategorisasi kontak. Agent boleh attach/detach; admin boleh hapus.
      </p>

      <div className="mb-4 flex flex-wrap items-center gap-2">
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Nama tag baru..."
          className="max-w-xs"
        />
        <div className="flex gap-1">
          {PRESET_COLORS.map((c) => (
            <button
              key={c}
              onClick={() => setColor(c)}
              className={
                'h-7 w-7 rounded-full border-2 transition ' +
                (color === c ? 'border-wa-text scale-110' : 'border-transparent')
              }
              style={{ backgroundColor: c }}
              title={c}
            />
          ))}
        </div>
        <Button onClick={create} disabled={busy || !name.trim()}>
          <Plus className="h-4 w-4" /> Tambah
        </Button>
      </div>

      {error && (
        <div className="mb-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700">
          {error}
        </div>
      )}

      <div className="space-y-1">
        {order.length === 0 && (
          <div className="py-6 text-center text-sm text-wa-subtext">
            Belum ada tag. Buat yang pertama di atas.
          </div>
        )}
        {order.map((id) => {
          const t = byId[id];
          return (
            <div
              key={id}
              className="flex items-center justify-between rounded border border-wa-divider px-3 py-2"
            >
              <span
                className="rounded-full border px-2 py-0.5 text-xs font-medium"
                style={{
                  color: t.color,
                  borderColor: t.color + '55',
                  backgroundColor: t.color + '11',
                }}
              >
                {t.name}
              </span>
              <button
                onClick={() => void remove(t.id, t.name)}
                className="rounded p-1.5 text-wa-subtext hover:bg-red-50 hover:text-red-600"
                title="Hapus"
              >
                <Trash2 className="h-4 w-4" />
              </button>
            </div>
          );
        })}
      </div>
    </div>
  );
}
