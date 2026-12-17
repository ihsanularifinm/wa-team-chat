// Types yang mirror JSON dari backend Go.
// Sumber: backend/internal/domain/*.go + delivery/http/*.go responses.

export type Role = 'superadmin' | 'admin' | 'manager' | 'lead' | 'agent_l2' | 'agent_l1' | 'qa' | 'auditor';

// Urutan untuk pilihan peran di form pengguna.
export const ROLES: Role[] = ['agent_l1', 'agent_l2', 'lead', 'manager', 'qa', 'auditor', 'admin', 'superadmin'];

export const ROLE_LABEL: Record<Role, string> = {
	superadmin: 'Superadmin',
	admin: 'Admin',
	manager: 'Manager',
	lead: 'Lead',
	agent_l2: 'Agen L2',
	agent_l1: 'Agen L1',
	qa: 'QA',
	auditor: 'Auditor',
};

export function roleLabel(role?: string | null): string {
	if (role === 'agent') return ROLE_LABEL.agent_l1; // peran lama
	return (role && ROLE_LABEL[role as Role]) || role || '';
}

// Cermin sebagian internal/rbac di backend. Hanya untuk tampilan: server
// tetap yang menegakkan izin.
const READ_ONLY: string[] = ['qa', 'auditor'];
const REPLY_ANY: string[] = ['lead', 'admin', 'superadmin'];

export function isReadOnlyRole(role?: string | null): boolean {
	return !!role && READ_ONLY.includes(role);
}

export function canViewAuditLog(role?: string | null): boolean {
	return role === 'manager' || role === 'auditor' || isAdminOrAbove(role);
}

// canReply sejalan dengan rbac.CanReply.
export function canReply(role: string | null | undefined, assignedTo: string | null | undefined, self: string | null | undefined): boolean {
	if (!role || isReadOnlyRole(role)) return false;
	if (REPLY_ANY.includes(role)) return true;
	if (!assignedTo) return role !== 'manager';
	return assignedTo === self;
}

// IsAdminOrAbove sejalan dengan domain.IsAdminOrAbove di backend.
export function isAdminOrAbove(role?: string | null): role is 'admin' | 'superadmin' {
	return role === 'admin' || role === 'superadmin';
}

// Stats untuk dashboard admin (mirror response GET /api/admin/stats).
export interface AdminStats {
	total_users: number;
	total_contacts: number;
	messages_today: number;
	whatsapp_state: string;
	server_time: string;
}

export interface User {
	id: string;
	username: string;
	full_name: string;
	role: Role;
	is_active: boolean;
	created_at: string;
	updated_at: string;
}

export interface LoginResponse {
	token: string;
	expires_at: string;
	user: User;
}

export interface Tag {
	id: string;
	name: string;
	color: string;
	created_at: string;
}

export interface Contact {
	id: string;
	jid: string;
	is_group: boolean;
	phone?: string | null;
	name?: string | null;
	push_name?: string | null;
	avatar_url?: string | null;
	last_seen_at?: string | null;
	assigned_agent_id?: string | null;
	assigned_at?: string | null;
	unread_count_for_me: number;
	mention_unread_count_for_me: number;
	is_pinned: boolean;
	is_archived: boolean;
	mute_until?: string | null;
	tags: Tag[];
	// Newsletter / Channel fields. Aktif kalau is_newsletter=true; JID
	// channel berformat `<id>@newsletter`. Channel bersifat read-only.
	is_newsletter: boolean;
	newsletter_invite?: string | null;
	newsletter_subscribers?: number | null;
	newsletter_verified: boolean;
	created_at: string;
	updated_at: string;
	// Last-message preview (denormalized dari backend untuk sidebar).
	last_message_preview?: string | null;
	last_message_type?: MessageType | null;
	last_message_from_me?: boolean | null;
	last_message_at?: string | null;
	last_message_sender_name?: string | null;
}

export interface MessageTemplate {
	id: string;
	owner_id?: string | null;
	shortcut: string;
	title: string;
	body: string;
	created_at: string;
	updated_at: string;
}

export interface Status {
	id: string;
	wa_message_id?: string | null;
	sender_jid: string;
	sender_name?: string | null;
	is_from_me: boolean;
	message_type: 'text' | 'image' | 'video' | 'audio';
	content?: string | null;
	media_url?: string | null;
	media_mime?: string | null;
	background_color?: string | null;
	font_style?: string | null;
	posted_at: string;
	expires_at: string;
	viewed_by: string[];
	created_at: string;
}

// BusinessProfile = profil business account WA (jika kontak adalah business).
// Mirror dari go.mau.fi/whatsmeow/types.BusinessProfile.
export interface BusinessProfileCategory {
	id: string;
	name: string;
}
export interface BusinessHoursConfig {
	day_of_week: string;
	mode: string;
	open_time: string;
	close_time: string;
}
export interface BusinessProfile {
	jid: string;
	address: string;
	email: string;
	categories: BusinessProfileCategory[] | null;
	profile_options?: Record<string, string> | null;
	business_hours_time_zone: string;
	business_hours: BusinessHoursConfig[] | null;
}

export type MessageType = 'text' | 'image' | 'audio' | 'video' | 'document' | 'sticker' | 'call';
export type DeliveryStatus = 'pending' | 'sent' | 'delivered' | 'read' | 'played' | 'failed';

export interface Message {
	id: string;
	contact_id: string;
	wa_message_id?: string | null;
	sender_id?: string | null;
	is_from_me: boolean;
	message_type: MessageType;
	content?: string | null;
	media_url?: string | null;
	media_mime?: string | null;
	participant_jid?: string | null;
	participant_pushname?: string | null; // PushName WA participant (group live/history)
	quoted_id?: string | null;
	// Diisi via LEFT JOIN pada query repository (atau hydrated saat send):
	sender_name?: string | null; // full_name agen (untuk outgoing) / null
	sender_username?: string | null; // username agen
	quoted_content?: string | null;
	quoted_message_type?: MessageType | null;
	quoted_is_from_me?: boolean | null;
	read_by: string[];
	delivery_status: DeliveryStatus;
	delivered_at?: string | null;
	read_at?: string | null;
	timestamp: string;
	created_at: string;
	mentions_me: boolean;
	starred: boolean;
	reactions?: MessageReaction[] | null;
}

export interface MessageReaction {
	id: string;
	message_id: string;
	reactor_jid: string;
	is_from_me: boolean;
	emoji: string;
	reacted_at: string;
}

// Generic envelope dari handler writeOK / writeError
export interface APIError {
	error: string;
}

export interface Paginated<T> {
	items: T[];
	total?: number;
	limit: number;
	offset: number;
}

export interface ContactListResponse extends Paginated<Contact> {
	filter: 'all' | 'mine' | 'unassigned';
	q?: string;
	tags?: string[];
}

export interface MessageListResponse {
	items: Message[];
	limit: number;
	offset: number;
}

// WhatsApp connection state
export type WAState = 'disconnected' | 'qr' | 'connecting' | 'connected';

export interface WAStatus {
	state: WAState;
	jid?: string;
	push_name?: string;
	platform?: string;
	connected_at?: string;
}

export interface WAQR {
	qr: string;
	qr_png: string; // data:image/png;base64,...
}

// ---------- WebSocket events ----------

export type WSEvent =
	| { type: 'qr'; data: WAQR }
	| { type: 'wa_connected'; data: WAStatus }
	| { type: 'wa_disconnected'; data?: unknown }
	| { type: 'wa_logged_out'; data?: unknown }
	| { type: 'message_in'; data: { message: Message; contact: Contact } }
	| { type: 'message_out'; data: { message: Message; contact: Contact } }
	| { type: 'contact_updated'; data: Contact }
	| { type: 'history_synced'; data: { type: string; imported: number; skipped: number } }
	| {
			type: 'read_receipt';
			data: { contact_id: string; agent_id: string; message_ids: string[] };
	  }
	| { type: 'chat_presence'; data: { jid: string; state: string; media?: string } }
	| { type: 'presence'; data: { jid: string; unavailable: boolean; last_seen?: string } }
	| {
			type: 'delivery_status';
			data: { message_ids: string[]; status: DeliveryStatus; timestamp: string };
	  }
	| {
			type: 'contact_assigned';
			data: {
				contact_id: string;
				assigned_agent_id?: string | null;
				assigned_at?: string | null;
				by: string;
			};
	  }
	| {
			type: 'tag_changed';
			data: { action: 'create' | 'delete'; tag?: Tag; tag_id?: string };
	  }
	| {
			type: 'contact_tag_changed';
			data: { contact_id: string; tag_id: string; action: 'attach' | 'detach' };
	  }
	| {
			type: 'contact_state_changed';
			data: {
				id?: string;
				jid: string;
				is_pinned?: boolean;
				is_archived?: boolean;
				mute_until?: string | null;
				read?: boolean;
			};
	  }
	| {
			type: 'group_info_changed';
			data: { contact_id: string; jid: string };
	  }
	| {
			type: 'group_joined';
			data: { contact: Contact };
	  }
	| { type: 'status_received'; data: { status: Status } }
	| { type: 'status_posted'; data: { status: Status } }
	| { type: 'message_starred'; data: { message_id?: string; wa_message_id?: string; starred: boolean } }
	| { type: 'call_state'; data: { wa_message_id: string; state: string } }
	| { type: 'newsletter_joined'; data: { contact: Contact } }
	| { type: 'newsletter_left'; data: { jid: string } }
	| { type: 'contact_updated_name'; data: { jid: string; name?: string | null } }
	| { type: 'contacts_reloaded'; data: { reason: string } }
	| {
			type: 'reaction_updated';
			data: {
				id?: string;
				message_id: string;
				reactor_jid: string;
				is_from_me: boolean;
				emoji: string;
				reacted_at?: string;
			};
	  };

export type WSEventType = WSEvent['type'];

// ---------- Rute grup (API kompatibel WAHA) ----------
export type RouteKind = 'redirect' | 'copy';

export interface RouteRule {
	id: string;
	name: string;
	kind: RouteKind;
	match_phone?: string;
	match_text?: string;
	target_jid: string;
	target_name?: string;
	mask_personal: boolean;
	is_active: boolean;
	note?: string;
	created_at: string;
	updated_at: string;
}

export interface RouteRuleInput {
	name: string;
	kind: RouteKind;
	match_phone: string | null;
	match_text: string | null;
	target_jid: string;
	mask_personal: boolean;
	is_active: boolean;
	note: string | null;
}

export interface RouteLog {
	id: string;
	rule_id?: string;
	rule_name: string;
	action: RouteKind;
	original_jid: string;
	target_jid: string;
	wa_message_id?: string;
	status: 'sent' | 'failed';
	error?: string;
	masked: boolean;
	created_at: string;
}

export interface GroupOption {
	jid: string;
	name: string;
}

// ---------- Audit log ----------
export interface AuditLog {
	id: string;
	actor_id?: string;
	actor_name?: string;
	actor_role?: string;
	action: string;
	entity_type?: string;
	entity_id?: string;
	data: Record<string, unknown>;
	ip?: string;
	created_at: string;
}
