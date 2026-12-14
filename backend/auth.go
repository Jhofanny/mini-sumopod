package main

// Auth Fase 1: register, login (JWT), /auth/me, logout.
// - Password hanya disimpan sebagai hash bcrypt, tidak pernah polos.
// - JWT ditandatangani HS256 dengan JWT_SECRET dari backend/.env.
// - Setiap login membuat sesi di Redis (key session:<jti>, TTL 24 jam).
//   /auth/me dan /auth/logout memeriksa sesi itu — jadi logout benar-
//   benar mencabut token: token lama ditolak walau JWT-nya belum
//   kedaluwarsa.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

type server struct {
	db       *sql.DB
	rdb      *redis.Client
	secret   []byte
	cfg      appConfig
	provider aiProvider
}

const sessionTTL = 24 * time.Hour

type user struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Balance   int64     `json:"balance"`
	CreatedAt time.Time `json:"created_at"`
}

type authRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// validEmail memeriksa format email secara sederhana (ada @ dan titik
// setelahnya). Bukan validasi penuh RFC — cukup untuk mencegah input
// asal-asalan.
func validEmail(e string) bool {
	e = strings.TrimSpace(e)
	if len(e) < 5 || len(e) > 254 {
		return false
	}
	at := strings.Index(e, "@")
	if at < 1 || at != strings.LastIndex(e, "@") {
		return false
	}
	dot := strings.LastIndex(e, ".")
	return dot > at+1 && dot < len(e)-1
}

func newJTI() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (s *server) issueToken(ctx context.Context, u user) (string, error) {
	jti := newJTI()
	now := time.Now()
	claims := jwt.MapClaims{
		"sub":   u.ID,
		"email": u.Email,
		"jti":   jti,
		"iat":   now.Unix(),
		"exp":   now.Add(sessionTTL).Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(s.secret)
	if err != nil {
		return "", err
	}
	// Sesi dicatat di Redis supaya bisa dicabut saat logout.
	if err := s.rdb.Set(ctx, "session:"+jti, u.ID, sessionTTL).Err(); err != nil {
		return "", err
	}
	return signed, nil
}

// authenticate memeriksa header Authorization Bearer, tanda tangan dan
// masa berlaku JWT, lalu keberadaan sesi di Redis. Mengembalikan user
// dan jti sesi. Gagal -> 401 (pesan sengaja umum, tidak membocorkan
// alasan detail).
func (s *server) authenticate(r *http.Request) (user, string, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return user{}, "", errors.New("token tidak ada")
	}
	raw := strings.TrimPrefix(h, "Bearer ")
	tok, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("metode tanda tangan tidak didukung")
		}
		return s.secret, nil
	})
	if err != nil || !tok.Valid {
		return user{}, "", errors.New("token tidak valid")
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return user{}, "", errors.New("token tidak valid")
	}
	jti, _ := claims["jti"].(string)
	sub, _ := claims["sub"].(float64)
	if jti == "" || sub == 0 {
		return user{}, "", errors.New("token tidak valid")
	}
	// Sesi harus masih ada di Redis (logout menghapusnya).
	if err := s.rdb.Get(r.Context(), "session:"+jti).Err(); err != nil {
		return user{}, "", errors.New("sesi sudah berakhir atau dicabut")
	}
	var u user
	err = s.db.QueryRow(
		`SELECT id, email, balance, created_at FROM users WHERE id = $1`,
		int64(sub)).Scan(&u.ID, &u.Email, &u.Balance, &u.CreatedAt)
	if err != nil {
		return user{}, "", errors.New("user tidak ditemukan")
	}
	return u, jti, nil
}

func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	if s.rateLimited(w, r, "auth:"+clientIP(r), s.cfg.rateAuth) {
		return
	}
	var req authRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if !validEmail(req.Email) {
		writeErr(w, http.StatusBadRequest, "email tidak valid")
		return
	}
	if len(req.Password) < 8 {
		writeErr(w, http.StatusBadRequest, "password minimal 8 karakter")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memproses password")
		return
	}
	var u user
	err = s.db.QueryRow(
		`INSERT INTO users (email, password_hash) VALUES ($1, $2)
		 RETURNING id, email, balance, created_at`,
		req.Email, string(hash)).Scan(&u.ID, &u.Email, &u.Balance, &u.CreatedAt)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			writeErr(w, http.StatusConflict, "email sudah terdaftar")
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal membuat akun")
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	if s.rateLimited(w, r, "auth:"+clientIP(r), s.cfg.rateAuth) {
		return
	}
	var req authRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	var u user
	var hash string
	err := s.db.QueryRow(
		`SELECT id, email, password_hash, balance, created_at FROM users WHERE email = $1`,
		req.Email).Scan(&u.ID, &u.Email, &hash, &u.Balance, &u.CreatedAt)
	// Pesan sengaja sama untuk email tidak ada dan password salah:
	// penyerang tidak boleh tahu email mana yang terdaftar.
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "email atau password salah")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)); err != nil {
		writeErr(w, http.StatusUnauthorized, "email atau password salah")
		return
	}
	token, err := s.issueToken(r.Context(), u)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat sesi")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  u,
	})
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	u, _, err := s.authenticate(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	_, jti, err := s.authenticate(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	_ = s.rdb.Del(r.Context(), "session:"+jti).Err()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
