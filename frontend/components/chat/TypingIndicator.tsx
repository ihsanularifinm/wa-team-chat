'use client';

import * as React from 'react';

export function TypingIndicator() {
  return (
    <div className="flex items-center gap-1 px-2 py-1 text-wa-subtext">
      <span className="h-1.5 w-1.5 animate-pulse-dot rounded-full bg-wa-subtext [animation-delay:-0.32s]" />
      <span className="h-1.5 w-1.5 animate-pulse-dot rounded-full bg-wa-subtext [animation-delay:-0.16s]" />
      <span className="h-1.5 w-1.5 animate-pulse-dot rounded-full bg-wa-subtext" />
      <span className="ml-2 text-xs">sedang mengetik...</span>
    </div>
  );
}
