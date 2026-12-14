-- Audit keamanan: status 'starting' (klaim atomik worker sebelum
-- menjalankan container, anti balapan stop/delete/multi-instance)
-- + constraint pertahanan-berlapis supaya saldo/kuota/harga tidak
-- pernah negatif walau ada bug di lapisan aplikasi.
ALTER TABLE deployments DROP CONSTRAINT IF EXISTS deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('creating', 'starting', 'running', 'stopped', 'failed'));

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'users_balance_nonneg') THEN
        ALTER TABLE users ADD CONSTRAINT users_balance_nonneg CHECK (balance >= 0);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ai_quotas_nonneg') THEN
        ALTER TABLE ai_quotas ADD CONSTRAINT ai_quotas_nonneg
            CHECK (available_tokens >= 0 AND used_tokens >= 0);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'templates_price_pos') THEN
        ALTER TABLE templates ADD CONSTRAINT templates_price_pos
            CHECK (price_per_hour > 0 AND container_port BETWEEN 1 AND 65535);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ai_models_package_pos') THEN
        ALTER TABLE ai_models ADD CONSTRAINT ai_models_package_pos
            CHECK (package_tokens > 0 AND package_price > 0);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'deployments_price_pos') THEN
        ALTER TABLE deployments ADD CONSTRAINT deployments_price_pos
            CHECK (price_per_hour > 0);
    END IF;
END $$;
