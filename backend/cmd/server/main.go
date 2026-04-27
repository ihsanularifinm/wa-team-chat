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

	"github.com/zs/wa-team-chat/backend/internal/config"
	"github.com/zs/wa-team-chat/backend/internal/database"
	httpDelivery "github.com/zs/wa-team-chat/backend/internal/delivery/http"
	"github.com/zs/wa-team-chat/backend/internal/repository"
	"github.com/zs/wa-team-chat/backend/internal/usecase"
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

	// 3. Wiring layers
	userRepo := repository.NewUserRepository(pool)
	jwtMgr := jwt.NewManager(cfg.JWTSecret, cfg.JWTExpiry)
	authUC := usecase.NewAuthUseCase(userRepo, jwtMgr)

	// 4. Seed admin awal (idempotent — hanya kalau tabel users masih kosong)
	if err := authUC.SeedAdminIfEmpty(rootCtx,
		cfg.SeedAdminUsername, cfg.SeedAdminPassword, cfg.SeedAdminFullName,
	); err != nil {
		log.Fatalf("seed admin: %v", err)
	}

	// 5. HTTP router
	router := httpDelivery.NewRouter(httpDelivery.RouterDeps{
		AuthHandler: httpDelivery.NewAuthHandler(authUC),
		JWTManager:  jwtMgr,
		CORSOrigins: cfg.CORSOrigins,
	})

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

	<-rootCtx.Done()
	log.Println("[server] shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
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
