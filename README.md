# mini-SumoPod

Tiruan kecil SumoPod untuk seleksi magang — login/register, topup saldo
(sandbox), deploy container, jualan AI. Stack: **Go + React + Postgres +
Redis**. Rencana lengkapnya ada di [RENCANA.md](RENCANA.md).

Status: **Fase 1 — Login / Register selesai + terverifikasi** (repo Git,
API Go, React + Vite, Postgres + Redis lokal; daftar → login → dashboard
email + saldo Rp0 → logout mencabut token).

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
# Sekali saja: buat backend/.env (JWT_SECRET random + koneksi DB/Redis).
# File ini sudah di-gitignore — JANGAN pernah commit.
test -f .env || { PW=$(grep '^POSTGRES_PASSWORD=' ../.env | cut -d= -f2-); printf 'DATABASE_URL=postgres://sumopod:%s@localhost:5432/sumopod?sslmode=disable\nREDIS_ADDR=localhost:6379\nJWT_SECRET=%s\n' "$PW" "$(openssl rand -hex 32)" > .env; chmod 600 .env; }
go run .
# -> API jalan di http://localhost:8080
# -> curl http://localhost:8080/health  (balas {"ok": true})

# 3. Frontend React (terminal ketiga)
cd frontend
npm run dev
# -> buka http://localhost:5173 — halaman login/daftar; setelah login
#    tampil dashboard (email + saldo Rp0).
#    Panggilan /api dan /auth diteruskan Vite ke API Go, jadi tanpa CORS.
#    Catatan: kalau vite.config.js diubah, restart `npm run dev`.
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

## Endpoint (Fase 1 — auth)

| Endpoint | Cara | Balasan |
|---|---|---|
| `POST /auth/register` | `{email, password}` (password ≥ 8 karakter) | 201 `{id, email, balance, created_at}`; email sudah ada → 409 |
| `POST /auth/login` | `{email, password}` | 200 `{token, user}`; salah → 401 |
| `GET /auth/me` | header `Authorization: Bearer <token>` | 200 `{id, email, balance, created_at}`; tanpa token/token dicabut → 401 |
| `POST /auth/logout` | header `Authorization: Bearer <token>` | 200 `{"ok": true}` — sesi dihapus dari Redis, token lama langsung ditolak |

Keamanan: password hanya tersimpan sebagai hash bcrypt (tidak pernah
polos); JWT HS256 (`JWT_SECRET` di `backend/.env`); tiap login membuat
sesi di Redis (`session:<jti>`, TTL 24 jam) dan `/auth/me` memeriksa
sesi itu, jadi logout benar-benar mencabut token.

## Struktur

```
mini-sumopod/
├── RENCANA.md          # rencana proyek (6 bagian)
├── backend/            # Go, stdlib net/http + bcrypt/JWT/driver Postgres/Redis
│   ├── go.mod
│   ├── main.go         # GET /health dan /api/health -> {"ok": true}
│   ├── config.go       # baca backend/.env
│   ├── db.go           # koneksi Postgres + migrasi (embed)
│   ├── auth.go         # POST /auth/register|login|logout, GET /auth/me
│   ├── migrations/001_users.sql  # tabel users (email unik, hash bcrypt, saldo)
│   └── .env            # JWT_SECRET + DATABASE_URL + REDIS_ADDR (tidak di-commit)
├── frontend/           # React + Vite (npm run dev, port 5173)
│   ├── vite.config.js  # proxy /api dan /auth -> localhost:8080
│   └── src/App.jsx     # Login / Register / Dashboard (tanpa router)
├── docker-compose.yml  # Postgres 16 + Redis 7 lokal
└── .env.example        # contoh variabel rahasia (salin jadi .env)
```

## Aturan

- Rahasia (password DB, API key) hanya di `.env`, tidak pernah masuk Git.
- Repo ini lokal saja — tidak ada repo GitHub.
