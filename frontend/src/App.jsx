import { useEffect, useState } from 'react'

// Fase 1 — Login / Register (tanpa router: tampilan dipilih dari state).
// Token JWT disimpan di localStorage dan dikirim sebagai header
// Authorization: Bearer. Saat buka halaman, token dicek ke /auth/me:
// kalau masih berlaku, langsung masuk dashboard.
const TOKEN_KEY = 'minisumopod_token'

async function api(path, { method = 'GET', body, token } = {}) {
  const res = await fetch(path, {
    method,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`)
  return data
}

const rupiah = (n) => `Rp${Number(n || 0).toLocaleString('id-ID')}`

function App() {
  const [view, setView] = useState('login') // 'login' | 'register' | 'dashboard'
  const [user, setUser] = useState(null)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [checking, setChecking] = useState(true)

  // Saat halaman dibuka: kalau ada token tersimpan, cek ke /auth/me.
  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY)
    if (!token) {
      setChecking(false)
      return
    }
    api('/auth/me', { token })
      .then((u) => {
        setUser(u)
        setView('dashboard')
      })
      .catch(() => localStorage.removeItem(TOKEN_KEY))
      .finally(() => setChecking(false))
  }, [])

  async function doLogin(e) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const data = await api('/auth/login', {
        method: 'POST',
        body: { email, password },
      })
      localStorage.setItem(TOKEN_KEY, data.token)
      setUser(data.user)
      setView('dashboard')
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function doRegister(e) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await api('/auth/register', {
        method: 'POST',
        body: { email, password },
      })
      // Daftar berhasil -> langsung login dengan akun yang sama.
      const data = await api('/auth/login', {
        method: 'POST',
        body: { email, password },
      })
      localStorage.setItem(TOKEN_KEY, data.token)
      setUser(data.user)
      setView('dashboard')
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function doLogout() {
    const token = localStorage.getItem(TOKEN_KEY)
    try {
      await api('/auth/logout', { method: 'POST', token })
    } catch {
      // Token sudah tidak berlaku pun tetap keluar dari dashboard.
    }
    localStorage.removeItem(TOKEN_KEY)
    setUser(null)
    setEmail('')
    setPassword('')
    setView('login')
  }

  const inputStyle = {
    display: 'block',
    width: '100%',
    boxSizing: 'border-box',
    padding: '10px 12px',
    margin: '8px 0',
    fontSize: 16,
    border: '1px solid #ccc',
    borderRadius: 8,
  }
  const buttonStyle = {
    width: '100%',
    padding: '11px 12px',
    fontSize: 16,
    fontWeight: 700,
    color: '#fff',
    background: '#2563eb',
    border: 'none',
    borderRadius: 8,
    cursor: busy ? 'wait' : 'pointer',
  }

  if (checking) {
    return (
      <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 420, margin: '48px auto', padding: '0 16px' }}>
        <p>Memeriksa sesi…</p>
      </main>
    )
  }

  if (view === 'dashboard' && user) {
    return (
      <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 640, margin: '48px auto', padding: '0 16px' }}>
        <h1>mini-SumoPod</h1>
        <h2>Dashboard</h2>
        <p>
          Login sebagai: <strong>{user.email}</strong>
        </p>
        <p>
          Saldo: <strong>{rupiah(user.balance)}</strong>
        </p>
        <p style={{ color: '#555' }}>
          Fase 1 selesai — akunmu sudah jalan. Topup saldo, deploy
          container, dan jualan AI menyusul di fase berikutnya.
        </p>
        <button type="button" onClick={doLogout} style={{ ...buttonStyle, width: 'auto', padding: '10px 20px' }}>
          Logout
        </button>
      </main>
    )
  }

  const isRegister = view === 'register'
  return (
    <main style={{ fontFamily: 'system-ui, sans-serif', maxWidth: 420, margin: '48px auto', padding: '0 16px' }}>
      <h1>mini-SumoPod</h1>
      <h2>{isRegister ? 'Daftar akun' : 'Login'}</h2>
      <form onSubmit={isRegister ? doRegister : doLogin}>
        <label>
          Email
          <input
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="kamu@contoh.id"
            style={inputStyle}
          />
        </label>
        <label>
          Password
          <input
            type="password"
            required
            minLength={8}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder={isRegister ? 'Minimal 8 karakter' : 'Passwordmu'}
            style={inputStyle}
          />
        </label>
        {error && <p style={{ color: '#b91c1c' }}>{error}</p>}
        <button type="submit" disabled={busy} style={buttonStyle}>
          {busy ? 'Memproses…' : isRegister ? 'Daftar' : 'Login'}
        </button>
      </form>
      <p>
        {isRegister ? (
          <>
            Sudah punya akun?{' '}
            <button type="button" onClick={() => { setError(''); setView('login') }} style={{ background: 'none', border: 'none', color: '#2563eb', cursor: 'pointer', fontSize: 16, padding: 0 }}>
              Login
            </button>
          </>
        ) : (
          <>
            Belum punya akun?{' '}
            <button type="button" onClick={() => { setError(''); setView('register') }} style={{ background: 'none', border: 'none', color: '#2563eb', cursor: 'pointer', fontSize: 16, padding: 0 }}>
              Daftar
            </button>
          </>
        )}
      </p>
    </main>
  )
}

export default App
