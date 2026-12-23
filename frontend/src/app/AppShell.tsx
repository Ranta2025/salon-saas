import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { fetchStaff } from '../lib/api'
import { canOpenMyAgenda } from '@/features/bookings/lib/myAgenda'
import { canViewOwnCommissions } from '@/features/team/lib/payroll'
import {
  activeRole,
  canViewDeposits,
  canViewInventory,
  canViewLoyalty,
  canViewPackages,
  canViewReviews,
  canViewSalonProfile,
  canViewWaitlist,
  isManager,
} from '../lib/permissions'
import type { StaffMember } from '../lib/staff'
import { purgeOfflineApiCache } from '../lib/pwa'
import { clearSalonId, clearToken, clearUserId } from '../lib/session'
import { EmailVerificationBanner } from './components/EmailVerificationBanner'
import { NotificationCenter } from '@/features/notifications'
import { MobileTabBar } from './components/MobileTabBar'
import { OfflineBanner, SyncStatusChip } from './components/SyncStatus'
import { ThemeToggle } from '@/features/theme'
import { NotificationsProvider } from './NotificationsContext'
import { OfflineProvider, offlineQueue } from './OfflineContext'
import { RealtimeProvider } from './RealtimeContext'
import { SalonProvider, useSalon } from './SalonContext'

type NavEntry = {
  to: string
  label: string
  end: boolean
  /** Only owner/admin see it; the page itself also guards the role. */
  managerOnly?: boolean
  /** Only whoever attends clients in the active salon sees it (S-F2b-5). */
  agendaOnly?: boolean
  /**
   * Only owner, admin and professional see their own commissions (D7); reception
   * does not, and the page itself also guards the role.
   */
  commissionsOnly?: boolean
  /**
   * Inventory (contract F6, D7): owner, admin and reception read the stock; a
   * professional does not see the entry and gets `ManagerOnlyNotice` on the page.
   */
  inventoryOnly?: boolean
  /**
   * Waiting list (contract F7, D8): owner, admin and reception read the avisos;
   * a professional does not see the entry and gets the notice on the page.
   */
  waitlistOnly?: boolean
  /**
   * Prepaid packages (contract F8, D8/D10): owner, admin and reception read the
   * catalog; a professional does not see the entry and gets the notice on the page.
   */
  packagesOnly?: boolean
  /**
   * Loyalty (contract F9, D5-D7): owner, admin and reception use it; a professional
   * does not see the entry and gets the notice on the page.
   */
  loyaltyOnly?: boolean
  /**
   * Deposits (contract F11, D3/D10): owner, admin and reception see the entry and the
   * list; a professional gets the notice on the page.
   */
  depositsOnly?: boolean
  /**
   * «Mi salón» (contract F16, D7): owner, admin and reception see the entry; a
   * professional does not and gets the notice on the page.
   */
  salonProfileOnly?: boolean
  /**
   * Reviews (contract F13, D6/D8): owner, admin and reception read them; a
   * professional does not see the entry and gets the notice on the page.
   */
  reviewsOnly?: boolean
}

const NAV: readonly NavEntry[] = [
  { to: '/panel', label: 'Panel', end: true },
  { to: '/panel/mi-agenda', label: 'Mi agenda', end: false, agendaOnly: true },
  { to: '/panel/calendario', label: 'Calendario', end: false },
  { to: '/panel/pos', label: 'Ventas', end: false },
  { to: '/panel/servicios', label: 'Servicios', end: false },
  { to: '/panel/inventario', label: 'Inventario', end: false, inventoryOnly: true },
  // F8: short label on purpose (three columns at 390 px); the page is titled
  // «Paquetes prepagos».
  { to: '/panel/paquetes', label: 'Paquetes', end: false, packagesOnly: true },
  // F9: short label on purpose (three columns at 390 px); the page is titled
  // «Programa de fidelidad».
  { to: '/panel/fidelidad', label: 'Fidelidad', end: false, loyaltyOnly: true },
  // F11: short label on purpose (three columns at 390 px); the page is titled «Señas».
  { to: '/panel/senas', label: 'Señas', end: false, depositsOnly: true },
  // The label is short on purpose: five columns at 375 px keep every entry in
  // two rows (S-F2e-5). The page itself is titled «Equipamiento del salón».
  { to: '/panel/equipamiento', label: 'Puestos', end: false, managerOnly: true },
  // F16: «Mi salón» is the profile and gallery of the public page. Owner/admin
  // edit it and reception reads it; a professional does not see the entry. The
  // label is short on purpose (three columns at 390 px); the page is titled
  // «Mi salón».
  { to: '/panel/mi-salon', label: 'Mi salón', end: false, salonProfileOnly: true },
  // F13: what clients wrote about the salon. Owner/admin hide and show a review and
  // write the settings; reception reads the list. A professional does not see it.
  { to: '/panel/resenas', label: 'Reseñas', end: false, reviewsOnly: true },
  { to: '/panel/clientes', label: 'Clientes', end: false },
  { to: '/panel/avisos', label: 'Avisos', end: false },
  // F7: the notices with personal data are read by owner, admin and reception.
  // Short label on purpose: the three columns at 390 px keep every entry in two
  // rows without clipping (S-F2e-5); the page is titled «Lista de espera».
  { to: '/panel/lista-de-espera', label: 'Espera', end: false, waitlistOnly: true },
  { to: '/panel/equipo', label: 'Equipo', end: false, managerOnly: true },
  { to: '/panel/nomina', label: 'Nómina', end: false, managerOnly: true },
  // F3b: expenses and net profit are money, so only owner/admin see them.
  { to: '/panel/gastos', label: 'Gastos', end: false, managerOnly: true },
  { to: '/panel/ganancias', label: 'Ganancias', end: false, managerOnly: true },
  // F4: the CSV exports include money and personal data, so only owner/admin.
  { to: '/panel/exportar', label: 'Exportar', end: false, managerOnly: true },
  // Short label on purpose: the entries keep five columns without overflow at
  // 375/390 px (S-F2e-5, S-F3.2-5 and S-F3b). The page is titled «Mis comisiones».
  { to: '/panel/mis-comisiones', label: 'Comisiones', end: false, commissionsOnly: true },
  { to: '/panel/ajustes', label: 'Ajustes', end: false, managerOnly: true },
  // F10: the audit log says who did what (names and money actions), so only
  // owner/admin see it; the page itself also guards the role and the server 403s.
  // Short label on purpose (three columns at 390 px).
  { to: '/panel/actividad', label: 'Actividad', end: false, managerOnly: true },
  // F10: the two-step verification belongs to the person, so EVERY member sees
  // «Seguridad» whatever the role. Short label on purpose (three columns at 390 px).
  { to: '/panel/seguridad', label: 'Seguridad', end: false },
]

// Agrupación de la navegación. Con 24 entradas en una sola lista plana el panel
// lateral se lee como una pared: todo junto, sin jerarquía, y el destino que
// buscás no aparece. Las secciones son las que usa el salón en el día a día.
// Los `to` de acá son la única fuente de orden: un ítem que no esté en ninguna
// sección no se dibuja, así que al agregar una entrada hay que sumarla acá.
const NAV_GROUPS: readonly { id: string; label: string; paths: readonly string[] }[] = [
  {
    id: 'operacion',
    label: 'Operación',
    paths: ['/panel', '/panel/calendario', '/panel/mi-agenda', '/panel/lista-de-espera', '/panel/avisos'],
  },
  {
    id: 'ventas',
    label: 'Ventas',
    paths: ['/panel/pos', '/panel/paquetes', '/panel/senas', '/panel/fidelidad'],
  },
  {
    id: 'catalogo',
    label: 'Catálogo',
    paths: ['/panel/servicios', '/panel/inventario', '/panel/equipamiento'],
  },
  {
    id: 'clientes',
    label: 'Clientes',
    paths: ['/panel/clientes', '/panel/resenas'],
  },
  {
    id: 'administracion',
    label: 'Administración',
    paths: [
      '/panel/mi-salon',
      '/panel/equipo',
      '/panel/nomina',
      '/panel/gastos',
      '/panel/ganancias',
      '/panel/exportar',
      '/panel/actividad',
      '/panel/ajustes',
    ],
  },
  {
    id: 'cuenta',
    label: 'Mi cuenta',
    paths: ['/panel/mis-comisiones', '/panel/seguridad'],
  },
]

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
      // On phones the brand of the header already shows this name, so CSS hides it.
      <span className="shell__salon shell__salon--static shell__salon--named">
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
  // Below 900 px the daily sections live in the bottom bar and the whole nav opens
  // from its «Más» button: the header is only the brand.
  const [navOpen, setNavOpen] = useState(false)
  const navPanelRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!navOpen) {
      return
    }
    // The button is at the end of the page and the panel at the start: without
    // moving the focus a keyboard or screen reader user would not find it.
    navPanelRef.current?.querySelector('a')?.focus()
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setNavOpen(false)
      }
    }
    window.addEventListener('keydown', closeOnEscape)
    return () => window.removeEventListener('keydown', closeOnEscape)
  }, [navOpen])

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
  // While `/me` is unknown (loading or failed) the entries stay visible; the page
  // behind them guards the role and explains a 403 instead of crashing.
  const showManagerEntries = isManager(role) || role === null
  const navItems = NAV.filter((item) => {
    if (item.managerOnly && !showManagerEntries) {
      return false
    }
    if (item.commissionsOnly && role !== null && !canViewOwnCommissions(role)) {
      return false
    }
    // While `/me` is unknown the entry stays visible (role === null) and the page
    // explains the 403 instead of hiding the section from a real reader.
    if (item.inventoryOnly && role !== null && !canViewInventory(role)) {
      return false
    }
    if (item.waitlistOnly && role !== null && !canViewWaitlist(role)) {
      return false
    }
    if (item.packagesOnly && role !== null && !canViewPackages(role)) {
      return false
    }
    if (item.loyaltyOnly && role !== null && !canViewLoyalty(role)) {
      return false
    }
    if (item.depositsOnly && role !== null && !canViewDeposits(role)) {
      return false
    }
    if (item.salonProfileOnly && role !== null && !canViewSalonProfile(role)) {
      return false
    }
    if (item.reviewsOnly && role !== null && !canViewReviews(role)) {
      return false
    }
    return !item.agendaOnly || canOpenMine
  })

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

        <div className="shell__nav-panel" id="nav-panel" ref={navPanelRef}>
          <nav className="shell__nav" aria-label="Navegación del panel">
            {NAV_GROUPS.map((group) => {
              // El orden lo manda `group.paths`, no el de NAV: si no, dentro de
              // una sección las entradas salen en el orden histórico de la lista
              // plana (por ejemplo «Reseñas» antes que «Clientes»).
              const items = group.paths
                .map((path) => navItems.find((item) => item.to === path))
                .filter((item): item is NavEntry => Boolean(item))
              if (items.length === 0) {
                return null
              }
              const headingId = `nav-${group.id}`
              return (
                <div className="shell__nav-group" key={group.id}>
                  <p className="shell__nav-label" id={headingId}>
                    {group.label}
                  </p>
                  <ul aria-labelledby={headingId}>
                    {items.map((item) => (
                      <li key={item.to}>
                        <NavLink to={item.to} end={item.end} onClick={() => setNavOpen(false)}>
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

      <MobileTabBar
        moreOpen={navOpen}
        onNavigate={() => setNavOpen(false)}
        onToggleMore={() => setNavOpen((value) => !value)}
      />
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
