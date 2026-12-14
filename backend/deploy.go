package main

// Fase 3 — katalog template + deployment.
// Prabayar: 1 jam pertama didebit atomik saat deploy; worker
// memperpanjang per periode (BILLING_PERIOD_SECONDS, default 1 jam)
// selama running, atau menghentikan deployment bila saldo kurang.
// Backend "simulated" (default) jujur berlabel simulasi di log & url
// demo.local; backend "docker" menjalankan container asli lewat
// Docker API di socket (lihat docker.go), image hanya dari katalog.

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

type template struct {
	ID           int64  `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Image        string `json:"image"`
	PricePerHour int64  `json:"price_per_hour"`
	Specs        string `json:"specs"`
	Icon         string `json:"icon"`
}

type deployment struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	TemplateID   int64     `json:"template_id"`
	TemplateName string    `json:"template_name"`
	Status       string    `json:"status"`
	URL          string    `json:"url"`
	PricePerHour int64     `json:"price_per_hour"`
	PaidUntil    time.Time `json:"paid_until"`
	Backend      string    `json:"backend"`
	CreatedAt    time.Time `json:"created_at"`
}

const deploymentCols = `d.id, d.name, d.template_id, t.name, d.status, d.url,
	d.price_per_hour, d.paid_until, d.backend, d.created_at`

func scanDeployment(row interface{ Scan(...any) error }) (deployment, error) {
	var d deployment
	err := row.Scan(&d.ID, &d.Name, &d.TemplateID, &d.TemplateName, &d.Status,
		&d.URL, &d.PricePerHour, &d.PaidUntil, &d.Backend, &d.CreatedAt)
	return d, err
}

func (s *server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT id, slug, name, description, image, price_per_hour, specs, icon
		 FROM templates ORDER BY id`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca katalog")
		return
	}
	defer rows.Close()
	list := []template{}
	for rows.Next() {
		var t template
		if err := rows.Scan(&t.ID, &t.Slug, &t.Name, &t.Description, &t.Image,
			&t.PricePerHour, &t.Specs, &t.Icon); err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca katalog")
			return
		}
		list = append(list, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": list})
}

// Nama 3-31 karakter, diawali huruf, diakhiri alfanumerik, tanpa
// strip berurutan. Nama reservasi ditolak supaya tidak bisa
// menyamar jadi layanan platform (subdomain masa depan).
var deploymentNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,29}[a-z0-9]$`)

var reservedNames = map[string]bool{
	"admin": true, "api": true, "www": true, "mail": true,
	"app": true, "auth": true, "login": true, "support": true,
	"status": true, "sumopod": true, "minisumopod": true,
	"billing": true, "dashboard": true,
}

const maxActiveDeployments = 10

type deploymentRequest struct {
	TemplateID     int64  `json:"template_id"`
	Name           string `json:"name"`
	IdempotencyKey string `json:"idempotency_key"`
}

// debitTx mendebit saldo bersyarat di dalam transaksi: gagal bila
// saldo kurang (tidak pernah membuat saldo negatif).
func debitTx(tx *sql.Tx, userID, amount int64, kind, ref string) error {
	res, err := tx.Exec(
		`UPDATE users SET balance = balance - $1 WHERE id = $2 AND balance >= $1`,
		amount, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errInsufficient
	}
	_, err = tx.Exec(
		`INSERT INTO wallet_ledger (user_id, delta, kind, ref) VALUES ($1, $2, $3, $4)`,
		userID, -amount, kind, ref)
	return err
}

func (s *server) logDeployment(db interface {
	Exec(string, ...any) (sql.Result, error)
}, deploymentID int64, line string) {
	_, _ = db.Exec(`INSERT INTO deployment_logs (deployment_id, line) VALUES ($1, $2)`,
		deploymentID, line)
}

func (s *server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req deploymentRequest
	if !decodeJSON(w, r, bodyLimit, &req) {
		return
	}
	if s.rateLimited(w, r, "deploy:"+strconv.FormatInt(u.ID, 10), 30) {
		return
	}
	if !deploymentNameRe.MatchString(req.Name) || reservedNames[req.Name] ||
		regexp.MustCompile(`--`).MatchString(req.Name) {
		writeErr(w, http.StatusBadRequest, "name harus 3-31 karakter: huruf kecil, angka, strip tunggal; diawali huruf; bukan nama reservasi")
		return
	}
	if !validIdempotencyKey(req.IdempotencyKey) {
		writeErr(w, http.StatusBadRequest, "idempotency_key wajib (8-128 karakter)")
		return
	}
	// Idempotency: key sama + payload sama -> deployment yang sama.
	existing, err := scanDeployment(s.db.QueryRow(
		`SELECT `+deploymentCols+` FROM deployments d JOIN templates t ON t.id = d.template_id
		 WHERE d.user_id = $1 AND d.idempotency_key = $2`, u.ID, req.IdempotencyKey))
	if err == nil {
		if existing.TemplateID != req.TemplateID || existing.Name != req.Name {
			writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
			return
		}
		writeJSON(w, http.StatusCreated, existing)
		return
	}

	var tmpl template
	err = s.db.QueryRow(
		`SELECT id, slug, name, description, image, price_per_hour, specs, icon
		 FROM templates WHERE id = $1`, req.TemplateID).
		Scan(&tmpl.ID, &tmpl.Slug, &tmpl.Name, &tmpl.Description, &tmpl.Image,
			&tmpl.PricePerHour, &tmpl.Specs, &tmpl.Icon)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusBadRequest, "template_id tidak ditemukan")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca template")
		return
	}

	backend := s.cfg.deployBackend
	url := "https://" + req.Name + ".demo.local"
	if backend == "docker" {
		url = "" // diisi worker setelah container jalan + port diketahui
	}
	paidUntil := time.Now().Add(s.cfg.billingPeriod)

	tx, err := s.db.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat deployment")
		return
	}
	defer tx.Rollback()
	// Kunci baris user supaya batas deployment aktif tidak bisa
	// dilewati request paralel; sekalian men-serialkan debit.
	var lockedID int64
	if err := tx.QueryRow(`SELECT id FROM users WHERE id=$1 FOR UPDATE`, u.ID).Scan(&lockedID); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat deployment")
		return
	}
	var active int
	if err := tx.QueryRow(
		`SELECT count(*) FROM deployments
		 WHERE user_id=$1 AND status IN ('creating','starting','running')`, u.ID).Scan(&active); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat deployment")
		return
	}
	if active >= maxActiveDeployments {
		writeErr(w, http.StatusConflict, "batas deployment aktif tercapai; hentikan/hapus deployment lain dulu")
		return
	}
	var depID int64
	err = tx.QueryRow(
		`INSERT INTO deployments (user_id, template_id, name, status, url, price_per_hour,
			paid_until, backend, ready_at, idempotency_key)
		 VALUES ($1, $2, $3, 'creating', $4, $5, $6, $7, now() + interval '3 seconds', $8)
		 RETURNING id`,
		u.ID, tmpl.ID, req.Name, url, tmpl.PricePerHour, paidUntil, backend, req.IdempotencyKey).
		Scan(&depID)
	if err != nil {
		// Balapan idempotency: baca pemenang setelah rollback.
		_ = tx.Rollback()
		existing, err2 := scanDeployment(s.db.QueryRow(
			`SELECT `+deploymentCols+` FROM deployments d JOIN templates t ON t.id = d.template_id
			 WHERE d.user_id = $1 AND d.idempotency_key = $2`, u.ID, req.IdempotencyKey))
		if err2 == nil {
			if existing.TemplateID != req.TemplateID || existing.Name != req.Name {
				writeErr(w, http.StatusConflict, "idempotency_key sudah dipakai dengan payload berbeda")
				return
			}
			writeJSON(w, http.StatusCreated, existing)
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal membuat deployment")
		return
	}
	// Prabayar 1 jam pertama, atomik dengan pembuatan deployment.
	ref := fmt.Sprintf("deployment:%d:%d:%d", depID, paidUntil.Unix(), time.Now().UnixNano())
	if err := debitTx(tx, u.ID, tmpl.PricePerHour, "deployment", ref); err != nil {
		if errors.Is(err, errInsufficient) {
			writeErr(w, http.StatusPaymentRequired, "saldo tidak cukup untuk 1 jam pertama")
			return
		}
		writeErr(w, http.StatusInternalServerError, "gagal mendebit saldo")
		return
	}
	if backend == "simulated" {
		s.logDeployment(tx, depID, "[simulasi] deployment dibuat, menyiapkan container "+tmpl.Image+" …")
	} else {
		s.logDeployment(tx, depID, "deployment dibuat, menyiapkan container "+tmpl.Image+" …")
	}
	if err := tx.Commit(); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membuat deployment")
		return
	}
	d, err := s.getDeployment(u.ID, depID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca deployment")
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// getDeployment hanya mengembalikan deployment milik user (anti-IDOR).
func (s *server) getDeployment(userID, id int64) (deployment, error) {
	return scanDeployment(s.db.QueryRow(
		`SELECT `+deploymentCols+` FROM deployments d JOIN templates t ON t.id = d.template_id
		 WHERE d.id = $1 AND d.user_id = $2`, id, userID))
}

func (s *server) ownDeployment(w http.ResponseWriter, r *http.Request) (user, deployment, bool) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return user{}, deployment{}, false
	}
	id, ok := parseID(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "deployment tidak ditemukan")
		return user{}, deployment{}, false
	}
	d, err := s.getDeployment(u.ID, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "deployment tidak ditemukan")
		return user{}, deployment{}, false
	}
	return u, d, true
}

func (s *server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(
		`SELECT `+deploymentCols+` FROM deployments d JOIN templates t ON t.id = d.template_id
		 WHERE d.user_id = $1 ORDER BY d.id DESC LIMIT 100`, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal membaca deployment")
		return
	}
	defer rows.Close()
	list := []deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "gagal membaca deployment")
			return
		}
		list = append(list, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": list})
}

func (s *server) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	_, d, ok := s.ownDeployment(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) handleStopDeployment(w http.ResponseWriter, r *http.Request) {
	_, d, ok := s.ownDeployment(w, r)
	if !ok {
		return
	}
	// Container dihentikan DULU dan kegagalannya dilaporkan: status
	// tidak boleh 'stopped' (penagihan berhenti) sementara container
	// masih jalan gratis.
	if d.Backend == "docker" && d.Status != "stopped" {
		if err := s.dockerStop(d.ID); err != nil {
			writeErr(w, http.StatusBadGateway, "gagal menghentikan container; deployment belum dihentikan, coba lagi")
			return
		}
	}
	_, err := s.db.Exec(
		`UPDATE deployments SET status='stopped', updated_at=now() WHERE id=$1 AND status <> 'stopped'`, d.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal menghentikan deployment")
		return
	}
	prefix := ""
	if d.Backend == "simulated" {
		prefix = "[simulasi] "
	}
	s.logDeployment(s.db, d.ID, prefix+"deployment dihentikan oleh pengguna; penagihan berhenti")
	d.Status = "stopped"
	writeJSON(w, http.StatusOK, d)
}

func (s *server) handleStartDeployment(w http.ResponseWriter, r *http.Request) {
	u, d, ok := s.ownDeployment(w, r)
	if !ok {
		return
	}
	if d.Status == "running" || d.Status == "creating" || d.Status == "starting" {
		writeJSON(w, http.StatusOK, d)
		return
	}
	now := time.Now()
	tx, err := s.db.Begin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memulai deployment")
		return
	}
	defer tx.Rollback()
	// Kunci baris + baca ulang status/paid_until di dalam transaksi.
	var status string
	var paidUntil time.Time
	if err := tx.QueryRow(
		`SELECT status, paid_until FROM deployments WHERE id=$1 FOR UPDATE`, d.ID).
		Scan(&status, &paidUntil); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memulai deployment")
		return
	}
	if status == "running" || status == "creating" || status == "starting" {
		_ = tx.Commit()
		writeJSON(w, http.StatusOK, d)
		return
	}
	// paid_until sudah lewat -> debit 1 periode lagi.
	if !paidUntil.After(now) {
		newPaidUntil := now.Add(s.cfg.billingPeriod)
		ref := fmt.Sprintf("deployment:%d:%d:%d", d.ID, newPaidUntil.Unix(), time.Now().UnixNano())
		if err := debitTx(tx, u.ID, d.PricePerHour, "deployment", ref); err != nil {
			if errors.Is(err, errInsufficient) {
				writeErr(w, http.StatusPaymentRequired, "saldo tidak cukup untuk memulai lagi")
				return
			}
			writeErr(w, http.StatusInternalServerError, "gagal mendebit saldo")
			return
		}
		paidUntil = newPaidUntil
	}
	if _, err := tx.Exec(
		`UPDATE deployments SET status='creating', paid_until=$2,
			ready_at=now() + interval '3 seconds', updated_at=now() WHERE id=$1`,
		d.ID, paidUntil); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memulai deployment")
		return
	}
	prefix := ""
	if d.Backend == "simulated" {
		prefix = "[simulasi] "
	}
	s.logDeployment(tx, d.ID, prefix+"deployment dimulai lagi …")
	if err := tx.Commit(); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal memulai deployment")
		return
	}
	d.Status = "creating"
	d.PaidUntil = paidUntil
	writeJSON(w, http.StatusOK, d)
}

func (s *server) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) {
	_, d, ok := s.ownDeployment(w, r)
	if !ok {
		return
	}
	if d.Backend == "docker" {
		if err := s.dockerRemove(d.ID); err != nil {
			writeErr(w, http.StatusBadGateway, "gagal menghapus container; deployment belum dihapus, coba lagi")
			return
		}
	}
	if _, err := s.db.Exec(`DELETE FROM deployments WHERE id=$1`, d.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "gagal menghapus deployment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	_, d, ok := s.ownDeployment(w, r)
	if !ok {
		return
	}
	type logLine struct {
		TS   time.Time `json:"ts"`
		Line string    `json:"line"`
	}
	logs := []logLine{}
	if d.Backend == "docker" {
		for _, l := range s.dockerLogs(d.ID) {
			logs = append(logs, logLine{TS: time.Now(), Line: l})
		}
	}
	rows, err := s.db.Query(
		`SELECT created_at, line FROM deployment_logs WHERE deployment_id=$1 ORDER BY id DESC LIMIT 100`, d.ID)
	if err == nil {
		defer rows.Close()
		stored := []logLine{}
		for rows.Next() {
			var l logLine
			if err := rows.Scan(&l.TS, &l.Line); err == nil {
				stored = append(stored, l)
			}
		}
		// Balik jadi urutan kronologis.
		for i, j := 0, len(stored)-1; i < j; i, j = i+1, j-1 {
			stored[i], stored[j] = stored[j], stored[i]
		}
		logs = append(stored, logs...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}
