package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config menyimpan seluruh konfigurasi aplikasi yang di-load dari environment.
type Config struct {
	AppEnv      string
	HTTPPort    string
	DatabaseURL string

	JWTSecret   string
	JWTExpiry   time.Duration
	CORSOrigins []string

	SeedAdminUsername string
	SeedAdminPassword string
	SeedAdminFullName string

	// Superadmin username di-hardcode di domain.SuperAdminUsername.
	// Hanya password & full name yang bisa di-konfigurasi via env.
	SeedSuperAdminPassword string
	SeedSuperAdminFullName string

	// WhatsApp
	WhatsAppSessionDB string // path file SQLite untuk session whatsmeow
	UploadsDir        string // folder lokal untuk simpan media incoming
	MediaPublicURL    string // URL prefix yang dilihat client (mis. "/api/media")
}

// Load membaca .env (jika ada) lalu memetakan environment variable ke Config.
// Tidak error jika .env tidak ditemukan — env asli OS tetap dipakai.
func Load() (*Config, error) {
	// .env optional di production (env biasanya di-inject runtime).
	_ = godotenv.Load()

	cfg := &Config{
		AppEnv:            getEnv("APP_ENV", "development"),
		HTTPPort:          getEnv("HTTP_PORT", "8080"),
		DatabaseURL:       getEnv("DATABASE_URL", ""),
		JWTSecret:         getEnv("JWT_SECRET", ""),
		SeedAdminUsername: getEnv("SEED_ADMIN_USERNAME", "admin"),
		SeedAdminPassword: getEnv("SEED_ADMIN_PASSWORD", "admin123"),
		SeedAdminFullName: getEnv("SEED_ADMIN_FULLNAME", "Administrator"),

		SeedSuperAdminPassword: getEnv("SEED_SUPERADMIN_PASSWORD", "superadmin123"),
		SeedSuperAdminFullName: getEnv("SEED_SUPERADMIN_FULLNAME", "Super Administrator"),
		WhatsAppSessionDB: getEnv("WHATSAPP_SESSION_DB", "./session/whatsmeow.db"),
		UploadsDir:        getEnv("UPLOADS_DIR", "./uploads"),
		MediaPublicURL:    getEnv("MEDIA_PUBLIC_URL", "/api/media"),
	}

	expiryHours, err := strconv.Atoi(getEnv("JWT_EXPIRY_HOURS", "24"))
	if err != nil {
		return nil, fmt.Errorf("JWT_EXPIRY_HOURS invalid: %w", err)
	}
	cfg.JWTExpiry = time.Duration(expiryHours) * time.Hour

	origins := getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000")
	cfg.CORSOrigins = splitAndTrim(origins, ",")

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL wajib diisi")
	}
	if c.JWTSecret == "" || len(c.JWTSecret) < 16 {
		return fmt.Errorf("JWT_SECRET wajib diisi dan minimal 16 karakter")
	}
	return nil
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func splitAndTrim(s, sep string) []string {
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
