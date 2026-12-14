package main

// Backend docker asli lewat Docker API di unix socket
// /var/run/docker.sock (tanpa dependensi tambahan). Hanya aktif bila
// DEPLOY_BACKEND=docker. Keamanan:
// - image hanya dari katalog template (allowlist), bukan input user
// - limit CPU/memori, label minisumopod; port di 127.0.0.1 saja,
//   kecuali DEPLOY_PUBLIC_HOST diisi -> bind 0.0.0.0 + URL publik
// - nama container dari id deployment, bukan nama bebas user
// - template WordPress dapat container MariaDB pendamping di network
//   internal khusus deployment itu (tanpa port terekspos, volume
//   sendiri, password acak) — lihat ensureWordPressDB.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

func dockerClient() *http.Client {
	return &http.Client{
		Timeout: 120 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", "/var/run/docker.sock")
			},
		},
	}
}

func dockerDo(method, path string, body any) (int, []byte, error) {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(method, "http://docker"+path, &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := dockerClient().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, b, nil
}

// deployBindIP: alamat bind port container di host. Tanpa
// DEPLOY_PUBLIC_HOST container hanya bisa diakses dari host itu
// sendiri (aman untuk dev); dengan host publik, port acak dibuka
// ke semua interface supaya URL http://<host>:<port> bisa dibuka
// dari internet. Firewall host tetap tanggung jawab operator.
func (s *server) deployBindIP() string {
	if s.cfg.deployPublicHost != "" {
		return "0.0.0.0"
	}
	return "127.0.0.1"
}

// deploymentURL membangun URL publik deployment docker dari host
// port hasil mapping acak.
func (s *server) deploymentURL(hostPort int) string {
	if hostPort <= 0 {
		return ""
	}
	if s.cfg.deployPublicHost != "" {
		return fmt.Sprintf("http://%s:%d", s.cfg.deployPublicHost, hostPort)
	}
	return fmt.Sprintf("http://localhost:%d", hostPort)
}

// Nama-nama resource Docker per deployment: deterministik dari id,
// jadi stop/start/hapus selalu menemukan pendamping yang sama.
func appContainerName(deploymentID int64) string {
	return fmt.Sprintf("minisumopod-%d", deploymentID)
}
func dbContainerName(deploymentID int64) string {
	return fmt.Sprintf("minisumopod-%d-db", deploymentID)
}
func deployNetworkName(deploymentID int64) string {
	return fmt.Sprintf("minisumopod-%d-net", deploymentID)
}
func dbVolumeName(deploymentID int64) string {
	return fmt.Sprintf("minisumopod-%d-dbdata", deploymentID)
}

// needsDatabase: template yang butuh container database pendamping.
func needsDatabase(slug string) bool { return slug == "wordpress" }

const mariadbImage = "mariadb:11"

// buildAppContainerBody: body POST /containers/create untuk container
// aplikasi. env hanya diisi untuk WordPress (kredensial DB pendamping).
func (s *server) buildAppContainerBody(deploymentID int64, slug, image string, containerPort int, env []string) map[string]any {
	portKey := fmt.Sprintf("%d/tcp", containerPort)
	hostConfig := map[string]any{
		"PortBindings": map[string]any{
			portKey: []map[string]string{{"HostIp": s.deployBindIP(), "HostPort": ""}},
		},
		"Memory":      512 << 20,   // 512 MB
		"NanoCpus":    500_000_000, // 0.5 CPU
		"CapDrop":     []string{"ALL"},
		"SecurityOpt": []string{"no-new-privileges"},
		"PidsLimit":   256,
	}
	if caps := capAddFor(slug); len(caps) > 0 {
		hostConfig["CapAdd"] = caps
	}
	if slug == "wordpress" {
		hostConfig["Memory"] = 768 << 20
	}
	body := map[string]any{
		"Image": image,
		"Labels": map[string]string{
			"minisumopod":            "true",
			"minisumopod.deployment": fmt.Sprint(deploymentID),
			"minisumopod.role":       "app",
		},
		"ExposedPorts": map[string]any{portKey: map[string]any{}},
		"HostConfig":   hostConfig,
	}
	if len(env) > 0 {
		body["Env"] = env
	}
	return body
}

// capAddFor: capability minimal per template di atas CapDrop ALL.
// Pelajaran deploy asli: nginx:alpine crash dengan CapDrop ALL
// (chown /var/cache/nginx/client_temp: operation not permitted),
// jadi static-web memakai image unprivileged (jalan sebagai user
// biasa, port 8080) yang memang dirancang tanpa capability.
//   - wordpress: entrypoint menyalin file sebagai root, Apache turun
//     ke www-data, bind port 80 -> cap file/uid + NET_BIND_SERVICE.
//   - n8n: jalan sebagai user node, tidak butuh capability.
//   - uptime-kuma: jalan sebagai root, menulis datanya sendiri,
//     tidak chown saat start -> tidak butuh capability.
//   - static-web (nginx-unprivileged): tanpa capability.
func capAddFor(slug string) []string {
	if slug == "wordpress" {
		return []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETUID", "SETGID", "NET_BIND_SERVICE"}
	}
	return nil
}

// buildDBContainerBody: MariaDB pendamping. Tanpa ExposedPorts /
// PortBindings sama sekali — hanya bisa dihubungi lewat network
// internal deployment. Data di volume bernama supaya awet saat
// container dibuat ulang.
func buildDBContainerBody(deploymentID int64, password string) map[string]any {
	return map[string]any{
		"Image": mariadbImage,
		"Labels": map[string]string{
			"minisumopod":            "true",
			"minisumopod.deployment": fmt.Sprint(deploymentID),
			"minisumopod.role":       "db",
		},
		"Env": []string{
			"MARIADB_DATABASE=wordpress",
			"MARIADB_USER=wordpress",
			"MARIADB_PASSWORD=" + password,
			"MARIADB_RANDOM_ROOT_PASSWORD=yes",
		},
		"HostConfig": map[string]any{
			"NetworkMode": deployNetworkName(deploymentID),
			"Binds":       []string{dbVolumeName(deploymentID) + ":/var/lib/mysql"},
			"Memory":      512 << 20,
			"NanoCpus":    500_000_000,
			"CapDrop":     []string{"ALL"},
			// Entrypoint MariaDB chown datadir + turun ke user mysql.
			"CapAdd":      []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETUID", "SETGID"},
			"SecurityOpt": []string{"no-new-privileges"},
			"PidsLimit":   256,
		},
	}
}

// envValue mengambil nilai KEY dari daftar "KEY=value" (hasil inspect
// container). Dipakai membaca ulang password DB pendamping yang sudah
// ada supaya start ulang tidak mengganti password di volume lama.
func envValue(env []string, key string) string {
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func randomPassword() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *server) containerIDOf(deploymentID int64) string {
	var cid string
	_ = s.db.QueryRow(`SELECT container_id FROM deployments WHERE id=$1`, deploymentID).Scan(&cid)
	return cid
}

// dockerCreateStart membuat container bernama name lalu menjalankannya.
// Container lama dengan nama sama dihapus dulu.
func dockerCreateStart(name string, body map[string]any) (string, error) {
	_, _, _ = dockerDo("DELETE", "/containers/"+name+"?force=true", nil)
	code, b, err := dockerDo("POST", "/containers/create?name="+name, body)
	if err != nil {
		return "", err
	}
	if code >= 300 {
		return "", fmt.Errorf("docker create %s %d: %s", name, code, strings.TrimSpace(string(b)))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(b, &created); err != nil || created.ID == "" {
		return "", fmt.Errorf("docker create %s: respons tidak dikenal", name)
	}
	code, b, err = dockerDo("POST", "/containers/"+created.ID+"/start", nil)
	if err != nil {
		return "", err
	}
	if code >= 300 && code != 304 { // 304 = sudah jalan
		return "", fmt.Errorf("docker start %s %d: %s", name, code, strings.TrimSpace(string(b)))
	}
	return created.ID, nil
}

// ensureWordPressDB menyiapkan network internal + volume + container
// MariaDB pendamping, lalu mengembalikan env WordPress yang menunjuk
// ke sana. Idempoten: pendamping yang sudah ada dipakai lagi (dan
// passwordnya dibaca dari inspect, bukan diganti), jadi stop/start
// tidak merusak database di volume.
func (s *server) ensureWordPressDB(deploymentID int64) ([]string, error) {
	netName := deployNetworkName(deploymentID)
	// Network internal: tidak ada NAT keluar; hanya app + db di dalamnya.
	code, b, err := dockerDo("POST", "/networks/create", map[string]any{
		"Name": netName, "Driver": "bridge", "Internal": true,
		"Labels": map[string]string{
			"minisumopod":            "true",
			"minisumopod.deployment": fmt.Sprint(deploymentID),
		},
	})
	if err != nil {
		return nil, err
	}
	if code >= 300 && code != 409 { // 409 = network sudah ada
		return nil, fmt.Errorf("docker network create %d: %s", code, strings.TrimSpace(string(b)))
	}
	// Volume data MariaDB (create yang sudah ada = sukses di Docker API).
	code, b, err = dockerDo("POST", "/volumes/create", map[string]any{
		"Name": dbVolumeName(deploymentID),
		"Labels": map[string]string{
			"minisumopod":            "true",
			"minisumopod.deployment": fmt.Sprint(deploymentID),
		},
	})
	if err != nil {
		return nil, err
	}
	if code >= 300 {
		return nil, fmt.Errorf("docker volume create %d: %s", code, strings.TrimSpace(string(b)))
	}

	dbName := dbContainerName(deploymentID)
	password := ""
	// Pendamping lama? Baca password dari env-nya, nyalakan lagi.
	if code, b, err := dockerDo("GET", "/containers/"+dbName+"/json", nil); err == nil && code == 200 {
		var inspect struct {
			Config struct {
				Env []string `json:"Env"`
			} `json:"Config"`
		}
		if json.Unmarshal(b, &inspect) == nil {
			password = envValue(inspect.Config.Env, "MARIADB_PASSWORD")
		}
		if password != "" {
			if code, b, err := dockerDo("POST", "/containers/"+dbName+"/start", nil); err != nil {
				return nil, err
			} else if code >= 300 && code != 304 {
				return nil, fmt.Errorf("docker start db %d: %s", code, strings.TrimSpace(string(b)))
			}
		}
	}
	if password == "" {
		// Belum ada pendamping (atau env-nya tidak terbaca): buat baru.
		// Volume lama yang passwordnya tidak diketahui tidak bisa
		// dipakai ulang — hanya terjadi bila container db dihapus
		// manual di luar aplikasi.
		password, err = randomPassword()
		if err != nil {
			return nil, err
		}
		_, _, _ = dockerDo("POST", "/images/create?fromImage="+mariadbImage, nil)
		if _, err := dockerCreateStart(dbName, buildDBContainerBody(deploymentID, password)); err != nil {
			return nil, err
		}
	}
	return []string{
		"WORDPRESS_DB_HOST=" + dbName,
		"WORDPRESS_DB_USER=wordpress",
		"WORDPRESS_DB_PASSWORD=" + password,
		"WORDPRESS_DB_NAME=wordpress",
	}, nil
}

// dockerRun membuat + menjalankan container aplikasi (plus pendamping
// database untuk WordPress); mengembalikan id + host port.
func (s *server) dockerRun(deploymentID int64, slug, image string, containerPort int) (string, int, error) {
	// Tarik image dulu (abaikan error: mungkin sudah ada lokal).
	_, _, _ = dockerDo("POST", "/images/create?fromImage="+image, nil)

	var env []string
	if needsDatabase(slug) {
		var err error
		env, err = s.ensureWordPressDB(deploymentID)
		if err != nil {
			return "", 0, fmt.Errorf("database pendamping: %w", err)
		}
	}

	appName := appContainerName(deploymentID)
	_, _, _ = dockerDo("DELETE", "/containers/"+appName+"?force=true", nil)
	code, b, err := dockerDo("POST", "/containers/create?name="+appName,
		s.buildAppContainerBody(deploymentID, slug, image, containerPort, env))
	if err != nil {
		return "", 0, err
	}
	if code >= 300 {
		return "", 0, fmt.Errorf("docker create %d: %s", code, strings.TrimSpace(string(b)))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(b, &created); err != nil || created.ID == "" {
		return "", 0, fmt.Errorf("docker create: respons tidak dikenal")
	}
	if needsDatabase(slug) {
		// Sambungkan app ke network internal SEBELUM start supaya nama
		// container db langsung bisa di-resolve. Port publik tetap lewat
		// bridge default (network internal tidak meneruskan port masuk).
		code, b, err = dockerDo("POST", "/networks/"+deployNetworkName(deploymentID)+"/connect",
			map[string]any{"Container": created.ID})
		if err != nil {
			return "", 0, err
		}
		if code >= 300 {
			return "", 0, fmt.Errorf("docker network connect %d: %s", code, strings.TrimSpace(string(b)))
		}
	}
	code, b, err = dockerDo("POST", "/containers/"+created.ID+"/start", nil)
	if err != nil {
		return "", 0, err
	}
	if code >= 300 && code != 304 {
		return "", 0, fmt.Errorf("docker start %d: %s", code, strings.TrimSpace(string(b)))
	}
	// Cek container tidak langsung crash (mis. entrypoint gagal):
	// deployment tidak boleh dilaporkan "running" padahal exited.
	// Worker juga memeriksa berkala untuk crash di kemudian hari.
	time.Sleep(800 * time.Millisecond)
	if st, err := dockerContainerState(created.ID); err == nil {
		if verdict := containerVerdict(st, 0); verdict == verdictFailed {
			return "", 0, fmt.Errorf("container langsung berhenti (status %s, exit code %d) — lihat log container", st.Status, st.ExitCode)
		}
	}
	// Baca host port hasil mapping acak.
	_, b, err = dockerDo("GET", "/containers/"+created.ID+"/json", nil)
	if err != nil {
		return created.ID, 0, nil
	}
	portKey := fmt.Sprintf("%d/tcp", containerPort)
	var inspect struct {
		NetworkSettings struct {
			Ports map[string][]struct {
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
		} `json:"NetworkSettings"`
	}
	hostPort := 0
	if json.Unmarshal(b, &inspect) == nil {
		if bindings := inspect.NetworkSettings.Ports[portKey]; len(bindings) > 0 {
			fmt.Sscanf(bindings[0].HostPort, "%d", &hostPort)
		}
	}
	return created.ID, hostPort, nil
}

// templateSlugOf membaca slug template deployment (untuk tahu apakah
// ada pendamping database yang ikut dikelola).
func (s *server) templateSlugOf(deploymentID int64) string {
	var slug string
	_ = s.db.QueryRow(
		`SELECT t.slug FROM deployments d JOIN templates t ON t.id = d.template_id
		 WHERE d.id = $1`, deploymentID).Scan(&slug)
	return slug
}

func (s *server) dockerStop(deploymentID int64) {
	if cid := s.containerIDOf(deploymentID); cid != "" {
		_, _, _ = dockerDo("POST", "/containers/"+cid+"/stop?t=5", nil)
	}
	if needsDatabase(s.templateSlugOf(deploymentID)) {
		_, _, _ = dockerDo("POST", "/containers/"+dbContainerName(deploymentID)+"/stop?t=10", nil)
	}
}

func (s *server) dockerRemove(deploymentID int64) {
	withDB := needsDatabase(s.templateSlugOf(deploymentID))
	if cid := s.containerIDOf(deploymentID); cid != "" {
		_, _, _ = dockerDo("DELETE", "/containers/"+cid+"?force=true", nil)
	}
	// Nama deterministik juga dibersihkan (container_id bisa basi).
	_, _, _ = dockerDo("DELETE", "/containers/"+appContainerName(deploymentID)+"?force=true", nil)
	if withDB {
		_, _, _ = dockerDo("DELETE", "/containers/"+dbContainerName(deploymentID)+"?force=true&v=true", nil)
		_, _, _ = dockerDo("DELETE", "/networks/"+deployNetworkName(deploymentID), nil)
		_, _, _ = dockerDo("DELETE", "/volumes/"+dbVolumeName(deploymentID), nil)
	}
}

func (s *server) dockerLogs(deploymentID int64) []string {
	cid := s.containerIDOf(deploymentID)
	if cid == "" {
		return nil
	}
	code, b, err := dockerDo("GET", "/containers/"+cid+"/logs?stdout=1&stderr=1&tail=100", nil)
	if err != nil || code >= 300 {
		return nil
	}
	// Frame log Docker: header 8 byte per chunk (non-TTY). Buang header.
	var lines []string
	for len(b) >= 8 {
		size := int(b[4])<<24 | int(b[5])<<16 | int(b[6])<<8 | int(b[7])
		b = b[8:]
		if size > len(b) {
			size = len(b)
		}
		for _, l := range strings.Split(strings.TrimRight(string(b[:size]), "\n"), "\n") {
			if l != "" {
				lines = append(lines, l)
			}
		}
		b = b[size:]
	}
	if len(lines) > 100 {
		lines = lines[len(lines)-100:]
	}
	return lines
}

// containerState: potongan State dari inspect container Docker.
type containerState struct {
	Status   string // created|running|paused|restarting|exited|dead
	Running  bool
	ExitCode int
}

func parseContainerState(body []byte) (containerState, error) {
	var inspect struct {
		State struct {
			Status   string `json:"Status"`
			Running  bool   `json:"Running"`
			ExitCode int    `json:"ExitCode"`
		} `json:"State"`
	}
	if err := json.Unmarshal(body, &inspect); err != nil {
		return containerState{}, err
	}
	return containerState{
		Status: inspect.State.Status, Running: inspect.State.Running,
		ExitCode: inspect.State.ExitCode,
	}, nil
}

// dockerContainerState meng-inspect container; error bila Docker
// tidak terjangkau atau container tidak ada (404 dibedakan lewat
// errContainerGone supaya worker bisa menandai failed, sedangkan
// Docker mati sesaat tidak boleh memalsukan kegagalan).
var errContainerGone = fmt.Errorf("container tidak ditemukan di Docker")

func dockerContainerState(containerID string) (containerState, error) {
	code, b, err := dockerDo("GET", "/containers/"+containerID+"/json", nil)
	if err != nil {
		return containerState{}, err
	}
	if code == 404 {
		return containerState{}, errContainerGone
	}
	if code >= 300 {
		return containerState{}, fmt.Errorf("docker inspect %d", code)
	}
	return parseContainerState(b)
}

type healthVerdict int

const (
	verdictOK healthVerdict = iota
	verdictWait
	verdictFailed
)

// containerVerdict menilai kesehatan container deployment running.
// age = lama sejak deployment terakhir berubah status (untuk masa
// tenggang status transisi). exited/dead selalu gagal; status
// transisi (created/restarting/paused) ditunggu sampai 2 menit.
func containerVerdict(st containerState, age time.Duration) healthVerdict {
	if st.Running || st.Status == "running" {
		return verdictOK
	}
	switch st.Status {
	case "exited", "dead":
		return verdictFailed
	case "created", "restarting", "paused":
		if age > 2*time.Minute {
			return verdictFailed
		}
		return verdictWait
	default:
		if age > 2*time.Minute {
			return verdictFailed
		}
		return verdictWait
	}
}
