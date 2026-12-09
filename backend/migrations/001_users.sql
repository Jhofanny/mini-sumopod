-- Fase 1 — tabel users.
-- Dijalankan otomatis saat server start (lihat db.go: migrate).
-- Saldo dalam rupiah, bilangan bulat (bukan desimal).
CREATE TABLE IF NOT EXISTS users (
    id            SERIAL PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    balance       BIGINT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
