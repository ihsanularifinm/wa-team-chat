'use client';

import * as React from 'react';
import { Users } from 'lucide-react';

import { Avatar } from '@/components/ui/Avatar';
import { TagPills } from '@/components/chat/TagPills';
import { cn, jidToPhone } from '@/lib/utils';
import { formatRelative } from '@/lib/time';
import type { Contact } from '@/types/api';

export interface ContactItemProps {
  contact: Contact;
  active: boolean;
  onClick: () => void;
}

export function ContactItem({ contact, active, onClick }: ContactItemProps) {
  const display =
    contact.name?.trim() ||
    contact.push_name?.trim() ||
    contact.phone ||
    jidToPhone(contact.jid);

  const subtext = contact.is_group
    ? 'Group'
    : contact.last_seen_at
      ? 'Online ' + formatRelative(contact.last_seen_at)
      : jidToPhone(contact.jid);

  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        'flex w-full items-center gap-3 px-3 py-3 text-left border-b border-wa-divider/60 transition',
        active ? 'bg-wa-divider' : 'hover:bg-wa-panel',
      )}
    >
      <Avatar src={contact.avatar_url} name={display} isGroup={contact.is_group} size={48} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-sm font-medium text-wa-text">
            {contact.is_group && (
              <Users className="mr-1 inline h-3.5 w-3.5 align-text-bottom text-wa-subtext" />
            )}
            {display}
          </span>
          <span className="shrink-0 text-xs text-wa-subtext">
            {formatRelative(contact.updated_at)}
          </span>
        </div>
        <div className="mt-0.5 flex items-center justify-between gap-2">
          <span className="truncate text-xs text-wa-subtext">{subtext}</span>
          {contact.unread_count_for_me > 0 && (
            <span className="grid h-5 min-w-[20px] place-items-center rounded-full bg-wa-accent px-1.5 text-[10px] font-semibold text-white">
              {contact.unread_count_for_me > 99 ? '99+' : contact.unread_count_for_me}
            </span>
          )}
        </div>
        {contact.tags.length > 0 && (
          <div className="mt-1.5">
            <TagPills tags={contact.tags} max={3} />
          </div>
        )}
      </div>
    </button>
  );
}
