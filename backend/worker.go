package main

// Worker latar: creating -> running, perpanjangan billing per
// periode, dan menandai topup kedaluwarsa. Satu goroutine, tick 1 dtk.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

func (s *server) startWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.workerTick()
			}
		}
	}()
}

func (s *server) workerTick() {
	s.processCreating()
	s.processContainerHealth()
	s.processBilling()
	_, _ = s.db.Exec(
		`UPDATE topups SET status='expired' WHERE status='pending' AND expires_at < now()`)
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
		if j.backend == "docker" {
			containerID, hostPort, err := s.dockerRun(j.id, j.slug, j.image, j.port)
			if err != nil {
				log.Printf("docker run deployment %d: %v", j.id, err)
				_, _ = s.db.Exec(
					`UPDATE deployments SET status='failed', updated_at=now() WHERE id=$1 AND status='creating'`, j.id)
				s.logDeployment(s.db, j.id, "gagal menjalankan container: "+err.Error())
				continue
			}
			_, _ = s.db.Exec(
				`UPDATE deployments SET status='running', container_id=$2, host_port=$3,
					url=$4, updated_at=now() WHERE id=$1 AND status='creating'`,
				j.id, containerID, hostPort, s.deploymentURL(hostPort))
			s.logDeployment(s.db, j.id, fmt.Sprintf("container %s berjalan di %s", j.image, s.deploymentURL(hostPort)))
			if needsDatabase(j.slug) {
				s.logDeployment(s.db, j.id, "database MariaDB pendamping berjalan di network internal (tanpa port publik); WordPress mungkin perlu beberapa detik sampai database siap")
			}
		} else {
			res, _ := s.db.Exec(
				`UPDATE deployments SET status='running', updated_at=now() WHERE id=$1 AND status='creating'`, j.id)
			if n, _ := res.RowsAffected(); n > 0 {
				s.logDeployment(s.db, j.id, "[simulasi] container "+j.image+" berjalan (mode simulasi, tidak ada container asli)")
				if needsDatabase(j.slug) {
					s.logDeployment(s.db, j.id, "[simulasi] database MariaDB pendamping ikut disimulasikan (mode docker: container MariaDB asli di network internal)")
				}
			}
		}
	}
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
	if errors.Is(err, sql.ErrNoRows) || err != nil {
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
			_, _ = tx.Exec(
				`UPDATE deployments SET status='stopped', updated_at=now() WHERE id=$1`, id)
			prefix := ""
			if backend == "simulated" {
				prefix = "[simulasi] "
			}
			s.logDeployment(tx, id, prefix+"saldo tidak cukup untuk perpanjangan; deployment dihentikan")
			_ = tx.Commit()
			if backend == "docker" {
				s.dockerStop(id)
			}
		}
		return
	}
	_, _ = tx.Exec(
		`UPDATE deployments SET paid_until=$2, updated_at=now() WHERE id=$1`, id, newPaidUntil)
	_ = tx.Commit()
}

// processContainerHealth memeriksa deployment docker yang statusnya
// "running": container yang exited/hilang ditandai "failed" + log,
// bukan dibiarkan "running" palsu. Penagihan berhenti karena
// processBilling hanya memperpanjang status running. Docker yang
// sesaat tidak terjangkau TIDAK menandai gagal (bisa pulih sendiri).
func (s *server) processContainerHealth() {
	rows, err := s.db.Query(
		`SELECT id, container_id, updated_at FROM deployments
		 WHERE status='running' AND backend='docker' AND container_id <> ''
		 ORDER BY id LIMIT 50`)
	if err != nil {
		return
	}
	type item struct {
		id          int64
		containerID string
		updatedAt   time.Time
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.containerID, &it.updatedAt); err == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	for _, it := range items {
		st, err := dockerContainerState(it.containerID)
		if err != nil {
			if errors.Is(err, errContainerGone) {
				s.markDeploymentFailed(it.id,
					"container tidak ditemukan lagi di Docker; deployment ditandai gagal, penagihan berhenti")
			}
			continue // Docker tidak terjangkau: jangan vonis gagal
		}
		if containerVerdict(st, time.Since(it.updatedAt)) == verdictFailed {
			s.markDeploymentFailed(it.id, fmt.Sprintf(
				"container berhenti tidak terduga (status %s, exit code %d); deployment ditandai gagal, penagihan berhenti — periksa log, lalu Start untuk mencoba lagi",
				st.Status, st.ExitCode))
		}
	}
}

// markDeploymentFailed mengubah running/creating -> failed sekali
// saja (guard status) dan mencatat alasannya di log deployment.
func (s *server) markDeploymentFailed(id int64, reason string) {
	res, err := s.db.Exec(
		`UPDATE deployments SET status='failed', updated_at=now()
		 WHERE id=$1 AND status IN ('running','creating')`, id)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.logDeployment(s.db, id, reason)
		log.Printf("deployment %d gagal: %s", id, reason)
	}
}
