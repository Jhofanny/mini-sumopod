package main

import "testing"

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
