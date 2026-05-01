'use client';

import * as React from 'react';

import { Badge } from '@/components/ui/Badge';
import type { Tag } from '@/types/api';

export interface TagPillsProps {
  tags: Tag[];
  className?: string;
  max?: number;
}

export function TagPills({ tags, className, max = 3 }: TagPillsProps) {
  if (!tags || tags.length === 0) return null;
  const visible = tags.slice(0, max);
  const overflow = tags.length - visible.length;

  return (
    <div className={'flex flex-wrap items-center gap-1 ' + (className || '')}>
      {visible.map((t) => (
        <Badge key={t.id} color={t.color}>
          {t.name}
        </Badge>
      ))}
      {overflow > 0 && (
        <Badge className="opacity-70">+{overflow}</Badge>
      )}
    </div>
  );
}
