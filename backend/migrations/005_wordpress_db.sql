-- WordPress kini dapat database MariaDB pendamping (mode docker).
-- Perbarui deskripsi katalog di database yang sudah ter-seed.
UPDATE templates
SET description = 'CMS blog & website paling populer, lengkap dengan database MariaDB terpisah per deployment.'
WHERE slug = 'wordpress';
