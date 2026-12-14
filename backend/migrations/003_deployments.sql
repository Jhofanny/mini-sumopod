-- Fase 3 — katalog template + deployment container.
-- Template adalah allowlist image: user hanya bisa deploy image dari
-- katalog ini, tidak bisa image sembarangan.
CREATE TABLE IF NOT EXISTS templates (
    id             SERIAL PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    description    TEXT NOT NULL,
    image          TEXT NOT NULL,
    container_port INT NOT NULL,
    price_per_hour BIGINT NOT NULL,
    specs          TEXT NOT NULL,
    icon           TEXT NOT NULL
);
INSERT INTO templates (slug, name, description, image, container_port, price_per_hour, specs, icon) VALUES
 ('n8n',         'n8n',          'Otomasi workflow visual (alternatif Zapier) yang bisa di-host sendiri.', 'n8nio/n8n:latest',          5678, 500, '1 vCPU · 1 GB RAM · 5 GB disk', 'workflow'),
 ('uptime-kuma', 'Uptime Kuma',  'Monitor uptime website & layanan dengan halaman status.',                  'louislam/uptime-kuma:1',    3001, 250, '0.5 vCPU · 512 MB RAM · 2 GB disk', 'pulse'),
 ('wordpress',   'WordPress',    'CMS blog & website paling populer. (Demo: satu container, database terpisah menyusul.)', 'wordpress:latest', 80, 500, '1 vCPU · 1 GB RAM · 10 GB disk', 'globe'),
 ('static-web',  'Static Web',   'Web server nginx ringan untuk situs statis HTML/CSS/JS.',                  'nginxinc/nginx-unprivileged:alpine', 8080,   150, '0.25 vCPU · 256 MB RAM · 1 GB disk', 'file')
ON CONFLICT (slug) DO NOTHING;

CREATE TABLE IF NOT EXISTS deployments (
    id              SERIAL PRIMARY KEY,
    user_id         INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    template_id     INT NOT NULL REFERENCES templates(id),
    name            TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'creating'
                    CHECK (status IN ('creating', 'running', 'stopped', 'failed')),
    url             TEXT NOT NULL DEFAULT '',
    price_per_hour  BIGINT NOT NULL,
    paid_until      TIMESTAMPTZ NOT NULL,
    backend         TEXT NOT NULL DEFAULT 'simulated'
                    CHECK (backend IN ('simulated', 'docker')),
    container_id    TEXT NOT NULL DEFAULT '',
    host_port       INT NOT NULL DEFAULT 0,
    ready_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    idempotency_key TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_deployments_user ON deployments(user_id, id DESC);

CREATE TABLE IF NOT EXISTS deployment_logs (
    id            SERIAL PRIMARY KEY,
    deployment_id INT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    line          TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_deplogs ON deployment_logs(deployment_id, id);
