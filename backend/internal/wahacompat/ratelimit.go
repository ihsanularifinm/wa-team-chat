package wahacompat

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"
)

// ErrRateLimited dikembalikan saat kiriman tidak bisa dijadwalkan sebelum
// batas waktu permintaan habis.
var ErrRateLimited = errors.New("batas kirim tercapai, coba lagi nanti")

// SendLimiter menjaga ritme kiriman dari API supaya nomor tidak mudah
// diblokir WhatsApp: jeda acak antarpesan dan batas jumlah per menit.
// Kiriman diantrekan berurutan; pemanggil menunggu gilirannya.
type SendLimiter struct {
	perMinute int
	minGap    time.Duration
	maxGap    time.Duration

	mu      sync.Mutex
	next    time.Time   // waktu paling cepat kiriman berikutnya boleh jalan
	history []time.Time // waktu kiriman dalam 1 menit terakhir

	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// NewSendLimiter membuat pembatas. perMinute <= 0 berarti tanpa batas jumlah.
func NewSendLimiter(perMinute int, minGap, maxGap time.Duration) *SendLimiter {
	if maxGap < minGap {
		maxGap = minGap
	}
	return &SendLimiter{
		perMinute: perMinute,
		minGap:    minGap,
		maxGap:    maxGap,
		now:       time.Now,
		sleep:     sleepCtx,
	}
}

// Wait memesan slot kirim lalu menunggu sampai slot itu tiba. Mengembalikan
// ErrRateLimited bila slot jatuh setelah tenggat ctx (slot dibatalkan).
func (l *SendLimiter) Wait(ctx context.Context) error {
	l.mu.Lock()
	now := l.now()
	at := now
	if l.next.After(at) {
		at = l.next
	}
	// Batas per menit: kalau sudah penuh, tunggu kiriman tertua keluar jendela.
	cutoff := at.Add(-time.Minute)
	kept := l.history[:0]
	for _, t := range l.history {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	l.history = kept
	if l.perMinute > 0 && len(l.history) >= l.perMinute {
		oldest := l.history[len(l.history)-l.perMinute]
		if free := oldest.Add(time.Minute); free.After(at) {
			at = free
		}
	}
	if dl, ok := ctx.Deadline(); ok && at.After(dl) {
		l.mu.Unlock()
		return ErrRateLimited
	}
	prevNext := l.next
	l.history = append(l.history, at)
	l.next = at.Add(l.gap())
	l.mu.Unlock()

	if err := l.sleep(ctx, at.Sub(now)); err != nil {
		// Batalkan slot terakhir bila masih milik kita, supaya antrean tidak macet.
		l.mu.Lock()
		if n := len(l.history); n > 0 && l.history[n-1].Equal(at) {
			l.history = l.history[:n-1]
			l.next = prevNext
		}
		l.mu.Unlock()
		return ErrRateLimited
	}
	return nil
}

func (l *SendLimiter) gap() time.Duration {
	if l.maxGap <= l.minGap {
		return l.minGap
	}
	return l.minGap + rand.N(l.maxGap-l.minGap)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
