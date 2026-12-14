-- static-web: nginx:alpine crash dengan CapDrop ALL (chown
-- /var/cache/nginx/client_temp: operation not permitted).
-- Ganti ke image unprivileged (user biasa, port 8080, tanpa cap).
UPDATE templates
SET image = 'nginxinc/nginx-unprivileged:alpine', container_port = 8080
WHERE slug = 'static-web';
