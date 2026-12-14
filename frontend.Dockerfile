# Frontend mini-SumoPod — build Vite, disajikan nginx.
# File ini sengaja di root repo (bukan di frontend/).
FROM node:22-alpine AS build
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM nginx:alpine
COPY --from=build /src/dist /usr/share/nginx/html
RUN printf '%s\n' \
  'server {' \
  '  listen 80;' \
  '  server_tokens off;' \
  '  root /usr/share/nginx/html;' \
  '  client_max_body_size 300k;' \
  '  add_header X-Content-Type-Options nosniff always;' \
  '  add_header X-Frame-Options DENY always;' \
  '  add_header Referrer-Policy no-referrer always;' \
  '  add_header Permissions-Policy "camera=(), microphone=(), geolocation=()" always;' \
  '  add_header Content-Security-Policy "default-src '\''self'\''; script-src '\''self'\''; style-src '\''self'\'' '\''unsafe-inline'\'' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src '\''self'\'' data:; connect-src '\''self'\''; frame-ancestors '\''none'\''; base-uri '\''self'\''; form-action '\''self'\''" always;' \
  '  location /api/ { proxy_pass http://backend:8080; include /etc/nginx/proxy_params; proxy_read_timeout 60s; }' \
  '  location /auth/ { proxy_pass http://backend:8080; include /etc/nginx/proxy_params; proxy_read_timeout 60s; }' \
  '  location /v1/ { proxy_pass http://backend:8080; include /etc/nginx/proxy_params; proxy_buffering off; proxy_read_timeout 120s; }' \
  '  location /webhooks/ { proxy_pass http://backend:8080; include /etc/nginx/proxy_params; proxy_read_timeout 60s; }' \
  '  location / { try_files $uri $uri/ /index.html; }' \
  '}' > /etc/nginx/conf.d/default.conf \
 && printf '%s\n' \
  'proxy_set_header Host $host;' \
  'proxy_set_header X-Real-IP $remote_addr;' \
  'proxy_set_header X-Forwarded-For $remote_addr;' \
  'proxy_set_header X-Forwarded-Proto $scheme;' \
  'proxy_connect_timeout 5s;' \
  > /etc/nginx/proxy_params
EXPOSE 80
