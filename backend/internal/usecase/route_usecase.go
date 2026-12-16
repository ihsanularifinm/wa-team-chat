package usecase

import (
	"context"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/types"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/routing"
)

// ruleCacheTTL: aturan dibaca ulang dari DB paling lama setiap 30 detik,
// dan langsung setelah admin mengubah aturan.
const ruleCacheTTL = 30 * time.Second

// GroupLister memberi daftar grup yang diikuti akun (untuk pilihan tujuan).
type GroupLister interface {
	GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error)
}

// GroupOption adalah grup yang bisa dipilih sebagai tujuan aturan.
type GroupOption struct {
	JID  string `json:"jid"`
	Name string `json:"name"`
}

// RouteInput adalah isian form aturan dari admin.
type RouteInput struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	MatchPhone   *string `json:"match_phone"`
	MatchText    *string `json:"match_text"`
	TargetJID    string  `json:"target_jid"`
	MaskPersonal bool    `json:"mask_personal"`
	IsActive     bool    `json:"is_active"`
	Note         *string `json:"note"`
}

// RouteUseCase mengelola aturan rute dan menjawab "pesan ini ke mana".
type RouteUseCase struct {
	repo   repository.RouteRepository
	groups GroupLister

	mu       sync.RWMutex
	rules    []routing.Rule
	loadedAt time.Time
}

func NewRouteUseCase(repo repository.RouteRepository, groups GroupLister) *RouteUseCase {
	return &RouteUseCase{repo: repo, groups: groups}
}

func toRoutingRule(r *domain.RouteRule) routing.Rule {
	out := routing.Rule{
		ID: r.ID, Name: r.Name, Kind: r.Kind, TargetJID: r.TargetJID,
		MaskPersonal: r.MaskPersonal, Active: r.IsActive,
	}
	if r.MatchPhone != nil {
		out.MatchPhone = *r.MatchPhone
	}
	if r.MatchText != nil {
		out.MatchText = *r.MatchText
	}
	return out
}

func (u *RouteUseCase) activeRules(ctx context.Context) []routing.Rule {
	u.mu.RLock()
	fresh := time.Since(u.loadedAt) < ruleCacheTTL
	rules := u.rules
	u.mu.RUnlock()
	if fresh {
		return rules
	}
	list, err := u.repo.List(ctx)
	if err != nil {
		log.Printf("[route] baca aturan gagal, pakai cache lama: %v", err)
		return rules
	}
	rules = make([]routing.Rule, 0, len(list))
	for _, r := range list {
		rules = append(rules, toRoutingRule(r))
	}
	u.mu.Lock()
	u.rules, u.loadedAt = rules, time.Now()
	u.mu.Unlock()
	return rules
}

func (u *RouteUseCase) invalidate() {
	u.mu.Lock()
	u.loadedAt = time.Time{}
	u.mu.Unlock()
}

// Plan memutuskan rute untuk kiriman ke jid. Hanya nomor pribadi
// (@s.whatsapp.net) yang dicocokkan; kiriman langsung ke grup tidak dirute.
func (u *RouteUseCase) Plan(ctx context.Context, jid, text string) routing.Plan {
	user, server, _ := strings.Cut(jid, "@")
	if server != types.DefaultUserServer {
		return routing.Plan{}
	}
	return routing.Decide(u.activeRules(ctx), user, text)
}

// Log mencatat hasil pengalihan/penyalinan. Kegagalan simpan hanya dicatat.
func (u *RouteUseCase) Log(ctx context.Context, l *domain.RouteLog) {
	if err := u.repo.InsertLog(ctx, l); err != nil {
		log.Printf("[route] simpan log gagal: %v", err)
	}
}

func (u *RouteUseCase) List(ctx context.Context) ([]*domain.RouteRule, error) {
	return u.repo.List(ctx)
}

func (u *RouteUseCase) Logs(ctx context.Context, limit int) ([]*domain.RouteLog, error) {
	return u.repo.ListLogs(ctx, limit)
}

func normalizeInput(in RouteInput) (*domain.RouteRule, error) {
	trim := func(p *string) *string {
		if p == nil {
			return nil
		}
		s := strings.TrimSpace(*p)
		if s == "" {
			return nil
		}
		return &s
	}
	r := &domain.RouteRule{
		Name:         strings.TrimSpace(in.Name),
		Kind:         in.Kind,
		MatchPhone:   trim(in.MatchPhone),
		MatchText:    trim(in.MatchText),
		TargetJID:    strings.TrimSpace(in.TargetJID),
		MaskPersonal: in.MaskPersonal,
		IsActive:     in.IsActive,
		Note:         trim(in.Note),
	}
	if r.MatchPhone != nil {
		// Terima "+62 812-..." dari form: simpan digit saja.
		digits := strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return c
			}
			return -1
		}, *r.MatchPhone)
		r.MatchPhone = &digits
	}
	if err := routing.Validate(toRoutingRule(r)); err != nil {
		return nil, err
	}
	return r, nil
}

func (u *RouteUseCase) Create(ctx context.Context, in RouteInput, actor uuid.UUID) (*domain.RouteRule, error) {
	r, err := normalizeInput(in)
	if err != nil {
		return nil, err
	}
	out, err := u.repo.Create(ctx, r, actor)
	if err == nil {
		u.invalidate()
	}
	return out, err
}

func (u *RouteUseCase) Update(ctx context.Context, id uuid.UUID, in RouteInput, actor uuid.UUID) (*domain.RouteRule, error) {
	r, err := normalizeInput(in)
	if err != nil {
		return nil, err
	}
	r.ID = id
	out, err := u.repo.Update(ctx, r, actor)
	if err == nil {
		u.invalidate()
	}
	return out, err
}

func (u *RouteUseCase) Delete(ctx context.Context, id, actor uuid.UUID) error {
	err := u.repo.SoftDelete(ctx, id, actor)
	if err == nil {
		u.invalidate()
	}
	return err
}

// Groups mengembalikan grup yang diikuti akun, urut nama.
func (u *RouteUseCase) Groups(ctx context.Context) ([]GroupOption, error) {
	if u.groups == nil {
		return []GroupOption{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := u.groups.GetJoinedGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GroupOption, 0, len(list))
	for _, g := range list {
		out = append(out, GroupOption{JID: g.JID.String(), Name: g.Name})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}
