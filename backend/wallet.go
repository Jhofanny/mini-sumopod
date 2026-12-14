package main

// Fase 2 — dompet + topup saldo SANDBOX.
// Pembayaran di sini jujur-jujuran simulasi: tidak ada uang asli.
// Dua jalan menandai topup "paid" dan mengkredit saldo:
//  1. POST /api/topups/{id}/simulate-pay (tombol simulasi, hanya
//     bila SANDBOX_MODE=true)
//  2. POST /webhooks/payment-sandbox (webhook ala payment gateway,
//     HMAC-SHA256 + timestamp anti-replay) — bentuknya meniru
//     webhook asli supaya nanti tinggal diganti gateway beneran.
// Kredit selalu atomik + idempoten: status pending->paid hanya bisa
// terjadi sekali (UPDATE ... WHERE status='pending') dan ledger
// punya UNIQUE(kind, ref), jadi replay tidak pernah double-credit.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type ledgerEntry struct {
	ID        int64     `json:"id"`
	Delta     int64     `json:"delta"`
	Kind      string    `json:"kind"`
	Ref       string    `json:"ref"`
	CreatedAt time.Time `json:"created_at"`
}

type topup struct {
	ID        int64     `json:"id"`
	Amount    int64     `json:"amount"`
	Method    string    `json:"method"`
	Status    string    `json:"status"`
	Reference string    `json:"reference"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

const topupCols = `id, amount, method, status, reference, created_at, expires_at`

func scanTopup(row interface{ Scan(...any) error }) (topup, error) {
	var t topup
	err := row.Scan(&t.ID, &t.Amount, &t.Method, &t.Status, &t.Reference, &t.CreatedAt, &t.ExpiresAt)
	return t, err
}

func (s *server) handleWallet(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT id, delta, kind, ref, created_at FROM wallet_ledger
		 WHERE user_id = $1 ORDER BY id DESC LIMIT 50`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca dompet")
		return
	}
	defer rows.Close()
	ledger := []ledgerEntry{}
	for rows.Next() {
		var e ledgerEntry
		if err := rows.Scan(&e.ID, &e.Delta, &e.Kind, &e.Ref, &e.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca dompet")
			return
		}
		ledger = append(ledger, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"balance": u.Balance, "ledger": ledger})
}

type topupRequest struct {
	Amount         int64  `json:"amount"`
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotency_key"`
}

func newReference(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b)
}

func (s *server) handleCreateTopup(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.rateLimited(w, r, "topup:"+strconv.FormatInt(u.ID, 10), s.cfg.rateTopup) {
		return
	}
	var req topupRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	if req.Amount < 10000 || req.Amount > 10000000 || req.Amount%1000 != 0 {
		writeErr(w, http.StatusBadRequest, "amount harus 10000..10000000 kelipatan 1000")
		return
	}
	if req.Method != "qris" && req.Method != "va" {
		writeErr(w, http.StatusBadRequest, "method harus qris atau va")
		return
	}
	if !validIdempotencyKey(req.IdempotencyKey) {
		writeErr(w, http.StatusBadRequest, "idempotency_key wajib (8-128 karakter)")
		return
	}
	// Idempotency: key sama + payload sama -> topup yang sama;
	// key sama + payload beda -> 409.
	existing, err := scanTopup(s.db.QueryRow(
		`SELECT `+topupCols+` FROM topups WHERE user_id = $1 AND idempotency_key = $2`,
		u.ID, req.IdempotencyKey))
	if err == nil {
		if existing.Amount != req.Amount || existing.Method != req.Method {
			writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
			return
		}
		writeJSON(w, http.StatusCreated, existing)
		return
	}
	t, err := scanTopup(s.db.QueryRow(
		`INSERT INTO topups (user_id, amount, method, reference, idempotency_key, expires_at)
		 VALUES ($1, $2, $3, $4, $5, now() + interval '1 hour')
		 RETURNING `+topupCols,
		u.ID, req.Amount, req.Method, newReference("topup_"), req.IdempotencyKey))
	if err != nil {
		// Balapan dua request bersamaan: yang kalah membaca pemenang.
		existing, err2 := scanTopup(s.db.QueryRow(
			`SELECT `+topupCols+` FROM topups WHERE user_id = $1 AND idempotency_key = $2`,
			u.ID, req.IdempotencyKey))
		if err2 == nil {
			if existing.Amount != req.Amount || existing.Method != req.Method {
				writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
				return
			}
			writeJSON(w, http.StatusCreated, existing)
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal membuat topup")
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *server) handleListTopups(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT `+topupCols+` FROM topups WHERE user_id = $1 ORDER BY id DESC LIMIT 50`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca topup")
		return
	}
	defer rows.Close()
	list := []topup{}
	for rows.Next() {
		t, err := scanTopup(rows)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca topup")
			return
		}
		list = append(list, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"topups": list})
}

// creditTopup menandai topup paid + mengkredit saldo dalam satu
// transaksi. Idempoten: topup yang sudah paid tidak dikredit lagi.
// Mengembalikan topup terbaru; errNotFound bila reference/id tidak ada.
var errNotFound = errors.New("tidak ditemukan")
var errTopupExpired = errors.New("topup kedaluwarsa")

func (s *server) creditTopup(byReference bool, arg any, checkAmount *int64) (topup, error) {
	where := "id = $1"
	if byReference {
		where = "reference = $1"
	}
	tx, err := s.db.Begin()
	if err != nil {
		return topup{}, err
	}
	defer tx.Rollback()

	var t topup
	var userID int64
	err = tx.QueryRow(
		`SELECT `+topupCols+`, user_id FROM topups WHERE `+where+` FOR UPDATE`, arg).
		Scan(&t.ID, &t.Amount, &t.Method, &t.Status, &t.Reference, &t.CreatedAt, &t.ExpiresAt, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return topup{}, errNotFound
	}
	if err != nil {
		return topup{}, err
	}
	if checkAmount != nil && *checkAmount != t.Amount {
		return topup{}, errors.New("amount tidak cocok")
	}
	if t.Status == "paid" {
		return t, tx.Commit() // replay aman, tidak double-credit
	}
	if t.Status != "pending" || time.Now().After(t.ExpiresAt) {
		if t.Status == "pending" {
			_, _ = tx.Exec(`UPDATE topups SET status='expired' WHERE id=$1`, t.ID)
			_ = tx.Commit()
		}
		return topup{}, errTopupExpired
	}
	if _, err := tx.Exec(
		`UPDATE topups SET status='paid', paid_at=now() WHERE id=$1 AND status='pending'`, t.ID); err != nil {
		return topup{}, err
	}
	if _, err := tx.Exec(`UPDATE users SET balance = balance + $1 WHERE id = $2`, t.Amount, userID); err != nil {
		return topup{}, err
	}
	if _, err := tx.Exec(
		`INSERT INTO wallet_ledger (user_id, delta, kind, ref) VALUES ($1, $2, 'topup', $3)`,
		userID, t.Amount, t.Reference); err != nil {
		return topup{}, err
	}
	t.Status = "paid"
	return t, tx.Commit()
}

// handleSimulatePay: tombol "simulasi pembayaran" sandbox. Jujur:
// hanya aktif bila SANDBOX_MODE=true, dan hanya untuk topup sendiri.
func (s *server) handleSimulatePay(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !s.cfg.sandboxMode {
		writeErr(w, http.StatusForbidden, "simulasi pembayaran nonaktif (bukan mode sandbox)")
		return
	}
	if s.rateLimited(w, r, "simulate-pay:"+strconv.FormatInt(u.ID, 10), 30) {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "topup tidak ditemukan")
		return
	}
	// Kepemilikan dicek dulu: topup orang lain -> 404 (anti-IDOR).
	var owner int64
	err := s.db.QueryRow(`SELECT user_id FROM topups WHERE id = $1`, id).Scan(&owner)
	if err != nil || owner != u.ID {
		writeErr(w, http.StatusNotFound, "topup tidak ditemukan")
		return
	}
	t, err := s.creditTopup(false, id, nil)
	if errors.Is(err, errTopupExpired) {
		writeErr(w, http.StatusBadRequest, "topup sudah kedaluwarsa")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memproses pembayaran sandbox")
		return
	}
	var balance int64
	_ = s.db.QueryRow(`SELECT balance FROM users WHERE id = $1`, u.ID).Scan(&balance)
	writeJSON(w, http.StatusOK, map[string]any{
		"id": t.ID, "amount": t.Amount, "method": t.Method, "status": t.Status,
		"reference": t.Reference, "created_at": t.CreatedAt, "expires_at": t.ExpiresAt,
		"balance": balance, "sandbox": true,
	})
}

type webhookRequest struct {
	Reference string `json:"reference"`
	Amount    int64  `json:"amount"`
	Status    string `json:"status"`
}

// verifySandboxSignature memeriksa header ala gateway produksi:
//
//	X-Sandbox-Timestamp: <unix detik>
//	X-Sandbox-Signature: sha256=<hex HMAC-SHA256(secret,
//	                     "<timestamp>.<body mentah>")>
//
// Timestamp wajib segar (maks 5 menit) sehingga webhook yang
// direkam tidak bisa di-replay belakangan; replay dalam jendela
// itu tetap aman karena kreditnya idempoten. Perbandingan
// constant-time lewat hmac.Equal. Secret statis TIDAK lagi
// diterima: secret yang dikirim polos di header mudah bocor di
// log proxy dan mengalahkan tujuan HMAC.
const webhookMaxSkew = 5 * time.Minute

func verifySandboxSignature(secret string, body []byte, tsHeader, sigHeader string, now time.Time) bool {
	ts, err := strconv.ParseInt(strings.TrimSpace(tsHeader), 10, 64)
	if err != nil {
		return false
	}
	if skew := now.Unix() - ts; skew > int64(webhookMaxSkew.Seconds()) ||
		skew < -int64(webhookMaxSkew.Seconds()) {
		return false
	}
	sig := strings.TrimPrefix(strings.TrimSpace(sigHeader), "sha256=")
	got, err := hex.DecodeString(sig)
	if err != nil || len(got) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(ts, 10) + "."))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// handlePaymentWebhook: webhook sandbox ala payment gateway,
// diautentikasi HMAC + timestamp (lihat verifySandboxSignature).
func (s *server) handlePaymentWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.webhookSecret == "" {
		writeErr(w, http.StatusServiceUnavailable, "webhook sandbox belum dikonfigurasi")
		return
	}
	if s.rateLimited(w, r, "webhook:"+s.clientIP(r), 60) {
		return
	}
	// Body mentah dibaca dulu: HMAC dihitung atas byte persis yang
	// dikirim pengirim, bukan hasil marshal ulang JSON.
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "body tidak bisa dibaca")
		return
	}
	if !verifySandboxSignature(s.cfg.webhookSecret, raw,
		r.Header.Get("X-Sandbox-Timestamp"),
		r.Header.Get("X-Sandbox-Signature"), time.Now()) {
		writeErr(w, http.StatusUnauthorized, "tanda tangan webhook tidak valid")
		return
	}
	var req webhookRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "body bukan JSON yang valid")
		return
	}
	if strings.TrimSpace(req.Reference) == "" || req.Status != "paid" {
		writeErr(w, http.StatusBadRequest, "reference wajib dan status harus paid")
		return
	}
	t, err := s.creditTopup(true, req.Reference, &req.Amount)
	switch {
	case errors.Is(err, errNotFound):
		writeErr(w, http.StatusNotFound, "reference tidak ditemukan")
	case errors.Is(err, errTopupExpired):
		writeErr(w, http.StatusBadRequest, "topup sudah kedaluwarsa")
	case err != nil && err.Error() == "amount tidak cocok":
		writeErr(w, http.StatusBadRequest, "amount tidak cocok")
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "gagal memproses webhook")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reference": t.Reference, "status": t.Status})
	}
}
