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
