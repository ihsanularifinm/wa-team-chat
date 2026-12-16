package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/zs/wa-team-chat/backend/internal/config"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
	"github.com/zs/wa-team-chat/backend/internal/wahacompat"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// wahaMe membaca identitas akun dari Manager dalam format WAHA.
func wahaMe(wa *whatsapp.Manager) func() *wahacompat.Me {
	return func() *wahacompat.Me {
		st := wa.Status()
		if st.Phone == "" {
			return nil
		}
		return &wahacompat.Me{ID: st.Phone + "@c.us", PushName: st.PushName}
	}
}

func newWAHADispatcher(
	cfg config.WAHAConfig,
	store *wahacompat.ConfigStore,
	wa *whatsapp.Manager,
	messages repository.MessageRepository,
	contacts repository.ContactRepository,
) *wahacompat.Dispatcher {
	var global []wahacompat.WebhookConfig
	if cfg.HookURL != "" {
		wh := wahacompat.WebhookConfig{
			URL:    cfg.HookURL,
			Events: cfg.HookEvents,
			Retries: &wahacompat.WebhookRetries{
				Policy:       cfg.HookRetryPolicy,
				DelaySeconds: cfg.HookRetryDelaySec,
				Attempts:     cfg.HookRetries,
			},
			CustomHeaders: wahacompat.ParseCustomHeaders(cfg.HookCustomHeaders),
		}
		if cfg.HookHMACKey != "" {
			wh.HMAC = &wahacompat.WebhookHMAC{Key: cfg.HookHMACKey}
		}
		global = append(global, wh)
	}
	return wahacompat.NewDispatcher(wahacompat.WebhookOptions{
		Session: cfg.SessionName,
		Global:  global,
		Store:   store,
		MeFn:    wahaMe(wa),
		StatusFn: func() string {
			return wahacompat.MapState(wa.Status().State, wa.HasClient())
		},
		AckFn: func(ctx context.Context, waID string) (string, bool) {
			id, err := messages.FindIDByWAID(ctx, waID)
			if err != nil || id == uuid.Nil {
				return "", false
			}
			msg, err := messages.FindByID(ctx, id)
			if err != nil {
				return "", false
			}
			c, err := contacts.FindByID(ctx, msg.ContactID, uuid.Nil)
			if err != nil {
				return "", false
			}
			return c.JID, true
		},
	})
}

func startWAHAServer(
	cfg config.WAHAConfig,
	store *wahacompat.ConfigStore,
	wa *whatsapp.Manager,
	chat *usecase.ChatUseCase,
	routes *usecase.RouteUseCase,
) *http.Server {
	h := wahacompat.NewHandler(wahacompat.Options{
		Session:      cfg.SessionName,
		APIKey:       wahacompat.NewAPIKey(cfg.APIKey),
		WA:           wa,
		Sender:       chat,
		Limiter:      wahacompat.NewSendLimiter(cfg.SendPerMinute, cfg.SendMinGap, cfg.SendMaxGap),
		GroupLimiter: wahacompat.NewSendLimiter(cfg.GroupSendPerMinute, cfg.GroupSendMinGap, cfg.GroupSendMaxGap),
		Router:       routes,
		Store:        store,
	})
	ln, port, err := wahacompat.ListenFrom(cfg.Host, cfg.Port)
	if err != nil {
		log.Fatalf("[waha] listen: %v", err)
	}
	srv := &http.Server{
		Handler:           h.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	host := cfg.Host
	if host == "" {
		host = "localhost"
	}
	if port != cfg.Port {
		log.Printf("[waha] port %d terpakai, pindah ke %d", cfg.Port, port)
	}
	log.Printf("[waha] API kompatibel WAHA di http://%s:%d (sesi=%s, batas kirim %d/menit)",
		host, port, cfg.SessionName, cfg.SendPerMinute)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[waha] serve: %v", err)
		}
	}()
	return srv
}
