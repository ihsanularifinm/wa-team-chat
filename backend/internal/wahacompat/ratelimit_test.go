package wahacompat

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeClock membuat waktu maju hanya saat sleep dipanggil.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if d > 0 {
		c.t = c.t.Add(d)
	}
	return ctx.Err()
}

func newTestLimiter(perMinute int, gap time.Duration) (*SendLimiter, *fakeClock) {
	l := NewSendLimiter(perMinute, gap, gap)
	c := &fakeClock{t: time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)}
	l.now = c.now
	l.sleep = c.sleep
	return l, c
}

func TestSendLimiterGap(t *testing.T) {
	l, c := newTestLimiter(0, 2*time.Second)
	start := c.t
	for i := 0; i < 3; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// Kiriman ke-1 langsung, ke-2 +2s, ke-3 +4s.
	if got := c.t.Sub(start); got != 4*time.Second {
		t.Fatalf("total tunggu %v, mau 4s", got)
	}
}

func TestSendLimiterPerMinute(t *testing.T) {
	l, c := newTestLimiter(3, 0)
	start := c.t
	for i := 0; i < 4; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// Kiriman ke-4 harus menunggu satu menit sejak kiriman pertama.
	if got := c.t.Sub(start); got != time.Minute {
		t.Fatalf("kiriman ke-4 setelah %v, mau 1m", got)
	}
}

func TestSendLimiterDeadline(t *testing.T) {
	l, c := newTestLimiter(1, 0)
	if err := l.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), c.t.Add(10*time.Second))
	defer cancel()
	if err := l.Wait(ctx); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("mau ErrRateLimited, dapat %v", err)
	}
	// Slot yang ditolak tidak boleh ikut terhitung.
	if n := len(l.history); n != 1 {
		t.Fatalf("history %d, mau 1", n)
	}
}
