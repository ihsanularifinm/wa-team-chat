package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	whatsmeowClient "go.mau.fi/whatsmeow"
	waLog "go.mau.fi/whatsmeow/util/log"

	"github.com/zs/wa-team-chat/backend/internal/config"
	"github.com/zs/wa-team-chat/backend/internal/database"
	httpDelivery "github.com/zs/wa-team-chat/backend/internal/delivery/http"
	"github.com/zs/wa-team-chat/backend/internal/domain"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
	"github.com/zs/wa-team-chat/backend/internal/wahacompat"
	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
	"github.com/zs/wa-team-chat/backend/internal/ws"
	"github.com/zs/wa-team-chat/backend/pkg/jwt"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config load: %v", err)
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 1. Postgres pool
	pool, err := database.NewPool(rootCtx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres connect: %v", err)
	}
	defer pool.Close()

	// 2. Migrasi (folder migrations relatif terhadap working directory)
	migrationsDir := resolveMigrationsDir()
	if err := database.Migrate(rootCtx, pool, migrationsDir); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	// 3. Repositories
	userRepo := repository.NewUserRepository(pool)
	contactRepo := repository.NewContactRepository(pool)
	messageRepo := repository.NewMessageRepository(pool)
	tagRepo := repository.NewTagRepository(pool)
	statusRepo := repository.NewStatusRepository(pool)
	templateRepo := repository.NewTemplateRepository(pool)
	reactionRepo := repository.NewReactionRepository(pool)
	routeRepo := repository.NewRouteRepository(pool)
	auditor := usecase.NewAuditor(repository.NewAuditRepository(pool))

	// 4. Auth (JWT) usecase + seed admin
	jwtMgr := jwt.NewManager(cfg.JWTSecret, cfg.JWTExpiry)
	authUC := usecase.NewAuthUseCase(userRepo, jwtMgr)

	// Admin awal di-seed dengan nilai konstan (bukan dari env) supaya konsisten
	// antar deployment. Password default "admin123" bisa diganti via UI admin.
	if err := authUC.SeedAdminIfEmpty(rootCtx, "admin", "admin123", "Administrator"); err != nil {
		log.Fatalf("seed admin: %v", err)
	}
	if err := authUC.SeedSuperAdminIfMissing(rootCtx,
		domain.SuperAdminUsername, cfg.SuperAdminDefaultPassword, cfg.SuperAdminDefaultFullName,
	); err != nil {
		log.Fatalf("seed superadmin: %v", err)
	}

	// 5. WhatsApp manager (whatsmeow)
	deviceOS, err := whatsapp.ApplyDeviceIdentity(cfg.DeviceOS, cfg.DevicePlatform)
	if err != nil {
		log.Fatalf("device identity: %v", err)
	}
	log.Printf("[whatsapp] nama perangkat tertaut: %s (%s)", cfg.DevicePlatform, deviceOS)
	waLogger := waLog.Stdout("WAClient", "INFO", true)
	waContainer, err := whatsapp.NewSQLStore(rootCtx, cfg.WhatsAppSessionDB, waLog.Stdout("WAStore", "WARN", true))
	if err != nil {
		log.Fatalf("whatsapp store: %v", err)
	}

	media, err := whatsapp.NewMediaDownloader(cfg.UploadsDir, cfg.MediaPublicURL)
	if err != nil {
		log.Fatalf("media downloader: %v", err)
	}

	// clientFn akan diisi setelah Manager dibuat (sebelum dipakai handler).
	var waManager *whatsapp.Manager
	clientFn := func() *whatsmeowClient.Client {
		if waManager == nil {
			return nil
		}
		return waManager.Client()
	}
	waHandler := whatsapp.NewMessageHandler(contactRepo, messageRepo, media, clientFn)
	waManager = whatsapp.NewManager(waContainer, waHandler, waLogger)
	waHandler.SetAvatarFn(waManager.GetAvatarURL)
	waHandler.SetOwnJIDFn(waManager.OwnJID)
	waHandler.SetStatusRepo(statusRepo)
	waHandler.SetReactionRepo(reactionRepo)

	// 6. WebSocket hub + inject sebagai Notifier ke whatsapp components.
	//    Bila API kompatibel WAHA aktif, event juga diteruskan ke webhook.
	hub := ws.NewHub()
	var notifier whatsapp.Notifier = hub
	var wahaDispatcher *wahacompat.Dispatcher
	var wahaStore *wahacompat.ConfigStore
	if cfg.WAHA.Enabled() {
		wahaStore, err = wahacompat.NewConfigStore(cfg.WAHA.StateFile)
		if err != nil {
			log.Fatalf("waha state: %v", err)
		}
		wahaDispatcher = newWAHADispatcher(cfg.WAHA, wahaStore, waManager, messageRepo, contactRepo)
		wahaDispatcher.Start(rootCtx)
		notifier = whatsapp.Fanout{hub, wahaDispatcher}
	}
	waManager.SetNotifier(notifier)
	waHandler.SetNotifier(notifier)

	// 7. Use cases (chat butuh wa manager + hub untuk send + broadcast)
	chatUC := usecase.NewChatUseCase(contactRepo, messageRepo, tagRepo, waManager, media, notifier)
	chatUC.SetReactionRepo(reactionRepo)
	whatsappUC := usecase.NewWhatsAppUseCase(waManager)
	tagUC := usecase.NewTagUseCase(tagRepo, hub)
	userUC := usecase.NewUserUseCase(userRepo)
	groupUC := usecase.NewGroupUseCase(contactRepo, waManager, hub)
	statusUC := usecase.NewStatusUseCase(statusRepo, waManager, hub)
	templateUC := usecase.NewTemplateUseCase(templateRepo)
	newsletterUC := usecase.NewNewsletterUseCase(contactRepo, waManager, hub)
	routeUC := usecase.NewRouteUseCase(routeRepo, waManager)

	// 8. HTTP handlers
	mediaHandler, err := httpDelivery.NewMediaHandler(cfg.UploadsDir)
	if err != nil {
		log.Fatalf("media handler: %v", err)
	}

	authHandler := httpDelivery.NewAuthHandler(authUC)
	authHandler.SetAuditor(auditor)
	router := httpDelivery.NewRouter(httpDelivery.RouterDeps{
		AuthHandler:       authHandler,
		AuditHandler:      httpDelivery.NewAuditHandler(auditor),
		ChatUC:            chatUC,
		Auditor:           auditor,
		WhatsAppHandler:   httpDelivery.NewWhatsAppHandler(whatsappUC),
		ChatHandler:       httpDelivery.NewChatHandler(chatUC),
		TagHandler:        httpDelivery.NewTagHandler(tagUC),
		MediaHandler:      mediaHandler,
		WSHandler:         httpDelivery.NewWSHandler(hub, jwtMgr, cfg.CORSOrigins),
		UserHandler:       httpDelivery.NewUserHandler(userUC),
		AdminHandler:      httpDelivery.NewAdminHandler(userRepo, contactRepo, messageRepo, waManager),
		GroupHandler:      httpDelivery.NewGroupHandler(groupUC),
		StatusHandler:     httpDelivery.NewStatusHandler(statusUC),
		TemplateHandler:   httpDelivery.NewTemplateHandler(templateUC),
		NewsletterHandler: httpDelivery.NewNewsletterHandler(newsletterUC),
		RouteHandler:      httpDelivery.NewRouteHandler(routeUC),
		JWTManager:        jwtMgr,
		CORSOrigins:       cfg.CORSOrigins,
	})

	// 8. Auto-reconnect WhatsApp jika sudah ada session sebelumnya
	go func() {
		if err := waManager.Connect(context.Background()); err != nil {
			log.Printf("[whatsapp] auto-connect failed: %v (akan menunggu admin /api/whatsapp/connect)", err)
		}
	}()

	srv := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// 6. Start (graceful shutdown)
	go func() {
		log.Printf("[server] listening on http://localhost:%s (env=%s)", cfg.HTTPPort, cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	// 9. API kompatibel WAHA (listener terpisah, hanya bila WAHA_API_KEY diisi).
	var wahaSrv *http.Server
	if cfg.WAHA.Enabled() {
		wahaSrv = startWAHAServer(cfg.WAHA, wahaStore, waManager, chatUC, routeUC)
	} else {
		log.Printf("[waha] API kompatibel WAHA nonaktif (WAHA_API_KEY kosong)")
	}

	<-rootCtx.Done()
	log.Println("[server] shutting down...")
	if wahaSrv != nil {
		wahaCtx, wahaCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = wahaSrv.Shutdown(wahaCtx)
		wahaCancel()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	waManager.Disconnect()
	log.Println("[server] bye")
}

// resolveMigrationsDir mencari folder migrations di lokasi yang masuk akal:
//  1. ./migrations  (saat dijalankan dari folder backend/)
//  2. ../migrations (saat dijalankan dari backend/cmd/server)
//  3. env MIGRATIONS_DIR (override eksplisit)
func resolveMigrationsDir() string {
	if v := os.Getenv("MIGRATIONS_DIR"); v != "" {
		return v
	}
	candidates := []string{"migrations", filepath.Join("..", "..", "migrations")}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return "migrations"
}
