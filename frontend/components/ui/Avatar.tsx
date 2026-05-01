'use client';

import * as React from 'react';

import { cn, initialsOf } from '@/lib/utils';

export interface AvatarProps {
  src?: string | null;
  name?: string | null;
  size?: number;
  className?: string;
  isGroup?: boolean;
}

export function Avatar({ src, name, size = 40, className, isGroup = false }: AvatarProps) {
  const [errored, setErrored] = React.useState(false);
  const showImage = !!src && !errored;

  return (
    <div
      className={cn(
        'shrink-0 overflow-hidden rounded-full bg-wa-divider flex items-center justify-center text-wa-subtext font-medium select-none',
        className,
      )}
      style={{ width: size, height: size, fontSize: Math.round(size * 0.35) }}
    >
      {showImage ? (
        <img
          src={src!}
          alt={name || 'avatar'}
          className="h-full w-full object-cover"
          onError={() => setErrored(true)}
        />
      ) : (
        <span aria-hidden>{isGroup ? 'G' : initialsOf(name)}</span>
      )}
    </div>
  );
}
