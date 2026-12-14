package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Tes unit logika URL/bind deployment docker (tanpa Docker asli:
// VM dev tidak bisa menjalankan Docker, jadi yang diuji fungsi murni).
func TestDeploymentURLDanBindIP(t *testing.T) {
	// Tanpa DEPLOY_PUBLIC_HOST: localhost + bind 127.0.0.1.
	s := &server{cfg: defaultConfig()}
	if got := s.deployBindIP(); got != "127.0.0.1" {
		t.Fatalf("bind tanpa host publik harus 127.0.0.1, dapat %s", got)
	}
	if got := s.deploymentURL(32768); got != "http://localhost:32768" {
		t.Fatalf("URL localhost salah: %s", got)
	}
	// Dengan host publik: bind 0.0.0.0 + URL http://<host>:<port>.
	s.cfg.deployPublicHost = "139.59.255.222"
	if got := s.deployBindIP(); got != "0.0.0.0" {
		t.Fatalf("bind dengan host publik harus 0.0.0.0, dapat %s", got)
	}
	if got := s.deploymentURL(32768); got != "http://139.59.255.222:32768" {
		t.Fatalf("URL publik salah: %s", got)
	}
	if got := s.deploymentURL(0); got != "" {
		t.Fatalf("port 0 harus URL kosong, dapat %s", got)
	}
}

func TestNormalizePublicHost(t *testing.T) {
	cases := map[string]string{
		"":                   "",
		"139.59.255.222":     "139.59.255.222",
		"https://contoh.id/": "contoh.id",
		"http://contoh.id":   "contoh.id",
		"  contoh.id  ":      "contoh.id",
		"contoh.id/path":     "",
		"contoh.id:8080":     "",
		"ada spasi.id":       "",
		"user@contoh.id":     "",
	}
	for in, want := range cases {
		if got := normalizePublicHost(in); got != want {
			t.Fatalf("normalizePublicHost(%q) = %q, mau %q", in, got, want)
		}
	}
}

// WordPress + MariaDB pendamping: logika murni builder container.
// (Docker asli tidak bisa jalan di VM dev; integrasi Docker API
// perlu diuji di host ber-Docker — lihat README bagian batasan.)
func TestWordPressDatabasePendamping(t *testing.T) {
	if !needsDatabase("wordpress") || needsDatabase("n8n") || needsDatabase("static-web") {
		t.Fatalf("needsDatabase salah")
	}
	// Nama resource deterministik per deployment.
	if dbContainerName(7) != "minisumopod-7-db" ||
		deployNetworkName(7) != "minisumopod-7-net" ||
		dbVolumeName(7) != "minisumopod-7-dbdata" ||
		appContainerName(7) != "minisumopod-7" {
		t.Fatalf("nama resource tidak deterministik")
	}
	// Body DB: tanpa port terekspos, network internal, volume, env benar.
	db := buildDBContainerBody(7, "rahasia-acak")
	if _, ok := db["ExposedPorts"]; ok {
		t.Fatalf("DB pendamping tidak boleh expose port")
	}
	hc := db["HostConfig"].(map[string]any)
	if _, ok := hc["PortBindings"]; ok {
		t.Fatalf("DB pendamping tidak boleh publish port")
	}
	if hc["NetworkMode"] != "minisumopod-7-net" {
		t.Fatalf("DB harus di network internal deployment: %v", hc["NetworkMode"])
	}
	if binds := hc["Binds"].([]string); len(binds) != 1 ||
		binds[0] != "minisumopod-7-dbdata:/var/lib/mysql" {
		t.Fatalf("volume DB salah: %v", binds)
	}
	env := db["Env"].([]string)
	if envValue(env, "MARIADB_PASSWORD") != "rahasia-acak" ||
		envValue(env, "MARIADB_DATABASE") != "wordpress" ||
		envValue(env, "MARIADB_USER") != "wordpress" {
		t.Fatalf("env DB salah: %v", env)
	}
	// Body app WordPress: env DB menunjuk container pendamping.
	s := &server{cfg: defaultConfig()}
	wpEnv := []string{"WORDPRESS_DB_HOST=minisumopod-7-db", "WORDPRESS_DB_PASSWORD=rahasia-acak"}
	app := s.buildAppContainerBody(7, "wordpress", "wordpress:latest", 80, wpEnv)
	if got := envValue(app["Env"].([]string), "WORDPRESS_DB_HOST"); got != "minisumopod-7-db" {
		t.Fatalf("WORDPRESS_DB_HOST salah: %s", got)
	}
	// Template lain tidak berubah: tanpa env, tanpa CapAdd.
	other := s.buildAppContainerBody(8, "n8n", "n8nio/n8n:latest", 5678, nil)
	if _, ok := other["Env"]; ok {
		t.Fatalf("template non-WordPress tidak boleh dapat env DB")
	}
	if _, ok := other["HostConfig"].(map[string]any)["CapAdd"]; ok {
		t.Fatalf("template non-WordPress tidak boleh dapat CapAdd")
	}
	// Password acak cukup panjang dan tidak berulang.
	p1, err1 := randomPassword()
	p2, err2 := randomPassword()
	if err1 != nil || err2 != nil || len(p1) < 32 || p1 == p2 {
		t.Fatalf("randomPassword lemah: %q %q", p1, p2)
	}
}

// Cap per template + verdict kesehatan container (temuan deploy:
// nginx crash CapDrop ALL & status running palsu).
func TestCapAddPerTemplate(t *testing.T) {
	for _, slug := range []string{"static-web", "n8n", "uptime-kuma"} {
		if caps := capAddFor(slug); len(caps) != 0 {
			t.Fatalf("%s tidak boleh butuh CapAdd, dapat %v", slug, caps)
		}
	}
	caps := capAddFor("wordpress")
	joined := strings.Join(caps, ",")
	for _, want := range []string{"CHOWN", "SETUID", "SETGID", "NET_BIND_SERVICE"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("wordpress butuh cap %s, dapat %v", want, caps)
		}
	}
	// Builder: static-web tanpa CapAdd, wordpress dengan CapAdd.
	s := &server{cfg: defaultConfig()}
	sw := s.buildAppContainerBody(1, "static-web", "nginxinc/nginx-unprivileged:alpine", 8080, nil)
	if _, ok := sw["HostConfig"].(map[string]any)["CapAdd"]; ok {
		t.Fatalf("static-web tidak boleh CapAdd")
	}
	if _, ok := sw["ExposedPorts"].(map[string]any)["8080/tcp"]; !ok {
		t.Fatalf("static-web harus expose 8080")
	}
}

func TestContainerVerdict(t *testing.T) {
	cases := []struct {
		st   containerState
		age  time.Duration
		want healthVerdict
	}{
		{containerState{Status: "running", Running: true}, time.Hour, verdictOK},
		{containerState{Status: "exited", ExitCode: 1}, 0, verdictFailed},
		{containerState{Status: "exited", ExitCode: 0}, time.Minute, verdictFailed},
		{containerState{Status: "dead"}, 0, verdictFailed},
		{containerState{Status: "created"}, 10 * time.Second, verdictWait},
		{containerState{Status: "restarting"}, 30 * time.Second, verdictWait},
		{containerState{Status: "restarting"}, 3 * time.Minute, verdictFailed},
		{containerState{Status: "paused"}, 3 * time.Minute, verdictFailed},
	}
	for _, c := range cases {
		if got := containerVerdict(c.st, c.age); got != c.want {
			t.Fatalf("verdict %+v age %v = %v, mau %v", c.st, c.age, got, c.want)
		}
	}
	st, err := parseContainerState([]byte(
		`{"State":{"Status":"exited","Running":false,"ExitCode":1}}`))
	if err != nil || st.Status != "exited" || st.ExitCode != 1 || st.Running {
		t.Fatalf("parseContainerState salah: %+v %v", st, err)
	}
}

// Container crash -> failed + log sekali, billing berhenti; Docker
// tidak terjangkau tidak memalsukan kegagalan.
func TestMarkDeploymentFailedDanHealthGuard(t *testing.T) {
	s, h := newTestServer(t)
	u, tok := makeUser(t, s, "crash@test.id", 100000)
	var tmplID, price int64
	if err := s.db.QueryRow(
		`SELECT id, price_per_hour FROM templates WHERE slug='static-web'`).
		Scan(&tmplID, &price); err != nil {
		t.Fatal(err)
	}
	code, body := doReq(t, h, "POST", "/api/deployments", tok, map[string]any{
		"template_id": tmplID, "name": "web-crash", "idempotency_key": "idem-crash-1"})
	if code != 201 {
		t.Fatalf("deploy: %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	// Pura-pura backend docker running dengan container yang crash.
	_, _ = s.db.Exec(
		`UPDATE deployments SET backend='docker', status='running',
		 container_id='fake-crash', paid_until=now()-interval '1 minute'
		 WHERE id=$1`, id)
	balBefore := balanceOf(t, s, u.ID)

	// Di VM dev socket Docker tidak ada: health check tidak boleh
	// memvonis gagal hanya karena Docker tidak terjangkau.
	if _, err := os.Stat("/var/run/docker.sock"); os.IsNotExist(err) {
		s.processContainerHealth()
		var status string
		_ = s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).Scan(&status)
		if status != "running" {
			t.Fatalf("Docker tak terjangkau tidak boleh memalsukan failed, status %s", status)
		}
	}

	s.markDeploymentFailed(id, "container berhenti tidak terduga (status exited, exit code 1); deployment ditandai gagal, penagihan berhenti")
	s.markDeploymentFailed(id, "duplikat tidak boleh tercatat dua kali")
	var status string
	_ = s.db.QueryRow(`SELECT status FROM deployments WHERE id=$1`, id).Scan(&status)
	if status != "failed" {
		t.Fatalf("status harus failed, dapat %s", status)
	}
	var logs int
	_ = s.db.QueryRow(
		`SELECT count(*) FROM deployment_logs WHERE deployment_id=$1 AND line LIKE '%exit code 1%'`, id).Scan(&logs)
	if logs != 1 {
		t.Fatalf("log kegagalan harus tepat 1, dapat %d", logs)
	}
	// Billing tidak memperpanjang deployment failed.
	s.processBilling()
	if b := balanceOf(t, s, u.ID); b != balBefore {
		t.Fatalf("deployment failed tidak boleh ditagih: %d -> %d", balBefore, b)
	}
	_ = price
}
