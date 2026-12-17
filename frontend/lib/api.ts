// Thin fetch wrapper untuk REST API backend.
// Header Authorization disuntik otomatis dari authStore (kalau ada token).

import type { AdminStats, AuditLog, GroupOption, RouteLog, RouteRule, RouteRuleInput, BusinessProfile, Contact, ContactListResponse, LoginResponse, Message, MessageListResponse, MessageReaction, MessageTemplate, Paginated, Role, Status, Tag, User, WAQR, WAStatus } from '@/types/api';

// getToken: hindari import circular dengan store. Auth store harus
// memanggil setToken setiap perubahan supaya helper ini bisa dipakai
// tanpa subscription React.
let _token: string | null = null;
export function setApiToken(token: string | null): void {
	_token = token;
}

export class ApiError extends Error {
	status: number;
	constructor(message: string, status: number) {
		super(message);
		this.status = status;
	}
}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
	const headers = new Headers(init?.headers);
	if (_token && !headers.has('Authorization')) {
		headers.set('Authorization', 'Bearer ' + _token);
	}
	if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
		headers.set('Content-Type', 'application/json');
	}

	const res = await fetch(path, { ...init, headers });
	const text = await res.text();
	let body: unknown = null;
	if (text) {
		try {
			body = JSON.parse(text);
		} catch {
			body = text;
		}
	}

	if (!res.ok) {
		const msg = (body && typeof body === 'object' && 'error' in body && typeof (body as { error: unknown }).error === 'string' ? (body as { error: string }).error : null) || (typeof body === 'string' ? body : null) || 'HTTP ' + res.status;
		throw new ApiError(msg, res.status);
	}

	// Backend membungkus response dengan envelope {success, data, error}.
	// Unwrap supaya konsumer cukup melihat payload sebenarnya.
	if (body && typeof body === 'object' && 'success' in body && 'data' in body) {
		const env = body as { success: boolean; data: unknown };
		return env.data as T;
	}
	return body as T;
}

// ---------- Auth ----------
export const auth = {
	login: (username: string, password: string) =>
		req<LoginResponse>('/api/auth/login', {
			method: 'POST',
			body: JSON.stringify({ username, password }),
		}),
	me: () => req<User>('/api/auth/me'),
};

// ---------- WhatsApp ----------
export const whatsapp = {
	status: () => req<WAStatus>('/api/whatsapp/status'),
	qr: () => req<WAQR>('/api/whatsapp/qr'),
	connect: () => req<WAStatus>('/api/whatsapp/connect', { method: 'POST' }),
	logout: () => req<{ message: string }>('/api/whatsapp/logout', { method: 'POST' }),
};

// ---------- Contacts ----------
export interface ListContactsParams {
	limit?: number;
	offset?: number;
	filter?: 'all' | 'mine' | 'unassigned';
	q?: string;
	tags?: string[]; // CSV nama tag
}

export const contacts = {
	list: (params: ListContactsParams = {}) => {
		const sp = new URLSearchParams();
		if (params.limit) sp.set('limit', String(params.limit));
		if (params.offset) sp.set('offset', String(params.offset));
		if (params.filter) sp.set('filter', params.filter);
		if (params.q) sp.set('q', params.q);
		if (params.tags && params.tags.length > 0) sp.set('tags', params.tags.join(','));
		const qs = sp.toString();
		return req<ContactListResponse>('/api/contacts' + (qs ? '?' + qs : ''));
	},
	messages: (id: string, limit = 50, offset = 0) => req<MessageListResponse>('/api/contacts/' + id + '/messages?limit=' + limit + '&offset=' + offset),
	sendText: (id: string, text: string, quotedId?: string) =>
		req<Message>('/api/contacts/' + id + '/messages', {
			method: 'POST',
			body: JSON.stringify({ text, quoted_id: quotedId }),
		}),
	sendMedia: (id: string, file: File, caption?: string, quotedId?: string) => {
		const fd = new FormData();
		fd.append('file', file);
		if (caption) fd.append('caption', caption);
		if (quotedId) fd.append('quoted_id', quotedId);
		return req<Message>('/api/contacts/' + id + '/media', { method: 'POST', body: fd });
	},
	typing: (id: string, composing: boolean) =>
		req<{ composing: boolean }>('/api/contacts/' + id + '/typing', {
			method: 'POST',
			body: JSON.stringify({ composing }),
		}),
	markRead: (messageId: string) => req<{ message: string }>('/api/messages/' + messageId + '/read', { method: 'POST' }),
	markAllRead: (id: string) => req<{ marked_count: number; message_ids: string[] }>('/api/contacts/' + id + '/read-all', { method: 'POST' }),
	claim: (id: string) => req<Contact>('/api/contacts/' + id + '/claim', { method: 'POST' }),
	release: (id: string) => req<Contact>('/api/contacts/' + id + '/release', { method: 'POST' }),
	assign: (id: string, agentId: string | null) =>
		req<Contact>('/api/contacts/' + id + '/assign', {
			method: 'POST',
			body: JSON.stringify({ agent_id: agentId }),
		}),
	attachTag: (id: string, tagId: string) =>
		req<{ message: string }>('/api/contacts/' + id + '/tags', {
			method: 'POST',
			body: JSON.stringify({ tag_id: tagId }),
		}),
	detachTag: (id: string, tagId: string) => req<{ message: string }>('/api/contacts/' + id + '/tags/' + tagId, { method: 'DELETE' }),
	pin: (id: string, pinned: boolean) =>
		req<Contact>('/api/contacts/' + id + '/pin', {
			method: 'POST',
			body: JSON.stringify({ pinned }),
		}),
	mute: (id: string, muteUntil: string | null, forever = false) =>
		req<Contact>('/api/contacts/' + id + '/mute', {
			method: 'POST',
			body: JSON.stringify({ mute_until: muteUntil, forever }),
		}),
	archive: (id: string, archived: boolean) =>
		req<Contact>('/api/contacts/' + id + '/archive', {
			method: 'POST',
			body: JSON.stringify({ archived }),
		}),
	// businessProfile fetch profil business account WA. Server return null kalau
	// kontak bukan business / belum punya profil. Type lebih longgar (BusinessProfile | null)
	// karena req<T> generic tidak bisa nyatakan T-or-null secara native.
	businessProfile: (id: string) => req<BusinessProfile | null>('/api/contacts/' + id + '/business-profile'),
};

// ---------- Newsletters / Channels ----------
export const newsletters = {
	list: () => req<{ items: Contact[] }>('/api/newsletters'),
	preview: (invite: string) =>
		req<Contact>('/api/newsletters/preview', {
			method: 'POST',
			body: JSON.stringify({ invite }),
		}),
	follow: (params: { invite?: string; jid?: string }) =>
		req<Contact | { ok: true; jid: string }>('/api/newsletters/follow', {
			method: 'POST',
			body: JSON.stringify(params),
		}),
	unfollow: (jid: string) =>
		req<{ ok: true; jid: string }>('/api/newsletters/' + encodeURIComponent(jid), {
			method: 'DELETE',
		}),
};

// ---------- Messages: star + react ----------
export const messages = {
	setStar: (id: string, starred: boolean) =>
		req<Message>('/api/messages/' + id + '/star', {
			method: 'POST',
			body: JSON.stringify({ starred }),
		}),
	listStarred: (limit = 100) => req<{ items: Message[] }>('/api/messages/starred?limit=' + limit),
	react: (id: string, emoji: string) =>
		req<MessageReaction | { deleted: boolean; message_id: string }>('/api/messages/' + id + '/react', {
			method: 'POST',
			body: JSON.stringify({ emoji }),
		}),
};

// ---------- Tags ----------
export const tags = {
	list: () => req<{ items: Tag[] }>('/api/tags'),
	create: (name: string, color: string) => req<Tag>('/api/tags', { method: 'POST', body: JSON.stringify({ name, color }) }),
	remove: (id: string) => req<{ message: string }>('/api/tags/' + id, { method: 'DELETE' }),
};

// ---------- Users (admin panel) ----------
export interface ListUsersParams {
	q?: string;
	limit?: number;
	offset?: number;
}

export interface UserListResponse extends Paginated<User> {
	q?: string;
}

export interface CreateUserPayload {
	username: string;
	password: string;
	full_name: string;
	role: Role;
}

export interface UpdateUserPayload {
	full_name?: string;
	role?: Role;
	is_active?: boolean;
}

export const users = {
	list: (params: ListUsersParams = {}) => {
		const sp = new URLSearchParams();
		if (params.q) sp.set('q', params.q);
		if (params.limit) sp.set('limit', String(params.limit));
		if (params.offset) sp.set('offset', String(params.offset));
		const qs = sp.toString();
		return req<UserListResponse>('/api/users' + (qs ? '?' + qs : ''));
	},
	get: (id: string) => req<User>('/api/users/' + id),
	create: (payload: CreateUserPayload) => req<User>('/api/users', { method: 'POST', body: JSON.stringify(payload) }),
	update: (id: string, payload: UpdateUserPayload) => req<User>('/api/users/' + id, { method: 'PATCH', body: JSON.stringify(payload) }),
	resetPassword: (id: string, password: string) =>
		req<{ message: string }>('/api/users/' + id + '/password', {
			method: 'POST',
			body: JSON.stringify({ password }),
		}),
	remove: (id: string) => req<{ message: string }>('/api/users/' + id, { method: 'DELETE' }),
};

// ---------- Admin (cross-cutting metrics) ----------
export const admin = {
	stats: () => req<AdminStats>('/api/admin/stats'),
};

// ---------- Statuses (stories 24h) ----------
export const statuses = {
	list: (limit = 100) => req<{ items: Status[]; limit: number }>('/api/statuses?limit=' + limit),
	mine: (limit = 50) => req<{ items: Status[]; limit: number }>('/api/statuses/mine?limit=' + limit),
	post: (text: string, backgroundColor?: string) =>
		req<Status>('/api/statuses', {
			method: 'POST',
			body: JSON.stringify({ text, background_color: backgroundColor }),
		}),
};

// ---------- Templates (quick reply shortcuts) ----------
export const templates = {
	list: () => req<{ items: MessageTemplate[] }>('/api/templates'),
	create: (payload: { shortcut: string; title: string; body: string; team_wide?: boolean }) => req<MessageTemplate>('/api/templates', { method: 'POST', body: JSON.stringify(payload) }),
	update: (id: string, payload: { shortcut: string; title: string; body: string }) => req<MessageTemplate>('/api/templates/' + id, { method: 'PATCH', body: JSON.stringify(payload) }),
	remove: (id: string) => req<{ message: string }>('/api/templates/' + id, { method: 'DELETE' }),
};

// ---------- Audit log (manager, auditor, admin) ----------
export const auditLogs = {
	list: (params: { action?: string; limit?: number; offset?: number } = {}) => {
		const q = new URLSearchParams();
		if (params.action) q.set('action', params.action);
		q.set('limit', String(params.limit ?? 50));
		q.set('offset', String(params.offset ?? 0));
		return req<Paginated<AuditLog>>('/api/audit-logs?' + q.toString());
	},
};

// ---------- Rute grup (admin) ----------
export const routeRules = {
	list: () => req<{ items: RouteRule[] }>('/api/route-rules'),
	create: (payload: RouteRuleInput) => req<RouteRule>('/api/route-rules', { method: 'POST', body: JSON.stringify(payload) }),
	update: (id: string, payload: RouteRuleInput) => req<RouteRule>('/api/route-rules/' + id, { method: 'PATCH', body: JSON.stringify(payload) }),
	remove: (id: string) => req<{ message: string }>('/api/route-rules/' + id, { method: 'DELETE' }),
	groups: () => req<{ items: GroupOption[] }>('/api/route-rules/groups'),
	logs: (limit = 100) => req<{ items: RouteLog[] }>('/api/route-rules/logs?limit=' + limit),
};

// ---------- Groups ----------

// GroupParticipant adalah bentuk participant yang dikembalikan whatsmeow.
// Field langsung di-mirror dari types.GroupParticipant (subset yang kita butuh).
export interface GroupParticipant {
	JID: string;
	LID?: string;
	IsAdmin: boolean;
	IsSuperAdmin: boolean;
	JoinedAt?: string;
	DisplayName?: string;
	Error?: number;
	AddRequest?: unknown;
}

export interface GroupInfoResponse {
	JID: string;
	OwnerJID: string;
	Name: string;
	NameSetAt?: string;
	Topic?: string;
	TopicSetAt?: string;
	IsAnnounce?: boolean;
	IsLocked?: boolean;
	GroupCreated?: string;
	Participants: GroupParticipant[];
	ParticipantCount: number;
	IsParent?: boolean;
	IsDefaultSubGroup?: boolean;
	[k: string]: unknown;
}

export const groups = {
	create: (name: string, participants: string[]) =>
		req<Contact>('/api/groups', {
			method: 'POST',
			body: JSON.stringify({ name, participants }),
		}),
	join: (code: string) =>
		req<Contact>('/api/groups/join', {
			method: 'POST',
			body: JSON.stringify({ code }),
		}),
	info: (id: string) => req<GroupInfoResponse>('/api/groups/' + id + '/info'),
	rename: (id: string, name: string) =>
		req<{ name: string }>('/api/groups/' + id + '/name', {
			method: 'PATCH',
			body: JSON.stringify({ name }),
		}),
	editTopic: (id: string, topic: string) =>
		req<{ topic: string }>('/api/groups/' + id + '/topic', {
			method: 'PATCH',
			body: JSON.stringify({ topic }),
		}),
	setPhoto: (id: string, file: File | null) => {
		const fd = new FormData();
		if (file) fd.append('file', file);
		return req<{ updated: boolean }>('/api/groups/' + id + '/photo', { method: 'PATCH', body: fd });
	},
	addMembers: (id: string, phones: string[]) =>
		req<{ action: string; phones: string[] }>('/api/groups/' + id + '/participants/add', {
			method: 'POST',
			body: JSON.stringify({ phones }),
		}),
	removeMembers: (id: string, phones: string[]) =>
		req<{ action: string; phones: string[] }>('/api/groups/' + id + '/participants/remove', {
			method: 'POST',
			body: JSON.stringify({ phones }),
		}),
	promoteMembers: (id: string, phones: string[]) =>
		req<{ action: string; phones: string[] }>('/api/groups/' + id + '/participants/promote', {
			method: 'POST',
			body: JSON.stringify({ phones }),
		}),
	demoteMembers: (id: string, phones: string[]) =>
		req<{ action: string; phones: string[] }>('/api/groups/' + id + '/participants/demote', {
			method: 'POST',
			body: JSON.stringify({ phones }),
		}),
	inviteLink: (id: string, reset = false) => req<{ link: string; reset: boolean }>('/api/groups/' + id + '/invite-link' + (reset ? '?reset=true' : '')),
	leave: (id: string) => req<{ left: boolean }>('/api/groups/' + id, { method: 'DELETE' }),
};

// Re-export Paginated supaya konsumer bisa import dari satu tempat
export type { Paginated };
