-- Fase 4 — jualan kuota AI (demo, provider mock berlabel jujur).
CREATE TABLE IF NOT EXISTS ai_models (
    id             SERIAL PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    provider_label TEXT NOT NULL,
    package_tokens BIGINT NOT NULL,
    package_price  BIGINT NOT NULL,
    description    TEXT NOT NULL
);
INSERT INTO ai_models (slug, name, provider_label, package_tokens, package_price, description) VALUES
 ('mini-chat-1',   'Mini Chat 1',   'demo (mock)', 100000, 10000, 'Model chat demo untuk percakapan sehari-hari. Provider mock — jawaban contoh berlabel demo.'),
 ('mini-chat-pro', 'Mini Chat Pro', 'demo (mock)', 100000, 25000, 'Model chat demo kelas pro: paket token sama, harga lebih tinggi (simulasi tier).'),
 ('mini-code-1',   'Mini Code 1',   'demo (mock)',  50000, 15000, 'Model demo untuk bantuan coding. Provider mock — jawaban contoh berlabel demo.')
ON CONFLICT (slug) DO NOTHING;

CREATE TABLE IF NOT EXISTS ai_quotas (
    user_id          INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model_id         INT NOT NULL REFERENCES ai_models(id),
    available_tokens BIGINT NOT NULL DEFAULT 0,
    used_tokens      BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, model_id)
);

CREATE TABLE IF NOT EXISTS ai_purchases (
    id              SERIAL PRIMARY KEY,
    user_id         INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model_id        INT NOT NULL REFERENCES ai_models(id),
    amount          BIGINT NOT NULL,
    tokens          BIGINT NOT NULL,
    idempotency_key TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);

-- API key hanya disimpan sebagai hash SHA-256; key utuh tampil sekali.
CREATE TABLE IF NOT EXISTS ai_keys (
    id         SERIAL PRIMARY KEY,
    user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    key_hash   TEXT NOT NULL UNIQUE,
    prefix     TEXT NOT NULL,
    revoked    BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_keys_user ON ai_keys(user_id, id DESC);

CREATE TABLE IF NOT EXISTS ai_usage (
    id                SERIAL PRIMARY KEY,
    user_id           INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    model_id          INT NOT NULL REFERENCES ai_models(id),
    prompt_tokens     BIGINT NOT NULL,
    completion_tokens BIGINT NOT NULL,
    total_tokens      BIGINT NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_ai_usage_user ON ai_usage(user_id, id DESC);
