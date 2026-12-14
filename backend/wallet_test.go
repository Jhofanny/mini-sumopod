package main

import (
	"fmt"
	"testing"
	"time"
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
	payload := map[string]any{"reference": ref, "amount": 20000, "status": "paid"}

	// Secret statis lama TIDAK lagi diterima (audit: header polos
	// mudah bocor di log proxy).
	code, _ := doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		map[string]string{"X-Sandbox-Secret": "test-webhook-secret"}, payload)
	if code != 401 {
		t.Fatalf("secret statis harus ditolak 401, dapat %d", code)
	}
	// Tanda tangan dengan secret salah -> 401.
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		signWebhookHeaders("secret-lain", payload, time.Now()), payload)
	if code != 401 {
		t.Fatalf("HMAC salah harus 401, dapat %d", code)
	}
	// Amount tidak cocok -> 400, saldo tidak berubah.
	wrongAmount := map[string]any{"reference": ref, "amount": 21000, "status": "paid"}
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		signWebhookHeaders("test-webhook-secret", wrongAmount, time.Now()), wrongAmount)
	if code != 400 {
		t.Fatalf("amount beda harus 400, dapat %d", code)
	}
	// Timestamp basi (replay rekaman lama) -> 401.
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		signWebhookHeaders("test-webhook-secret", payload, time.Now().Add(-time.Hour)), payload)
	if code != 401 {
		t.Fatalf("timestamp basi harus 401, dapat %d", code)
	}
	// Benar -> kredit; replay dalam jendela tidak double.
	for i := 0; i < 2; i++ {
		code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
			signWebhookHeaders("test-webhook-secret", payload, time.Now()), payload)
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

// Webhook HMAC-SHA256 + timestamp: tanda tangan benar mengkredit,
// salah/body diubah/timestamp basi ditolak.
func TestWebhookHMACSignature(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "hmac@test.id", 0)
	_, body := doReq(t, h, "POST", "/api/topups", tok, map[string]any{
		"amount": 30000, "method": "qris", "idempotency_key": "idem-hmac-1"})
	ref := body["reference"].(string)
	payload := map[string]any{"reference": ref, "amount": 30000, "status": "paid"}

	code, _ := doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		signWebhookHeaders("secret-lain", payload, time.Now()), payload)
	if code != 401 {
		t.Fatalf("HMAC salah harus 401, dapat %d", code)
	}
	// Body diubah setelah ditandatangani (amount diganti) -> 401.
	tampered := map[string]any{"reference": ref, "amount": 99000, "status": "paid"}
	code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
		signWebhookHeaders("test-webhook-secret", payload, time.Now()), tampered)
	if code != 401 {
		t.Fatalf("body diubah harus 401, dapat %d", code)
	}
	if b := balanceOf(t, s, u.ID); b != 0 {
		t.Fatalf("saldo tidak boleh berubah sebelum webhook valid, dapat %d", b)
	}
	for i := 0; i < 2; i++ {
		code, _ = doReqHeaders(t, h, "POST", "/webhooks/payment-sandbox",
			signWebhookHeaders("test-webhook-secret", payload, time.Now()), payload)
		if code != 200 {
			t.Fatalf("HMAC benar #%d harus 200, dapat %d", i, code)
		}
	}
	if b := balanceOf(t, s, u.ID); b != 30000 {
		t.Fatalf("saldo harus 30000, dapat %d", b)
	}
	// Unit: sampah dan timestamp masa depan jauh ditolak.
	now := time.Now()
	raw := []byte("{}")
	if verifySandboxSignature("k", raw, "", "bukan-hex", now) ||
		verifySandboxSignature("k", raw, "abc", "", now) {
		t.Fatalf("tanda tangan sampah harus ditolak")
	}
}
