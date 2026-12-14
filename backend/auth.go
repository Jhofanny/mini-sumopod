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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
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

// Cookie sesi httpOnly: JWT tidak lagi disimpan di localStorage
// (yang bisa dibaca skrip apa pun di halaman bila ada XSS).
// SameSite=Lax + header kustom X-Mini-Client untuk request mutasi
// berbasis cookie = pertahanan CSRF berlapis.
const sessionCookie = "mini_session"

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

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

// validEmail memeriksa format email secara sederhana dan menolak
// spasi/karakter kontrol (yang bisa dipakai menyelundupkan header
// atau mengacaukan log). Bukan validasi penuh RFC.
func validEmail(e string) bool {
	if len(e) < 5 || len(e) > 254 || strings.TrimSpace(e) != e {
		return false
	}
	for _, c := range e {
		if c <= ' ' || c == 0x7f || strings.ContainsRune(`<>()[]\\,;:"`, c) {
			return false
		}
	}
	at := strings.Index(e, "@")
	if at < 1 || at > 64 || at != strings.LastIndex(e, "@") {
		return false
	}
	domain := e[at+1:]
	dot := strings.LastIndex(domain, ".")
	return dot > 0 && dot < len(domain)-1 &&
		!strings.HasPrefix(domain, ".") && !strings.HasPrefix(domain, "-") &&
		!strings.Contains(domain, "..")
}

// passwordPolicy: 10-72 byte (72 = batas bcrypt; lebih panjang
// ditolak jelas, bukan dipotong diam-diam), bukan password umum,
// dan tidak mengandung bagian lokal email.
var commonPasswords = map[string]bool{
	"password123": true, "password1234": true, "1234567890": true,
	"qwerty12345": true, "admin12345": true, "letmein123": true,
	"indonesia123": true, "jakarta123": true, "sumopod123": true,
}

func validPassword(email, pw string) bool {
	if len(pw) < 10 || len(pw) > 72 {
		return false
	}
	if commonPasswords[strings.ToLower(pw)] {
		return false
	}
	if local, _, ok := strings.Cut(email, "@"); ok && len(local) >= 4 &&
		strings.Contains(strings.ToLower(pw), strings.ToLower(local)) {
		return false
	}
	return true
}

// dummyHash untuk membandingkan password saat email tidak ditemukan,
// supaya waktu respons login tidak membocorkan email mana terdaftar
// (sebelumnya: tidak ada user = respons instan, ada user = bcrypt).
var dummyHash, _ = bcrypt.GenerateFromPassword(
	[]byte("dummy-password-bukan-akun-asli"), bcrypt.DefaultCost)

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
	var raw string
	if strings.HasPrefix(h, "Bearer ") {
		raw = strings.TrimPrefix(h, "Bearer ")
	} else if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		// Auth berbasis cookie: request mutasi wajib membawa header
		// kustom (tidak bisa dikirim form lintas situs) sebagai
		// pertahanan CSRF di atas SameSite=Lax.
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			r.Header.Get("X-Mini-Client") != "web" {
			return user{}, "", errors.New("token tidak ada")
		}
		raw = c.Value
	} else {
		return user{}, "", errors.New("token tidak ada")
	}
	tok, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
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
	// Sesi harus masih ada di Redis (logout menghapusnya) DAN milik
	// user yang sama dengan klaim sub token.
	sessUser, err := s.rdb.Get(r.Context(), "session:"+jti).Result()
	if err != nil || sessUser != strconv.FormatInt(int64(sub), 10) {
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
	if s.rateLimited(w, r, "auth:"+s.clientIP(r), s.cfg.rateAuth) {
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
	if !validPassword(req.Email, req.Password) {
		writeErr(w, http.StatusBadRequest,
			"password harus 10-72 karakter, bukan password umum, dan tidak mengandung nama email")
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
	if s.rateLimited(w, r, "auth:"+s.clientIP(r), s.cfg.rateAuth) {
		return
	}
	var req authRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	// Batas per akun (selain per IP): credential stuffing terarah ke
	// satu email tetap terbatas walau penyerang berganti IP. Email
	// di-hash supaya tidak tersimpan polos sebagai key Redis.
	emailKey := sha256.Sum256([]byte(req.Email))
	if s.rateLimited(w, r, "auth-email:"+hex.EncodeToString(emailKey[:16]), 10) {
		return
	}
	var u user
	var hash string
	err := s.db.QueryRow(
		`SELECT id, email, password_hash, balance, created_at FROM users WHERE email = $1`,
		req.Email).Scan(&u.ID, &u.Email, &hash, &u.Balance, &u.CreatedAt)
	// Pesan sengaja sama untuk email tidak ada dan password salah:
	// penyerang tidak boleh tahu email mana yang terdaftar.
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password))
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
	setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": u,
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
	clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
