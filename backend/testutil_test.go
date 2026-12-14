package main

// Harness tes integrasi: DB test terpisah (sumopod_test) dibuat
// otomatis dari DATABASE_URL_TEST atau DATABASE_URL (nama db diganti).
// Bila Postgres/Redis tidak terjangkau, tes di-skip rapi.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func testDSN(t *testing.T) string {
	t.Helper()
	loadEnv(".env")
	dsn := os.Getenv("DATABASE_URL_TEST")
	if dsn == "" {
		base := os.Getenv("DATABASE_URL")
		if base == "" {
			t.Skip("DATABASE_URL tidak ada, skip tes integrasi")
		}
		u, err := url.Parse(base)
		if err != nil {
			t.Skipf("DATABASE_URL tidak bisa diparse: %v", err)
		}
		// Buat db sumopod_test bila belum ada (lewat db postgres).
		admin := *u
		admin.Path = "/postgres"
		adb, err := sql.Open("postgres", admin.String())
		if err == nil {
			_, _ = adb.Exec(`CREATE DATABASE sumopod_test`)
			adb.Close()
		}
		u.Path = "/sumopod_test"
		dsn = u.String()
	}
	return dsn
}

func newTestServer(t *testing.T) (*server, http.Handler) {
	t.Helper()
	db, err := sql.Open("postgres", testDSN(t))
	if err != nil {
		t.Skipf("postgres tidak terjangkau: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Skipf("postgres tidak terjangkau: %v", err)
	}
	migrate(db)
	// Bersihkan data antar tes (urutan FK aman via CASCADE).
	if _, err := db.Exec(`TRUNCATE users RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: envOr("REDIS_ADDR", "localhost:6379"), DB: 15})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Skipf("redis tidak terjangkau: %v", err)
	}
	_ = rdb.FlushDB(context.Background()).Err()
	cfg := defaultConfig()
	cfg.webhookSecret = "test-webhook-secret"
	cfg.rateAuth = 1000
	cfg.rateTopup = 1000
	cfg.rateChat = 1000
	s := &server{db: db, rdb: rdb, secret: []byte("test-secret"), cfg: cfg, provider: mockProvider{}}
	t.Cleanup(func() { db.Close(); rdb.Close() })
	return s, s.routes()
}

// makeUser membuat user langsung di DB + token JWT valid.
func makeUser(t *testing.T, s *server, email string, balance int64) (user, string) {
	t.Helper()
	var u user
	err := s.db.QueryRow(
		`INSERT INTO users (email, password_hash, balance) VALUES ($1, 'x', $2)
		 RETURNING id, email, balance, created_at`, email, balance).
		Scan(&u.ID, &u.Email, &u.Balance, &u.CreatedAt)
	if err != nil {
		t.Fatalf("makeUser: %v", err)
	}
	tok, err := s.issueToken(context.Background(), u)
	if err != nil {
		t.Fatalf("issueToken: %v", err)
	}
	return u, tok
}

func doReq(t *testing.T, h http.Handler, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out == nil {
		out = map[string]any{}
	}
	return rec.Code, out
}

func doReqHeaders(t *testing.T, h http.Handler, method, path string, headers map[string]string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out == nil {
		out = map[string]any{}
	}
	return rec.Code, out
}

func balanceOf(t *testing.T, s *server, userID int64) int64 {
	t.Helper()
	var b int64
	if err := s.db.QueryRow(`SELECT balance FROM users WHERE id=$1`, userID).Scan(&b); err != nil {
		t.Fatalf("balanceOf: %v", err)
	}
	return b
}

var _ = fmt.Sprintf
var _ = strings.TrimSpace
var _ = time.Now

// doReqRaw seperti doReqHeaders tapi mengembalikan header + body mentah
// (untuk respons SSE / non-JSON).
func doReqRaw(t *testing.T, h http.Handler, method, path string, headers map[string]string, body any) (int, http.Header, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Header(), rec.Body.String()
}

// signWebhookHeaders membuat header webhook valid (HMAC atas
// "<timestamp>.<body JSON + newline harness>") untuk payload.
func signWebhookHeaders(secret string, payload map[string]any, ts time.Time) map[string]string {
	raw, _ := json.Marshal(payload)
	raw = append(raw, '\n')
	tsStr := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr + "."))
	mac.Write(raw)
	return map[string]string{
		"X-Sandbox-Timestamp": tsStr,
		"X-Sandbox-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	}
}
