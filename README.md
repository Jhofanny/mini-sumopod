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
