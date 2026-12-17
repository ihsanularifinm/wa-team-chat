package rbac

import "testing"

func p(s string) *string { return &s }

func TestMatrix(t *testing.T) {
	cases := []struct {
		role string
		perm Perm
		want bool
	}{
		{AgentL1, ViewAllChats, false},
		{AgentL2, ViewAllChats, true},
		{AgentL1, ReassignChat, false},
		{Lead, ReassignChat, true},
		{Manager, ReplyUnassigned, false},
		{Manager, ExportChats, true},
		{Lead, ExportChats, false},
		{QA, ModifyChat, false},
		{QA, GradeChats, true},
		{Auditor, ViewAuditLog, true},
		{Auditor, GradeChats, false},
		{Admin, ManageSystem, true},
		{Manager, ManageSystem, false},
		{"agent", ClaimChat, true}, // peran lama = L1
		{"agent", ViewAllChats, false},
		{"tamu", ViewAllChats, false},
	}
	for _, c := range cases {
		if got := Can(c.role, c.perm); got != c.want {
			t.Errorf("Can(%s,%s)=%v mau %v", c.role, c.perm, got, c.want)
		}
	}
	if Valid("agent") || !Valid(AgentL1) || Valid("") {
		t.Error("Valid salah")
	}
}

func TestCanSeeChat(t *testing.T) {
	if !CanSeeChat(AgentL1, nil, "a") || !CanSeeChat(AgentL1, p("a"), "a") || CanSeeChat(AgentL1, p("b"), "a") {
		t.Error("L1 hanya antrean + miliknya")
	}
	if !CanSeeChat(Auditor, p("b"), "a") {
		t.Error("auditor boleh lihat semua")
	}
}

func TestCanReply(t *testing.T) {
	cases := []struct {
		role     string
		assigned *string
		want     bool
	}{
		{AgentL1, nil, true},
		{AgentL1, p("me"), true},
		{AgentL1, p("other"), false},
		{AgentL2, p("other"), false},
		{Lead, p("other"), true},
		{Manager, nil, false},
		{Manager, p("me"), true}, // setelah ambil alih
		{QA, nil, false},
		{Auditor, p("me"), false},
		{SuperAdmin, p("other"), true},
	}
	for _, c := range cases {
		if got := CanReply(c.role, c.assigned, "me"); got != c.want {
			t.Errorf("CanReply(%s,%v)=%v mau %v", c.role, c.assigned, got, c.want)
		}
	}
}

func TestCanAssign(t *testing.T) {
	me := p("me")
	cases := []struct {
		name            string
		role            string
		current, target *string
		want            bool
	}{
		{"L1 ambil dari antrean", AgentL1, nil, me, true},
		{"L1 ambil chat orang", AgentL1, p("x"), me, false},
		{"L1 lepas miliknya", AgentL1, me, nil, true},
		{"L1 lepas chat orang", AgentL1, p("x"), nil, false},
		{"L1 tugaskan ke orang", AgentL1, nil, p("x"), false},
		{"lead tugaskan ulang", Lead, p("x"), p("y"), true},
		{"manager ambil alih", Manager, p("x"), me, true},
		{"QA ambil", QA, nil, me, false},
		{"auditor lepas", Auditor, me, nil, false},
	}
	for _, c := range cases {
		if got := CanAssign(c.role, c.current, c.target, "me"); got != c.want {
			t.Errorf("%s: %v mau %v", c.name, got, c.want)
		}
	}
}
