-- Fase 2 — dompet (ledger) + topup saldo sandbox.
-- Saldo tetap di users.balance (rupiah bulat); setiap perubahan saldo
-- dicatat di wallet_ledger. UNIQUE(kind, ref) adalah pengaman anti
-- double-credit/double-debit: satu referensi hanya boleh tercatat sekali.
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id         SERIAL PRIMARY KEY,
    user_id    INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    delta      BIGINT NOT NULL,
    kind       TEXT NOT NULL,
    ref        TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (kind, ref)
);
CREATE INDEX IF NOT EXISTS idx_ledger_user ON wallet_ledger(user_id, id DESC);

CREATE TABLE IF NOT EXISTS topups (
    id              SERIAL PRIMARY KEY,
    user_id         INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount          BIGINT NOT NULL CHECK (amount > 0),
    method          TEXT NOT NULL CHECK (method IN ('qris', 'va')),
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'paid', 'expired', 'failed')),
    reference       TEXT NOT NULL UNIQUE,
    idempotency_key TEXT NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    paid_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_topups_user ON topups(user_id, id DESC);
