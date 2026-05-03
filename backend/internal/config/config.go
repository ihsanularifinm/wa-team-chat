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

	// Superadmin username di-hardcode di domain.SuperAdminUsername.
	// Hanya password & full name yang bisa di-konfigurasi via env.
	// Admin biasa (username="admin") di-seed dengan nilai default hardcoded
	// di main.go — tidak dikonfigurasi lewat env supaya konsisten antar
	// deployment dan onboarding (password awal selalu admin123, diganti via UI).
	SuperAdminDefaultPassword string
	SuperAdminDefaultFullName string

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
		AppEnv:      getEnv("APP_ENV", "development"),
		HTTPPort:    getEnv("HTTP_PORT", "8080"),
		DatabaseURL: getEnv("DATABASE_URL", ""),
		JWTSecret:   getEnv("JWT_SECRET", ""),

		SuperAdminDefaultPassword: getEnv("SUPERADMIN_DEFAULT_PASSWORD", "admin123"),
		SuperAdminDefaultFullName: getEnv("SUPERADMIN_DEFAULT_FULLNAME", "Super Administrator"),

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
