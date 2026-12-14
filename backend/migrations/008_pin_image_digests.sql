-- Pin image template ke digest persis (bukan tag melayang seperti
-- :latest) supaya isi container tidak berubah diam-diam saat
-- registry menerbitkan versi baru. Digest diambil 2026-12-14.
UPDATE templates SET image = 'n8nio/n8n@sha256:ff6579e7045a8916ea101cc11081ed7a3593d5cab61ad31d07fa48d2e1155f9b' WHERE slug = 'n8n';
UPDATE templates SET image = 'louislam/uptime-kuma@sha256:70233f4acb5163fd2a59a49909cf01e44415cecff13dba69e3a86647a2919f83' WHERE slug = 'uptime-kuma';
UPDATE templates SET image = 'wordpress@sha256:4970ecc8fd82e1372e52efe925e438ab9dbe53059778a1607954802c07cf4b5b' WHERE slug = 'wordpress';
UPDATE templates SET image = 'nginxinc/nginx-unprivileged@sha256:b5047b9b76845eac124358373c6852377c52e4b05834a47647e955dd91cb8f1e' WHERE slug = 'static-web';
