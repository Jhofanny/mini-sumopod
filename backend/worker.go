package main

// Worker latar: creating -> starting (klaim atomik) -> running,
// perpanjangan billing per periode, kesehatan container, reaper
// container yatim, dan menandai topup kedaluwarsa. Tick 1 dtk;
// pekerjaan docker berjalan paralel per deployment supaya satu
// image pull lambat tidak memblokir billing deployment lain.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"
)

func (s *server) startWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		tick := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tick++
				s.workerTick(tick)
			}
		}
	}()
}

func (s *server) workerTick(tick int) {
	s.processCreating()
	s.processContainerHealth()
	s.processBilling()
	if tick%30 == 0 {
		s.reapOrphanContainers()
	}
	_, _ = s.db.Exec(
		`UPDATE topups SET status='expired' WHERE status='pending' AND expires_at < now()`)
}

// refundTx mengkredit kembali saldo + ledger dalam transaksi yang
// sama. Ref unik per (deployment, paid_until) + UNIQUE(kind, ref)
// membuat refund tidak pernah dobel walau dipanggil berulang.
func refundTx(tx *sql.Tx, userID, deploymentID, amount int64, paidUntil time.Time) error {
	if amount <= 0 {
		return nil
	}
	if _, err := tx.Exec(`UPDATE users SET balance = balance + $1 WHERE id=$2`,
		amount, userID); err != nil {
		return err
	}
	_, err := tx.Exec(
		`INSERT INTO wallet_ledger (user_id, delta, kind, ref)
		 VALUES ($1, $2, 'deployment_refund', $3)
		 ON CONFLICT (kind, ref) DO NOTHING`,
		userID, amount,
		fmt.Sprintf("deployment-refund:%d:%d", deploymentID, paidUntil.Unix()))
	return err
}

// proRataRefund: sisa periode prabayar yang belum terpakai.
func proRataRefund(price int64, paidUntil, now time.Time, period time.Duration) int64 {
	remaining := paidUntil.Sub(now)
	if remaining <= 0 || period <= 0 {
		return 0
	}
	if remaining > period {
		remaining = period
	}
	return price * int64(remaining) / int64(period)
}

// failDeployment menandai deployment gagal sekali saja dan
// mengembalikan uang periode berjalan yang belum terpakai:
// - gagal saat starting (container tidak pernah jalan): refund penuh
// - crash saat running: refund pro-rata sisa periode
// paid_until dimajukan ke sekarang supaya Start berikutnya debit
// lagi (tidak gratis dari periode yang sudah di-refund).
func (s *server) failDeployment(id int64, reason string) {
	tx, err := s.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	var userID, price int64
	var status string
	var paidUntil time.Time
	err = tx.QueryRow(
		`SELECT user_id, price_per_hour, status, paid_until
		 FROM deployments WHERE id=$1 FOR UPDATE`, id).
		Scan(&userID, &price, &status, &paidUntil)
	if err != nil {
		return
	}
	if status != "creating" && status != "starting" && status != "running" {
		return // sudah stopped/failed/dihapus: bukan kegagalan baru
	}
	now := time.Now()
	refund := price
	if status == "running" {
		refund = proRataRefund(price, paidUntil, now, s.cfg.billingPeriod)
	}
	if err := refundTx(tx, userID, id, refund, paidUntil); err != nil {
		log.Printf("refund deployment %d: %v", id, err)
		return
	}
	if _, err := tx.Exec(
		`UPDATE deployments SET status='failed', paid_until=$2, updated_at=now()
		 WHERE id=$1`, id, now); err != nil {
		return
	}
	if refund > 0 {
		reason += fmt.Sprintf(" Saldo dikembalikan Rp%d.", refund)
	}
	s.logDeployment(tx, id, reason)
	if err := tx.Commit(); err != nil {
		return
	}
	log.Printf("deployment %d gagal: %s", id, reason)
}

// markDeploymentFailed: nama lama untuk jalur kesehatan container.
func (s *server) markDeploymentFailed(id int64, reason string) {
	s.failDeployment(id, reason)
}

func (s *server) processCreating() {
	rows, err := s.db.Query(
		`SELECT d.id, d.backend, t.image, t.container_port, d.name, t.slug
		 FROM deployments d JOIN templates t ON t.id = d.template_id
		 WHERE d.status='creating' AND d.ready_at <= now() LIMIT 20`)
	if err != nil {
		return
	}
	type job struct {
		id                         int64
		backend, image, name, slug string
		port                       int
	}
	jobs := []job{}
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.backend, &j.image, &j.port, &j.name, &j.slug); err == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	for _, j := range jobs {
		// Klaim atomik creating -> starting: hanya satu worker/instance
		// yang menjalankan container; stop/delete yang balapan sesudah
		// ini terlihat dari status akhir dan container dibersihkan.
		res, err := s.db.Exec(
			`UPDATE deployments SET status='starting', updated_at=now()
			 WHERE id=$1 AND status='creating'`, j.id)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		go s.runDeployment(j.id, j.backend, j.slug, j.image, j.port)
	}
}

func (s *server) runDeployment(id int64, backend, slug, image string, port int) {
	if backend != "docker" {
		res, _ := s.db.Exec(
			`UPDATE deployments SET status='running', updated_at=now()
			 WHERE id=$1 AND status='starting'`, id)
		if n, _ := res.RowsAffected(); n > 0 {
			s.logDeployment(s.db, id, "[simulasi] container "+image+" berjalan (mode simulasi, tidak ada container asli)")
			if needsDatabase(slug) {
				s.logDeployment(s.db, id, "[simulasi] database MariaDB pendamping ikut disimulasikan (mode docker: container MariaDB asli di network internal)")
			}
		}
		return
	}
	containerID, hostPort, err := s.dockerRun(id, slug, image, port)
	if err != nil {
		// Detail hanya di log server; log deployment yang dilihat user
		// tidak memuat pesan mentah Docker (path host, env, dsb).
		log.Printf("docker run deployment %d: %v", id, err)
		s.failDeployment(id, "gagal menjalankan container; periksa log container lalu Start untuk mencoba lagi.")
		var status string
		if err := s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).
			Scan(&status); errors.Is(err, sql.ErrNoRows) {
			_ = s.dockerRemove(id) // dihapus di tengah jalan: semua dibersihkan
		} else {
			_ = s.dockerRemoveApp(id)
		}
		return
	}
	res, err := s.db.Exec(
		`UPDATE deployments SET status='running', container_id=$2, host_port=$3,
			url=$4, updated_at=now() WHERE id=$1 AND status='starting'`,
		id, containerID, hostPort, s.deploymentURL(hostPort))
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			s.logDeployment(s.db, id, fmt.Sprintf("container %s berjalan di %s", image, s.deploymentURL(hostPort)))
			if needsDatabase(slug) {
				s.logDeployment(s.db, id, "database MariaDB pendamping berjalan di network internal (tanpa port publik); WordPress mungkin perlu beberapa detik sampai database siap")
			}
			return
		}
	}
	// Status berubah saat container dibuat (stop/delete balapan):
	// container tidak boleh dibiarkan jalan tanpa penagihan.
	var status string
	err = s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		_ = s.dockerRemove(id) // deployment dihapus: bersihkan semua
		return
	}
	_ = s.dockerRemoveApp(id) // dihentikan: app saja, volume DB tetap
}

// processBilling memperpanjang deployment running yang paid_until-nya
// lewat: debit periode berikutnya, atau stop bila saldo kurang.
func (s *server) processBilling() {
	rows, err := s.db.Query(
		`SELECT id FROM deployments WHERE status='running' AND paid_until <= now() LIMIT 50`)
	if err != nil {
		return
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		s.renewDeployment(id)
	}
}

func (s *server) renewDeployment(id int64) {
	tx, err := s.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	var userID, price int64
	var status, backend string
	var paidUntil time.Time
	err = tx.QueryRow(
		`SELECT user_id, price_per_hour, status, backend, paid_until
		 FROM deployments WHERE id=$1 FOR UPDATE`, id).
		Scan(&userID, &price, &status, &backend, &paidUntil)
	if err != nil {
		return
	}
	if status != "running" || paidUntil.After(time.Now()) {
		return
	}
	newPaidUntil := paidUntil.Add(s.cfg.billingPeriod)
	if newPaidUntil.Before(time.Now()) {
		newPaidUntil = time.Now().Add(s.cfg.billingPeriod)
	}
	ref := fmt.Sprintf("deployment:%d:%d:%d", id, newPaidUntil.Unix(), time.Now().UnixNano())
	if err := debitTx(tx, userID, price, "deployment", ref); err != nil {
		if errors.Is(err, errInsufficient) {
			if _, err := tx.Exec(
				`UPDATE deployments SET status='stopped', updated_at=now() WHERE id=$1`, id); err != nil {
				return
			}
			prefix := ""
			if backend == "simulated" {
				prefix = "[simulasi] "
			}
			s.logDeployment(tx, id, prefix+"saldo tidak cukup untuk perpanjangan; deployment dihentikan")
			if err := tx.Commit(); err != nil {
				return
			}
			if backend == "docker" {
				if err := s.dockerStop(id); err != nil {
					// Reaper berkala akan menghentikan container ini.
					log.Printf("docker stop deployment %d setelah saldo habis: %v", id, err)
				}
			}
		}
		return
	}
	if _, err := tx.Exec(
		`UPDATE deployments SET paid_until=$2, updated_at=now() WHERE id=$1`, id, newPaidUntil); err != nil {
		return
	}
	_ = tx.Commit()
}

// processContainerHealth memeriksa deployment docker yang statusnya
// "running": container yang exited/hilang ditandai "failed" + log
// (+ refund pro-rata), bukan dibiarkan "running" palsu. Docker yang
// sesaat tidak terjangkau TIDAK menandai gagal (bisa pulih sendiri).
func (s *server) processContainerHealth() {
	rows, err := s.db.Query(
		`SELECT id, updated_at FROM deployments
		 WHERE status='running' AND backend='docker'
		 ORDER BY id LIMIT 50`)
	if err != nil {
		return
	}
	type item struct {
		id        int64
		updatedAt time.Time
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.updatedAt); err == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	for _, it := range items {
		st, err := dockerContainerState(appContainerName(it.id))
		if err != nil {
			if errors.Is(err, errContainerGone) {
				s.markDeploymentFailed(it.id,
					"container tidak ditemukan lagi di Docker; deployment ditandai gagal, penagihan berhenti.")
			}
			continue // Docker tidak terjangkau: jangan vonis gagal
		}
		if containerVerdict(st, time.Since(it.updatedAt)) == verdictFailed {
			s.markDeploymentFailed(it.id, fmt.Sprintf(
				"container berhenti tidak terduga (status %s, exit code %d); deployment ditandai gagal, penagihan berhenti — periksa log, lalu Start untuk mencoba lagi.",
				st.Status, st.ExitCode))
			_ = s.dockerStop(it.id)
		}
	}
}

// reapOrphanContainers: jaring pengaman balapan stop/delete/gagal
// stop. Container berlabel minisumopod yang deployment-nya sudah
// tidak ada di DB dihapus; yang statusnya stopped/failed tapi
// containernya masih jalan dihentikan. DB/Docker error = lewati
// semuanya (jangan menghapus berdasarkan data yang tidak pasti).
func (s *server) reapOrphanContainers() {
	if s.cfg.deployBackend != "docker" {
		return
	}
	filters := url.QueryEscape(`{"label":["minisumopod=true"]}`)
	code, b, err := dockerDo("GET", "/containers/json?all=1&filters="+filters, nil)
	if err != nil || code >= 300 {
		return
	}
	var containers []struct {
		Names  []string          `json:"Names"`
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(b, &containers); err != nil {
		return
	}
	for _, c := range containers {
		if c.Labels["minisumopod.role"] != "app" || len(c.Names) == 0 {
			continue
		}
		id, ok := parseAppContainerName(c.Names[0])
		if !ok {
			continue
		}
		var status string
		err := s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			log.Printf("reaper: hapus container yatim deployment %d", id)
			_ = s.dockerRemove(id)
			continue
		}
		if err != nil {
			return
		}
		if (status == "stopped" || status == "failed") && c.State == "running" {
			log.Printf("reaper: hentikan container deployment %d status %s", id, status)
			_ = s.dockerStop(id)
		}
	}
}
