package main

// API mini-SumoPod — Fase 1: fondasi + auth (register/login/me/logout).
// Stdlib net/http + database/sql; dependensi luar hanya untuk bcrypt,
// JWT, driver Postgres, dan client Redis (lihat go.mod).
//
// Endpoint:
//   GET  /health, /api/health  -> {"ok": true}
//   POST /auth/register        -> 201 {id, email, balance, created_at}
//   POST /auth/login           -> 200 {token, user}
//   GET  /auth/me              -> 200 {id, email, balance, created_at} (butuh Bearer)
//   POST /auth/logout          -> 200 {"ok": true} (mencabut sesi di Redis)
//
// Jalankan dari folder backend/: `go run .` (baca backend/.env dulu).

import (
	"context"
	"encoding/json"
	"log"
	"net/http"

	"github.com/redis/go-redis/v9"
)

func main() {
	loadEnv(".env")

	db := openDB(mustEnv("DATABASE_URL"))
	defer db.Close()
	migrate(db)

	rdb := redis.NewClient(&redis.Options{Addr: envOr("REDIS_ADDR", "localhost:6379")})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		log.Fatalf("ping redis: %v", err)
	}

	srv := &server{db: db, rdb: rdb, secret: []byte(mustEnv("JWT_SECRET"))}

	mux := http.NewServeMux()

	health := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method tidak diizinkan", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}
	mux.HandleFunc("/health", health)
	mux.HandleFunc("/api/health", health)

	mux.HandleFunc("/auth/register", srv.handleRegister)
	mux.HandleFunc("/auth/login", srv.handleLogin)
	mux.HandleFunc("/auth/me", srv.handleMe)
	mux.HandleFunc("/auth/logout", srv.handleLogout)

	addr := ":8080"
	log.Printf("API mini-SumoPod jalan di http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
