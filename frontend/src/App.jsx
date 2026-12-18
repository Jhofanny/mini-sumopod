import { useCallback, useEffect, useRef, useState } from 'react'

// mini-SumoPod — demo seleksi magang.
// SPA tanpa router library: halaman dipilih dari state `view`.
// Sesi memakai cookie httpOnly dari server (tidak bisa dibaca JS);
// request mutasi membawa header X-Mini-Client sebagai anti-CSRF.
// API key AI TIDAK disimpan permanen — hanya di memori selama halaman terbuka.


// Hanya http/https yang boleh jadi href (URL deployment dari API).
const safeUrl = (u) => (typeof u === 'string' && /^https?:\/\//.test(u) ? u : null)

function errMessage(data, status) {
  if (data && typeof data.error === 'string') return data.error
  if (data && data.error && typeof data.error.message === 'string') return data.error.message
  if (data && typeof data.message === 'string') return data.message
  // Cadangan ramah Bahasa Indonesia bila server tidak memberi pesan.
  if (status === 401) return 'Sesi kamu sudah berakhir. Masuk lagi ya.'
  if (status === 402) return 'Saldo atau kuota tidak cukup. Topup dulu untuk melanjutkan.'
  if (status === 404) return 'Data yang dicari tidak ditemukan.'
  if (status === 409) return 'Permintaan bentrok dengan data yang sudah ada. Muat ulang halaman lalu coba lagi.'
  if (status === 429) return 'Terlalu banyak permintaan. Tunggu sebentar lalu coba lagi.'
  if (status >= 500) return 'Server sedang bermasalah. Coba lagi beberapa saat lagi.'
  return `Permintaan gagal (HTTP ${status}). Coba lagi ya.`
}

async function api(path, { method = 'GET', body, token } = {}) {
  let res
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        'X-Mini-Client': 'web',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
    })
  } catch {
    throw new Error('Tidak bisa menghubungi server. Periksa koneksi lalu coba lagi.')
  }
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    const e = new Error(errMessage(data, res.status))
    e.status = res.status
    throw e
  }
  return data
}

const idemKey = () =>
  window.crypto && crypto.randomUUID
    ? crypto.randomUUID()
    : `idem-${Date.now()}-${Math.random().toString(36).slice(2, 12)}`

const rupiah = (n) => `Rp${Number(n || 0).toLocaleString('id-ID')}`
const num = (n) => Number(n || 0).toLocaleString('id-ID')

/* Angka hidup: count-up halus saat nilai berubah (saldo/kuota).
   Reduced-motion -> nilai akhir langsung. Nilai akhir tetap yang
   diumumkan pembaca layar (aria-label), angka berjalan aria-hidden. */
function CountUp({ value, format = num, className }) {
  const target = Number(value || 0)
  const [shown, setShown] = useState(0)
  const fromRef = useRef(0)
  useEffect(() => {
    const from = fromRef.current
    if (from === target) return
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      fromRef.current = target
      const id = requestAnimationFrame(() => setShown(target))
      return () => cancelAnimationFrame(id)
    }
    let raf; const t0 = performance.now(); const dur = 700
    const tick = (t) => {
      const p = Math.min(1, (t - t0) / dur)
      const eased = 1 - Math.pow(1 - p, 3)
      const v = Math.round(from + (target - from) * eased)
      setShown(v); fromRef.current = v
      if (p < 1) raf = requestAnimationFrame(tick)
      else fromRef.current = target
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [target])
  return (
    <span className={className} aria-label={format(target)}>
      <span aria-hidden="true">{format(shown)}</span>
    </span>
  )
}

/* Reveal saat masuk layar (kartu fitur landing). Konten terlihat
   secara default; kelas penyembunyi hanya dipasang JS dan ada
   fallback waktu, jadi tanpa JS / IO gagal konten tetap utuh. */
function useReveal(ref) {
  useEffect(() => {
    const rootEl = ref.current
    if (!rootEl || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
    const els = rootEl.querySelectorAll('.reveal')
    if (!('IntersectionObserver' in window) || els.length === 0) return
    rootEl.classList.add('js-reveal')
    const io = new IntersectionObserver((entries) => {
      entries.forEach((e) => {
        if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target) }
      })
    }, { threshold: 0.12, rootMargin: '0px 0px -6% 0px' })
    els.forEach((el) => io.observe(el))
    const fallback = setTimeout(() => els.forEach((el) => el.classList.add('in')), 1600)
    return () => { io.disconnect(); clearTimeout(fallback) }
  }, [ref])
}

function fmtDate(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return String(v)
  return new Intl.DateTimeFormat('id-ID', {
    timeZone: 'Asia/Jakarta',
    day: 'numeric', month: 'short', year: 'numeric',
    hour: '2-digit', minute: '2-digit',
  }).format(d) + ' WIB'
}

/* ---------- ikon SVG sederhana (stroke, satu warna) ---------- */
const I = ({ d, size = 20 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
    strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    {d}
  </svg>
)
const icons = {
  dashboard: <I d={<><rect x="3" y="3" width="8" height="8" rx="2" /><rect x="13" y="3" width="8" height="5" rx="2" /><rect x="13" y="10" width="8" height="11" rx="2" /><rect x="3" y="13" width="8" height="8" rx="2" /></>} />,
  wallet: <I d={<><path d="M3 7a2 2 0 0 1 2-2h13a1 1 0 0 1 1 1v2" /><path d="M3 7v10a2 2 0 0 0 2 2h15a1 1 0 0 0 1-1v-8a1 1 0 0 0-1-1H5a2 2 0 0 1-2-2Z" /><circle cx="16.5" cy="14" r="1" fill="currentColor" /></>} />,
  server: <I d={<><rect x="3" y="4" width="18" height="7" rx="2" /><rect x="3" y="13" width="18" height="7" rx="2" /><circle cx="7" cy="7.5" r="1" fill="currentColor" /><circle cx="7" cy="16.5" r="1" fill="currentColor" /></>} />,
  key: <I d={<><circle cx="8" cy="15" r="4.5" /><path d="m11.2 11.8 8.3-8.3" /><path d="M16 7l3 3" /><path d="M13.5 9.5l2.5 2.5" /></>} />,
  list: <I d={<><path d="M8 6h13M8 12h13M8 18h13" /><circle cx="4" cy="6" r="1" fill="currentColor" /><circle cx="4" cy="12" r="1" fill="currentColor" /><circle cx="4" cy="18" r="1" fill="currentColor" /></>} />,
  logout: <I d={<><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" /><path d="m16 17 5-5-5-5M21 12H9" /></>} />,
  check: <I size={18} d={<path d="M20 6 9 17l-5-5" />} />,
  copy: <I size={16} d={<><rect x="9" y="9" width="12" height="12" rx="2" /><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" /></>} />,
  plus: <I size={18} d={<path d="M12 5v14M5 12h14" />} />,
  refresh: <I size={16} d={<><path d="M21 12a9 9 0 1 1-2.64-6.36" /><path d="M21 3v6h-6" /></>} />,
}

const NAV = [
  { id: 'dashboard', label: 'Dashboard', icon: icons.dashboard },
  { id: 'topup', label: 'Topup Saldo', icon: icons.wallet },
  { id: 'deploy', label: 'Deploy App', icon: icons.server },
  { id: 'ai', label: 'AI & API Key', icon: icons.key },
  { id: 'wallet', label: 'Riwayat Saldo', icon: icons.list },
]

/* ---------- komponen kecil ---------- */
function Loading({ text = 'Memuat…' }) {
  return <div className="loading" role="status"><span className="spinner" />{text}</div>
}
/* Skeleton: bayangan bentuk konten saat data awal dimuat. */
function Skeleton({ rows = 3, label = 'Memuat data…' }) {
  return (
    <div className="skeleton" role="status" aria-label={label}>
      {Array.from({ length: rows }).map((_, i) => (
        <div key={i} className="skeleton-row" style={{ width: `${92 - i * 14}%` }} />
      ))}
      <span className="sr-only">{label}</span>
    </div>
  )
}
function SkeletonCards({ count = 3, label = 'Memuat data…' }) {
  return (
    <div className="template-grid" role="status" aria-label={label}>
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="card skeleton-card">
          <div className="skeleton-row" style={{ width: '55%' }} />
          <div className="skeleton-row" style={{ width: '90%' }} />
          <div className="skeleton-row" style={{ width: '70%' }} />
        </div>
      ))}
      <span className="sr-only">{label}</span>
    </div>
  )
}
function Empty({ title, children, actionLabel, onAction }) {
  return (
    <div className="empty">
      <strong>{title}</strong>
      {children}
      {actionLabel && onAction && (
        <div style={{ marginTop: 14 }}>
          <button type="button" className="btn btn-sm btn-primary" onClick={onAction}>{actionLabel}</button>
        </div>
      )}
    </div>
  )
}
function ErrorBox({ message, onRetry }) {
  return (
    <div className="alert alert-error" role="alert">
      {message}
      {onRetry && <> <button type="button" className="link-btn" onClick={onRetry}>Coba lagi</button></>}
    </div>
  )
}
function StatusBadge({ status }) {
  const s = String(status || '').toLowerCase()
  const map = {
    running: ['Berjalan', 'badge-green'], active: ['Aktif', 'badge-green'],
    paid: ['Lunas', 'badge-green'], success: ['Berhasil', 'badge-green'],
    creating: ['Membuat…', 'badge-amber'], starting: ['Menyalakan…', 'badge-amber'],
    stopping: ['Menghentikan…', 'badge-amber'], pending: ['Menunggu bayar', 'badge-amber'],
    stopped: ['Berhenti', ''], expired: ['Kedaluwarsa', 'badge-red'],
    failed: ['Gagal', 'badge-red'], error: ['Error', 'badge-red'],
    cancelled: ['Dibatalkan', ''], revoked: ['Dicabut', 'badge-red'],
  }
  const [label, cls] = map[s] || [status || '—', 'badge-blue']
  const live = s === 'running' || s === 'active' ? ' badge-live' : ''
  return <span className={`badge ${cls}${live}`}>{label}</span>
}
function ConfirmModal({ title, children, confirmLabel, danger, busy, onConfirm, onClose }) {
  const ref = useRef(null)
  useEffect(() => { ref.current?.focus() }, [])
  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal" role="alertdialog" aria-modal="true" aria-label={title}
        onClick={(e) => e.stopPropagation()}>
        <h2>{title}</h2>
        <div className="muted">{children}</div>
        <div className="modal-actions">
          <button type="button" className="btn" onClick={onClose} disabled={busy}>Batal</button>
          <button type="button" ref={ref} className={`btn ${danger ? 'btn-danger' : 'btn-primary'}`}
            onClick={onConfirm} disabled={busy}>
            {busy ? 'Memproses…' : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  )
}
async function copyText(text, toast, okMsg = 'Berhasil disalin.') {
  try {
    await navigator.clipboard.writeText(text)
    toast(okMsg)
  } catch {
    toast('Gagal menyalin — salin manual ya.', true)
  }
}

/* Hook muat data sederhana: {data, error, loading, reload} */
function useLoad(loader, deps = []) {
  const [state, setState] = useState({ data: null, error: '', loading: true })
  const loaderRef = useRef(loader)
  loaderRef.current = loader
  const reload = useCallback(async (silent = false) => {
    if (!silent) setState((s) => ({ ...s, loading: true, error: '' }))
    try {
      const data = await loaderRef.current()
      setState({ data, error: '', loading: false })
      return data
    } catch (e) {
      setState((s) => ({ data: s.data, error: e.message, loading: false }))
      return null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)
  useEffect(() => { reload() }, [reload])
  return { ...state, reload, setData: (data) => setState((s) => ({ ...s, data })) }
}

const ledgerLabel = (kind) => ({
  topup: 'Topup saldo', deployment: 'Deploy aplikasi', deploy: 'Deploy aplikasi',
  ai_purchase: 'Beli kuota AI', ai: 'Beli kuota AI', refund: 'Pengembalian dana',
  adjustment: 'Penyesuaian', bonus: 'Bonus',
}[String(kind || '').toLowerCase()] || kind || 'Transaksi')

function LedgerTable({ rows }) {
  if (!rows || rows.length === 0)
    return <Empty title="Belum ada transaksi">Topup saldo pertamamu akan tercatat di sini.</Empty>
  return (
    <div className="table-wrap">
      <table>
        <thead><tr><th>Waktu</th><th>Keterangan</th><th className="num">Nominal</th></tr></thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td style={{ whiteSpace: 'nowrap' }}>{fmtDate(r.created_at)}</td>
              <td>{ledgerLabel(r.kind)}{r.ref ? <div className="small muted mono" title={r.ref}>{String(r.ref).length>28?String(r.ref).slice(0,28)+'…':r.ref}</div> : null}</td>
              <td className={`num ${Number(r.delta) >= 0 ? 'pos' : 'neg'}`}>
                {Number(r.delta) >= 0 ? '+' : '−'}{rupiah(Math.abs(Number(r.delta || 0)))}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/* ================= LANDING + LOGIN/DAFTAR ================= */
function Landing({ onAuth }) {
  const rootRef = useRef(null)
  useReveal(rootRef)
  const [mode, setMode] = useState('login')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const isRegister = mode === 'register'

  async function submit(e) {
    e.preventDefault()
    setError(''); setBusy(true)
    try {
      if (isRegister) {
        await api('/auth/register', { method: 'POST', body: { email, password } })
      }
      const data = await api('/auth/login', { method: 'POST', body: { email, password } })
      onAuth(data.user)
    } catch (err) {
      setError(err.message)
    } finally { setBusy(false) }
  }

  const features = [
    { icon: icons.wallet, cls: 'feature-wide feature-dark', title: 'Topup saldo sandbox', text: 'Buat tagihan QRIS atau Virtual Account, lalu klik simulasi bayar. Saldo bertambah untuk mencoba alurnya — tidak ada uang asli yang berpindah.' },
    { icon: icons.server, cls: 'feature-wide', title: 'Deploy dari template', text: 'Pilih n8n, Uptime Kuma, WordPress, atau Static Web, beri nama, lalu container dijalankan dan ditagih per jam dari saldo demo.' },
    { icon: icons.key, cls: 'feature-wide', title: 'Kuota AI & API key', text: 'Beli paket kuota dari saldo, buat API key, lalu panggil endpoint /v1/chat/completions yang kompatibel dengan format OpenAI.' },
    { icon: icons.list, cls: 'feature-ledger', title: 'Riwayat saldo', text: 'Topup, biaya deploy, dan pembelian kuota dicatat sebagai mutasi, jadi asal-usul saldo bisa ditelusuri satu per satu.' },
  ]
  const templates = [
    ['n8n', 'otomasi workflow', 'Rp500/jam'],
    ['Uptime Kuma', 'monitor website', 'Rp250/jam'],
    ['WordPress', 'CMS + MariaDB pendamping', 'Rp500/jam'],
    ['Static Web', 'nginx untuk HTML/CSS/JS', 'Rp150/jam'],
  ]

  return (
    <div className="landing" ref={rootRef}>
      <header className="landing-top">
        <div className="brand"><span className="brand-mark">S</span>mini-SumoPod</div>
        <span className="sandbox-note">Mode sandbox — pembayaran tidak asli</span>
      </header>
      <main className="landing-main">
        <section className="hero">
          <div>
            <p className="hero-kicker">Demo seleksi magang, dibuat Meyzel Jhofany Yuana</p>
            <h1>Topup, deploy container, dan API key AI dari satu saldo.</h1>
            <p className="hero-sub">
              Ini versi mini untuk tugas seleksi: isi saldo lewat simulasi QRIS/VA,
              jalankan container dari template, lalu pakai saldo yang sama untuk
              membeli kuota AI. <strong>Bukan layanan SumoPod resmi.</strong>
            </p>
            <ul className="hero-points">
              <li>{icons.check}<span>Daftar memakai email dan password, langsung masuk ke dashboard demo.</span></li>
              <li>{icons.check}<span>Tagihan QRIS/VA dibayar lewat tombol simulasi; dana sungguhan tidak berpindah.</span></li>
              <li>{icons.check}<span>API key dipakai ke <span className="mono">/v1/chat/completions</span>, formatnya mengikuti OpenAI.</span></li>
            </ul>
          </div>
          <div className="auth-card">
            <div key={mode} className="auth-head">
              <h2>{isRegister ? 'Daftar akun' : 'Masuk'}</h2>
              <p className="muted small" style={{ margin: '6px 0 18px' }}>
                {isRegister ? 'Buat akun baru untuk mulai mencoba demo.' : 'Masuk untuk mengelola saldo, aplikasi, dan kuota AI.'}
              </p>
            </div>
            {error && <div className="alert alert-error" role="alert">{error}</div>}
            <form onSubmit={submit}>
              <div className="field">
                <label htmlFor="auth-email">Email</label>
                <input id="auth-email" className="input" type="email" required autoComplete="email"
                  value={email} onChange={(e) => setEmail(e.target.value)} placeholder="nama@email.com" />
              </div>
              <div className="field">
                <label htmlFor="auth-password">Password</label>
                <input id="auth-password" className="input" type="password" required minLength={isRegister ? 10 : undefined} maxLength={72}
                  autoComplete={isRegister ? 'new-password' : 'current-password'}
                  value={password} onChange={(e) => setPassword(e.target.value)}
                  placeholder={isRegister ? 'Minimal 10 karakter' : 'Password akunmu'} />
                {isRegister && <p className="hint">Minimal 10 karakter, bukan password umum.</p>}
              </div>
              <button type="submit" className="btn btn-primary btn-block" disabled={busy}>
                {busy ? 'Memproses…' : isRegister ? 'Daftar & masuk' : 'Masuk'}
              </button>
            </form>
            <p className="auth-switch">
              {isRegister ? 'Sudah punya akun? ' : 'Belum punya akun? '}
              <button type="button" className="link-btn"
                onClick={() => { setError(''); setMode(isRegister ? 'login' : 'register') }}>
                {isRegister ? 'Masuk' : 'Daftar'}
              </button>
            </p>
          </div>
        </section>
        <section className="proof-panel" aria-label="Template dan contoh API">
          <div className="proof-templates">
            <h2>Template yang bisa dideploy</h2>
            <p>Tarif katalog demo, ditagih per jam dari saldo sandbox.</p>
            <ul>
              {templates.map(([name, desc, price]) => (
                <li key={name}><strong>{name}</strong><span>{desc}</span><span className="proof-price">{price}</span></li>
              ))}
            </ul>
          </div>
          <div className="proof-api">
            <h2>Contoh panggilan API</h2>
            <pre tabIndex="0">{`BASE_URL="https://minisumopod.my.id"
curl "$BASE_URL/v1/chat/completions" \\
  -H "Authorization: Bearer <API_KEY_KAMU>" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "nama-model",
    "messages": [
      {"role": "user", "content": "Halo!"}
    ]
  }'`}</pre>
            <p>API key dibuat setelah masuk dan hanya ditampilkan sekali. Nama model dipilih dari katalog di dashboard, dan kuota berkurang sesuai token yang dipakai.</p>
          </div>
        </section>
        <section className="feature-grid" aria-label="Fitur">
          {features.map((f, i) => (
            <article key={f.title} className={`feature-card ${f.cls}`} style={{ '--d': `${i * 90}ms` }}>
              <div className="feature-icon">{f.icon}</div>
              <h3>{f.title}</h3><p>{f.text}</p>
            </article>
          ))}
        </section>
      </main>
      <footer className="landing-foot">mini-SumoPod · demo seleksi magang · pembayaran &amp; deployment mode sandbox</footer>
    </div>
  )
}

/* ================= DASHBOARD ================= */
function Dashboard({ user, balance, go }) {
  const wallet = useLoad(() => api('/api/wallet'))
  const deps = useLoad(() => api('/api/deployments'))
  const quota = useLoad(() => api('/api/ai/quota'))

  const deployments = deps.data?.deployments || []
  const running = deployments.filter((d) => String(d.status).toLowerCase() === 'running')
  const quotas = quota.data?.quotas || []
  const totalTokens = quotas.reduce((a, q) => a + Number(q.available_tokens || 0), 0)
  const ledger = (wallet.data?.ledger || []).slice(0, 5)
  const shownBalance = wallet.data?.balance ?? balance ?? user?.balance ?? 0

  return (
    <>
      <div className="page-head">
        <h1>Halo, {user?.email?.split('@')[0] || 'kamu'}</h1>
        <p>Ringkasan saldo, aplikasi, dan kuota AI kamu.</p>
      </div>
      <div className="stack">
        <section className="balance-hero" aria-label="Saldo">
          <div>
            <div className="label">Saldo saat ini</div>
            <div className="value"><CountUp value={shownBalance} format={rupiah} /></div>
            <div className="small" style={{ opacity: .85 }}>Saldo sandbox untuk demo — bukan uang asli.</div>
          </div>
          <button type="button" className="btn" onClick={() => go('topup')}>{icons.plus} Topup saldo</button>
        </section>

        <div className="grid-3">
          <section className="card stat">
            <div className="label">Aplikasi berjalan</div>
            <div className="value">{deps.loading ? '…' : `${running.length}`}<span className="muted" style={{ fontSize: 16, fontWeight: 600 }}> / {deployments.length}</span></div>
            <div className="sub">{running.length ? running.map((d) => d.name).join(', ') : 'Belum ada yang jalan'}</div>
          </section>
          <section className="card stat">
            <div className="label">Kuota AI tersedia</div>
            <div className="value">{quota.loading ? '…' : <CountUp value={totalTokens} />}</div>
            <div className="sub">token dari {quotas.length} model</div>
          </section>
          <section className="card">
            <div className="label" style={{ fontSize: 13, color: 'var(--muted)', fontWeight: 600, marginBottom: 10 }}>Aksi cepat</div>
            <div className="quick-actions">
              <button type="button" className="btn btn-sm" onClick={() => go('deploy')}>{icons.server} Deploy app</button>
              <button type="button" className="btn btn-sm" onClick={() => go('ai')}>{icons.key} Beli kuota AI</button>
              <button type="button" className="btn btn-sm" onClick={() => go('wallet')}>{icons.list} Riwayat</button>
            </div>
          </section>
        </div>

        {(deps.error || quota.error) && (
          <ErrorBox message={deps.error || quota.error}
            onRetry={() => { deps.reload(); quota.reload(); wallet.reload() }} />
        )}

        <section className="card">
          <div className="card-head">
            <h2>Transaksi terakhir</h2>
            <button type="button" className="btn btn-sm" onClick={() => go('wallet')}>Lihat semua</button>
          </div>
          {wallet.loading ? <Skeleton rows={4} label="Memuat transaksi…" /> : wallet.error
            ? <ErrorBox message={wallet.error} onRetry={() => wallet.reload()} />
            : <LedgerTable rows={ledger} />}
        </section>
      </div>
    </>
  )
}

/* ================= RIWAYAT SALDO ================= */
function WalletPage({ balance, go }) {
  const wallet = useLoad(() => api('/api/wallet'))
  const rows = wallet.data?.ledger || []
  return (
    <>
      <div className="page-head">
        <h1>Riwayat saldo</h1>
        <p>Semua keluar-masuk saldo tercatat di sini.</p>
      </div>
      <div className="stack">
        <section className="balance-hero" aria-label="Saldo">
          <div>
            <div className="label">Saldo saat ini</div>
            <div className="value"><CountUp value={wallet.data?.balance ?? balance ?? 0} format={rupiah} /></div>
          </div>
          <button type="button" className="btn" onClick={() => go('topup')}>{icons.plus} Topup saldo</button>
        </section>
        <section className="card">
          <div className="card-head">
            <h2>Ledger</h2>
            <button type="button" className="btn btn-sm" onClick={() => wallet.reload()}>{icons.refresh} Muat ulang</button>
          </div>
          {wallet.loading ? <Skeleton rows={6} label="Memuat riwayat saldo…" /> : wallet.error
            ? <ErrorBox message={wallet.error} onRetry={() => wallet.reload()} />
            : <LedgerTable rows={rows} />}
        </section>
      </div>
    </>
  )
}

/* ================= TOPUP ================= */
const PRESETS = [10000, 25000, 50000, 100000, 250000, 500000]

function TopupPage({ toast, refreshBalance }) {
  const [preset, setPreset] = useState(50000)
  const [custom, setCustom] = useState('')
  const [method, setMethod] = useState('qris')
  const [invoice, setInvoice] = useState(null)
  const [busy, setBusy] = useState(false)
  const [payingId, setPayingId] = useState(null)
  const [error, setError] = useState('')
  const history = useLoad(() => api('/api/topups'))
  const topups = history.data?.topups || []
  const amount = custom !== '' ? Number(custom) : preset

  async function createTopup(e) {
    e.preventDefault()
    setError('')
    if (!Number.isFinite(amount) || amount < 10000 || amount > 10000000 || amount % 1000 !== 0) {
      setError('Nominal harus Rp10.000–Rp10.000.000 dan kelipatan Rp1.000.')
      return
    }
    setBusy(true)
    try {
      const data = await api('/api/topups', {
        method: 'POST',
        body: { amount, method, idempotency_key: idemKey() },
      })
      setInvoice(data.topup || data)
      history.reload(true)
      toast('Tagihan topup dibuat. Selesaikan pembayaran sandbox di bawah.')
    } catch (err) { setError(err.message) } finally { setBusy(false) }
  }

  async function simulatePay(topup) {
    setPayingId(topup.id); setError('')
    try {
      const data = await api(`/api/topups/${topup.id}/simulate-pay`, { method: 'POST', body: {} })
      const updated = data.topup || data
      if (invoice && invoice.id === topup.id) setInvoice({ ...invoice, ...updated, status: updated.status || 'paid' })
      await Promise.all([history.reload(true), refreshBalance()])
      toast(`Pembayaran sandbox berhasil — saldo bertambah ${rupiah(topup.amount)}.`)
    } catch (err) { setError(err.message) } finally { setPayingId(null) }
  }

  const invoicePaid = invoice && String(invoice.status).toLowerCase() === 'paid'

  return (
    <>
      <div className="page-head">
        <h1>Topup saldo</h1>
        <p>Isi saldo untuk deploy aplikasi dan membeli kuota AI. <span className="badge badge-sandbox">SANDBOX</span></p>
      </div>
      <div className="stack">
        <div className="alert alert-warn" role="note" style={{ marginBottom: 0 }}>
          <strong>Mode sandbox:</strong> pembayaran di halaman ini simulasi untuk demo seleksi magang.
          Tidak ada uang asli yang berpindah — gunakan tombol “Simulasi Bayar” untuk menyelesaikan tagihan.
        </div>
        {error && <ErrorBox message={error} />}

        <section className="card">
          <h2 style={{ marginBottom: 16 }}>Buat tagihan topup</h2>
          <form onSubmit={createTopup}>
            <div className="field">
              <label id="preset-label">Pilih nominal</label>
              <div className="preset-grid" role="group" aria-labelledby="preset-label">
                {PRESETS.map((p) => (
                  <button key={p} type="button"
                    className={`choice ${custom === '' && preset === p ? 'selected' : ''}`}
                    aria-pressed={custom === '' && preset === p}
                    onClick={() => { setPreset(p); setCustom('') }}>
                    <span className="choice-title">{rupiah(p)}</span>
                  </button>
                ))}
              </div>
            </div>
            <div className="field">
              <label htmlFor="custom-amount">Atau nominal lain (Rp)</label>
              <input id="custom-amount" className="input" type="number" min="10000" max="10000000" step="1000"
                inputMode="numeric" placeholder="Contoh: 75000"
                value={custom} onChange={(e) => setCustom(e.target.value)} />
              <p className="hint">Rp10.000–Rp10.000.000, kelipatan Rp1.000. Kosongkan untuk memakai nominal pilihan di atas.</p>
            </div>
            <div className="field">
              <label id="method-label">Metode pembayaran</label>
              <div className="method-grid" role="group" aria-labelledby="method-label">
                <button type="button" className={`choice ${method === 'qris' ? 'selected' : ''}`}
                  aria-pressed={method === 'qris'} onClick={() => setMethod('qris')}>
                  <span className="choice-title">QRIS</span>
                  <span className="choice-sub" style={{ display: 'block' }}>Scan kode QR dari e-wallet / m-banking</span>
                </button>
                <button type="button" className={`choice ${method === 'va' ? 'selected' : ''}`}
                  aria-pressed={method === 'va'} onClick={() => setMethod('va')}>
                  <span className="choice-title">Virtual Account</span>
                  <span className="choice-sub" style={{ display: 'block' }}>Transfer ke nomor VA bank</span>
                </button>
              </div>
            </div>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              {busy ? 'Membuat tagihan…' : `Buat tagihan ${rupiah(amount || 0)}`}
            </button>
          </form>
        </section>

        {invoice && (
          <section className="invoice" aria-label="Tagihan topup">
            <div className="card-head">
              <h2 style={{ fontSize: 17, fontWeight: 700 }}>Tagihan topup</h2>
              <span style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <span className="badge badge-sandbox">SANDBOX</span>
                <StatusBadge status={invoice.status} />
              </span>
            </div>
            <dl className="kv">
              <dt>Nominal</dt><dd>{rupiah(invoice.amount)}</dd>
              <dt>Metode</dt><dd>{String(invoice.method).toLowerCase() === 'va' ? 'Virtual Account' : 'QRIS'}</dd>
              <dt>Referensi</dt><dd className="mono">{invoice.reference || '—'}</dd>
              <dt>Dibuat</dt><dd>{fmtDate(invoice.created_at)}</dd>
              {invoice.expires_at && <><dt>Berlaku sampai</dt><dd>{fmtDate(invoice.expires_at)}</dd></>}
            </dl>
            <p className="small" style={{ margin: '14px 0' }}>
              {invoicePaid
                ? 'Tagihan ini sudah lunas dan saldo kamu sudah bertambah.'
                : String(invoice.method).toLowerCase() === 'va'
                  ? `Instruksi: transfer tepat ${rupiah(invoice.amount)} ke nomor Virtual Account ${invoice.reference || ''}, lalu saldo bertambah otomatis. Di sandbox, cukup klik tombol simulasi di bawah.`
                  : `Instruksi: scan QRIS dan bayar tepat ${rupiah(invoice.amount)} dengan referensi ${invoice.reference || ''}. Di sandbox, cukup klik tombol simulasi di bawah.`}
            </p>
            {!invoicePaid && (
              <button type="button" className="btn btn-primary" disabled={payingId === invoice.id}
                onClick={() => simulatePay(invoice)}>
                {payingId === invoice.id ? 'Memproses…' : 'Simulasi Bayar (Sandbox)'}
              </button>
            )}
          </section>
        )}

        <section className="card">
          <div className="card-head">
            <h2>Riwayat topup</h2>
            <button type="button" className="btn btn-sm" onClick={() => history.reload()}>{icons.refresh} Muat ulang</button>
          </div>
          {history.loading ? <Skeleton rows={3} label="Memuat riwayat topup…" /> : history.error
            ? <ErrorBox message={history.error} onRetry={() => history.reload()} />
            : topups.length === 0
              ? <Empty title="Belum ada topup">Tagihan topup pertamamu akan muncul di sini.</Empty>
              : topups.map((t) => (
                <div key={t.id} className="list-row">
                  <div>
                    <strong>{rupiah(t.amount)}</strong>{' '}
                    <span className="muted small">· {String(t.method).toLowerCase() === 'va' ? 'Virtual Account' : 'QRIS'}</span>
                    <div className="small muted">{fmtDate(t.created_at)}{t.reference ? <> · <span className="mono">{t.reference}</span></> : null}</div>
                  </div>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                    <StatusBadge status={t.status} />
                    {String(t.status).toLowerCase() === 'pending' && (
                      <button type="button" className="btn btn-sm btn-primary" disabled={payingId === t.id}
                        onClick={() => simulatePay(t)}>
                        {payingId === t.id ? 'Memproses…' : 'Simulasi Bayar'}
                      </button>
                    )}
                  </div>
                </div>
              ))}
        </section>
      </div>
    </>
  )
}

/* ================= DEPLOY ================= */
function LogsModal({ deployment, onClose }) {
  const logs = useLoad(() => api(`/api/deployments/${deployment.id}/logs`))
  const rows = logs.data?.logs || []
  const simulated = String(deployment.backend || '').toLowerCase().includes('simul')
  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal wide" role="dialog" aria-modal="true" aria-label={`Log ${deployment.name}`}
        onClick={(e) => e.stopPropagation()}>
        <div className="card-head">
          <h2 style={{ marginBottom: 0 }}>Log — {deployment.name}</h2>
          {simulated && <span className="badge badge-sandbox">SIMULASI</span>}
        </div>
        {simulated && (
          <p className="small muted" style={{ marginBottom: 12 }}>
            Deployment ini berjalan di backend simulasi, jadi log di bawah adalah log contoh.
          </p>
        )}
        {logs.loading ? <Loading text="Mengambil log…" /> : logs.error
          ? <ErrorBox message={logs.error} onRetry={() => logs.reload()} />
          : rows.length === 0
            ? <Empty title="Log masih kosong">Belum ada baris log dari aplikasi ini.</Empty>
            : (
              <div className="log-box" tabIndex="0" aria-label="Isi log">
                {rows.map((l, i) => (
                  <div key={i}>{l.ts ? <span className="ts">[{fmtDate(l.ts)}] </span> : null}{l.line}</div>
                ))}
              </div>
            )}
        <div className="modal-actions">
          <button type="button" className="btn" onClick={() => logs.reload()}>{icons.refresh} Muat ulang log</button>
          <button type="button" className="btn btn-primary" onClick={onClose}>Tutup</button>
        </div>
      </div>
    </div>
  )
}

function DeployPage({ toast, refreshBalance, go }) {
  const templates = useLoad(() => api('/api/templates'))
  const deps = useLoad(() => api('/api/deployments'))
  const [selected, setSelected] = useState(null)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [confirm, setConfirm] = useState(null) // {type:'delete'|'stop', dep}
  const [actionId, setActionId] = useState(null)
  const [logsFor, setLogsFor] = useState(null)

  const list = templates.data?.templates || []
  const deployments = deps.data?.deployments || []
  const chosen = list.find((t) => t.id === selected) || null

  // Polling status selama ada deployment yang sedang berubah status.
  const transitional = deployments.some((d) =>
    ['creating', 'starting', 'stopping', 'pending'].includes(String(d.status).toLowerCase()))
  useEffect(() => {
    if (!transitional) return undefined
    const t = setInterval(() => deps.reload(true), 3000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [transitional])

  async function deploy(e) {
    e.preventDefault()
    setError('')
    if (!chosen) { setError('Pilih template dulu ya.'); return }
    const clean = name.trim().toLowerCase()
    if (!/^[a-z]([a-z0-9-]{1,29}[a-z0-9])?$/.test(clean)) {
      setError('Nama aplikasi: 3–31 karakter, diawali huruf kecil, berisi huruf kecil/angka/tanda hubung, dan diakhiri huruf atau angka.')
      return
    }
    setBusy(true)
    try {
      const data = await api('/api/deployments', {
        method: 'POST',
        body: { template_id: chosen.id, name: clean, idempotency_key: idemKey() },
      })
      const dep = data.deployment || data
      toast(`Deployment “${dep.name || clean}” dibuat — statusnya akan berubah jadi Berjalan.`)
      setName('')
      await Promise.all([deps.reload(true), refreshBalance()])
    } catch (err) { setError(err.message) } finally { setBusy(false) }
  }

  async function act(dep, action) {
    setActionId(dep.id); setError('')
    try {
      if (action === 'delete') await api(`/api/deployments/${dep.id}`, { method: 'DELETE' })
      else await api(`/api/deployments/${dep.id}/${action}`, { method: 'POST', body: {} })
      toast(action === 'delete' ? `Deployment “${dep.name}” dihapus.`
        : action === 'stop' ? `Deployment “${dep.name}” dihentikan.`
        : `Deployment “${dep.name}” dinyalakan.`)
      setConfirm(null)
      await Promise.all([deps.reload(true), refreshBalance()])
    } catch (err) { setError(err.message) } finally { setActionId(null) }
  }

  return (
    <>
      <div className="page-head">
        <h1>Deploy aplikasi</h1>
        <p>Pilih template, beri nama, aplikasi langsung jalan. Biaya dipotong dari saldo per jam.</p>
      </div>
      <div className="stack">
        {error && (
          <div className="alert alert-error" role="alert">
            {error}
            {/saldo/i.test(error) && <> <button type="button" className="link-btn" onClick={() => go('topup')}>Topup saldo</button></>}
          </div>
        )}

        <section aria-label="Katalog template">
          <h2 style={{ fontSize: 18, fontWeight: 700, marginBottom: 14 }}>Katalog template</h2>
          {templates.loading ? <SkeletonCards count={4} label="Memuat template…" /> : templates.error
            ? <ErrorBox message={templates.error} onRetry={() => templates.reload()} />
            : list.length === 0
              ? <div className="card"><Empty title="Belum ada template">Katalog template masih kosong.</Empty></div>
              : (
                <div className="template-grid">
                  {list.map((t) => (
                    <article key={t.id} className="card template-card"
                      style={selected === t.id ? { borderColor: 'var(--accent)', boxShadow: '0 0 0 1px var(--accent) inset' } : undefined}>
                      <div className="t-head">
                        <span className="template-icon" aria-hidden="true">
                          {t.icon && String(t.icon).length <= 2 ? t.icon : (t.name || '?').slice(0, 1).toUpperCase()}
                        </span>
                        <h3>{t.name}</h3>
                      </div>
                      <p className="desc">{t.description}</p>
                      {t.specs && <p className="specs">{typeof t.specs === 'string' ? t.specs : JSON.stringify(t.specs)}</p>}
                      {t.image && <p className="specs mono">{t.image}</p>}
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                        <span className="price">{rupiah(t.price_per_hour)}<span>/jam</span></span>
                        <button type="button" className={`btn btn-sm ${selected === t.id ? 'btn-primary' : ''}`}
                          aria-pressed={selected === t.id} onClick={() => setSelected(t.id)}>
                          {selected === t.id ? 'Dipilih' : 'Pilih'}
                        </button>
                      </div>
                    </article>
                  ))}
                </div>
              )}
        </section>

        <section className="card">
          <h2 style={{ marginBottom: 6 }}>Deploy baru</h2>
          <p className="muted small" style={{ marginBottom: 16 }}>
            {chosen
              ? <>Template: <strong>{chosen.name}</strong> · {rupiah(chosen.price_per_hour)}/jam dipotong dari saldo.</>
              : 'Pilih salah satu template di atas, lalu beri nama aplikasimu.'}
          </p>
          <form onSubmit={deploy}>
            <div className="field">
              <label htmlFor="app-name">Nama aplikasi</label>
              <input id="app-name" className="input" required value={name}
                onChange={(e) => setName(e.target.value.toLowerCase())}
                placeholder="contoh: toko-saya" autoComplete="off" />
              <p className="hint">3–31 karakter, diawali huruf kecil. Nama ini jadi bagian URL aplikasimu.</p>
            </div>
            <button type="submit" className="btn btn-primary" disabled={busy || !chosen}>
              {busy ? 'Men-deploy…' : chosen ? `Deploy ${chosen.name}` : 'Pilih template dulu'}
            </button>
          </form>
        </section>

        <section aria-label="Deployment saya">
          <div className="card-head">
            <h2 style={{ fontSize: 18, fontWeight: 700 }}>Deployment saya</h2>
            <button type="button" className="btn btn-sm" onClick={() => deps.reload()}>{icons.refresh} Muat ulang</button>
          </div>
          {deps.loading ? <Skeleton rows={4} label="Memuat deployment…" /> : deps.error
            ? <ErrorBox message={deps.error} onRetry={() => deps.reload()} />
            : deployments.length === 0
              ? <div className="card"><Empty title="Belum ada deployment"
                  actionLabel="Deploy aplikasi pertama"
                  onAction={() => document.getElementById('app-name')?.focus()}>
                  Pilih template di katalog atas, beri nama, lalu klik Deploy.
                </Empty></div>
              : (
                <div className="stack">
                  {deployments.map((d) => {
                    const st = String(d.status).toLowerCase()
                    const simulated = String(d.backend || '').toLowerCase().includes('simul')
                    return (
                      <article key={d.id} className="card deploy-card">
                        <div className="d-head">
                          <div>
                            <h3>{d.name}</h3>
                            <p className="small muted">
                              {d.template_name || 'Template'} · {rupiah(d.price_per_hour)}/jam
                              {simulated ? ' · backend simulasi' : d.backend ? ` · ${d.backend}` : ''}
                            </p>
                          </div>
                          <span style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            {simulated && <span className="badge badge-sandbox">SIMULASI</span>}
                            <StatusBadge status={d.status} />
                          </span>
                        </div>
                        <dl className="kv" style={{ marginTop: 14 }}>
                          <dt>URL</dt>
                          <dd>{safeUrl(d.url)
                            ? <a href={safeUrl(d.url)} target="_blank" rel="noreferrer">{d.url}</a>
                            : <span className="muted">Menunggu aplikasi jalan…</span>}</dd>
                          <dt>Dibayar sampai</dt><dd>{fmtDate(d.paid_until)}</dd>
                          <dt>Dibuat</dt><dd>{fmtDate(d.created_at)}</dd>
                        </dl>
                        <div className="actions">
                          {st === 'running' && (
                            <button type="button" className="btn btn-sm" disabled={actionId === d.id}
                              onClick={() => setConfirm({ type: 'stop', dep: d })}>Stop</button>
                          )}
                          {st === 'stopped' && (
                            <button type="button" className="btn btn-sm btn-primary" disabled={actionId === d.id}
                              onClick={() => act(d, 'start')}>
                              {actionId === d.id ? 'Memproses…' : 'Start'}
                            </button>
                          )}
                          <button type="button" className="btn btn-sm" onClick={() => setLogsFor(d)}>Lihat log</button>
                          {safeUrl(d.url) && st === 'running' && (
                            <>
                              <a className="btn btn-sm btn-primary" href={safeUrl(d.url)} target="_blank" rel="noreferrer">
                                Buka aplikasi
                              </a>
                              <button type="button" className="btn btn-sm"
                                onClick={() => copyText(d.url, toast, 'URL aplikasi disalin.')}>
                                {icons.copy} Salin URL
                              </button>
                            </>
                          )}
                          <button type="button" className="btn btn-sm btn-danger" disabled={actionId === d.id}
                            onClick={() => setConfirm({ type: 'delete', dep: d })}>Hapus</button>
                        </div>
                      </article>
                    )
                  })}
                </div>
              )}
        </section>
      </div>

      {logsFor && <LogsModal deployment={logsFor} onClose={() => setLogsFor(null)} />}
      {confirm && (
        <ConfirmModal
          title={confirm.type === 'delete' ? 'Hapus deployment?' : 'Stop deployment?'}
          confirmLabel={confirm.type === 'delete' ? 'Ya, hapus' : 'Ya, stop'}
          danger={confirm.type === 'delete'}
          busy={actionId === confirm.dep.id}
          onClose={() => setConfirm(null)}
          onConfirm={() => act(confirm.dep, confirm.type)}>
          {confirm.type === 'delete'
            ? <>Deployment <strong>{confirm.dep.name}</strong> akan dihapus permanen dan URL-nya tidak bisa diakses lagi. Tindakan ini tidak bisa dibatalkan.</>
            : <>Deployment <strong>{confirm.dep.name}</strong> akan dihentikan dan URL-nya tidak bisa diakses sampai dinyalakan lagi.</>}
        </ConfirmModal>
      )}
    </>
  )
}

/* ================= AI ================= */
function AiPage({ toast, refreshBalance, go }) {
  const models = useLoad(() => api('/api/ai/models'))
  const quota = useLoad(() => api('/api/ai/quota'))
  const keys = useLoad(() => api('/api/ai/keys'))
  const usage = useLoad(() => api('/api/ai/usage'))

  const [error, setError] = useState('')
  const [buyConfirm, setBuyConfirm] = useState(null)
  const [buying, setBuying] = useState(false)
  const [keyName, setKeyName] = useState('')
  const [creatingKey, setCreatingKey] = useState(false)
  const [newKey, setNewKey] = useState(null) // {id,name,key,prefix} — tampil sekali
  const [revokeConfirm, setRevokeConfirm] = useState(null)
  const [revoking, setRevoking] = useState(false)

  // Test console
  const [chatModel, setChatModel] = useState('')
  const [chatKey, setChatKey] = useState('')
  const [prompt, setPrompt] = useState('Halo! Perkenalkan dirimu dalam satu kalimat.')
  const [chatBusy, setChatBusy] = useState(false)
  const [chatResult, setChatResult] = useState(null)
  const [chatError, setChatError] = useState('')
  const chatAbort = useRef(null)

  const modelList = models.data?.models || []
  const quotas = quota.data?.quotas || []
  const keyList = keys.data?.keys || []
  const usageRows = usage.data?.usage || []

  useEffect(() => {
    if (!chatModel && modelList.length) setChatModel(modelList[0].slug || modelList[0].id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [modelList.length])

  async function buy(model) {
    setBuying(true); setError('')
    try {
      await api('/api/ai/purchase', {
        method: 'POST',
        body: { model_id: model.id, idempotency_key: idemKey() },
      })
      toast(`Kuota ${model.name} bertambah ${num(model.package_tokens)} token.`)
      setBuyConfirm(null)
      await Promise.all([quota.reload(true), refreshBalance()])
    } catch (err) { setError(err.message) } finally { setBuying(false) }
  }

  async function createKey(e) {
    e.preventDefault()
    setCreatingKey(true); setError('')
    try {
      const data = await api('/api/ai/keys', { method: 'POST', body: { name: keyName.trim() || 'API key' } })
      const k = data.key && typeof data.key === 'object' ? data.key : data
      setNewKey(k)
      if (k.key) setChatKey(k.key)
      setKeyName('')
      keys.reload(true)
      toast('API key dibuat. Salin sekarang — key hanya ditampilkan sekali.')
    } catch (err) { setError(err.message) } finally { setCreatingKey(false) }
  }

  async function revoke(k) {
    setRevoking(true); setError('')
    try {
      await api(`/api/ai/keys/${k.id}`, { method: 'DELETE' })
      toast(`API key “${k.name}” dicabut.`)
      setRevokeConfirm(null)
      if (newKey && newKey.id === k.id) { setNewKey(null); setChatKey('') }
      keys.reload(true)
    } catch (err) { setError(err.message) } finally { setRevoking(false) }
  }

  async function sendChat(e) {
    e.preventDefault()
    setChatError(''); setChatResult(null)
    if (!chatKey.trim()) { setChatError('Isi API key dulu — buat key baru di atas atau tempel key yang sudah ada.'); return }
    if (!chatModel) { setChatError('Pilih model dulu.'); return }
    if (!prompt.trim()) { setChatError('Tulis pesan dulu ya.'); return }
    setChatBusy(true)
    const controller = new AbortController()
    chatAbort.current = controller
    // Jawaban ditampilkan bertahap (streaming) seperti playground AI.
    setChatResult({ reply: '', usage: null, model: chatModel, streaming: true })
    try {
      let res
      try {
        res = await fetch('/v1/chat/completions', {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            Authorization: `Bearer ${chatKey.trim()}`,
          },
          body: JSON.stringify({
            model: chatModel,
            messages: [{ role: 'user', content: prompt }],
            stream: true,
            stream_options: { include_usage: true },
          }),
          signal: controller.signal,
        })
      } catch (err) {
        if (err.name === 'AbortError') throw err
        throw new Error('Tidak bisa menghubungi server. Periksa koneksi lalu coba lagi.')
      }
      if (!res.ok) {
        const data = await res.json().catch(() => ({}))
        throw new Error(errMessage(data, res.status))
      }
      if (!res.body || !res.body.getReader) {
        // Browser lama tanpa ReadableStream: baca sekaligus.
        const text = await res.text()
        const reply = [...text.matchAll(/"content":"((?:[^"\\]|\\.)*)"/g)]
          .map((m) => JSON.parse(`"${m[1]}"`)).join('')
        setChatResult({ reply: reply || '(jawaban kosong)', usage: null, model: chatModel, streaming: false })
      } else {
        const reader = res.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ''
        let reply = ''
        let usage = null
        let model = chatModel
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          const lines = buffer.split('\n')
          buffer = lines.pop() || ''
          for (const line of lines) {
            const trimmed = line.trim()
            if (!trimmed.startsWith('data:')) continue
            const payload = trimmed.slice(5).trim()
            if (payload === '[DONE]') continue
            try {
              const ev = JSON.parse(payload)
              if (ev.model) model = ev.model
              if (ev.usage) usage = ev.usage
              const piece = ev.choices?.[0]?.delta?.content || ''
              if (piece) {
                reply += piece
                setChatResult({ reply, usage, model, streaming: true })
              }
            } catch { /* potongan belum utuh, abaikan */ }
          }
        }
        setChatResult({ reply: reply || '(jawaban kosong)', usage, model, streaming: false })
      }
      quota.reload(true); usage.reload(true)
    } catch (err) {
      if (err.name === 'AbortError') {
        setChatResult((r) => (r ? { ...r, streaming: false, stopped: true } : r))
        setChatError('Streaming dihentikan. Kuota untuk permintaan ini sudah terpotong saat permintaan dimulai.')
        quota.reload(true); usage.reload(true)
      } else {
        setChatResult(null)
        setChatError(err.message)
      }
    } finally {
      setChatBusy(false)
      chatAbort.current = null
    }
  }

  const curlExample = [
    `curl ${window.location.origin}/v1/chat/completions \\`,
    `  -H "Authorization: Bearer sk-mini-..." \\`,
    `  -H "Content-Type: application/json" \\`,
    `  -d '{`,
    `    "model": "${chatModel || 'nama-model'}",`,
    `    "messages": [{"role": "user", "content": "Halo!"}]`,
    `  }'`,
    `# Streaming: tambah "stream": true di body untuk jawaban SSE bertahap.`,
  ].join('\n')

  return (
    <>
      <div className="page-head">
        <h1>AI &amp; API Key</h1>
        <p>Beli kuota token, buat API key, lalu panggil model lewat endpoint kompatibel OpenAI.</p>
      </div>
      <div className="stack">
        {error && (
          <div className="alert alert-error" role="alert">
            {error}
            {/saldo/i.test(error) && <> <button type="button" className="link-btn" onClick={() => go('topup')}>Topup saldo</button></>}
          </div>
        )}

        <section className="card" aria-label="Mulai cepat">
          <div className="card-head">
            <h2>Mulai cepat</h2>
            <span className="badge badge-blue">Kompatibel OpenAI</span>
          </div>
          <ol className="quickstart">
            <li><strong>Beli kuota</strong><span>Pilih model di katalog bawah, bayar pakai saldo.</span></li>
            <li><strong>Buat API key</strong><span>Key tampil sekali — simpan di tempat aman.</span></li>
            <li><strong>Panggil API</strong><span>Ganti base URL &amp; key di klien OpenAI favoritmu, atau coba test console di bawah.</span></li>
          </ol>
          <div className="base-url">
            <span className="small muted">Base URL</span>
            <code className="mono">{window.location.origin}/v1</code>
            <button type="button" className="btn btn-sm"
              onClick={() => copyText(`${window.location.origin}/v1`, toast, 'Base URL disalin.')}>
              {icons.copy} Salin
            </button>
          </div>
        </section>

        <section aria-label="Katalog model AI">
          <h2 style={{ fontSize: 18, fontWeight: 700, marginBottom: 14 }}>Katalog model</h2>
          {models.loading ? <SkeletonCards count={3} label="Memuat model AI…" /> : models.error
            ? <ErrorBox message={models.error} onRetry={() => models.reload()} />
            : modelList.length === 0
              ? <div className="card"><Empty title="Belum ada model">Katalog model AI masih kosong.</Empty></div>
              : (
                <div className="template-grid">
                  {modelList.map((m) => (
                    <article key={m.id} className="card template-card">
                      <div className="t-head">
                        <span className="template-icon" aria-hidden="true">{icons.server}</span>
                        <div>
                          <h3>{m.name}</h3>
                          <p className="small muted">{m.provider_label || m.slug}</p>
                        </div>
                      </div>
                      <p className="desc">{m.description}</p>
                      <p className="specs mono">{m.slug}</p>
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                        <span className="price">{rupiah(m.package_price)}
                          <span> / {num(m.package_tokens)} token</span></span>
                        <button type="button" className="btn btn-sm btn-primary" onClick={() => setBuyConfirm(m)}>
                          Beli kuota
                        </button>
                      </div>
                    </article>
                  ))}
                </div>
              )}
        </section>

        <section className="card" aria-label="Kuota saya">
          <div className="card-head">
            <h2>Kuota saya</h2>
            <button type="button" className="btn btn-sm" onClick={() => quota.reload()}>{icons.refresh} Muat ulang</button>
          </div>
          {quota.loading ? <Skeleton rows={3} label="Memuat kuota…" /> : quota.error
            ? <ErrorBox message={quota.error} onRetry={() => quota.reload()} />
            : quotas.length === 0
              ? <Empty title="Belum punya kuota AI">Beli paket kuota dari katalog model di atas untuk mulai.</Empty>
              : quotas.map((q) => {
                const avail = Number(q.available_tokens || 0)
                const used = Number(q.used_tokens || 0)
                const total = avail + used
                return (
                  <div key={q.model_id} style={{ padding: '10px 0', borderBottom: '1px solid var(--border)' }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                      <strong>{q.model_name}</strong>
                      <span className="small muted">
                        Tersedia <strong style={{ color: 'var(--ink)' }}><CountUp value={avail} /></strong> token · terpakai {num(used)}
                      </span>
                    </div>
                    <div className="progress" role="progressbar" aria-valuemin="0"
                      aria-valuemax={total || 1} aria-valuenow={avail}
                      aria-label={`Kuota tersisa ${q.model_name}`}>
                      <div style={{ width: `${total ? Math.round((avail / total) * 100) : 0}%` }} />
                    </div>
                  </div>
                )
              })}
        </section>

        <section className="card" aria-label="API key">
          <h2 style={{ marginBottom: 6 }}>API key</h2>
          <p className="muted small" style={{ marginBottom: 16 }}>
            API key dipakai untuk memanggil <span className="mono">/v1/chat/completions</span>.
            Key lengkap hanya ditampilkan <strong>sekali</strong> saat dibuat — simpan di tempat aman.
          </p>
          <form onSubmit={createKey} style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'flex-end' }}>
            <div className="field" style={{ flex: '1 1 220px', marginBottom: 0 }}>
              <label htmlFor="key-name">Nama key</label>
              <input id="key-name" className="input" value={keyName} required
                onChange={(e) => setKeyName(e.target.value)} placeholder="contoh: aplikasi-saya" />
            </div>
            <button type="submit" className="btn btn-primary" disabled={creatingKey}>
              {creatingKey ? 'Membuat…' : 'Buat API key'}
            </button>
          </form>

          {newKey && newKey.key && (
            <div className="key-reveal" style={{ marginTop: 18 }} role="status">
              <strong>API key baru “{newKey.name}” — salin sekarang.</strong>
              <p className="small muted">Key ini tidak akan ditampilkan lagi. Siapa pun yang memegangnya bisa memakai kuotamu.</p>
              <div className="key-value">{newKey.key}</div>
              <div className="actions" style={{ marginTop: 0 }}>
                <button type="button" className="btn btn-sm btn-primary"
                  onClick={() => copyText(newKey.key, toast, 'API key disalin.')}>
                  {icons.copy} Salin key
                </button>
                <button type="button" className="btn btn-sm" onClick={() => setNewKey(null)}>
                  Sudah kusimpan, sembunyikan
                </button>
              </div>
            </div>
          )}

          <div style={{ marginTop: 18 }}>
            {keys.loading ? <Skeleton rows={2} label="Memuat API key…" /> : keys.error
              ? <ErrorBox message={keys.error} onRetry={() => keys.reload()} />
              : keyList.length === 0
                ? <Empty title="Belum ada API key">Buat key pertamamu dengan form di atas.</Empty>
                : keyList.map((k) => (
                  <div key={k.id} className="list-row">
                    <div>
                      <strong>{k.name}</strong>{' '}
                      <span className="mono small muted">{k.prefix}…</span>
                      <div className="small muted">Dibuat {fmtDate(k.created_at)}</div>
                    </div>
                    {k.revoked
                      ? <StatusBadge status="revoked" />
                      : (
                        <button type="button" className="btn btn-sm btn-danger"
                          onClick={() => setRevokeConfirm(k)}>Revoke</button>
                      )}
                  </div>
                ))}
          </div>
        </section>

        <section className="card" aria-label="Test console">
          <h2 style={{ marginBottom: 6 }}>Test console</h2>
          <p className="muted small" style={{ marginBottom: 16 }}>
            Coba panggil model langsung dari sini. Permintaan memakai API key dan mengurangi kuota tokenmu.
          </p>
          <form onSubmit={sendChat}>
            <div className="grid-2">
              <div className="field">
                <label htmlFor="chat-model">Model</label>
                <select id="chat-model" className="input" value={chatModel}
                  onChange={(e) => setChatModel(e.target.value)}>
                  {modelList.length === 0 && <option value="">— belum ada model —</option>}
                  {modelList.map((m) => (
                    <option key={m.id} value={m.slug || m.id}>{m.name} ({m.slug})</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label htmlFor="chat-key">API key</label>
                <input id="chat-key" className="input mono" type="password" autoComplete="off"
                  value={chatKey} onChange={(e) => setChatKey(e.target.value)}
                  placeholder="sk-mini-…" />
                <p className="hint">Terisi otomatis setelah kamu membuat key baru, atau tempel key yang sudah ada.</p>
              </div>
            </div>
            <div className="field">
              <label htmlFor="chat-prompt">Pesan</label>
              <textarea id="chat-prompt" className="input" required value={prompt}
                onChange={(e) => setPrompt(e.target.value)} />
            </div>
            {chatError && <div className="alert alert-error" role="alert">{chatError}</div>}
            <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
              <button type="submit" className="btn btn-primary" disabled={chatBusy}>
                {chatBusy ? 'Menghasilkan respons…' : 'Kirim ke model'}
              </button>
              {chatBusy && (
                <button type="button" className="btn" onClick={() => chatAbort.current?.abort()}>
                  Hentikan
                </button>
              )}
            </div>
          </form>
          {chatResult && (
            <div style={{ marginTop: 18 }}>
              <div className="card-head" style={{ marginBottom: 8 }}>
                <p className="small muted">
                  Jawaban dari <strong>{chatResult.model}</strong>
                  {chatResult.streaming && <> · <span className="streaming-dot" aria-hidden="true" /> streaming…</>}
                  {chatResult.stopped && <> · dihentikan</>}
                  {chatResult.usage && (
                    <> · token: prompt {num(chatResult.usage.prompt_tokens)}, jawaban {num(chatResult.usage.completion_tokens)}, total {num(chatResult.usage.total_tokens)}</>
                  )}
                </p>
                {chatResult.reply && !chatResult.streaming && (
                  <button type="button" className="btn btn-sm"
                    onClick={() => copyText(chatResult.reply, toast, 'Jawaban disalin.')}>
                    {icons.copy} Salin jawaban
                  </button>
                )}
              </div>
              <div className="chat-reply" aria-live="polite">
                {chatResult.reply || 'Menunggu token pertama…'}
                {chatResult.streaming && <span className="chat-cursor" aria-hidden="true" />}
              </div>
            </div>
          )}
          <div style={{ marginTop: 22 }}>
            <div className="card-head">
              <h3 style={{ fontSize: 15, fontWeight: 700 }}>Contoh curl</h3>
              <button type="button" className="btn btn-sm"
                onClick={() => copyText(curlExample, toast, 'Contoh curl disalin.')}>
                {icons.copy} Salin
              </button>
            </div>
            <pre className="code" tabIndex="0">{curlExample}</pre>
          </div>
        </section>

        <section className="card" aria-label="Riwayat pemakaian AI">
          <div className="card-head">
            <h2>Riwayat pemakaian</h2>
            <button type="button" className="btn btn-sm" onClick={() => usage.reload()}>{icons.refresh} Muat ulang</button>
          </div>
          {usage.loading ? <Skeleton rows={4} label="Memuat riwayat pemakaian…" /> : usage.error
            ? <ErrorBox message={usage.error} onRetry={() => usage.reload()} />
            : usageRows.length === 0
              ? <Empty title="Belum ada pemakaian">Panggilan API pertamamu akan tercatat di sini.</Empty>
              : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr><th>Waktu</th><th>Model</th><th className="num">Prompt</th>
                        <th className="num">Jawaban</th><th className="num">Total token</th></tr>
                    </thead>
                    <tbody>
                      {usageRows.map((u) => (
                        <tr key={u.id}>
                          <td style={{ whiteSpace: 'nowrap' }}>{fmtDate(u.created_at)}</td>
                          <td>{u.model_name}</td>
                          <td className="num">{num(u.prompt_tokens)}</td>
                          <td className="num">{num(u.completion_tokens)}</td>
                          <td className="num"><strong>{num(u.total_tokens)}</strong></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
        </section>
      </div>

      {buyConfirm && (
        <ConfirmModal title="Beli kuota AI?" confirmLabel={`Bayar ${rupiah(buyConfirm.package_price)}`}
          busy={buying} onClose={() => setBuyConfirm(null)} onConfirm={() => buy(buyConfirm)}>
          Paket <strong>{num(buyConfirm.package_tokens)} token</strong> untuk model{' '}
          <strong>{buyConfirm.name}</strong> seharga <strong>{rupiah(buyConfirm.package_price)}</strong>{' '}
          akan dipotong dari saldo kamu.
        </ConfirmModal>
      )}
      {revokeConfirm && (
        <ConfirmModal title="Revoke API key?" confirmLabel="Ya, revoke" danger
          busy={revoking} onClose={() => setRevokeConfirm(null)} onConfirm={() => revoke(revokeConfirm)}>
          API key <strong>{revokeConfirm.name}</strong> (<span className="mono">{revokeConfirm.prefix}…</span>)
          akan langsung berhenti berfungsi. Aplikasi yang memakainya harus memakai key baru.
        </ConfirmModal>
      )}
    </>
  )
}

/* ================= APP SHELL ================= */
function App() {
  const [checking, setChecking] = useState(true)
  const [user, setUser] = useState(null)
  const [view, setView] = useState('dashboard')
  const [balance, setBalance] = useState(null)
  const [toastState, setToastState] = useState(null)
  const toastTimer = useRef(null)

  const toast = useCallback((msg, isError = false) => {
    setToastState({ msg, isError })
    clearTimeout(toastTimer.current)
    toastTimer.current = setTimeout(() => setToastState(null), 4200)
  }, [])

  const refreshBalance = useCallback(async () => {
    try {
      const w = await api('/api/wallet')
      if (typeof w.balance === 'number') setBalance(w.balance)
    } catch { /* saldo lama tetap ditampilkan */ }
  }, [])

  // Cek sesi tersimpan saat halaman dibuka.
  useEffect(() => {
    api('/auth/me')
      .then((data) => {
        const u = data.user || data
        setUser(u)
        if (typeof u.balance === 'number') setBalance(u.balance)
        refreshBalance()
      })
      .catch(() => {})
      .finally(() => setChecking(false))
  }, [refreshBalance])

  function handleAuth(u) {
    setUser(u)
    if (typeof u?.balance === 'number') setBalance(u.balance)
    setView('dashboard')
    refreshBalance()
  }

  async function logout() {
    try { await api('/auth/logout', { method: 'POST', body: {} }) } catch { /* tetap keluar */ }
    setUser(null); setBalance(null); setView('dashboard')
  }

  const go = (v) => { setView(v); window.scrollTo({ top: 0 }) }

  const toastEl = toastState && (
    <div className="toast-wrap" aria-live="polite">
      <div className={`toast ${toastState.isError ? 'toast-error' : ''}`} role="status">{toastState.msg}</div>
    </div>
  )

  if (checking) {
    return (
      <div className="center-screen">
        <div>
          <div className="brand" style={{ justifyContent: 'center', marginBottom: 14 }}>
            <span className="brand-mark">S</span>mini-SumoPod
          </div>
          <Loading text="Memeriksa sesi…" />
        </div>
      </div>
    )
  }

  if (!user) return <>{toastEl}<Landing onAuth={handleAuth} /></>

  const pageProps = { user, balance, go, toast, refreshBalance }

  return (
    <div className="shell">
      {toastEl}
      <aside className="sidebar">
        <div className="brand"><span className="brand-mark">S</span>mini-SumoPod</div>
        <nav aria-label="Navigasi utama">
          {NAV.map((n) => (
            <button key={n.id} type="button"
              className={`nav-item ${view === n.id ? 'active' : ''}`}
              aria-current={view === n.id ? 'page' : undefined}
              onClick={() => go(n.id)}>
              {n.icon}{n.label}
            </button>
          ))}
        </nav>
        <div className="sidebar-foot">
          <div className="sidebar-balance">
            <div className="label">Saldo</div>
            <div className="value"><CountUp value={balance ?? user.balance ?? 0} format={rupiah} /></div>
          </div>
          <div className="sidebar-user">{user.email}</div>
          <button type="button" className="nav-item" onClick={logout}>{icons.logout}Keluar</button>
        </div>
      </aside>

      <div style={{ minWidth: 0 }}>
        <header className="mobile-top">
          <div className="brand"><span className="brand-mark">S</span>mini-SumoPod</div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <strong><CountUp value={balance ?? user.balance ?? 0} format={rupiah} /></strong>
            <button type="button" className="btn btn-sm" onClick={logout} aria-label="Keluar">
              {icons.logout}
            </button>
          </div>
        </header>
        <main className="main page-enter" key={view}>
          {view === 'dashboard' && <Dashboard {...pageProps} />}
          {view === 'topup' && <TopupPage {...pageProps} />}
          {view === 'deploy' && <DeployPage {...pageProps} />}
          {view === 'ai' && <AiPage {...pageProps} />}
          {view === 'wallet' && <WalletPage {...pageProps} />}
        </main>
      </div>

      <nav className="bottom-nav" aria-label="Navigasi utama">
        {NAV.map((n) => (
          <button key={n.id} type="button" className={view === n.id ? 'active' : ''}
            aria-current={view === n.id ? 'page' : undefined} onClick={() => go(n.id)}>
            {n.icon}
            {n.id === 'topup' ? 'Topup' : n.id === 'deploy' ? 'Deploy' : n.id === 'ai' ? 'AI' : n.id === 'wallet' ? 'Riwayat' : 'Home'}
          </button>
        ))}
      </nav>
    </div>
  )
}

export default App
