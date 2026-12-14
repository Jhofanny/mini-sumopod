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

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// rateLimitScript: fixed-window counter atomik di Redis.
var rateLimitScript = `
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end
return n`

// allowRate mengembalikan false bila kuota window terlampaui.
// Redis error -> fail-open (sesi auth sendiri sudah bergantung Redis,
// jadi Redis mati toh membuat request terautentikasi gagal).
func (s *server) allowRate(ctx context.Context, key string, limit int, window time.Duration) bool {
	if s.rdb == nil || limit <= 0 {
		return true
	}
	n, err := s.rdb.Eval(ctx, rateLimitScript, []string{"ratelimit:" + key},
		int(window.Seconds())).Int64()
	if err != nil {
		return true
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
	k = strings.TrimSpace(k)
	return len(k) >= 8 && len(k) <= 128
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
