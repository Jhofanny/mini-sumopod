package main

// Helper bersama: baca JSON berbatas ukuran, auth wajib, rate limit Redis.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	bodyLimit     = 64 << 10  // 64 KB untuk endpoint biasa
	chatBodyLimit = 256 << 10 // 256 KB untuk chat completions
)

// decodeJSON membaca body JSON dengan batas ukuran supaya body raksasa
// tidak menghabiskan memori server.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // field selundupan (mis. harga dari client) ditolak, bukan diabaikan diam-diam
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "body bukan JSON yang valid")
		return false
	}
	// Tolak sisa data setelah satu objek JSON.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeErr(w, http.StatusBadRequest, "body harus satu objek JSON")
		return false
	}
	return true
}

// requireAuth memeriksa Bearer JWT + sesi Redis; gagal -> 401.
func (s *server) requireAuth(w http.ResponseWriter, r *http.Request) (user, bool) {
	u, _, err := s.authenticate(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "tidak terautentikasi")
		return user{}, false
	}
	return u, true
}

// clientIP: IP klien untuk rate limit. Default hanya RemoteAddr —
// header X-Forwarded-For dari klien TIDAK dipercaya (mudah dipalsukan
// untuk mengakali rate limit). Bila TRUST_PROXY=true (backend hanya
// bisa dijangkau lewat reverse proxy sendiri yang menimpa header ini,
// mis. nginx frontend di compose), IP asli dibaca dari X-Real-IP /
// entri pertama X-Forwarded-For; tanpa itu semua user terlihat satu
// IP proxy dan rate limit jadi global (satu penyerang mengunci semua).
func (s *server) clientIP(r *http.Request) string {
	if s.cfg.trustProxy {
		for _, h := range []string{r.Header.Get("X-Real-IP"),
			strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]} {
			if ip := net.ParseIP(strings.TrimSpace(h)); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// securityHeaders: header keamanan untuk semua respons API. CSP
// 'none' karena API hanya mengembalikan JSON/SSE, tidak pernah HTML;
// no-store supaya token login & API key tidak tersimpan di cache
// browser/proxy; HSTS hanya bila request memang lewat HTTPS.
func securityHeaders(trustProxy bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("Cache-Control", "no-store")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.TLS != nil || (trustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// rateLimitScript: fixed-window counter atomik di Redis.
var rateLimitScript = `
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end
return n`

// allowRate mengembalikan false bila kuota window terlampaui.
// Redis error -> fail-CLOSED: rate limit yang diam-diam mati saat
// Redis bermasalah membuka brute-force login/register/webhook.
// (rdb nil hanya di tes unit murni.)
func (s *server) allowRate(ctx context.Context, key string, limit int, window time.Duration) bool {
	if s.rdb == nil || limit <= 0 {
		return true
	}
	n, err := s.rdb.Eval(ctx, rateLimitScript, []string{"ratelimit:" + key},
		int(window.Seconds())).Int64()
	if err != nil {
		return false
	}
	return n <= int64(limit)
}

// rateLimited menulis 429 dan mengembalikan true bila terlampaui.
func (s *server) rateLimited(w http.ResponseWriter, r *http.Request, key string, limit int) bool {
	if s.allowRate(r.Context(), key, limit, time.Minute) {
		return false
	}
	w.Header().Set("Retry-After", "60")
	writeErr(w, http.StatusTooManyRequests, "terlalu banyak permintaan, coba lagi sebentar")
	return true
}

func parseID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func validIdempotencyKey(k string) bool {
	if len(k) < 8 || len(k) > 128 {
		return false
	}
	for _, c := range k {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

var errInsufficient = errors.New("saldo tidak cukup")

// decodeJSONBody seperti decodeJSON tapi mengembalikan error, supaya
// pemanggil bisa menulis format error sendiri (mis. OpenAI-style).
func decodeJSONBody(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body harus satu objek JSON")
	}
	return nil
}
