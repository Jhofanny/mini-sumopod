package main

// API mini-SumoPod — Fase 0-4: auth, topup sandbox, deploy container
// (simulasi/docker), dan jualan kuota AI demo.
// Stdlib net/http + database/sql; dependensi luar hanya untuk bcrypt,
// JWT, driver Postgres, dan client Redis (lihat go.mod).
//
// Jalankan dari folder backend/: `go run .` (baca backend/.env dulu).

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

// routes mendaftarkan semua endpoint. Dipakai main() dan tes.
func (s *server) routes() http.Handler {
	mux := http.NewServeMux()

	health := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /api/health", health)

	// Auth (Fase 1)
	mux.HandleFunc("/auth/register", s.handleRegister)
	mux.HandleFunc("/auth/login", s.handleLogin)
	mux.HandleFunc("/auth/me", s.handleMe)
	mux.HandleFunc("/auth/logout", s.handleLogout)

	// Fase 2 — dompet + topup sandbox
	mux.HandleFunc("GET /api/wallet", s.handleWallet)
	mux.HandleFunc("POST /api/topups", s.handleCreateTopup)
	mux.HandleFunc("GET /api/topups", s.handleListTopups)
	mux.HandleFunc("POST /api/topups/{id}/simulate-pay", s.handleSimulatePay)
	mux.HandleFunc("POST /webhooks/payment-sandbox", s.handlePaymentWebhook)

	// Fase 3 — katalog template + deployment
	mux.HandleFunc("GET /api/templates", s.handleListTemplates)
	mux.HandleFunc("POST /api/deployments", s.handleCreateDeployment)
	mux.HandleFunc("GET /api/deployments", s.handleListDeployments)
	mux.HandleFunc("GET /api/deployments/{id}", s.handleGetDeployment)
	mux.HandleFunc("POST /api/deployments/{id}/stop", s.handleStopDeployment)
	mux.HandleFunc("POST /api/deployments/{id}/start", s.handleStartDeployment)
	mux.HandleFunc("DELETE /api/deployments/{id}", s.handleDeleteDeployment)
	mux.HandleFunc("GET /api/deployments/{id}/logs", s.handleDeploymentLogs)

	// Fase 4 — kuota AI demo + API key + chat OpenAI-compatible
	mux.HandleFunc("GET /api/ai/models", s.handleListAIModels)
	mux.HandleFunc("POST /api/ai/purchase", s.handlePurchaseAI)
	mux.HandleFunc("GET /api/ai/quota", s.handleAIQuota)
	mux.HandleFunc("POST /api/ai/keys", s.handleCreateAIKey)
	mux.HandleFunc("GET /api/ai/keys", s.handleListAIKeys)
	mux.HandleFunc("DELETE /api/ai/keys/{id}", s.handleDeleteAIKey)
	mux.HandleFunc("GET /api/ai/usage", s.handleAIUsage)
	mux.HandleFunc("POST /v1/chat/completions", s.handleChatCompletions)

	return securityHeaders(s.cfg.trustProxy, mux)
}

func main() {
	loadEnv(".env")

	db := openDB(mustEnv("DATABASE_URL"))
	defer db.Close()
	migrate(db)

	validateSecret("JWT_SECRET", mustEnv("JWT_SECRET"))
	cfg := loadConfig()
	if cfg.webhookSecret != "" {
		validateSecret("SANDBOX_WEBHOOK_SECRET", cfg.webhookSecret)
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     envOr("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"),
	})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		log.Fatalf("ping redis: %v", err)
	}

	srv := &server{
		db: db, rdb: rdb, secret: []byte(mustEnv("JWT_SECRET")),
		cfg: cfg, provider: newProvider(cfg.aiProvider),
	}
	srv.startWorker(context.Background())

	addr := ":" + envOr("PORT", "8080")
	log.Printf("API mini-SumoPod jalan di http://localhost%s (sandbox=%v deploy=%s ai=%s)",
		addr, cfg.sandboxMode, cfg.deployBackend, cfg.aiProvider)
	httpSrv := &http.Server{
		Addr: addr, Handler: srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if err := httpSrv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
