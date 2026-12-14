package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func modelIDBySlug(t *testing.T, s *server, slug string) (int64, int64, int64) {
	t.Helper()
	var id, tokens, price int64
	if err := s.db.QueryRow(
		`SELECT id, package_tokens, package_price FROM ai_models WHERE slug=$1`, slug).
		Scan(&id, &tokens, &price); err != nil {
		t.Fatalf("model %s: %v", slug, err)
	}
	return id, tokens, price
}

func TestBeliKuotaDebitDan402(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "ai@test.id", 5000)
	mid, tokens, price := modelIDBySlug(t, s, "mini-chat-1")

	// Saldo 5000 < harga paket -> 402.
	code, _ := doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-ai-miskin"})
	if code != 402 {
		t.Fatalf("saldo kurang harus 402, dapat %d", code)
	}
	_, _ = s.db.Exec(`UPDATE users SET balance=50000 WHERE id=$1`, u.ID)
	code, body := doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-ai-1"})
	if code != 201 || int64(body["available_tokens"].(float64)) != tokens {
		t.Fatalf("beli kuota: %d %v", code, body)
	}
	if b := balanceOf(t, s, u.ID); b != 50000-price {
		t.Fatalf("debit paket: saldo %d mau %d", b, 50000-price)
	}
	// Replay idempotency tidak debit/tambah lagi.
	code, body = doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-ai-1"})
	if code != 201 || int64(body["available_tokens"].(float64)) != tokens {
		t.Fatalf("replay beli: %d %v", code, body)
	}
	if b := balanceOf(t, s, u.ID); b != 50000-price {
		t.Fatalf("replay tidak boleh debit, saldo %d", b)
	}
	// Katalog berlabel demo.
	_, body = doReq(t, h, "GET", "/api/ai/models", tok, nil)
	for _, item := range body["models"].([]any) {
		m := item.(map[string]any)
		if !strings.Contains(m["provider_label"].(string), "demo") {
			t.Fatalf("provider_label harus jujur demo: %v", m)
		}
	}
}

func TestChatPotongKuotaHabis402KeyRevoke401(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "chat@test.id", 100000)
	mid, tokens, _ := modelIDBySlug(t, s, "mini-chat-1")
	_, _ = doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-chat-1"})

	// Buat API key: tampil sekali, daftar tidak memuat key utuh.
	code, body := doReq(t, h, "POST", "/api/ai/keys", tok, map[string]any{"name": "kunci-saya"})
	if code != 201 {
		t.Fatalf("buat key: %d %v", code, body)
	}
	key := body["key"].(string)
	keyID := int64(body["id"].(float64))
	if !strings.HasPrefix(key, "sk-mini-") {
		t.Fatalf("format key salah: %s", key)
	}
	_, body = doReq(t, h, "GET", "/api/ai/keys", tok, nil)
	for _, item := range body["keys"].([]any) {
		if _, leaked := item.(map[string]any)["key"]; leaked {
			t.Fatalf("daftar key membocorkan key utuh: %v", item)
		}
	}

	chatBody := map[string]any{
		"model":    "mini-chat-1",
		"messages": []map[string]string{{"role": "user", "content": "halo apa kabar"}},
	}
	code, body = doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, chatBody)
	if code != 200 || body["object"] != "chat.completion" {
		t.Fatalf("chat: %d %v", code, body)
	}
	usage := body["usage"].(map[string]any)
	total := int64(usage["total_tokens"].(float64))
	if total <= 0 {
		t.Fatalf("total_tokens harus > 0: %v", usage)
	}
	content := body["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"].(string)
	if !strings.Contains(content, "demo") {
		t.Fatalf("jawaban mock harus menyebut demo: %s", content)
	}
	// Kuota terpotong persis total_tokens.
	_, body = doReq(t, h, "GET", "/api/ai/quota", tok, nil)
	for _, item := range body["quotas"].([]any) {
		q := item.(map[string]any)
		if int64(q["model_id"].(float64)) == mid {
			if int64(q["available_tokens"].(float64)) != tokens-total ||
				int64(q["used_tokens"].(float64)) != total {
				t.Fatalf("kuota salah potong: %v (total %d)", q, total)
			}
		}
	}
	// Usage tercatat.
	_, body = doReq(t, h, "GET", "/api/ai/usage", tok, nil)
	if len(body["usage"].([]any)) != 1 {
		t.Fatalf("usage harus 1: %v", body)
	}
	// Key salah -> 401 OpenAI-style.
	code, body = doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer sk-mini-salah"}, chatBody)
	if code != 401 {
		t.Fatalf("key salah harus 401, dapat %d", code)
	}
	if _, ok := body["error"].(map[string]any); !ok {
		t.Fatalf("error harus OpenAI-style: %v", body)
	}
	// Kuota habis -> 402.
	_, _ = s.db.Exec(`UPDATE ai_quotas SET available_tokens=1 WHERE user_id=$1 AND model_id=$2`, u.ID, mid)
	code, body = doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, chatBody)
	if code != 402 {
		t.Fatalf("kuota habis harus 402, dapat %d %v", code, body)
	}
	// Revoke -> 401. User lain tidak bisa revoke (404).
	_, tokB := makeUser(t, s, "chat2@test.id", 0)
	code, _ = doReq(t, h, "DELETE", fmt.Sprintf("/api/ai/keys/%d", keyID), tokB, nil)
	if code != 404 {
		t.Fatalf("IDOR revoke harus 404, dapat %d", code)
	}
	// Usage user B kosong (tidak bocor).
	_, bodyB := doReq(t, h, "GET", "/api/ai/usage", tokB, nil)
	if len(bodyB["usage"].([]any)) != 0 {
		t.Fatalf("usage user lain bocor: %v", bodyB)
	}
	code, _ = doReq(t, h, "DELETE", fmt.Sprintf("/api/ai/keys/%d", keyID), tok, nil)
	if code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	code, _ = doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, chatBody)
	if code != 401 {
		t.Fatalf("key revoke harus 401, dapat %d", code)
	}
}

// Streaming SSE: format chunk OpenAI + [DONE], kuota terpotong
// tepat sekali sebesar usage, dan kuota habis tetap 402 JSON
// (bukan stream setengah jalan).
func TestChatStreamingSSEKuotaSekali(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "stream@test.id", 100000)
	mid, tokens, _ := modelIDBySlug(t, s, "mini-chat-1")
	_, _ = doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-stream-1"})
	_, body := doReq(t, h, "POST", "/api/ai/keys", tok, map[string]any{"name": "stream-key"})
	key := body["key"].(string)

	streamBody := map[string]any{
		"model":          "mini-chat-1",
		"messages":       []map[string]string{{"role": "user", "content": "halo streaming"}},
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	code, headers, raw := doReqRaw(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, streamBody)
	if code != 200 {
		t.Fatalf("stream harus 200, dapat %d: %s", code, raw)
	}
	if ct := headers.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type harus SSE, dapat %q", ct)
	}
	if !strings.HasSuffix(strings.TrimSpace(raw), "data: [DONE]") {
		t.Fatalf("stream harus diakhiri [DONE]: %q", raw)
	}
	var joined strings.Builder
	var usageTotal int64 = -1
	chunks, sawStop, sawRole := 0, false, false
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("chunk bukan JSON valid: %q", line)
		}
		if ev["object"] != "chat.completion.chunk" {
			t.Fatalf("object chunk salah: %v", ev)
		}
		chunks++
		if u, ok := ev["usage"].(map[string]any); ok {
			usageTotal = int64(u["total_tokens"].(float64))
		}
		for _, c := range ev["choices"].([]any) {
			choice := c.(map[string]any)
			if choice["finish_reason"] == "stop" {
				sawStop = true
			}
			delta := choice["delta"].(map[string]any)
			if delta["role"] == "assistant" {
				sawRole = true
			}
			if piece, ok := delta["content"].(string); ok {
				joined.WriteString(piece)
			}
		}
	}
	if chunks < 3 || !sawStop || !sawRole {
		t.Fatalf("chunk tidak lengkap: %d chunk stop=%v role=%v", chunks, sawStop, sawRole)
	}
	if !strings.Contains(joined.String(), "demo") {
		t.Fatalf("gabungan chunk harus jawaban utuh: %q", joined.String())
	}
	if usageTotal <= 0 {
		t.Fatalf("usage chunk harus ada (include_usage), total=%d", usageTotal)
	}
	// Kuota terpotong tepat sekali = usageTotal; usage tercatat 1x.
	var avail, used int64
	if err := s.db.QueryRow(
		`SELECT available_tokens, used_tokens FROM ai_quotas WHERE user_id=$1 AND model_id=$2`,
		u.ID, mid).Scan(&avail, &used); err != nil {
		t.Fatal(err)
	}
	if avail != tokens-usageTotal || used != usageTotal {
		t.Fatalf("kuota streaming salah: avail=%d used=%d tokens=%d usage=%d",
			avail, used, tokens, usageTotal)
	}
	_, body = doReq(t, h, "GET", "/api/ai/usage", tok, nil)
	if len(body["usage"].([]any)) != 1 {
		t.Fatalf("usage harus tercatat tepat 1x: %v", body)
	}
	// Kuota habis + stream=true -> 402 JSON OpenAI-style, bukan SSE.
	_, _ = s.db.Exec(`UPDATE ai_quotas SET available_tokens=1 WHERE user_id=$1 AND model_id=$2`, u.ID, mid)
	code, headers, raw = doReqRaw(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, streamBody)
	if code != 402 || strings.Contains(headers.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("kuota habis streaming harus 402 JSON, dapat %d %q", code, raw)
	}
	// Unit: gabungan potongan = teks asli.
	orig := "satu dua  tiga empat lima enam tujuh"
	if strings.Join(splitStreamChunks(orig), "") != orig {
		t.Fatalf("splitStreamChunks mengubah teks")
	}
}
