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
	DeviceOS          string // nama OS perangkat tertaut; "auto" = deteksi OS server
	DevicePlatform    string // CHROME, FIREFOX, EDGE, SAFARI, DESKTOP, ...

	WAHA WAHAConfig
}

// WAHAConfig mengatur API kompatibel WAHA (listener terpisah). Nonaktif
// bila APIKey kosong.
type WAHAConfig struct {
	APIKey      string // WAHA_API_KEY atau WHATSAPP_API_KEY (boleh "sha512:{hex}")
	Port        int    // port awal; naik satu bila terpakai
	Host        string // alamat bind (kosong = semua interface)
	SessionName string
	StateFile   string // simpan config sesi (webhooks) dari klien

	SendPerMinute int
	SendMinGap    time.Duration
	SendMaxGap    time.Duration

	// Kiriman yang dialihkan/disalin ke grup (aturan rute) punya ritme sendiri.
	GroupSendPerMinute int
	GroupSendMinGap    time.Duration
	GroupSendMaxGap    time.Duration

	HookURL           string
	HookEvents        []string
	HookHMACKey       string
	HookRetries       int
	HookRetryPolicy   string
	HookRetryDelaySec float64
	HookCustomHeaders string
}

// Enabled true bila API kompatibel WAHA perlu dijalankan.
func (w WAHAConfig) Enabled() bool { return w.APIKey != "" }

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
		DeviceOS:          getEnv("WHATSAPP_DEVICE_OS", "auto"),
		DevicePlatform:    getEnv("WHATSAPP_DEVICE_PLATFORM", "CHROME"),
	}

	if err := loadWAHA(cfg); err != nil {
		return nil, err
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

func loadWAHA(cfg *Config) error {
	w := &cfg.WAHA
	w.APIKey = getEnv("WAHA_API_KEY", os.Getenv("WHATSAPP_API_KEY"))
	w.Host = getEnv("WAHA_COMPAT_HOST", "")
	w.SessionName = getEnv("WAHA_SESSION_NAME", "default")
	w.StateFile = getEnv("WAHA_STATE_FILE", "./session/waha-sessions.json")
	w.HookURL = getEnv("WHATSAPP_HOOK_URL", "")
	w.HookEvents = splitAndTrim(getEnv("WHATSAPP_HOOK_EVENTS", "message,session.status"), ",")
	w.HookHMACKey = getEnv("WHATSAPP_HOOK_HMAC_KEY", "")
	w.HookRetryPolicy = getEnv("WHATSAPP_HOOK_RETRIES_POLICY", "exponential")
	w.HookCustomHeaders = getEnv("WHATSAPP_HOOK_CUSTOM_HEADERS", "")

	ints := []struct {
		key string
		def int
		dst *int
	}{
		{"WAHA_COMPAT_PORT", 3000, &w.Port},
		{"WAHA_SEND_PER_MINUTE", 20, &w.SendPerMinute},
		{"WAHA_GROUP_SEND_PER_MINUTE", 10, &w.GroupSendPerMinute},
		{"WHATSAPP_HOOK_RETRIES_ATTEMPTS", 3, &w.HookRetries},
	}
	for _, it := range ints {
		v, err := strconv.Atoi(getEnv(it.key, strconv.Itoa(it.def)))
		if err != nil {
			return fmt.Errorf("%s invalid: %w", it.key, err)
		}
		*it.dst = v
	}
	minMs, err := strconv.Atoi(getEnv("WAHA_SEND_DELAY_MIN_MS", "1000"))
	if err != nil {
		return fmt.Errorf("WAHA_SEND_DELAY_MIN_MS invalid: %w", err)
	}
	maxMs, err := strconv.Atoi(getEnv("WAHA_SEND_DELAY_MAX_MS", "3000"))
	if err != nil {
		return fmt.Errorf("WAHA_SEND_DELAY_MAX_MS invalid: %w", err)
	}
	w.SendMinGap = time.Duration(minMs) * time.Millisecond
	w.SendMaxGap = time.Duration(maxMs) * time.Millisecond
	gMinMs, err := strconv.Atoi(getEnv("WAHA_GROUP_SEND_DELAY_MIN_MS", "3000"))
	if err != nil {
		return fmt.Errorf("WAHA_GROUP_SEND_DELAY_MIN_MS invalid: %w", err)
	}
	gMaxMs, err := strconv.Atoi(getEnv("WAHA_GROUP_SEND_DELAY_MAX_MS", "6000"))
	if err != nil {
		return fmt.Errorf("WAHA_GROUP_SEND_DELAY_MAX_MS invalid: %w", err)
	}
	w.GroupSendMinGap = time.Duration(gMinMs) * time.Millisecond
	w.GroupSendMaxGap = time.Duration(gMaxMs) * time.Millisecond
	delay, err := strconv.ParseFloat(getEnv("WHATSAPP_HOOK_RETRIES_DELAY_SECONDS", "2"), 64)
	if err != nil {
		return fmt.Errorf("WHATSAPP_HOOK_RETRIES_DELAY_SECONDS invalid: %w", err)
	}
	w.HookRetryDelaySec = delay

	if w.APIKey != "" && !strings.HasPrefix(w.APIKey, "sha512:") && len(w.APIKey) < 16 {
		return fmt.Errorf("WAHA_API_KEY minimal 16 karakter")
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
