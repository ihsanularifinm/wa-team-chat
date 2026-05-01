'use client';

import * as React from 'react';

import { cn } from '@/lib/utils';

export interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement> {
  color?: string; // hex; jika ada, override default
}

export function Badge({ className, color, style, children, ...props }: BadgeProps) {
  const customStyle: React.CSSProperties = color
    ? { backgroundColor: color + '22', color, borderColor: color + '55', ...style }
    : style || {};
  return (
    <span
      className={cn(
        'inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium leading-none',
        !color && 'bg-wa-accent/10 text-wa-accent border-wa-accent/30',
        className,
      )}
      style={customStyle}
      {...props}
    >
      {children}
    </span>
  );
}
