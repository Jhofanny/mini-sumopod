package main

import (
	"fmt"
	"strings"
	"testing"
)

func templateIDBySlug(t *testing.T, s *server, slug string) (int64, int64) {
	t.Helper()
	var id, price int64
	if err := s.db.QueryRow(
		`SELECT id, price_per_hour FROM templates WHERE slug=$1`, slug).Scan(&id, &price); err != nil {
		t.Fatalf("template %s: %v", slug, err)
	}
	return id, price
}

func TestDeploySaldoKurang402(t *testing.T) {
	s, h := newTestServer(t)
	_, tok := makeUser(t, s, "miskin@test.id", 100)
	tid, _ := templateIDBySlug(t, s, "static-web")
	code, _ := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tid, "name": "situs-saya", "idempotency_key": "idem-dep-miskin"})
	if code != 402 {
		t.Fatalf("saldo kurang harus 402, dapat %d", code)
	}
	// Tidak ada deployment / debit yang tertinggal.
	_, body := doReq(t, h, "GET", "/api/deployments", tok, nil)
	if len(body["deployments"].([]any)) != 0 {
		t.Fatalf("deployment gagal tidak boleh tersimpan: %v", body)
	}
}

func TestDeployStopStartDanIDOR(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "dep@test.id", 100000)
	_, tokB := makeUser(t, s, "dep2@test.id", 100000)
	tid, price := templateIDBySlug(t, s, "static-web")

	code, body := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tid, "name": "situs-saya", "idempotency_key": "idem-dep-1"})
	if code != 201 || body["status"] != "creating" || body["backend"] != "simulated" {
		t.Fatalf("deploy: %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if b := balanceOf(t, s, u.ID); b != 100000-price {
		t.Fatalf("debit 1 jam pertama: saldo %d, mau %d", b, 100000-price)
	}
	// Replay idempotency tidak debit lagi.
	code, body2 := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tid, "name": "situs-saya", "idempotency_key": "idem-dep-1"})
	if code != 201 || int64(body2["id"].(float64)) != id {
		t.Fatalf("replay deploy: %d %v", code, body2)
	}
	if b := balanceOf(t, s, u.ID); b != 100000-price {
		t.Fatalf("replay tidak boleh debit lagi, saldo %d", b)
	}
	// Nama tidak valid.
	code, _ = doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tid, "name": "Nama Jelek!", "idempotency_key": "idem-dep-2"})
	if code != 400 {
		t.Fatalf("nama jelek harus 400, dapat %d", code)
	}
	// IDOR: user B -> 404 untuk get/stop/logs/delete.
	for _, tc := range []struct{ method, path string }{
		{"GET", fmt.Sprintf("/api/deployments/%d", id)},
		{"POST", fmt.Sprintf("/api/deployments/%d/stop", id)},
		{"GET", fmt.Sprintf("/api/deployments/%d/logs", id)},
		{"DELETE", fmt.Sprintf("/api/deployments/%d", id)},
	} {
		code, _ = doReq(t, h, tc.method, tc.path, tokB, nil)
		if code != 404 {
			t.Fatalf("IDOR %s %s harus 404, dapat %d", tc.method, tc.path, code)
		}
	}
	// Worker: creating -> running (majukan ready_at).
	_, _ = s.db.Exec(`UPDATE deployments SET ready_at=now() WHERE id=$1`, id)
	s.processCreating()
	_, body = doReq(t, h, "GET", fmt.Sprintf("/api/deployments/%d", id), tok, nil)
	if body["status"] != "running" {
		t.Fatalf("setelah worker harus running: %v", body)
	}
	// Log berlabel simulasi.
	_, body = doReq(t, h, "GET", fmt.Sprintf("/api/deployments/%d/logs", id), tok, nil)
	logs := body["logs"].([]any)
	found := false
	for _, l := range logs {
		if strings.Contains(l.(map[string]any)["line"].(string), "[simulasi]") {
			found = true
		}
	}
	if !found {
		t.Fatalf("log harus berlabel [simulasi]: %v", logs)
	}
	// Stop, lalu paid_until lewat, start -> debit lagi.
	code, body = doReq(t, h, "POST", fmt.Sprintf("/api/deployments/%d/stop", id), tok, nil)
	if code != 200 || body["status"] != "stopped" {
		t.Fatalf("stop: %d %v", code, body)
	}
	_, _ = s.db.Exec(`UPDATE deployments SET paid_until=now()-interval '1 minute' WHERE id=$1`, id)
	code, body = doReq(t, h, "POST", fmt.Sprintf("/api/deployments/%d/start", id), tok, nil)
	if code != 200 || body["status"] != "creating" {
		t.Fatalf("start: %d %v", code, body)
	}
	if b := balanceOf(t, s, u.ID); b != 100000-2*price {
		t.Fatalf("start setelah paid_until lewat harus debit lagi, saldo %d", b)
	}
	// Perpanjangan worker: running + paid_until lewat -> debit / stop.
	_, _ = s.db.Exec(`UPDATE deployments SET status='running', paid_until=now()-interval '1 minute' WHERE id=$1`, id)
	s.processBilling()
	if b := balanceOf(t, s, u.ID); b != 100000-3*price {
		t.Fatalf("perpanjangan worker harus debit, saldo %d", b)
	}
	// Saldo habis -> worker menghentikan.
	_, _ = s.db.Exec(`UPDATE users SET balance=0 WHERE id=$1`, u.ID)
	_, _ = s.db.Exec(`UPDATE deployments SET paid_until=now()-interval '1 minute' WHERE id=$1`, id)
	s.processBilling()
	_, body = doReq(t, h, "GET", fmt.Sprintf("/api/deployments/%d", id), tok, nil)
	if body["status"] != "stopped" {
		t.Fatalf("saldo habis harus stopped: %v", body)
	}
}

func TestTemplatesKatalog(t *testing.T) {
	s, h := newTestServer(t)
	_, tok := makeUser(t, s, "kat@test.id", 0)
	code, body := doReq(t, h, "GET", "/api/templates", tok, nil)
	if code != 200 {
		t.Fatalf("templates: %d", code)
	}
	list := body["templates"].([]any)
	if len(list) < 4 {
		t.Fatalf("katalog minimal 4 template, dapat %d", len(list))
	}
	for _, item := range list {
		m := item.(map[string]any)
		for _, k := range []string{"id", "slug", "name", "description", "image", "price_per_hour", "specs", "icon"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("template %v kehilangan field %s", m, k)
			}
		}
	}
}
