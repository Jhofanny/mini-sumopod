package main

// Backend docker asli lewat Docker API di unix socket
// /var/run/docker.sock (tanpa dependensi tambahan). Hanya aktif bila
// DEPLOY_BACKEND=docker. Keamanan:
// - image hanya dari katalog template (allowlist), bukan input user
// - limit CPU/memori, label minisumopod; port di 127.0.0.1 saja,
//   kecuali DEPLOY_PUBLIC_HOST diisi -> bind 0.0.0.0 + URL publik
// - nama container dari id deployment, bukan nama bebas user

import (
	"bytes"
	"context"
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

func (s *server) containerIDOf(deploymentID int64) string {
	var cid string
	_ = s.db.QueryRow(`SELECT container_id FROM deployments WHERE id=$1`, deploymentID).Scan(&cid)
	return cid
}

// dockerRun membuat + menjalankan container; mengembalikan id + host port.
func (s *server) dockerRun(deploymentID int64, name, image string, containerPort int) (string, int, error) {
	// Tarik image dulu (abaikan error: mungkin sudah ada lokal).
	_, _, _ = dockerDo("POST", "/images/create?fromImage="+image, nil)

	portKey := fmt.Sprintf("%d/tcp", containerPort)
	createBody := map[string]any{
		"Image": image,
		"Labels": map[string]string{
			"minisumopod":            "true",
			"minisumopod.deployment": fmt.Sprint(deploymentID),
		},
		"ExposedPorts": map[string]any{portKey: map[string]any{}},
		"HostConfig": map[string]any{
			"PortBindings": map[string]any{
				portKey: []map[string]string{{"HostIp": s.deployBindIP(), "HostPort": ""}},
			},
			"Memory":      512 << 20,   // 512 MB
			"NanoCpus":    500_000_000, // 0.5 CPU
			"CapDrop":     []string{"ALL"},
			"SecurityOpt": []string{"no-new-privileges"},
			"PidsLimit":   256,
		},
	}
	cname := fmt.Sprintf("minisumopod-%d", deploymentID)
	// Bersihkan container lama dengan nama sama (start ulang).
	_, _, _ = dockerDo("DELETE", "/containers/"+cname+"?force=true", nil)

	code, b, err := dockerDo("POST", "/containers/create?name="+cname, createBody)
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
	code, b, err = dockerDo("POST", "/containers/"+created.ID+"/start", nil)
	if err != nil {
		return "", 0, err
	}
	if code >= 300 {
		return "", 0, fmt.Errorf("docker start %d: %s", code, strings.TrimSpace(string(b)))
	}
	// Baca host port hasil mapping acak.
	_, b, err = dockerDo("GET", "/containers/"+created.ID+"/json", nil)
	if err != nil {
		return created.ID, 0, nil
	}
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

func (s *server) dockerStop(deploymentID int64) {
	if cid := s.containerIDOf(deploymentID); cid != "" {
		_, _, _ = dockerDo("POST", "/containers/"+cid+"/stop?t=5", nil)
	}
}

func (s *server) dockerRemove(deploymentID int64) {
	if cid := s.containerIDOf(deploymentID); cid != "" {
		_, _, _ = dockerDo("DELETE", "/containers/"+cid+"?force=true", nil)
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
