# mini-SumoPod

Tiruan kecil [SumoPod](https://sumopod.com) untuk tugas seleksi magang:
daftar/login, topup saldo (sandbox), deploy container dari template, dan
jualan AI lewat API key — dalam satu saldo rupiah. Stack yang sama dengan
SumoPod asli: **Go + React (Vite) + Postgres + Redis**.

> **Jujur soal demo ini:** pembayaran adalah **sandbox** (uang tidak asli),
> deployment lokal berjalan di **backend simulasi** yang dilabeli jelas
> (mode Docker asli tersedia untuk host ber-Docker), dan model AI adalah
> **mock demo** dengan arsitektur provider yang siap dicolok penyedia asli.
> Bukan layanan SumoPod resmi.

**Preview live (VPS cadangan, mode Docker asli):**
https://minisumopod.my.id — daftar sendiri, topup
sandbox, deploy container beneran, beli kuota AI demo. Screenshot
verifikasi di `shots-vps/` dan `shots-domain/`.

## Fitur

| Fitur | Isi |
|---|---|
| **Akun** | Register/login, password bcrypt, JWT HS256 + sesi Redis (logout benar-benar mencabut token) |
| **Topup saldo** | Tagihan QRIS/VA sandbox, tombol simulasi bayar + webhook sandbox bersecret, idempotency anti double-credit, ledger saldo lengkap |
| **Deploy container** | Katalog template (n8n, Uptime Kuma, WordPress, Static Web), prabayar per jam dari saldo, status creating→running, URL, log, stop/start/hapus, perpanjangan otomatis atau berhenti saat saldo habis |
| **Jualan AI** | Katalog model demo, beli paket kuota token pakai saldo, API key `sk-mini-…` tampil sekali (tersimpan sebagai hash), endpoint chat **kompatibel OpenAI** (`POST /v1/chat/completions`), kuota terpotong per pemakaian, riwayat usage |

Keamanan: otorisasi kepemilikan semua resource (anti-IDOR, 404 untuk milik
orang lain), debit saldo selalu atomik bersyarat dalam transaksi Postgres,
ledger `UNIQUE(kind, ref)`, rate limit Redis (per IP asli di belakang
proxy tepercaya + per akun), batas ukuran body, field JSON tak dikenal
ditolak, header keamanan + CSP, rahasia hanya dari environment (secret
pendek/placeholder ditolak saat start). Deploy yang gagal sebelum jalan
di-refund penuh, container crash di-refund pro-rata sisa periode; kuota
AI direservasi atomik sebelum provider dipanggil.

## Arsitektur

```
React (Vite) ──HTTPS/JSON──▶ Go API (stdlib net/http)
                                ├── Postgres  users, wallet_ledger, topups,
                                │             deployments, ai quota/keys/usage
                                ├── Redis     sesi login, rate limit
                                └── Worker    status deployment, billing per jam
                                              (simulated | Docker API)
```

Backend sengaja memakai stdlib Go; dependensi luar hanya bcrypt, JWT,
driver Postgres, dan client Redis.

## Menjalankan

### Cara cepat — Docker Compose (mesin/VPS normal)

```bash
cp .env.example .env          # isi password + secret acak
docker compose up -d --build  # postgres + redis + backend + frontend
# buka http://localhost:5173
```

Untuk deploy container **asli**, set `DEPLOY_BACKEND=docker` dan aktifkan
mount `/var/run/docker.sock` pada service backend di `docker-compose.yml`
(lihat komentar di file itu). Backend berjalan sebagai user non-root
(uid 10001), jadi ia juga butuh `group_add` berisi gid grup `docker` di
host supaya boleh membuka socket — cek dengan `getent group docker`
(di satu VPS contoh gid-nya 998; host lain bisa berbeda). Tanpa itu
deploy docker gagal `permission denied` saat membuka socket.
Peringatan: akses Docker socket setara root host — hanya untuk host
demo terisolasi, jangan pernah di host yang juga menjalankan layanan
produksi lain. Container tenant berjalan di network bridge sendiri per
deployment (tidak bisa saling menghubungi). Firewall host tersedia di
`deploy/firewall-tenant.sh` (+ unit systemd
`deploy/minisumopod-firewall.service`, dijalankan juga via cron tiap
menit untuk network tenant baru): chain `DOCKER-USER` memblokir tujuan
`169.254.0.0/16`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` dari
bridge Docker, dan chain `INPUT` memblokir container mencapai IP host
sendiri (jalur ini tidak melewati FORWARD). Pengecualian: koneksi
balasan dan trafik intra-subnet satu network (frontend→backend,
WordPress→MariaDB). Teruji dari container tenant 2026-12-14:
metadata/privat/host terblokir, internet publik tetap jalan.

Catatan template mode docker: semua container `CapDrop ALL` dengan
capability minimal per template (WordPress dapat cap file/uid +
`NET_BIND_SERVICE`; n8n, Uptime Kuma, dan Static Web tanpa capability —
Static Web memakai `nginxinc/nginx-unprivileged:alpine` port 8080
karena `nginx:alpine` crash tanpa `CHOWN`). Worker memeriksa container
yang `running` secara berkala: container yang exited/hilang ditandai
`failed` + log dan penagihannya berhenti, bukan dibiarkan `running`
palsu.

### Cara dev tanpa Docker

VM pengembangan proyek ini tidak bisa menjalankan Docker, jadi Postgres +
Redis dijalankan native; port-nya sama sehingga kode tidak berubah:

```bash
sudo apt-get install -y postgresql redis-server
service postgresql start
redis-server /etc/redis/redis.conf --daemonize yes
su postgres -c "psql -c \"CREATE USER sumopod WITH PASSWORD 'devpassword';\""
su postgres -c "createdb -O sumopod sumopod"

# backend (terminal 1)
export PATH=$HOME/workspace/tools/go/bin:$PATH
cd backend && cp .env.example .env   # sesuaikan DATABASE_URL + JWT_SECRET
go run .                              # API di http://localhost:8080

# frontend (terminal 2)
cd frontend && npm install && npm run dev   # http://localhost:5173
```

## Konfigurasi (environment)

| Variabel | Default | Arti |
|---|---|---|
| `DATABASE_URL` | — (wajib) | Koneksi Postgres |
| `REDIS_ADDR` | `localhost:6379` | Alamat Redis |
| `REDIS_PASSWORD` | — | Password Redis (compose: wajib, Redis `requirepass`) |
| `TRUST_PROXY` | `false` | `true` hanya bila backend hanya dijangkau lewat reverse proxy sendiri yang menimpa `X-Real-IP`/`X-Forwarded-For` (compose mengaturnya) |
| `JWT_SECRET` | — (wajib) | Secret tanda tangan JWT |
| `SANDBOX_MODE` | `true` | Izinkan tombol simulasi bayar topup |
| `SANDBOX_WEBHOOK_SECRET` | — | Kunci HMAC webhook sandbox (acak ≥32 karakter) |
| `DEPLOY_BACKEND` | `simulated` | `simulated` atau `docker` |
| `DEPLOY_PUBLIC_HOST` | — (kosong) | Host publik deployment docker, mis. IP VPS. Terisi: container bind `0.0.0.0` port acak, URL `http://<host>:<port>`. Kosong: bind `127.0.0.1`, URL `http://localhost:<port>` |
| `BILLING_PERIOD_SECONDS` | `3600` | Periode tagihan deployment (harga per jam) |
| `AI_PROVIDER` | `mock` | Provider AI (mock demo; siap diganti asli) |

## API ringkas

```
POST /auth/register | /auth/login | /auth/logout     GET /auth/me
GET  /api/wallet                  POST/GET /api/topups
POST /api/topups/{id}/simulate-pay        (sandbox)
POST /webhooks/payment-sandbox            (X-Sandbox-Timestamp + X-Sandbox-Signature:
                                           sha256=<HMAC "<timestamp>.<body>">)
GET  /api/templates               POST/GET /api/deployments
POST /api/deployments/{id}/stop|start     DELETE /api/deployments/{id}
GET  /api/deployments/{id}/logs
GET  /api/ai/models               POST /api/ai/purchase   GET /api/ai/quota
POST/GET /api/ai/keys             DELETE /api/ai/keys/{id}
POST /v1/chat/completions         (Bearer sk-mini-…, OpenAI-compatible)
GET  /api/ai/usage
```

Streaming juga didukung ala OpenAI: kirim `"stream": true` untuk
menerima chunk SSE `chat.completion.chunk` diakhiri `data: [DONE]`
(tambah `"stream_options": {"include_usage": true}` untuk chunk usage
terakhir). Kuota direservasi (perkiraan prompt + `max_tokens`, default
1024) sebelum provider dipanggil lalu disesuaikan ke pemakaian aktual;
kuota kurang dijawab `402` JSON tanpa memanggil provider.

Contoh memakai API key AI:

```bash
curl http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer sk-mini-…" \
  -H "Content-Type: application/json" \
  -d '{"model":"mini-chat-1","messages":[{"role":"user","content":"Halo!"}]}'
```

## Tes

```bash
cd backend && go vet ./... && go test ./...
```

26 tes (integrasi Postgres + Redis asli, database `sumopod_test`
dibuat otomatis, plus unit logika Docker): idempotency topup + replay
tidak double-credit, webhook secret/HMAC/nominal, anti-IDOR, rate
limit, deploy saldo kurang/stop/start/perpanjangan, URL publik
deployment, builder WordPress+MariaDB pendamping, capability per
template, verdict container exited -> failed, beli kuota, chat
memotong kuota, streaming SSE kuota sekali, key revoke.

Alur UI juga diverifikasi end-to-end dengan Playwright (desktop 1440 + HP
390, overflow 0): daftar → topup sandbox → deploy → berjalan → beli kuota
→ buat API key → chat streaming. Screenshot awal di `shots-final/`.

## Batasan demo (sengaja, ditulis jujur)

- Pembayaran sandbox: tidak ada uang asli; webhook memakai HMAC-SHA256
  atas `"<timestamp>.<body mentah>"` dengan jendela 5 menit (secret
  statis ditolak), dan kreditnya idempoten terhadap replay.
- Mode `simulated`: container tidak benar-benar jalan — status, URL
  `*.demo.local`, dan log dilabeli simulasi. Mode `docker` menjalankan
  container asli dari allowlist template dengan limit CPU/RAM/swap/pids,
  log berotasi, network sendiri per deployment, tanpa privileged/host
  mount; belum teruji di VM dev (Docker tidak bisa jalan di sana),
  perlu uji di host ber-Docker. Sisa risiko jujur: `docker.sock` setara
  root host demo; disk container belum berkuota (hanya log yang
  dibatasi); password DB WordPress terlihat lewat `docker inspect`
  oleh siapa pun yang punya akses Docker host; nama deployment belum
  unik global antar user. Image katalog + MariaDB sudah dipin ke
  digest persis (migrasi 008, 2026-12-14) dan sesi login memakai
  cookie `HttpOnly` + `SameSite=Lax` + header anti-CSRF
  `X-Mini-Client` untuk mutasi (JWT tidak lagi di `localStorage`;
  Bearer tetap diterima untuk klien API).
- AI mock: jawaban demo deterministik, token dihitung perkiraan; provider
  asli tinggal mengimplementasikan interface di `backend/provider.go`.
- WordPress (mode `docker`) berjalan dengan container MariaDB
  pendamping per deployment: network internal khusus deployment itu
  (database tanpa port publik), volume data sendiri, password acak
  per deployment; stop/start/hapus ikut mengelola pendampingnya dan
  start ulang memakai password lama dari container pendamping supaya
  data di volume tetap bisa dibuka. Batasan jujur: logika ini baru
  teruji unit (builder container/nama/env) karena VM dev tidak bisa
  menjalankan Docker — uji end-to-end perlu host ber-Docker; file
  WordPress (tema/plugin/upload) belum punya volume sendiri, jadi
  yang awet antar start ulang adalah databasenya; sesaat setelah
  deploy, WordPress bisa menampilkan error koneksi database sampai
  MariaDB selesai inisialisasi (refresh saja). Mode `simulated`
  melabeli pendamping ini sebagai simulasi di log.

## Struktur

```
backend/    Go API: auth, wallet/topup, deploy+worker, AI, migrasi SQL, tes
frontend/   React + Vite: landing, dashboard, topup, deploy, AI, riwayat
docker-compose.yml, backend/Dockerfile, frontend.Dockerfile
RENCANA.md  rencana awal + hasil riset SumoPod
shots-final/ screenshot verifikasi alur lengkap
```

Dibuat oleh Meyzel Jhofany Yuana untuk seleksi magang SumoPod.
