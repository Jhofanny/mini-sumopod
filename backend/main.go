package main

// API mini-SumoPod — Fase 0: fondasi.
// Stdlib net/http saja, tanpa dependensi luar.
// Endpoint: GET /health dan GET /api/health -> {"ok": true}
// (Frontend memanggil /api/health lewat proxy Vite, jadi tidak perlu CORS.)

import (
	"encoding/json"
	"log"
	"net/http"
)

func main() {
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

	addr := ":8080"
	log.Printf("API mini-SumoPod jalan di http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
