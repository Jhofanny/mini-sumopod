# mini-SumoPod

Tiruan kecil SumoPod untuk seleksi magang — login/register, topup saldo
(sandbox), deploy container, jualan AI. Stack: **Go + React + Postgres +
Redis**. Rencana lengkapnya ada di [RENCANA.md](RENCANA.md).

Status: **Fase 0 — Fondasi** (repo Git, API Go, React + Vite, Postgres +
Redis lokal). Belum ada fitur user.

## Yang terpasang

- Go 1.27.4 di `~/workspace/tools/go` (bukan di /usr/local, supaya tidak
  hilang kalau VM diganti)
- Node v24 + npm 10
- Docker (docker.io + docker-compose-plugin, instal via apt) — untuk
  Postgres + Redis lokal

## Cara menjalankan (3 terminal)

```bash
# 1. Database + cache (dari root repo)
cp .env.example .env   # sekali saja, kalau belum ada .env
docker compose up -d
docker compose ps      # postgres + redis harus Up (healthy)

# 2. Backend Go (terminal kedua)
export PATH=$HOME/workspace/tools/go/bin:$PATH
cd backend
go run .
# -> API jalan di http://localhost:8080
# -> curl http://localhost:8080/health  (balas {"ok": true})

# 3. Frontend React (terminal ketiga)
cd frontend
npm run dev
# -> buka http://localhost:5173 — halaman menampilkan "API: OK"
#    (panggilan /api/health diteruskan Vite ke API Go, jadi tanpa CORS)
```

Berhenti: `docker compose down` (data Postgres/Redis tersimpan di volume
Docker, tidak hilang).

## Catatan: Docker tidak bisa jalan di VM ini

VM ini membatasi syscall yang dibutuhkan Docker (tidak ada CAP_SYS_ADMIN:
daemon gagal bikin NAT iptables, overlayfs gagal mount, dan runc gagal
membuat session key — container tidak bisa start sama sekali, walau
daemon-nya jalan dengan `--iptables=false --bridge=none
--storage-driver=vfs`). Jadi `docker-compose.yml` di atas dipakai nanti
di mesin/VPS normal, sedangkan di VM ini Postgres + Redis dijalankan
langsung via apt:

```bash
# Instal sekali saja
sudo apt-get install -y postgresql redis-server

# Jalankan (sekali saja setelah instal / setelah VM restart)
sudo systemctl start postgresql redis-server

# Buat user + database yang sama seperti di docker-compose.yml
sudo -u postgres psql -c "CREATE USER sumopod WITH PASSWORD 'devpassword';"
sudo -u postgres psql -c "CREATE DATABASE sumopod OWNER sumopod;"

# Cek
pg_isready                 # -> /var/run/postgresql:5432 - accepting connections
redis-cli ping             # -> PONG
psql "postgresql://sumopod:devpassword@localhost:5432/sumopod" -c "SELECT 1;"
```

Port-nya sama seperti compose (Postgres :5432, Redis :6379), jadi kode Go
nantinya tidak perlu diubah saat pindah ke Docker.

## Struktur

```
mini-sumopod/
├── RENCANA.md          # rencana proyek (6 bagian)
├── backend/            # Go, stdlib net/http saja (Fase 0)
│   ├── go.mod
│   └── main.go         # GET /health dan /api/health -> {"ok": true}
├── frontend/           # React + Vite (npm run dev, port 5173)
│   ├── vite.config.js  # proxy /api -> localhost:8080
│   └── src/App.jsx     # tampilkan status API Go
├── docker-compose.yml  # Postgres 16 + Redis 7 lokal
└── .env.example        # contoh variabel rahasia (salin jadi .env)
```

## Aturan

- Rahasia (password DB, API key) hanya di `.env`, tidak pernah masuk Git.
- Repo ini lokal saja — tidak ada repo GitHub.
