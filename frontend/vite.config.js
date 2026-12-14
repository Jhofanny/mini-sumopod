import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  // Fase 0: semua panggilan /api diteruskan ke API Go di :8080,
  // jadi frontend tidak perlu CORS dan tidak perlu tahu alamat API.
  // Fase 1: /auth juga diteruskan (endpoint register/login/me/logout).
  // Berikutnya: /v1 untuk endpoint chat kompatibel OpenAI (API key sk-mini-...).
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
      '/auth': 'http://localhost:8080',
      '/v1': 'http://localhost:8080',
    },
  },
})
