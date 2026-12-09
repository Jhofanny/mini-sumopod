import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  // Fase 0: semua panggilan /api diteruskan ke API Go di :8080,
  // jadi frontend tidak perlu CORS dan tidak perlu tahu alamat API.
  server: {
    proxy: {
      '/api': 'http://localhost:8080',
    },
  },
})
