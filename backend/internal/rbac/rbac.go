// Package rbac menyimpan matriks izin per peran. Semua pengecekan izin di
// server memakai Can() supaya aturan ada di satu tempat (lihat rancangan CS,
// bagian 4).
package rbac

// Peran.
const (
	SuperAdmin = "superadmin"
	Admin      = "admin"
	Manager    = "manager"
	Lead       = "lead"
	AgentL2    = "agent_l2"
	AgentL1    = "agent_l1"
	QA         = "qa"
	Auditor    = "auditor"

	// legacyAgent: peran lama sebelum migrasi 015; diperlakukan sebagai L1
	// supaya token JWT lama tetap jalan sampai kedaluwarsa.
	legacyAgent = "agent"
)

// Roles adalah semua peran yang boleh disimpan, urut dari tertinggi.
var Roles = []string{SuperAdmin, Admin, Manager, Lead, AgentL2, AgentL1, QA, Auditor}

// Perm adalah satu izin.
type Perm string

const (
	ViewAllChats    Perm = "chat.view_all"    // lihat semua chat (bukan hanya antrean + miliknya)
	ClaimChat       Perm = "chat.claim"       // ambil chat dari antrean untuk diri sendiri
	ReplyUnassigned Perm = "chat.reply_queue" // membalas chat antrean (otomatis jadi miliknya)
	Reply           Perm = "chat.reply"       // membalas chat miliknya
	ReplyAny        Perm = "chat.reply_any"   // membalas chat milik siapa pun
	ReassignChat    Perm = "chat.reassign"    // tugaskan ulang / ambil alih chat orang lain
	ModifyChat      Perm = "chat.modify"      // aksi tulis lain: label, pin, tanda baca, dll.
	ManageTemplates Perm = "templates.manage" // template tim
	ViewAuditLog    Perm = "audit.view"       // lihat audit log
	ExportChats     Perm = "chat.export"      // ekspor data chat
	ManageSystem    Perm = "system.manage"    // pengguna, nomor WA, rute, API, AI
	ViewTeamReports Perm = "reports.team"     // laporan tim
	ViewAllReports  Perm = "reports.all"      // laporan semua
	GradeChats      Perm = "chat.grade"       // nilai mutu chat
	ManageShifts    Perm = "shifts.manage"    // kelola jadwal shift
)

var matrix = map[string]map[Perm]bool{
	AgentL1: set(ClaimChat, ReplyUnassigned, Reply, ModifyChat),
	AgentL2: set(ViewAllChats, ClaimChat, ReplyUnassigned, Reply, ModifyChat),
	Lead: set(ViewAllChats, ClaimChat, ReplyUnassigned, Reply, ReplyAny, ReassignChat, ModifyChat,
		ManageTemplates, ViewTeamReports, GradeChats, ManageShifts),
	// Manager memantau; membalas hanya setelah mengambil alih (ReassignChat ke diri sendiri).
	Manager: set(ViewAllChats, Reply, ReassignChat, ModifyChat, ViewAuditLog, ExportChats,
		ViewTeamReports, ViewAllReports, GradeChats, ManageShifts),
	QA:         set(ViewAllChats, ViewTeamReports, ViewAllReports, GradeChats),
	Auditor:    set(ViewAllChats, ViewAuditLog, ViewTeamReports, ViewAllReports),
	Admin:      all(),
	SuperAdmin: all(),
}

func set(ps ...Perm) map[Perm]bool {
	m := make(map[Perm]bool, len(ps))
	for _, p := range ps {
		m[p] = true
	}
	return m
}

func all() map[Perm]bool {
	return set(ViewAllChats, ClaimChat, ReplyUnassigned, Reply, ReplyAny, ReassignChat, ModifyChat,
		ManageTemplates, ViewAuditLog, ExportChats, ManageSystem, ViewTeamReports, ViewAllReports,
		GradeChats, ManageShifts)
}

// Normalize memetakan peran lama ke peran baru.
func Normalize(role string) string {
	if role == legacyAgent {
		return AgentL1
	}
	return role
}

// Can mengembalikan true bila peran punya izin p. Peran tidak dikenal tidak punya izin apa pun.
func Can(role string, p Perm) bool {
	return matrix[Normalize(role)][p]
}

// Valid true bila peran boleh disimpan.
func Valid(role string) bool {
	_, ok := matrix[role]
	return ok
}

// ReadOnly true bila peran tidak boleh melakukan aksi tulis apa pun di inbox.
func ReadOnly(role string) bool {
	return !Can(role, ModifyChat)
}

// CanSeeChat memutuskan apakah peran boleh membuka satu chat.
// assigned = pemegang chat (nil = di antrean), self = pengguna yang bertanya.
func CanSeeChat(role string, assigned *string, self string) bool {
	if Can(role, ViewAllChats) {
		return true
	}
	return assigned == nil || *assigned == self
}

// CanReply memutuskan apakah peran boleh membalas satu chat.
func CanReply(role string, assigned *string, self string) bool {
	switch {
	case Can(role, ReplyAny):
		return true
	case assigned == nil:
		return Can(role, ReplyUnassigned)
	case *assigned == self:
		return Can(role, Reply)
	}
	return false
}

// CanAssign memutuskan perubahan pemegang chat.
// target nil = lepas ke antrean.
func CanAssign(role string, current, target *string, self string) bool {
	if Can(role, ReassignChat) {
		return true
	}
	switch {
	case target == nil: // lepas: hanya pemegangnya
		return current != nil && *current == self && Can(role, Reply)
	case *target == self: // ambil: hanya dari antrean (atau sudah miliknya)
		return Can(role, ClaimChat) && (current == nil || *current == self)
	}
	return false
}
