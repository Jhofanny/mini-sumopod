package main

// Konfigurasi backend: baca backend/.env (format KEY=VALUE sederhana)
// lalu variabel lingkungan OS. .env tidak pernah masuk Git.

import (
	"bufio"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

// loadEnv membaca file .env kalau ada. Variabel yang sudah ada di
// lingkungan OS tidak ditimpa.
func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// mustEnv mengembalikan nilai variabel atau mematikan server dengan
// pesan jelas — rahasia wajib diisi, tidak ada nilai default yang
// tidak aman (mis. JWT secret tidak boleh ditebak).
func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("%s kosong — isi di backend/.env", key)
	}
	return v
}

// appConfig: pengaturan Fase 2-4 dari environment.
// Default aman untuk dev/demo dan jujur diberi label sandbox/simulasi.
type appConfig struct {
	sandboxMode      bool          // SANDBOX_MODE (default true): tombol simulate-pay aktif
	webhookSecret    string        // SANDBOX_WEBHOOK_SECRET
	deployBackend    string        // DEPLOY_BACKEND: "simulated" (default) | "docker"
	deployPublicHost string        // DEPLOY_PUBLIC_HOST: host publik deployment docker (mis. IP VPS); kosong = localhost saja
	billingPeriod    time.Duration // BILLING_PERIOD_SECONDS (default 3600 = 1 jam)
	aiProvider       string        // AI_PROVIDER: "mock" (default)
	rateAuth         int           // request/menit per IP untuk register+login
	rateTopup        int           // request/menit per user untuk buat topup
	rateChat         int           // request/menit per API key untuk chat
	trustProxy       bool          // TRUST_PROXY: percaya X-Real-IP/X-Forwarded-For dari reverse proxy sendiri
}

func defaultConfig() appConfig {
	return appConfig{
		sandboxMode:   true,
		deployBackend: "simulated",
		billingPeriod: time.Hour,
		aiProvider:    "mock",
		rateAuth:      20,
		rateTopup:     30,
		rateChat:      60,
	}
}

func loadConfig() appConfig {
	cfg := defaultConfig()
	if v := os.Getenv("SANDBOX_MODE"); v != "" {
		cfg.sandboxMode = v == "true" || v == "1"
	}
	cfg.webhookSecret = os.Getenv("SANDBOX_WEBHOOK_SECRET")
	if v := os.Getenv("TRUST_PROXY"); v != "" {
		cfg.trustProxy = v == "true" || v == "1"
	}
	if v := os.Getenv("DEPLOY_BACKEND"); v == "docker" {
		cfg.deployBackend = "docker"
	}
	cfg.deployPublicHost = normalizePublicHost(os.Getenv("DEPLOY_PUBLIC_HOST"))
	if v := os.Getenv("BILLING_PERIOD_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 10 {
			cfg.billingPeriod = time.Duration(n) * time.Second
		}
	}
	if v := os.Getenv("AI_PROVIDER"); v != "" {
		cfg.aiProvider = v
	}
	return cfg
}

// normalizePublicHost membersihkan DEPLOY_PUBLIC_HOST: buang skema
// http(s):// dan garis miring akhir. Nilai yang mengandung spasi,
// path, atau port ditolak (jadi kosong = mode localhost yang aman),
// karena URL deployment dibangun sebagai http://<host>:<port acak>.
func normalizePublicHost(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "https://")
	v = strings.TrimPrefix(v, "http://")
	v = strings.TrimSuffix(v, "/")
	if v == "" || strings.ContainsAny(v, " /\\:@") {
		return ""
	}
	return v
}

// validateSecret menolak secret pendek / placeholder contoh. JWT dan
// webhook secret yang bisa ditebak = seluruh auth bisa dipalsukan,
// jadi server menolak start daripada jalan tidak aman diam-diam.
func validateSecret(name, v string) {
	lower := strings.ToLower(v)
	if len(v) < 32 || strings.Contains(lower, "ganti") ||
		strings.Contains(lower, "change-me") || strings.Contains(lower, "changeme") ||
		strings.Contains(lower, "example") || strings.Contains(lower, "contoh") {
		log.Fatalf("%s harus acak minimal 32 karakter (buat mis. `openssl rand -hex 32`), bukan placeholder contoh", name)
	}
}
