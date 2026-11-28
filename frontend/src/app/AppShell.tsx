import { useEffect, useState } from 'react'
import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { fetchStaff } from '../lib/api'
import { canOpenMyAgenda } from '@/features/bookings/lib/myAgenda'
import { activeRole } from '../lib/permissions'
import { panelNavHeadingId, visiblePanelNav } from '../lib/panelNav'
import type { StaffMember } from '../lib/staff'
import { purgeOfflineApiCache } from '../lib/pwa'
import { clearSalonId, clearToken, clearUserId } from '../lib/session'
import { EmailVerificationBanner } from './components/EmailVerificationBanner'
import { NotificationCenter } from '@/features/notifications'
import { OfflineBanner, SyncStatusChip } from './components/SyncStatus'
import { ThemeToggle } from '@/features/theme'
import { NotificationsProvider } from './NotificationsContext'
import { OfflineProvider, offlineQueue } from './OfflineContext'
import { RealtimeProvider } from './RealtimeContext'
import { SalonProvider, useSalon } from './SalonContext'

function SalonSwitcher() {
  const { salonId, salons, loading, error, updateSalonId, refresh } = useSalon()

  if (loading) {
    return (
      <span className="shell__salon shell__salon--static" role="status">
        Cargando salón…
      </span>
    )
  }

  if (salons.length > 1) {
    return (
      <label className="shell__salon shell__salon--select">
        <span className="shell__salon-label">Salón</span>
        <select
          className="select shell__salon-select"
          value={salonId ?? ''}
          onChange={(event) => updateSalonId(event.target.value)}
          aria-label="Salón activo"
        >
          {salonId === null ? <option value="">Elegí un salón</option> : null}
          {salons.map((salon) => (
            <option key={salon.id} value={salon.id}>
              {salon.name}
            </option>
          ))}
        </select>
      </label>
    )
  }

  const active = salons.find((salon) => salon.id === salonId) ?? salons[0]
  if (active) {
    return (
      <span className="shell__salon shell__salon--static">
        <span className="shell__salon-label">Salón</span>
        <span className="shell__salon-value">{active.name}</span>
      </span>
    )
  }

  return (
    <button
      type="button"
      className="shell__salon shell__salon--static"
      onClick={refresh}
      title={error ?? undefined}
    >
      Sin salón asignado · Reintentar
    </button>
  )
}

function ShellChrome() {
  const navigate = useNavigate()
  const { salonId, salons, user } = useSalon()
  const role = activeRole(salons, salonId)
  // The brand of the panel is the ACTIVE salon (F16: no salon name is hard-coded).
  const brandName = salons.find((salon) => salon.id === salonId)?.name ?? 'Salón'
  // «Mi agenda» is shown only to whoever appears in /staff (the bookable team of
  // F2a); the list is re-read on every salon switch, so the entry follows it.
  const [staff, setStaff] = useState<StaffMember[]>([])
  const [staffLoaded, setStaffLoaded] = useState(false)
  // Below 900 px the nav lives behind this disclosure: the header stays a compact
  // sticky bar so the page content starts on the first screen.
  const [navOpen, setNavOpen] = useState(false)

  useEffect(() => {
    if (!salonId) {
      setStaff([])
      setStaffLoaded(false)
      return
    }
    let active = true
    setStaff([])
    setStaffLoaded(false)
    fetchStaff(salonId)
      .then((list) => {
        if (active) {
          setStaff(list)
          setStaffLoaded(true)
        }
      })
      .catch(() => {
        // The fallback of canOpenMyAgenda keeps a professional's agenda reachable.
      })
    return () => {
      active = false
    }
  }, [salonId])

  const canOpenMine = canOpenMyAgenda({
    staff,
    staffLoaded,
    userId: user?.id ?? null,
    role,
  })
  // S1/S2: the sections and who sees each entry live in `panelNav`, not here. While
  // `/me` is unknown only the entries every role has are offered: the menu never
  // proposes a page that would answer 403, and each page keeps its own guard.
  const navSections = visiblePanelNav({ role, canOpenMyAgenda: canOpenMine })

  const handleLogout = () => {
    clearToken()
    clearUserId()
    clearSalonId()
    // The queue of this account is never synced by the next one that signs in.
    offlineQueue.clear()
    offlineQueue.setScope(null)
    offlineQueue.clear()
    purgeOfflineApiCache()
    navigate('/login', { replace: true })
  }

  return (
    <div className="shell">
      <a className="skip-link" href="#contenido-panel">
        Saltar al contenido
      </a>

      <aside className="shell__sidebar" data-nav-open={navOpen}>
        <div className="shell__brand">
          <span className="shell__brand-name" title={brandName}>
            {brandName}
          </span>
          <span className="shell__brand-kicker">Panel del salón</span>
        </div>

        <button
          type="button"
          className="shell__nav-toggle"
          aria-expanded={navOpen}
          aria-controls="nav-panel"
          onClick={() => setNavOpen((value) => !value)}
        >
          <svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true" focusable="false">
            <path d="M3 5h14M3 10h14M3 15h14" stroke="currentColor" strokeWidth="1.8" />
          </svg>
          <span>{navOpen ? 'Cerrar' : 'Menú'}</span>
        </button>

        <div className="shell__nav-panel" id="nav-panel">
          <nav className="shell__nav" aria-label="Navegación del panel">
            {/* S2: one list per section, in order, each one labelled by the visible
                heading of its group. A section left empty is not rendered. */}
            {navSections.map((section) => {
              const headingId = panelNavHeadingId(section.title)
              return (
                <div className="shell__nav-group" key={section.title}>
                  <h2 className="shell__nav-heading" id={headingId}>
                    {section.title}
                  </h2>
                  <ul aria-labelledby={headingId}>
                    {section.entries.map((item) => (
                      <li key={item.to}>
                        <NavLink
                          to={item.to}
                          end={item.to === '/panel'}
                          onClick={() => setNavOpen(false)}
                        >
                          {item.label}
                        </NavLink>
                      </li>
                    ))}
                  </ul>
                </div>
              )
            })}
          </nav>

          <div className="shell__sidebar-foot">
            <a href="/" className="shell__public-link">
              Ver sitio público ↗
            </a>
            <button type="button" className="btn btn--quiet btn--sm" onClick={handleLogout}>
              Cerrar sesión
            </button>
          </div>
        </div>
      </aside>

      <div className="shell__main">
        <header className="shell__topbar">
          <div className="shell__topbar-main">
            <SalonSwitcher />
            <p className="shell__hint">Los montos se muestran en dólares estadounidenses (USD).</p>
          </div>
          <div className="shell__topbar-actions">
            <ThemeToggle />
            <SyncStatusChip />
            <NotificationCenter />
          </div>
        </header>
        <EmailVerificationBanner />
        <OfflineBanner />
        <main className="shell__content" id="contenido-panel">
          <Outlet />
        </main>
      </div>
    </div>
  )
}

/**
 * Providers of the internal app: the active salon, the notification stream and
 * the offline queue/connectivity state. Order matters: notifications need the
 * salon id, the offline queue is independent.
 */
export function AppShell() {
  return (
    <SalonProvider>
      <RealtimeProvider>
        <NotificationsProvider>
          <OfflineProvider>
            <ShellChrome />
          </OfflineProvider>
        </NotificationsProvider>
      </RealtimeProvider>
    </SalonProvider>
  )
}
