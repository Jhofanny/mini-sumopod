package main

// Konfigurasi backend: baca backend/.env (format KEY=VALUE sederhana)
// lalu variabel lingkungan OS. .env tidak pernah masuk Git.

import (
	"bufio"
	"log"
	"os"
	"strings"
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
