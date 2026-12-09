# Rencana Proyek: mini-SumoPod

> Tujuan: membangun tiruan kecil SumoPod sebagai bukti kemampuan untuk
> seleksi magang di SumoPod. Bukan klon penuh — cukup 4 fitur inti yang
> diminta founder, dibuat dengan stack yang sama: **Go + React + Postgres
> + Redis**. Dokumen ini rencana saja; belum ada kode.

Dibuat: 2026-12-09. Status: rencana, belum mulai coding.

> **Domain: minisumopod.my.id** — dibeli user 2026-12-09. DNS masih di
> default registrar (belum diarahkan ke server). Rencana hosting demo:
> VPS utama 104.64.211.208 — A record `@` + `www` → 104.64.211.208,
> nginx + Let's Encrypt saat demo siap deploy.

---

## 1. SumoPod itu apa (hasil riset, 2026-12-09)

**SumoPod** adalah platform cloud Indonesia untuk developer — daftar,
top up saldo rupiah, lalu deploy aplikasi/container atau sewa VPS dalam
hitungan detik. Tagline di situsnya: *"Deploy Applications in 15
Seconds!"*.

| Fakta | Isi | Sumber |
|---|---|---|
| Perusahaan | PT Koding Kreasi Indonesia (nama dagang KodingWorks), didirikan Ariaseta Setia Alam, 2025 | 1001startup.id |
| Kantor | Semarang (Forus Space, Jl. Semeru Raya No. 22, Gajahmungkur) | 1001startup.id |
| Tim | ~11 orang (halaman LinkedIn KodingWorks) | 1001startup.id |
| Pengguna | 50.000 user dalam 12 bulan pertama (blog founder, Apr 2026); 100.000+ user menurut video Builder's Story | 1001startup.id, YouTube |
| Layanan | Container/app 1-klik (n8n, OpenClaw, WhatsApp gateway/WAHA, WordPress), VPS murah, SumoPod AI (API model AI) | sumopod.com, matthewswong.com |
| Infrastruktur | Kapasitas dari Tencent Cloud & Cloudeka (Lintasarta), region Jakarta/Singapura | matthewswong.com |
| Harga VPS | 2 vCPU / 2 GB mulai ~Rp36–60 ribu/bulan, tagihan rupiah | matthewswong.com |
| Partner AI | OpenAI, Claude, GLM, Kimi, DeepSeek, Netra Runtime | sumopod.com |

### Fitur utama SumoPod (yang ditiru di versi mini)

1. **Akun + saldo (Billing)** — daftar, login, top up saldo rupiah.
   Saldo dipakai untuk bayar VPS/container. Saldo AI terpisah (dalam USD).
2. **Deploy container 1-klik** — pilih template aplikasi (n8n, OpenClaw,
   WordPress, Uptime Kuma…), klik deploy, aplikasi jalan dalam ~15 detik
   dan dapat URL sendiri.
3. **VPS** — sewa server virtual, pilih spek (vCPU/RAM/disk), bayar bulanan.
4. **SumoPod AI** — jualan akses model AI lewat API: user top up AI
   Balance, buat API key (`sk-...`, tampil sekali saja), lalu pakai
   50+ model (GPT, Claude, Gemini, DeepSeek, Qwen, Kimi, GLM) dengan
   harga per token. Key bisa dibatasi budget dan modelnya.
   (Sumber: docs.sumopod.com — "Creating an API Key", "Top Up AI Balance".)
5. **Pembayaran lokal** — top up pakai QRIS dan payment gateway lokal
   (ada "SumoPod Managed Payment" sandbox untuk percobaan).

### Syarat seleksi magang (postingan LinkedIn Ariaseta Setia Alam, 2026-12-09)

> "Magang di SumoPod? … Seleksinya gampang, bikin kayak sumopod dulu,
> bisa login/register, bisa topup saldo (bisa pake managed payment
> sandbox sumopod), bisa deploy container, bisa jualan AI. Atau bisa usil
> nyari celah sumopod.com juga boleh, kirim laporannya ntar ya.
> Pengalaman 1-2 hari udah pada bisa jadi, backend golang, frontend
> react vite, database postgres, cache redis."

Fakta magang dari postingan yang sama:

- Uang saku **Rp1,5–5 juta/bulan**, jam kerja **08.00–17.00**
  (termasuk istirahat). Magang dibayar, bukan magang gratis.
- **Onsite saja, Jakarta/Semarang** — tidak ada remote.
- Progress boleh dikirim lewat email, sekalian ceritakan blocker-nya —
  founder bilang bisa bantu, tapi harus ada progress dulu.
- Kalau sudah jadi dan siap interview: kirim **CV + progress** ke
  **ariaseta@sumopod.com**.
- Infra gratis untuk POC (dari founder sendiri): frontend di Cloudflare
  Pages, backend di VPS gratisan, database di Neon/Supabase.

Sumber: https://www.linkedin.com/posts/ariaseta_sumopod-container-and-application-management-activity-7536334221087440896-pnbP

**Catatan jujur:** "1–2 hari udah bisa jadi" itu untuk orang yang
**sudah biasa Go + React**. Untuk pemula yang baru pertama kali pegang
keduanya, wajar butuh lebih lama — lihat timeline di bagian 5.

---

## 2. Arsitektur mini-SumoPod

### Gambaran besar (analogi dari yang sudah kamu kuasai)

Kamu sudah bangun toko Flask + SQLite. Mini-SumoPod itu pola yang sama,
hanya bahannya diganti:

| Bagian | Di proyek Flask kamu | Di mini-SumoPod | Bedanya apa |
|---|---|---|---|
| Backend | Python + Flask | **Go** (pakai framework ringan, mis. Gin atau stdlib `net/http`) | Go itu bahasa yang di-compile (jadi file program biner), lebih cepat, dan dipakai luas untuk backend cloud. Sintaksnya beda dari Python, tapi logikanya sama: terima request → cek auth → baca/tulis DB → balas JSON. |
| Frontend | HTML + JS polos (Jinja) | **React + Vite** | React itu JS yang dipecah jadi "komponen" (mis. komponen `LoginForm`, `SaldoCard`). Vite itu alat build-nya (pengganti "buka file HTML langsung"). Sekali paham komponen + state, sisanya mirip. |
| Database | SQLite (file) | **Postgres** | Sama-sama SQL. Bedanya Postgres itu server database beneran (jalan sebagai service, bisa diakses banyak koneksi), sedangkan SQLite cuma file. Query-nya hampir sama. |
| Cache | — (belum ada) | **Redis** | Penyimpanan super cepat di memori. Dipakai untuk: sesi login (token), rate limit, dan cache daftar template — supaya tidak bolak-balik query Postgres untuk data yang jarang berubah. |
| Pembayaran | Tripay sandbox + webhook | **SumoPod Managed Payment sandbox** (atau Tripay sandbox sebagai cadangan) | Polanya sama seperti yang sudah kamu buat: buat invoice → user "bayar" (simulasi) → webhook/callback → saldo bertambah. |

### Bagaimana tiap bagian terhubung

```
┌──────────────┐   HTTPS/JSON    ┌──────────────────┐
│  React (Vite)│ ─────────────▶  │  Go API server   │
│  (browser)   │ ◀─────────────  │  (REST, JSON)    │
└──────────────┘   token JWT     └──────┬───────────┘
                                        │
                        ┌───────────────┼───────────────┐
                        ▼               ▼               ▼
                 ┌────────────┐  ┌───────────┐  ┌────────────┐
                 │  Postgres  │  │   Redis   │  │  (opsional)│
                 │  users,    │  │  sesi,    │  │  Docker di │
                 │  saldo,    │  │  cache,   │  │  VPS untuk │
                 │  order,    │  │  rate     │  │  deploy    │
                 │  deploy,   │  │  limit    │  │  beneran   │
                 │  api keys  │  │           │  │  (fase 3)  │
                 └────────────┘  └───────────┘  └────────────┘
```

Alur satu request (contoh: user klik "Deploy n8n"):

1. React kirim `POST /api/deployments` + token JWT di header.
2. Go cek token (valid? user siapa? saldonya cukup? — harga dihitung
   per jam dari Redis cache).
3. Go tulis baris baru ke Postgres (`deployments`, status `creating`),
   potong saldo user.
4. Go balas JSON ke React → React tampilkan status "Creating…", lalu
   polling `GET /api/deployments/:id` tiap beberapa detik sampai status
   jadi `running` + dapat URL.
5. Status berubah `creating → running` oleh worker sederhana di Go
   (simulasi) — atau, kalau mau naik level, oleh Docker beneran di VPS.

### Struktur repo (rencana)

```
mini-sumopod/
├── backend/            # Go: main.go, handler auth/billing/deploy/ai,
│                       #   db Postgres, Redis client, migrasi SQL
├── frontend/           # React + Vite + TypeScript (opsional TS):
│                       #   pages Login, Register, Dashboard, Topup,
│                       #   Deploy, AI Keys
├── docker-compose.yml  # Postgres + Redis lokal untuk dev
└── README.md           # cara jalanin + link demo
```

### Aturan main selama membangun

- Satu fitur selesai + dites dulu, baru lanjut ke fitur berikut.
  Jangan bangun 4 fitur sekaligus setengah-setengah.
- Rahasia (API key, password DB) hanya di file `.env`, tidak pernah
  masuk Git. Sama seperti aturan di semua proyek kamu.
- Tiap fase ditutup dengan: commit Git + demo jalan + catatan apa yang
  dipelajari (buat bahan email progress ke founder).

---

## 3. Urutan fitur (dari yang paling kecil dulu)

Urutan ini dipilih supaya tiap langkah berdiri di atas langkah
sebelumnya — tidak ada fitur yang butuh sesuatu yang belum dibangun.

### Fase 0 — Fondasi (setup, bukan fitur user)

**Yang dibangun:** Go terpasang (sudah ada di `~/workspace/tools/go`),
Node.js + Vite, Docker Compose berisi Postgres + Redis lokal, repo Git,
"Hello World": Go balas `{"ok": true}` dan React menampilkannya.

**Kenapa dulu:** semua fase butuh fondasi ini. Kalau fondasi goyah
(koneksi DB tidak jalan, CORS error), semua fitur di atasnya ikut macet.

**Selesai kalau:** `docker compose up` → Postgres + Redis jalan;
`go run .` → API balas OK; `npm run dev` → halaman React tampil.

### Fase 1 — Login / Register

**Yang dibangun:**

- Tabel `users` (email, password hash bcrypt, saldo, dibuat kapan).
- Endpoint Go: `POST /auth/register`, `POST /auth/login`
  (balas JWT), `GET /auth/me`.
- Halaman React: Register, Login, Dashboard kosong yang menampilkan
  email + saldo Rp0.
- Sesi/token disimpan di Redis (bisa dicabut/logout dari server);
  password tidak pernah disimpan polos.

**Kenapa pertama:** semua fitur lain butuh "siapa user-nya". Tanpa auth,
saldo dan deploy tidak bisa dikaitkan ke siapa pun. Ini juga fitur yang
paling kamu kuasai polanya dari Flask (JWT + bcrypt sudah pernah dibuat
di TokoAPI) — tinggal pindah bahasa.

**Selesai kalau:** bisa daftar → login → buka dashboard → logout →
token lama ditolak.

### Fase 2 — Topup saldo (sandbox)

**Yang dibangun:**

- Kolom `balance` di user + tabel `topups` (jumlah, status, referensi).
- Endpoint Go: `POST /topups` (buat tagihan), `POST /webhooks/payment`
  (terima callback "pembayaran berhasil" → saldo bertambah),
  `GET /topups` (riwayat).
- Halaman React: pilih nominal (mis. Rp10.000/25.000/50.000) → tampil
  QR/instruksi bayar sandbox → status berubah otomatis jadi "Berhasil"
  (polling, seperti halaman QRIS TopupSini) → saldo dashboard bertambah.
- Pembayaran pakai **SumoPod Managed Payment sandbox** (sesuai saran
  founder). Cadangan kalau mentok: Tripay sandbox — polanya sudah kamu
  kuasai dari TokoAPI Store.

**Kenapa kedua:** saldo adalah "bahan bakar" semua fitur berikutnya.
Deploy container dan jualan AI sama-sama butuh potong saldo. Membangun
ini dulu berarti fase 3 dan 4 tinggal memakai, bukan membangun ulang.

**Selesai kalau:** topup Rp10.000 (uang simulasi) → saldo jadi
Rp10.000, riwayat tercatat, dan topup gagal/tidak dibayar tidak
menambah saldo (tidak bisa diakali dengan refresh halaman).

### Fase 3 — Deploy container

**Yang dibangun:**

- Katalog template: n8n, OpenClaw, WordPress, Uptime Kuma (4 saja dulu
  — sama seperti template populer di SumoPod asli).
- Tabel `deployments` (user, template, status, URL, harga/jam, dibuat
  kapan). Harga per jam dari Redis cache.
- Endpoint Go: `GET /templates`, `POST /deployments` (cek saldo →
  potong → status `creating`), `GET /deployments`,
  `POST /deployments/:id/stop`, `DELETE /deployments/:id`.
- Halaman React: pilih template → klik Deploy → status berjalan
  `creating → running` (polling) → dapat URL `https://xxx.mini-sumo...`
  → tombol Stop/Hapus.
- **Versi mini (jujur):** status dan URL-nya simulasi dulu — Go hanya
  mengubah status di DB setelah beberapa detik, tidak benar-benar
  menjalankan container. Ini cukup untuk membuktikan alur produknya.
- **Naik level (kalau sempat):** deploy beneran pakai Docker di VPS
  kamu sendiri — Go menjalankan `docker run` untuk template yang dipilih
  dan mengembalikan URL asli. Ini yang paling mengesankan, tapi
  risikonya lebih besar (port, keamanan, bersih-bersih container).

**Kenapa ketiga:** butuh auth (fase 1) dan saldo (fase 2). Ini fitur
paling "SumoPod" — yang membedakan dari toko online biasa.

**Selesai kalau:** saldo cukup → deploy n8n → status jadi Running +
dapat URL → Stop → saldo berhenti berkurang → Hapus.

### Fase 4 — Jualan AI

**Yang dibangun:**

- Katalog model: tiru yang dijual SumoPod asli — GPT, Claude, Gemini,
  DeepSeek, Qwen, Kimi, GLM — masing-masing dengan harga per 1 juta
  token (input/output) yang disimpan di DB.
- API key user: `POST /ai/keys` → buat key `sk-...` (tampil sekali
  saja, seperti SumoPod asli), bisa diberi limit budget dan batas model.
- Endpoint pemakaian: `POST /ai/chat` (terima key + prompt → balas
  jawaban) + `GET /ai/usage` (riwayat pemakaian + biaya).
- Cara kerja versi mini: request diteruskan ke **SumoPod AI beneran**
  (pakai API key SumoPod sendiri dari ai.sumopod.com) atau, kalau mau
  tanpa biaya, ke model gratis — lalu biaya dihitung dari jumlah token
  dan dipotong dari saldo user. Yang penting: key user sendiri, meteran
  jalan, saldo berkurang.
- Halaman React: daftar model + harga, buat API key, coba chat di
  browser (test console), lihat grafik/riwayat pemakaian.

**Kenapa terakhir:** ini gabungan semua yang sudah dibangun — auth
(fase 1), saldo (fase 2), dan pola "layanan yang jalan + ditagih"
(fase 3). Membangunnya di akhir berarti tidak ada yang perlu diulang.

**Selesai kalau:** buat key → panggil `/ai/chat` pakai key → dapat
jawaban → saldo berkurang sesuai token → key yang limit-nya habis
ditolak.

### Bonus (kalau masih ada waktu, bukan wajib)

- **Jalur kedua dari founder:** cari celah keamanan di sumopod.com
  (baca saja, jangan menyerang) dan kirim laporan. Bisa dikerjakan
  paralel, tapi jangan sampai mengganggu jalur utama.
- Halaman admin sederhana: lihat semua user/deploy/pendapatan.
- Mode gelap + tampilan HP yang rapi (founder pasti buka dari HP).

---

## 4. Infra gratis untuk dev

Semua gratis, sesuai saran founder di postingannya:

| Kebutuhan | Pilihan gratis | Catatan |
|---|---|---|
| Postgres + Redis lokal | **Docker Compose** di laptop/VM | Paling gampang untuk dev. Satu file `docker-compose.yml`, `up` langsung jalan. Data tidak hilang kalau container restart (pakai volume). |
| Postgres online (demo) | **Neon** atau **Supabase** (free tier) | Kalau demo harus online terus. Neon: Postgres serverless, free tier cukup untuk POC. |
| Redis online (demo) | **Upstash** (free tier) | Redis serverless. Kalau tidak ada, sesi bisa disimpan di Postgres dulu — Redis boleh diganti sementara. |
| Frontend | **Cloudflare Pages** (gratis) | Deploy React dari GitHub, otomatis tiap push. |
| Backend demo | **VPS kamu sendiri** (VPS 2, 139.59.255.222) atau VPS gratisan | Paling gampang: pakai VPS yang sudah ada, jalankan Go sebagai service + nginx. Alternatif gratis: Fly.io / Render free tier (sering tidur kalau tidak dipakai — jelek buat demo). |
| Pembayaran | **SumoPod Managed Payment sandbox** (utama), **Tripay sandbox** (cadangan) | Uang simulasi, bukan uang asli. |
| Domain demo | Subdomain dari yang sudah ada (mis. `mini.meyzel.my.id`) | Tidak perlu beli domain baru. |
| AI beneran (fase 4) | **SumoPod AI** (ai.sumopod.com) — top up kecil saja | Atau model gratis dulu supaya nol biaya. |

**Prinsip:** dev lokal pakai Docker; demo online pakai yang gratis;
VPS sendiri hanya untuk backend demo kalau free tier tidak cukup.

---

## 5. Timeline realistis (untuk pemula Go + React)

Founder bilang ada yang jadi dalam **1–2 hari** — itu untuk yang sudah
biasa Go + React. Kamu baru pertama kali pegang keduanya, jadi target
yang jujur: **8–11 hari kerja fokus** (sekitar 2 minggu kalender kalau
ada selingan). Jangan kejar 2 hari dengan mengorbankan kualitas —
founder lebih menghargai progress nyata tiap hari daripada janji cepat.

| Hari | Kerja | Output yang bisa didemo |
|---|---|---|
| 0 (½ hari) | Setup: Go, Node, Docker, repo, Hello World end-to-end | API + halaman React saling terhubung |
| 0–1 | Belajar kilat: Go dasar (struct, handler, JSON) + React dasar (component, state, fetch) — sambil jalan, bukan kursus dulu | — |
| 1–2 | **Fase 1: Login/Register** | Daftar + login jalan, dashboard tampil |
| 3–4 | **Fase 2: Topup sandbox** | Topup simulasi → saldo bertambah, riwayat ada |
| 5–7 | **Fase 3: Deploy container** | Deploy template → Running + URL, Stop/Hapus |
| 8–9 | **Fase 4: Jualan AI** | Buat key → chat → saldo berkurang per token |
| 10–11 | Poles + deploy demo + README + video demo 2–3 menit + email ke founder | **Link demo + repo + video terkirim** |

**Aturan darurat:** kalau satu fase mentok lebih dari 1 hari, kirim
email progress ke founder sambil ceritakan blocker-nya (founder
bilang boleh dan bisa bantu) — jangan diam sampai semuanya beres.

**Risiko yang perlu diantisipasi:**

- Go: error compiler yang cerewet (tipe data ketat, `nil`, error
  handling di tiap baris). Solusi: contoh kecil dulu, jangan langsung
  handler besar.
- React: bingung state/props dan CORS (frontend port 5173 vs backend
  port 8080). Solusi: dari awal set CORS di Go, dan fetch pakai satu
  helper yang sama.
- Docker deploy beneran (fase 3 level lanjut): port bentrok dan
  container nyangkut. Solusi: mulai dari simulasi; Docker beneran hanya
  kalau fase 3 versi simulasi sudah beres.

---

## 6. Yang ditunjukkan ke founder (bukti progress)

Founder minta progress, bukan janji. Kirim bertahap, jangan menunggu
semua jadi:

**Tiap 1–2 hari (email ke ariaseta@sumopod.com):**

- 1–2 kalimat: apa yang selesai hari ini + link demo/repo.
- Blocker (kalau ada): apa yang mentok + apa yang sudah dicoba.
- Screenshot atau GIF singkat lebih meyakinkan daripada paragraf panjang.

**Saat 4 fase selesai (paket interview):**

1. **Link demo live** (frontend + backend jalan, bisa dicoba langsung:
   daftar → topup sandbox → deploy → buat AI key).
2. **Repo GitHub publik** — README jelas, commit per fase (bukan satu
   commit raksasa di akhir), tanpa secret.
3. **Video demo 2–3 menit** — rekam layar: alur lengkap dari daftar
   sampai AI key dipakai. Founder bisa nilai dalam 3 menit tanpa
   install apa pun.
4. **CV + email singkat** ke ariaseta@sumopod.com: apa yang dibangun,
   stack yang dipakai, apa yang dipelajari, dan apa yang mau dipelajari
   selama magang.

**Yang dinilai founder (dari postingannya):** bisa membangun alur
produknya sampai jalan, pakai stack yang sama (Go/React/Postgres/Redis),
dan ada progress yang bisa dilihat — bukan CV yang panjang.

---

## Sumber (dibaca langsung 2026-12-09)

- sumopod.com — https://sumopod.com/
- Postingan LinkedIn Ariaseta Setia Alam (seleksi magang) —
  https://www.linkedin.com/posts/ariaseta_sumopod-container-and-application-management-activity-7536334221087440896-pnbP
- SumoPod di 1001startup.id — https://1001startup.id/company/sumopod
- Review SumoPod (Matthew Wong) —
  https://www.matthewswong.com/en/blog/sumopod-cheap-indonesian-vps-review/
- Docs SumoPod: Membuat API Key —
  https://docs.sumopod.com/guides/ai/create-api-key
- Docs SumoPod: Top Up AI Balance —
  https://docs.sumopod.com/guides/ai/top-up-ai-balance
- SumoRouter (contoh produk "jualan AI" di ekosistem SumoPod) —
  https://sumorouter.com/en/
