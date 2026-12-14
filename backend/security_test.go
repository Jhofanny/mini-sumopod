package main

// Tes regresi audit keamanan: auth, rate limit/proxy, refund
// deployment, reservasi kuota, validasi image/nama, batas key.

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPasswordPolicyDanLoginSeragam(t *testing.T) {
	_, h := newTestServer(t)
	weak := []string{"pendek1", "password123", strings.Repeat("a", 73), "budi.santoso99"}
	for i, pw := range weak {
		code, _ := doReq(t, h, "POST", "/auth/register", "", map[string]any{
			"email": "budi.santoso@test.id", "password": pw})
		if code != 400 {
			t.Fatalf("password lemah #%d harus 400, dapat %d", i, code)
		}
	}
	code, _ := doReq(t, h, "POST", "/auth/register", "", map[string]any{
		"email": "budi.santoso@test.id", "password": "Kuda-Lari-Pagi-42!"})
	if code != 201 {
		t.Fatalf("register valid harus 201, dapat %d", code)
	}
	// Email tidak ada vs password salah: status + pesan identik.
	c1, b1 := doReq(t, h, "POST", "/auth/login", "", map[string]any{
		"email": "tidak-ada@test.id", "password": "apa-saja-12345"})
	c2, b2 := doReq(t, h, "POST", "/auth/login", "", map[string]any{
		"email": "budi.santoso@test.id", "password": "salah-total-123"})
	if c1 != 401 || c2 != 401 || b1["error"] != b2["error"] {
		t.Fatalf("login harus seragam anti-enumerasi: %d %v vs %d %v", c1, b1, c2, b2)
	}
	// Email aneh (spasi/kontrol) ditolak.
	code, _ = doReq(t, h, "POST", "/auth/register", "", map[string]any{
		"email": "a b@test.id", "password": "Kuda-Lari-Pagi-42!"})
	if code != 400 {
		t.Fatalf("email ber-spasi harus 400, dapat %d", code)
	}
}

func TestJWTAlgNoneDanSesiMilikOrangLain(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "jwt@test.id", 0)
	// Token alg=none tanpa tanda tangan harus ditolak.
	b64 := func(x string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(x))
	}
	noneTok := b64(`{"alg":"none","typ":"JWT"}`) + "." +
		b64(fmt.Sprintf(`{"sub":%d,"jti":"x","exp":9999999999}`, u.ID)) + "."
	code, _ := doReq(t, h, "GET", "/auth/me", noneTok, nil)
	if code != 401 {
		t.Fatalf("alg none harus 401, dapat %d", code)
	}
	// Sesi Redis yang pemiliknya diganti -> token ditolak.
	keys, _ := s.rdb.Keys(context.Background(), "session:*").Result()
	if len(keys) != 1 {
		t.Fatalf("harus 1 sesi, dapat %v", keys)
	}
	_ = s.rdb.Set(context.Background(), keys[0], u.ID+999, time.Hour).Err()
	code, _ = doReq(t, h, "GET", "/auth/me", tok, nil)
	if code != 401 {
		t.Fatalf("sesi milik user lain harus 401, dapat %d", code)
	}
}

func TestClientIPProxyDanRateLimitAuth(t *testing.T) {
	s, h := newTestServer(t)
	s.cfg.rateAuth = 2
	// X-Forwarded-For palsu tidak menghindar rate limit (trustProxy mati).
	for i := 0; i < 3; i++ {
		code, _ := doReqHeaders(t, h, "POST", "/auth/login",
			map[string]string{"X-Forwarded-For": fmt.Sprintf("1.2.3.%d", i)},
			map[string]any{"email": "x@test.id", "password": "salah-salah-1"})
		if i < 2 && code == 429 {
			t.Fatalf("request %d belum boleh 429", i)
		}
		if i == 2 && code != 429 {
			t.Fatalf("XFF palsu harus tetap kena rate limit 429, dapat %d", code)
		}
	}
	// Unit clientIP: trustProxy hanya membaca IP valid.
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.9:1234"
	req.Header.Set("X-Real-IP", "203.0.113.7")
	if got := s.clientIP(req); got != "10.0.0.9" {
		t.Fatalf("tanpa trustProxy harus RemoteAddr, dapat %s", got)
	}
	s.cfg.trustProxy = true
	if got := s.clientIP(req); got != "203.0.113.7" {
		t.Fatalf("dengan trustProxy harus X-Real-IP, dapat %s", got)
	}
	req.Header.Set("X-Real-IP", "bukan-ip")
	req.Header.Set("X-Forwarded-For", "198.51.100.3, 10.0.0.1")
	if got := s.clientIP(req); got != "198.51.100.3" {
		t.Fatalf("XFF entri pertama, dapat %s", got)
	}
}

func TestSecurityHeadersDanNoStore(t *testing.T) {
	_, h := newTestServer(t)
	code, headers, _ := doReqRaw(t, h, "GET", "/api/health", nil, nil)
	if code != 200 {
		t.Fatalf("health %d", code)
	}
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Cache-Control":          "no-store",
	} {
		if got := headers.Get(k); got != want {
			t.Fatalf("header %s = %q, mau %q", k, got, want)
		}
	}
	if !strings.Contains(headers.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("CSP API hilang: %q", headers.Get("Content-Security-Policy"))
	}
}

// Deploy gagal sebelum jalan -> refund penuh sekali saja; crash
// saat running -> refund pro-rata; start berikutnya debit lagi
// karena paid_until dimajukan.
func TestRefundDeploymentGagal(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "refund@test.id", 100000)
	var tmplID, price int64
	if err := s.db.QueryRow(
		`SELECT id, price_per_hour FROM templates WHERE slug='static-web'`).
		Scan(&tmplID, &price); err != nil {
		t.Fatal(err)
	}
	code, body := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tmplID, "name": "web-refund", "idempotency_key": "idem-refund-1"})
	if code != 201 {
		t.Fatalf("deploy: %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if b := balanceOf(t, s, u.ID); b != 100000-price {
		t.Fatalf("setelah debit saldo %d", b)
	}
	_, _ = s.db.Exec(`UPDATE deployments SET status='starting' WHERE id=$1`, id)
	s.failDeployment(id, "gagal menjalankan container.")
	s.failDeployment(id, "duplikat tidak boleh refund dua kali.")
	if b := balanceOf(t, s, u.ID); b != 100000 {
		t.Fatalf("refund penuh harus kembali 100000, dapat %d", b)
	}
	var status string
	_ = s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).Scan(&status)
	if status != "failed" {
		t.Fatalf("status %s", status)
	}
	// Start lagi harus debit lagi (periode lama sudah di-refund).
	code, _ = doReq(t, h, "POST", fmt.Sprintf("/api/deployments/%d/start", id), tok, nil)
	if code != 200 || balanceOf(t, s, u.ID) != 100000-price {
		t.Fatalf("start setelah refund: code %d saldo %d", code, balanceOf(t, s, u.ID))
	}
	// Pro-rata: setengah periode tersisa -> refund setengah harga.
	if got := proRataRefund(1000, time.Now().Add(30*time.Minute), time.Now(), time.Hour); got < 490 || got > 500 {
		t.Fatalf("proRataRefund setengah periode = %d", got)
	}
	if got := proRataRefund(1000, time.Now().Add(-time.Minute), time.Now(), time.Hour); got != 0 {
		t.Fatalf("proRataRefund lewat = %d", got)
	}
}

type countingProvider struct {
	mu    sync.Mutex
	calls int
	s     *server
	user  int64
	model int64
	avail int64 // kuota terlihat SAAT provider dipanggil
}

func (c *countingProvider) Complete(_ context.Context, _ string, _ []chatMessage) (string, int, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.s != nil {
		_ = c.s.db.QueryRow(
			`SELECT available_tokens FROM ai_quotas WHERE user_id=$1 AND model_id=$2`,
			c.user, c.model).Scan(&c.avail)
	}
	return "jawaban demo", 10, 10, nil
}

// Kuota direservasi sebelum provider: kuota habis = provider tidak
// dipanggil; paralel tidak pernah melebihi kuota / negatif.
func TestReservasiKuotaSebelumProvider(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "reserve@test.id", 100000)
	mid, _, _ := modelIDBySlug(t, s, "mini-chat-1")
	_, _ = doReq(t, h, "POST", "/api/ai/purchase", tok, map[string]any{
		"model_id": mid, "idempotency_key": "idem-reserve-1"})
	_, body := doReq(t, h, "POST", "/api/ai/keys", tok, map[string]any{"name": "k"})
	key := body["key"].(string)
	chat := map[string]any{
		"model":      "mini-chat-1",
		"messages":   []map[string]string{{"role": "user", "content": "halo"}},
		"max_tokens": 100,
	}
	prov := &countingProvider{s: s, user: u.ID, model: mid}
	s.provider = prov

	// Kuota kecil < reservasi (prompt+100): 402, provider 0 panggilan.
	_, _ = s.db.Exec(`UPDATE ai_quotas SET available_tokens=50, used_tokens=0 WHERE user_id=$1 AND model_id=$2`, u.ID, mid)
	code, _ := doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, chat)
	if code != 402 || prov.calls != 0 {
		t.Fatalf("kuota kurang: code %d provider calls %d (mau 402/0)", code, prov.calls)
	}
	// Kuota cukup: saat provider dipanggil reservasi sudah terpotong.
	_, _ = s.db.Exec(`UPDATE ai_quotas SET available_tokens=1000, used_tokens=0 WHERE user_id=$1 AND model_id=$2`, u.ID, mid)
	code, _ = doReqHeaders(t, h, "POST", "/v1/chat/completions",
		map[string]string{"Authorization": "Bearer " + key}, chat)
	if code != 200 {
		t.Fatalf("chat harus 200, dapat %d", code)
	}
	if prov.avail >= 1000 {
		t.Fatalf("reservasi belum terpotong saat provider dipanggil: avail %d", prov.avail)
	}
	// Settle: total aktual 20, sisa reservasi kembali.
	var avail, used int64
	_ = s.db.QueryRow(`SELECT available_tokens, used_tokens FROM ai_quotas WHERE user_id=$1 AND model_id=$2`,
		u.ID, mid).Scan(&avail, &used)
	if avail != 980 || used != 20 {
		t.Fatalf("settle salah: avail %d used %d (mau 980/20)", avail, used)
	}

	// Paralel 10x, kuota 350, reservasi ~102/chat: yang lolos
	// terbatas, kuota tidak negatif, used = 20 x sukses.
	_, _ = s.db.Exec(`UPDATE ai_quotas SET available_tokens=350, used_tokens=0 WHERE user_id=$1 AND model_id=$2`, u.ID, mid)
	_, _ = s.db.Exec(`DELETE FROM ai_usage WHERE user_id=$1`, u.ID)
	var wg sync.WaitGroup
	codes := make([]int, 10)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, _ := doReqHeaders(t, h, "POST", "/v1/chat/completions",
				map[string]string{"Authorization": "Bearer " + key}, chat)
			codes[i] = c
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		} else if c != 402 {
			t.Fatalf("kode paralel tak terduga %d", c)
		}
	}
	_ = s.db.QueryRow(`SELECT available_tokens, used_tokens FROM ai_quotas WHERE user_id=$1 AND model_id=$2`,
		u.ID, mid).Scan(&avail, &used)
	if avail < 0 || used != int64(20*ok) || avail+used != 350 {
		t.Fatalf("kuota paralel bocor: ok=%d avail=%d used=%d", ok, avail, used)
	}
	if ok == 0 || ok >= 10 {
		t.Fatalf("paralel harus sebagian lolos sebagian 402, ok=%d", ok)
	}
}

func TestBatasKeyDanNamaDeployment(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "limit@test.id", 100000)
	for i := 0; i < 20; i++ {
		_, _ = s.db.Exec(
			`INSERT INTO ai_keys (user_id, name, key_hash, prefix) VALUES ($1,'k',$2,'sk-mini-x')`,
			u.ID, fmt.Sprintf("hash-%d", i))
	}
	code, _ := doReq(t, h, "POST", "/api/ai/keys", tok, map[string]any{"name": "ke-21"})
	if code != 409 {
		t.Fatalf("key ke-21 harus 409, dapat %d", code)
	}
	var tmplID int64
	_ = s.db.QueryRow(`SELECT id FROM templates WHERE slug='static-web'`).Scan(&tmplID)
	for _, name := range []string{"a", "ab", "admin", "web--x", "-web", "web-"} {
		code, _ := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
			"template_id": tmplID, "name": name,
			"idempotency_key": "idem-name-" + name})
		if code != 400 {
			t.Fatalf("nama %q harus 400, dapat %d", name, code)
		}
	}
	// Field selundupan harga dari client ditolak (DisallowUnknownFields).
	code, _ = doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tmplID, "name": "web-ok", "price_per_hour": 1,
		"idempotency_key": "idem-price-1"})
	if code != 400 {
		t.Fatalf("harga dari client harus ditolak 400, dapat %d", code)
	}
}

func TestValidasiImageDanBodyContainer(t *testing.T) {
	for _, img := range []string{
		"n8nio/n8n:latest", "wordpress:latest",
		"nginxinc/nginx-unprivileged:alpine", "mariadb:11",
	} {
		if !validImageRef(img) {
			t.Fatalf("image katalog %q harus valid", img)
		}
	}
	for _, img := range []string{
		"n8n&tag=evil", "n8n?x=1", "../etc/passwd", "UPPER:latest",
		"evil.com:5000/img", "img;rm", "", "a b", "-flag",
	} {
		if validImageRef(img) {
			t.Fatalf("image %q harus ditolak", img)
		}
	}
	s := &server{cfg: defaultConfig()}
	body := s.buildAppContainerBody(9, "n8n", "n8nio/n8n:latest", 5678, nil)
	hc := body["HostConfig"].(map[string]any)
	if hc["NetworkMode"] != "minisumopod-9-appnet" {
		t.Fatalf("app harus di network sendiri: %v", hc["NetworkMode"])
	}
	if hc["MemorySwap"] != hc["Memory"] {
		t.Fatalf("MemorySwap harus = Memory: %v vs %v", hc["MemorySwap"], hc["Memory"])
	}
	if _, ok := hc["LogConfig"]; !ok {
		t.Fatalf("LogConfig wajib ada (batas disk log)")
	}
	if id, ok := parseAppContainerName("/minisumopod-42"); !ok || id != 42 {
		t.Fatalf("parseAppContainerName: %d %v", id, ok)
	}
	if _, ok := parseAppContainerName("minisumopod-42-db"); ok {
		t.Fatalf("container db bukan app")
	}
	// Estimasi token teks tanpa spasi tidak boleh ~nol.
	if got := approxTokens(strings.Repeat("漢", 4000)); got < 900 {
		t.Fatalf("approxTokens CJK 4000 rune = %d, terlalu kecil", got)
	}
	if got := sanitizeLogLine("\x1b[31mmerah\x1b[0m\x07"); strings.Contains(got, "\x1b") {
		t.Fatalf("ANSI harus dibuang: %q", got)
	}
}

func TestCookieSesiHttpOnlyDanCSRF(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "cookie@example.com", 0)
	_ = u
	// GET /auth/me hanya dengan cookie -> 200.
	code, _ := doReqHeaders(t, h, "GET", "/auth/me",
		map[string]string{"Cookie": sessionCookie + "=" + tok}, nil)
	if code != 200 {
		t.Fatalf("cookie GET /auth/me = %d, mau 200", code)
	}
	// POST mutasi hanya cookie tanpa header kustom -> 401 (CSRF).
	code, _ = doReqHeaders(t, h, "POST", "/auth/logout",
		map[string]string{"Cookie": sessionCookie + "=" + tok}, map[string]any{})
	if code != 401 {
		t.Fatalf("cookie POST tanpa X-Mini-Client = %d, mau 401", code)
	}
	// Dengan header kustom -> 200 dan cookie dibersihkan.
	req := httptest.NewRequest("POST", "/auth/logout", strings.NewReader("{}"))
	req.Header.Set("Cookie", sessionCookie+"="+tok)
	req.Header.Set("X-Mini-Client", "web")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("cookie POST + header = %d, mau 200", rec.Code)
	}
	joined := strings.Join(rec.Header().Values("Set-Cookie"), ";")
	if !strings.Contains(joined, sessionCookie+"=;") ||
		!strings.Contains(joined, "HttpOnly") {
		t.Fatalf("logout harus membersihkan cookie httpOnly: %q", joined)
	}
}
