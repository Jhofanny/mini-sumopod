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
  '  root /usr/share/nginx/html;' \
  '  location /api/ { proxy_pass http://backend:8080; proxy_set_header Host $host; }' \
  '  location /auth/ { proxy_pass http://backend:8080; proxy_set_header Host $host; }' \
  '  location /v1/ { proxy_pass http://backend:8080; proxy_set_header Host $host; }' \
  '  location /webhooks/ { proxy_pass http://backend:8080; proxy_set_header Host $host; }' \
  '  location / { try_files $uri $uri/ /index.html; }' \
  '}' > /etc/nginx/conf.d/default.conf
EXPOSE 80
