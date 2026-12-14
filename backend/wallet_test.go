package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestTopupIdempotencyDanSimulatePayTidakDouble(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "a@test.id", 0)

	code, body := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 50000, "method": "qris", "idempotency_key": "idem-topup-1"})
	if code != 201 || body["status"] != "pending" {
		t.Fatalf("buat topup: %d %v", code, body)
	}
	id := int64(body["id"].(float64))

	// Replay idempotency sama -> topup yang sama.
	code, body2 := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 50000, "method": "qris", "idempotency_key": "idem-topup-1"})
	if code != 201 || int64(body2["id"].(float64)) != id {
		t.Fatalf("replay idempotency: %d %v", code, body2)
	}
	// Payload beda dengan key sama -> 409.
	code, _ = doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 60000, "method": "qris", "idempotency_key": "idem-topup-1"})
	if code != 409 {
		t.Fatalf("payload beda harus 409, dapat %d", code)
	}
	// Validasi amount.
	code, _ = doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 1500, "method": "qris", "idempotency_key": "idem-topup-2"})
	if code != 400 {
		t.Fatalf("amount tidak valid harus 400, dapat %d", code)
	}

	// Simulate-pay dua kali: saldo hanya bertambah sekali.
	for i := 0; i < 2; i++ {
		code, body = doReq(t, h, "POST", fmt.Sprintf("/api/topups/%d/simulate-pay", id), tok, nil)
		if code != 200 || body["status"] != "paid" {
			t.Fatalf("simulate-pay #%d: %d %v", i, code, body)
		}
	}
	if b := balanceOf(t, s, u.ID); b != 50000 {
		t.Fatalf("saldo harus 50000 (tidak double), dapat %d", b)
	}
	// Wallet + ledger.
	code, body = doReq(t, h, "GET", "/api/wallet", tok, nil)
	if code != 200 || int64(body["balance"].(float64)) != 50000 {
		t.Fatalf("wallet: %d %v", code, body)
	}
	if ledger := body["ledger"].([]any); len(ledger) != 1 {
		t.Fatalf("ledger harus 1 entri, dapat %d", len(ledger))
	}
}

func TestWebhookSecretDanAmount(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "b@test.id", 0)
	_, body := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 20000, "method": "va", "idempotency_key": "idem-webhook-1"})
	ref := body["reference"].(string)

	// Secret salah -> 401.
	code, _ := doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{"X-Sandbox-Secret": "salah"},
		map[string]any{"reference": ref, "amount": 20000, "status": "paid"})
	if code != 401 {
		t.Fatalf("secret salah harus 401, dapat %d", code)
	}
	// Amount tidak cocok -> 400, saldo tidak berubah.
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{"X-Sandbox-Secret": "test-webhook-secret"},
		map[string]any{"reference": ref, "amount": 21000, "status": "paid"})
	if code != 400 {
		t.Fatalf("amount beda harus 400, dapat %d", code)
	}
	// Benar -> kredit; replay webhook tidak double.
	for i := 0; i < 2; i++ {
		code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
			map[string]string{"X-Sandbox-Secret": "test-webhook-secret"},
			map[string]any{"reference": ref, "amount": 20000, "status": "paid"})
		if code != 200 {
			t.Fatalf("webhook #%d harus 200, dapat %d", i, code)
		}
	}
	if b := balanceOf(t, s, u.ID); b != 20000 {
		t.Fatalf("saldo harus 20000, dapat %d", b)
	}
}

func TestTopupIDOR(t *testing.T) {
	s, h := newTestServer(t)
	_, tokA := makeUser(t, s, "c@test.id", 0)
	_, tokB := makeUser(t, s, "d@test.id", 0)
	_, body := doReq(t, h, "POST", "/api/topups", tokA, map[string]any{
		"amount": 10000, "method": "qris", "idempotency_key": "idem-idor-1"})
	id := int64(body["id"].(float64))
	// User B tidak boleh simulate-pay topup A.
	code, _ := doReq(t, h, "POST", fmt.Sprintf("/api/topups/%d/simulate-pay", id), tokB, nil)
	if code != 404 {
		t.Fatalf("IDOR simulate-pay harus 404, dapat %d", code)
	}
	// Daftar topup B kosong.
	_, bodyB := doReq(t, h, "GET", "/api/topups", tokB, nil)
	if len(bodyB["topups"].([]any)) != 0 {
		t.Fatalf("topup user lain bocor: %v", bodyB)
	}
	// Tanpa token -> 401.
	code, _ = doReq(t, h, "GET", "/api/wallet", "", nil)
	if code != 401 {
		t.Fatalf("tanpa token harus 401, dapat %d", code)
	}
}

func TestRateLimitTopup(t *testing.T) {
	s, h := newTestServer(t)
	s.cfg.rateTopup = 2
	_, tok := makeUser(t, s, "e@test.id", 0)
	for i := 0; i < 2; i++ {
		code, _ := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
			"amount": 10000, "method": "qris",
			"idempotency_key": fmt.Sprintf("idem-rate-%d", i)})
		if code != 201 {
			t.Fatalf("request %d harus 201, dapat %d", i, code)
		}
	}
	code, _ := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 10000, "method": "qris", "idempotency_key": "idem-rate-3"})
	if code != 429 {
		t.Fatalf("request ke-3 harus 429, dapat %d", code)
	}
}

// Webhook HMAC-SHA256: tanda tangan benar mengkredit, tanda tangan
// salah ditolak (walau secret statis benar), body diubah setelah
// ditandatangani ditolak, secret statis lama tetap jalan.
func TestWebhookHMACSignature(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "hmac@test.id", 0)
	_, body := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 30000, "method": "qris", "idempotency_key": "idem-hmac-1"})
	ref := body["reference"].(string)
	payload := map[string]any{"reference": ref, "amount": 30000, "status": "paid"}
	raw, _ := json.Marshal(payload)
	raw = append(raw, '\n') // json.Encoder di harness menambah newline
	sign := func(secret string, b []byte) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(b)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}

	// Tanda tangan salah -> 401, saldo tidak berubah.
	code, _ := doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{"X-Sandbox-Signature": sign("secret-lain", raw)}, payload)
	if code != 401 {
		t.Fatalf("HMAC salah harus 401, dapat %d", code)
	}
	// Tanda tangan salah + secret statis benar -> tetap 401.
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{
			"X-Sandbox-Signature": "sha256=0000",
			"X-Sandbox-Secret":    "test-webhook-secret",
		}, payload)
	if code != 401 {
		t.Fatalf("HMAC rusak harus 401 walau secret benar, dapat %d", code)
	}
	// Body diubah setelah ditandatangani (amount diganti) -> 401.
	tampered := map[string]any{"reference": ref, "amount": 99000, "status": "paid"}
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{"X-Sandbox-Signature": sign("test-webhook-secret", raw)}, tampered)
	if code != 401 {
		t.Fatalf("body diubah harus 401, dapat %d", code)
	}
	if b := balanceOf(t, s, u.ID); b != 0 {
		t.Fatalf("saldo tidak boleh berubah sebelum webhook valid, dapat %d", b)
	}
	// Tanda tangan benar -> kredit; replay tidak double.
	for i := 0; i < 2; i++ {
		code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
			map[string]string{"X-Sandbox-Signature": sign("test-webhook-secret", raw)}, payload)
		if code != 200 {
			t.Fatalf("HMAC benar #%d harus 200, dapat %d", i, code)
		}
	}
	if b := balanceOf(t, s, u.ID); b != 30000 {
		t.Fatalf("saldo harus 30000, dapat %d", b)
	}
	// Unit: format tanpa prefix sha256= juga diterima; sampah ditolak.
	if !verifySandboxSignature("k", raw, strings.TrimPrefix(sign("k", raw), "sha256=")) {
		t.Fatalf("hex polos harus diterima")
	}
	if verifySandboxSignature("k", raw, "bukan-hex") || verifySandboxSignature("k", raw, "") {
		t.Fatalf("tanda tangan sampah harus ditolak")
	}
}
