package main

// Fase 4 — jualan kuota AI demo + API key + chat OpenAI-compatible.
// Provider default "mock": jawaban demo berlabel jujur (provider.go).
// Kuota dipotong atomik; API key disimpan sebagai hash SHA-256 dan
// hanya tampil sekali saat dibuat.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type aiModel struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	ProviderLabel string `json:"provider_label"`
	PackageTokens int64  `json:"package_tokens"`
	PackagePrice  int64  `json:"package_price"`
	Description   string `json:"description"`
}

func (s *server) handleListAIModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT id, slug, name, provider_label, package_tokens, package_price, description
		 FROM ai_models ORDER BY id`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca katalog AI")
		return
	}
	defer rows.Close()
	list := []aiModel{}
	for rows.Next() {
		var m aiModel
		if err := rows.Scan(&m.ID, &m.Slug, &m.Name, &m.ProviderLabel,
			&m.PackageTokens, &m.PackagePrice, &m.Description); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca katalog AI")
			return
		}
		list = append(list, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": list})
}

type purchaseRequest struct {
	ModelID        int64  `json:"model_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (s *server) handlePurchaseAI(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req purchaseRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	if s.rateLimited(w, r, "ai-purchase:"+strconv.FormatInt(u.ID, 10), 30) {
		return
	}
	if !validIdempotencyKey(req.IdempotencyKey) {
		writeErr(w, http.StatusBadRequest, "idempotency_key wajib (8-128 karakter)")
		return
	}
	var m aiModel
	err := s.db.QueryRow(
		`SELECT id, slug, name, provider_label, package_tokens, package_price, description
		 FROM ai_models WHERE id = $1`, req.ModelID).
		Scan(&m.ID, &m.Slug, &m.Name, &m.ProviderLabel, &m.PackageTokens, &m.PackagePrice, &m.Description)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusBadRequest, "model_id tidak ditemukan")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca model")
		return
	}
	// Idempotency: pembelian yang sama tidak debit dua kali.
	var existingID, existingModel int64
	err = s.db.QueryRow(
		`SELECT id, model_id FROM ai_purchases WHERE user_id=$1 AND idempotency_key=$2`,
		u.ID, req.IdempotencyKey).Scan(&existingID, &existingModel)
	if err == nil {
		if existingModel != req.ModelID {
			writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
			return
		}
		s.writePurchase(w, u.ID, existingID, m)
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membeli kuota")
		return
	}
	defer tx.Rollback()
	var purchaseID int64
	err = tx.QueryRow(
		`INSERT INTO ai_purchases (user_id, model_id, amount, tokens, idempotency_key)
		 VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		u.ID, m.ID, m.PackagePrice, m.PackageTokens, req.IdempotencyKey).Scan(&purchaseID)
	if err != nil {
		_ = tx.Rollback()
		var eid, emodel int64
		if err2 := s.db.QueryRow(
			`SELECT id, model_id FROM ai_purchases WHERE user_id=$1 AND idempotency_key=$2`,
			u.ID, req.IdempotencyKey).Scan(&eid, &emodel); err2 == nil {
			if emodel != req.ModelID {
				writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
				return
			}
			s.writePurchase(w, u.ID, eid, m)
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal membeli kuota")
		return
	}
	if err := debitTx(tx, u.ID, m.PackagePrice, "ai_purchase",
		fmt.Sprintf("ai_purchase:%d", purchaseID)); err != nil {
		if errors.Is(err, errInsufficient) {
			writeErr(w, http.StatusPaymentRequired, "saldo tidak cukup untuk membeli kuota")
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal mendebit saldo")
		return
	}
	if _, err := tx.Exec(
		`INSERT INTO ai_quotas (user_id, model_id, available_tokens) VALUES ($1, $2, $3)
		 ON CONFLICT (user_id, model_id)
		 DO UPDATE SET available_tokens = ai_quotas.available_tokens + EXCLUDED.available_tokens`,
		u.ID, m.ID, m.PackageTokens); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal menambah kuota")
		return
	}
	if err := tx.Commit(); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membeli kuota")
		return
	}
	s.writePurchase(w, u.ID, purchaseID, m)
}

func (s *server) writePurchase(w http.ResponseWriter, userID, purchaseID int64, m aiModel) {
	var balance, available int64
	_ = s.db.QueryRow(`SELECT balance FROM users WHERE id=$1`, userID).Scan(&balance)
	_ = s.db.QueryRow(
		`SELECT available_tokens FROM ai_quotas WHERE user_id=$1 AND model_id=$2`,
		userID, m.ID).Scan(&available)
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": purchaseID, "model_id": m.ID, "model_name": m.Name,
		"package_tokens": m.PackageTokens, "package_price": m.PackagePrice,
		"balance": balance, "available_tokens": available,
	})
}

func (s *server) handleAIQuota(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT m.id, m.name, COALESCE(q.available_tokens, 0), COALESCE(q.used_tokens, 0)
		 FROM ai_models m
		 LEFT JOIN ai_quotas q ON q.model_id = m.id AND q.user_id = $1
		 ORDER BY m.id`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca kuota")
		return
	}
	defer rows.Close()
	type quota struct {
		ModelID         int64  `json:"model_id"`
		ModelName       string `json:"model_name"`
		AvailableTokens int64  `json:"available_tokens"`
		UsedTokens      int64  `json:"used_tokens"`
	}
	list := []quota{}
	for rows.Next() {
		var q quota
		if err := rows.Scan(&q.ModelID, &q.ModelName, &q.AvailableTokens, &q.UsedTokens); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca kuota")
			return
		}
		list = append(list, q)
	}
	writeJSON(w, http.StatusOK, map[string]any{"quotas": list})
}

// --- API key ---

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

type aiKey struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
	Revoked   bool      `json:"revoked"`
}

func (s *server) handleCreateAIKey(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	if s.rateLimited(w, r, "ai-key:"+strconv.FormatInt(u.ID, 10), 30) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 60 {
		writeErr(w, http.StatusBadRequest, "name wajib (maks 60 karakter)")
		return
	}
	// Batas key aktif: tanpa ini rate limit per key bisa diakali
	// dengan membuat key tanpa batas, dan tabel key bisa di-spam.
	var activeKeys int
	if err := s.db.QueryRow(
		`SELECT count(*) FROM ai_keys WHERE user_id=$1 AND revoked=false`, u.ID).
		Scan(&activeKeys); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat key")
		return
	}
	if activeKeys >= 20 {
		writeErr(w, http.StatusConflict, "batas 20 API key aktif tercapai; cabut key lama dulu")
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat key")
		return
	}
	key := "sk-mini-" + hex.EncodeToString(b)
	prefix := key[:16]
	var k aiKey
	err := s.db.QueryRow(
		`INSERT INTO ai_keys (user_id, name, key_hash, prefix) VALUES ($1, $2, $3, $4)
		 RETURNING id, name, prefix, created_at, revoked`,
		u.ID, req.Name, hashKey(key), prefix).
		Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.Revoked)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat key")
		return
	}
	// Key utuh hanya tampil sekali, di respons ini.
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": k.ID, "name": k.Name, "key": key, "prefix": k.Prefix,
		"created_at": k.CreatedAt,
	})
}

func (s *server) handleListAIKeys(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT id, name, prefix, created_at, revoked FROM ai_keys
		 WHERE user_id=$1 ORDER BY id DESC LIMIT 100`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca key")
		return
	}
	defer rows.Close()
	list := []aiKey{}
	for rows.Next() {
		var k aiKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.Revoked); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca key")
			return
		}
		list = append(list, k)
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": list})
}

func (s *server) handleDeleteAIKey(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "key tidak ditemukan")
		return
	}
	res, err := s.db.Exec(
		`UPDATE ai_keys SET revoked=true WHERE id=$1 AND user_id=$2`, id, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal mencabut key")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusNotFound, "key tidak ditemukan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleAIUsage(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT us.id, m.name, us.prompt_tokens, us.completion_tokens, us.total_tokens, us.created_at
		 FROM ai_usage us JOIN ai_models m ON m.id = us.model_id
		 WHERE us.user_id=$1 ORDER BY us.id DESC LIMIT 100`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca usage")
		return
	}
	defer rows.Close()
	type usage struct {
		ID               int64     `json:"id"`
		ModelName        string    `json:"model_name"`
		PromptTokens     int64     `json:"prompt_tokens"`
		CompletionTokens int64     `json:"completion_tokens"`
		TotalTokens      int64     `json:"total_tokens"`
		CreatedAt        time.Time `json:"created_at"`
	}
	list := []usage{}
	for rows.Next() {
		var x usage
		if err := rows.Scan(&x.ID, &x.ModelName, &x.PromptTokens,
			&x.CompletionTokens, &x.TotalTokens, &x.CreatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca usage")
			return
		}
		list = append(list, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"usage": list})
}

// --- Chat completions (OpenAI-compatible) ---

func writeOpenAIError(w http.ResponseWriter, status int, msg, typ, code string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"message": msg, "type": typ, "code": code},
	})
}

type chatRequest struct {
	Model         string        `json:"model"`
	Messages      []chatMessage `json:"messages"`
	MaxTokens     *int          `json:"max_tokens,omitempty"`
	Stream        bool          `json:"stream,omitempty"`
	StreamOptions *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options,omitempty"`
}

func (s *server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	// Auth via API key user (bukan JWT).
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		writeOpenAIError(w, http.StatusUnauthorized, "API key tidak ada", "invalid_request_error", "invalid_api_key")
		return
	}
	rawKey := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if len(rawKey) > 200 {
		writeOpenAIError(w, http.StatusUnauthorized, "API key tidak valid atau sudah dicabut", "invalid_request_error", "invalid_api_key")
		return
	}
	if !s.allowRate(r.Context(), "chat-ip:"+s.clientIP(r), 300, time.Minute) {
		w.Header().Set("Retry-After", "60")
		writeOpenAIError(w, http.StatusTooManyRequests, "terlalu banyak permintaan", "rate_limit_error", "rate_limit_exceeded")
		return
	}
	var keyID, userID int64
	err := s.db.QueryRow(
		`SELECT id, user_id FROM ai_keys WHERE key_hash=$1 AND revoked=false`,
		hashKey(rawKey)).Scan(&keyID, &userID)
	if err != nil {
		writeOpenAIError(w, http.StatusUnauthorized, "API key tidak valid atau sudah dicabut", "invalid_request_error", "invalid_api_key")
		return
	}
	if !s.allowRate(r.Context(), fmt.Sprintf("chat:%d", keyID), s.cfg.rateChat, time.Minute) {
		w.Header().Set("Retry-After", "60")
		writeOpenAIError(w, http.StatusTooManyRequests, "terlalu banyak permintaan", "rate_limit_error", "rate_limit_exceeded")
		return
	}
	var req chatRequest
	r.Body = http.MaxBytesReader(w, r.Body, chatBodyLimit)
	if err := decodeJSONBody(r, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "body bukan JSON yang valid", "invalid_request_error", "invalid_json")
		return
	}
	if len(req.Model) == 0 || len(req.Model) > 100 {
		writeOpenAIError(w, http.StatusBadRequest, "model wajib (maks 100 karakter)", "invalid_request_error", "invalid_model")
		return
	}
	if len(req.Messages) == 0 || len(req.Messages) > 50 {
		writeOpenAIError(w, http.StatusBadRequest, "messages wajib (1-50)", "invalid_request_error", "invalid_messages")
		return
	}
	for _, m := range req.Messages {
		if m.Role != "system" && m.Role != "user" && m.Role != "assistant" {
			writeOpenAIError(w, http.StatusBadRequest, "role harus system/user/assistant", "invalid_request_error", "invalid_role")
			return
		}
		if strings.TrimSpace(m.Content) == "" || len(m.Content) > 8000 {
			writeOpenAIError(w, http.StatusBadRequest, "content wajib (maks 8000 karakter)", "invalid_request_error", "invalid_content")
			return
		}
	}
	if req.MaxTokens != nil && (*req.MaxTokens < 1 || *req.MaxTokens > 4096) {
		writeOpenAIError(w, http.StatusBadRequest, "max_tokens harus 1..4096", "invalid_request_error", "invalid_max_tokens")
		return
	}
	var modelID int64
	err = s.db.QueryRow(`SELECT id FROM ai_models WHERE slug=$1`, req.Model).Scan(&modelID)
	if errors.Is(err, sql.ErrNoRows) {
		writeOpenAIError(w, http.StatusNotFound, "model tidak ditemukan", "invalid_request_error", "model_not_found")
		return
	}
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "gagal membaca model", "server_error", "internal")
		return
	}

	// Reservasi kuota SEBELUM provider dipanggil: perkiraan prompt +
	// batas output (max_tokens, default 1024). Sebelumnya provider
	// dipanggil dulu baru kuota dicek — user kuota habis / request
	// paralel tetap membakar biaya provider asli. Reservasi atomik
	// bersyarat: paralel tidak pernah melebihi kuota.
	maxCompletion := 1024
	if req.MaxTokens != nil {
		maxCompletion = *req.MaxTokens
	}
	promptEstimate := 0
	for _, m := range req.Messages {
		promptEstimate += approxTokens(m.Content)
	}
	reserve := int64(promptEstimate + maxCompletion)
	res, err := s.db.Exec(
		`UPDATE ai_quotas SET available_tokens = available_tokens - $1,
			used_tokens = used_tokens + $1
		 WHERE user_id=$2 AND model_id=$3 AND available_tokens >= $1`,
		reserve, userID, modelID)
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "gagal memproses kuota", "server_error", "internal")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeOpenAIError(w, http.StatusPaymentRequired,
			"kuota token tidak cukup untuk permintaan ini; beli paket kuota atau kecilkan max_tokens",
			"insufficient_quota", "insufficient_quota")
		return
	}
	var promptTokens, completionTokens int
	// settle menyesuaikan reservasi ke pemakaian aktual + mencatat
	// usage dalam satu transaksi. delta>0 = kembalikan kelebihan
	// reservasi; delta<0 = debit tambahan (bersyarat).
	settle := func(total int64, record bool) bool {
		tx, err := s.db.Begin()
		if err != nil {
			return false
		}
		defer tx.Rollback()
		delta := reserve - total
		if delta > 0 {
			if _, err := tx.Exec(
				`UPDATE ai_quotas SET available_tokens = available_tokens + $1,
					used_tokens = used_tokens - $1
				 WHERE user_id=$2 AND model_id=$3`, delta, userID, modelID); err != nil {
				return false
			}
		} else if delta < 0 {
			r, err := tx.Exec(
				`UPDATE ai_quotas SET available_tokens = available_tokens + $1,
					used_tokens = used_tokens - $1
				 WHERE user_id=$2 AND model_id=$3 AND available_tokens >= $4`,
				delta, userID, modelID, -delta)
			if err != nil {
				return false
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return false
			}
		}
		if record {
			if _, err := tx.Exec(
				`INSERT INTO ai_usage (user_id, model_id, prompt_tokens, completion_tokens, total_tokens)
				 VALUES ($1, $2, $3, $4, $5)`,
				userID, modelID, promptTokens, completionTokens, total); err != nil {
				return false
			}
		}
		return tx.Commit() == nil
	}

	provider := s.provider
	if provider == nil {
		provider = mockProvider{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	var content string
	content, promptTokens, completionTokens, err = provider.Complete(ctx, req.Model, req.Messages)
	if err != nil {
		_ = settle(0, false) // provider gagal: reservasi kembali utuh
		writeOpenAIError(w, http.StatusBadGateway, "provider AI gagal", "server_error", "provider_error")
		return
	}
	total := int64(promptTokens + completionTokens)
	if total < 0 || !settle(total, true) {
		// Pemakaian aktual melebihi reservasi + sisa kuota: jawaban
		// ditahan, reservasi dikembalikan, kuota tidak pernah negatif.
		_ = settle(0, false)
		writeOpenAIError(w, http.StatusPaymentRequired,
			"kuota token tidak cukup untuk permintaan ini; beli paket kuota atau kecilkan max_tokens",
			"insufficient_quota", "insufficient_quota")
		return
	}

	completionID := "chatcmpl-" + newReference("")[:24]
	created := time.Now().Unix()
	if req.Stream {
		// Kuota SUDAH terpotong sekali di transaksi di atas, sebelum
		// byte pertama dikirim — streaming tidak memotong lagi.
		includeUsage := req.StreamOptions != nil && req.StreamOptions.IncludeUsage
		writeChatStream(r.Context(), w, completionID, created, req.Model,
			content, int64(promptTokens), int64(completionTokens), total, includeUsage)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      completionID,
		"object":  "chat.completion",
		"created": created,
		"model":   req.Model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]string{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": map[string]int64{
			"prompt_tokens":     int64(promptTokens),
			"completion_tokens": int64(completionTokens),
			"total_tokens":      total,
		},
	})
}

// splitStreamChunks memecah jawaban jadi potongan kecil (per ~4 kata,
// spasi dipertahankan) supaya klien menerima token bertahap ala
// OpenAI. Gabungan semua potongan persis sama dengan teks asli.
func splitStreamChunks(content string) []string {
	words := strings.SplitAfter(content, " ")
	chunks := []string{}
	for i := 0; i < len(words); i += 4 {
		end := i + 4
		if end > len(words) {
			end = len(words)
		}
		if piece := strings.Join(words[i:end], ""); piece != "" {
			chunks = append(chunks, piece)
		}
	}
	if len(chunks) == 0 {
		chunks = []string{content}
	}
	return chunks
}

// writeChatStream menulis SSE format OpenAI: chunk
// chat.completion.chunk per potongan, chunk finish_reason=stop,
// chunk usage opsional (stream_options.include_usage), lalu [DONE].
func writeChatStream(ctx context.Context, w http.ResponseWriter, id string,
	created int64, model, content string, promptTokens, completionTokens,
	total int64, includeUsage bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeOpenAIError(w, http.StatusInternalServerError,
			"streaming tidak didukung server", "server_error", "internal")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // jangan ditahan reverse proxy
	w.WriteHeader(http.StatusOK)

	send := func(payload any) bool {
		b, err := json.Marshal(payload)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	chunk := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{
			"id": id, "object": "chat.completion.chunk",
			"created": created, "model": model,
			"choices": []map[string]any{{
				"index": 0, "delta": delta, "finish_reason": finish,
			}},
		}
	}
	for i, piece := range splitStreamChunks(content) {
		delta := map[string]any{"content": piece}
		if i == 0 {
			delta["role"] = "assistant"
		}
		if !send(chunk(delta, nil)) {
			return
		}
		// Jeda kecil supaya aliran token terasa; berhenti bila klien pergi.
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Millisecond):
		}
	}
	if !send(chunk(map[string]any{}, "stop")) {
		return
	}
	if includeUsage {
		if !send(map[string]any{
			"id": id, "object": "chat.completion.chunk",
			"created": created, "model": model,
			"choices": []any{},
			"usage": map[string]int64{
				"prompt_tokens":     promptTokens,
				"completion_tokens": completionTokens,
				"total_tokens":      total,
			},
		}) {
			return
		}
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()
}
