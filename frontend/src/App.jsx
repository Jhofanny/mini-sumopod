import { useEffect, useState } from 'react'

// Fase 0 — Fondasi: halaman ini memanggil API Go lewat proxy Vite
// (GET /api/health diteruskan ke http://localhost:8080/api/health)
// dan menampilkan balasannya. Kalau tertulis "API: OK", fondasi beres.
function App() {
  const [status, setStatus] = useState('Memeriksa API…')

  useEffect(() => {
    fetch('/api/health')
      .then((r) => r.json())
      .then((data) => setStatus(data.ok ? 'API: OK' : 'API: balasan aneh'))
      .catch(() => setStatus('API: tidak bisa dihubungi — pastikan `go run .` jalan di backend/'))
  }, [])

  return (
    <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 640, margin: '48px auto', padding: '0 16px' }}>
      <h1>mini-SumoPod</h1>
      <p>Tiruan kecil SumoPod untuk seleksi magang — Fase 0: Fondasi.</p>
      <p>
        Status backend (Go): <strong>{status}</strong>
      </p>
      <p style={{ color: '#555' }}>
        Backend: Go + stdlib net/http (port 8080) · Frontend: React + Vite
        (port 5173) · Database: Postgres · Cache: Redis
      </p>
    </main>
  )
}

export default App
