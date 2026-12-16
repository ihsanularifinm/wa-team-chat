package wahacompat

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/routing"
)

// Router memutuskan rute kiriman (alihkan ke grup, salin ke grup pemantau)
// dan mencatat hasilnya. Aturan dikelola admin di dashboard.
type Router interface {
	Plan(ctx context.Context, jid, text string) routing.Plan
	Log(ctx context.Context, l *domain.RouteLog)
}

// copyTimeout: batas waktu seluruh salinan satu pesan (antre di limiter grup).
const copyTimeout = 10 * time.Minute

func (h *Handler) plan(ctx context.Context, jid, text string) routing.Plan {
	if h.opt.Router == nil {
		return routing.Plan{}
	}
	return h.opt.Router.Plan(ctx, jid, text)
}

func (h *Handler) groupLimiter() *SendLimiter {
	if h.opt.GroupLimiter != nil {
		return h.opt.GroupLimiter
	}
	return h.opt.Limiter
}

func textFor(r *routing.Rule, text string) string {
	if r.MaskPersonal {
		return routing.MaskPersonal(text)
	}
	return text
}

func (h *Handler) logRoute(ctx context.Context, r *routing.Rule, action, original string, msg *domain.Message, err error) {
	if h.opt.Router == nil {
		return
	}
	id := r.ID
	l := &domain.RouteLog{
		RuleID: &id, RuleName: r.Name, Action: action,
		OriginalJID: original, TargetJID: r.TargetJID, Status: "sent", Masked: r.MaskPersonal,
	}
	if msg != nil {
		l.WAMessageID = msg.WAMessageID
	}
	if err != nil {
		e := err.Error()
		l.Status, l.Error = "failed", &e
	}
	h.opt.Router.Log(ctx, l)
}

// sendCopies mengirim salinan di latar belakang supaya respons ke klien
// tidak menunggu antrean grup.
func (h *Handler) sendCopies(copies []routing.Rule, original, text string) {
	if len(copies) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), copyTimeout)
		defer cancel()
		for i := range copies {
			r := &copies[i]
			var (
				msg *domain.Message
				err error
			)
			if lim := h.groupLimiter(); lim != nil {
				err = lim.Wait(ctx)
			}
			if err == nil {
				msg, _, err = h.opt.Sender.SendTextToJID(ctx, r.TargetJID, textFor(r, text), "")
			}
			if err != nil {
				log.Printf("[waha] salin ke grup %s (aturan %q) gagal: %v", r.TargetJID, r.Name, err)
			}
			h.logRoute(ctx, r, routing.KindCopy, original, msg, err)
		}
	}()
}

// waitWith seperti waitTurn tetapi dengan limiter tertentu.
func waitWith(w http.ResponseWriter, r *http.Request, lim *SendLimiter) bool {
	if lim == nil {
		return true
	}
	if err := lim.Wait(r.Context()); err != nil {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, ErrRateLimited.Error())
		return false
	}
	return true
}
