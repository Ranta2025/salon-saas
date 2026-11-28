/**
 * Menu of the panel (S1, S2, S3). The sections, the order and who sees each entry
 * live here as pure data plus one predicate per access rule, so `AppShell` only
 * renders what this returns and the tests pin the matrix without a browser.
 *
 * The server is the authority and every page keeps its own guard: an entry the
 * menu hides is never rendered by typing its URL. While the role is unknown (the
 * identity call is loading or failed) only the entries every role has are shown —
 * never the whole menu, which would offer pages that answer 403.
 */

import { canViewOwnCommissions } from '../features/team/lib/payroll.ts'
import {
  canSell,
  canViewDashboard,
  canViewDeposits,
  canViewInventory,
  canViewLoyalty,
  canViewPackages,
  canViewReviews,
  canViewSalonProfile,
  canViewWaitlist,
  isManager,
  type Role,
} from './permissions.ts'

/**
 * Why an entry is visible. Each tag names one rule of the server, so a new page
 * picks a tag instead of re-inventing a condition in the shell.
 */
export type PanelNavAccess =
  /** Every member of the salon, whatever the role (and while it is unknown). */
  | 'everyone'
  /** Dashboard of `/panel`: `PuedeVerPlata`. */
  | 'dashboard'
  /** Whoever is bookable in `/staff` (no role needed). */
  | 'myAgenda'
  /** Owner and admin (`CanManage`). */
  | 'manager'
  /** POS and sales: `PuedeVender` / `PuedeVerPlata`. */
  | 'sell'
  /** Waiting list of the salon. */
  | 'waitlist'
  /** Loyalty program. */
  | 'loyalty'
  /** Reviews of the salon. */
  | 'reviews'
  /** Deposits (señas). */
  | 'deposits'
  /** Prepaid packages. */
  | 'packages'
  /** Inventory of the salon. */
  | 'inventory'
  /** Own commissions (owner, admin and professional; not reception). */
  | 'commissions'
  /** «Mi salón»: profile and gallery of the public page. */
  | 'salonProfile'

export type PanelNavEntry = {
  to: string
  label: string
  access: PanelNavAccess
}

export type PanelNavSection = {
  /** Visible heading of the group; a section with no visible entry is not rendered. */
  title: string
  entries: readonly PanelNavEntry[]
}

export type PanelNavInput = {
  /** Role in the active salon; `null` while `/me` loads or after it failed. */
  role: Role | null
  /** Bookability of the person in the active salon (`/staff`). */
  canOpenMyAgenda: boolean
}

/** Visibility rule of each tag (S1). */
const VISIBLE: Record<PanelNavAccess, (input: PanelNavInput) => boolean> = {
  everyone: () => true,
  dashboard: ({ role }) => canViewDashboard(role),
  myAgenda: ({ canOpenMyAgenda }) => canOpenMyAgenda,
  manager: ({ role }) => isManager(role),
  sell: ({ role }) => canSell(role),
  waitlist: ({ role }) => canViewWaitlist(role),
  loyalty: ({ role }) => canViewLoyalty(role),
  reviews: ({ role }) => canViewReviews(role),
  deposits: ({ role }) => canViewDeposits(role),
  packages: ({ role }) => canViewPackages(role),
  inventory: ({ role }) => canViewInventory(role),
  commissions: ({ role }) => canViewOwnCommissions(role),
  salonProfile: ({ role }) => canViewSalonProfile(role),
}

/** Sections and entries of the sidebar, in the order S2 documents them. */
export const PANEL_NAV: readonly PanelNavSection[] = [
  {
    title: 'Agenda',
    entries: [
      { to: '/panel', label: 'Panel', access: 'dashboard' },
      { to: '/panel/mi-agenda', label: 'Mi agenda', access: 'myAgenda' },
      { to: '/panel/calendario', label: 'Calendario', access: 'everyone' },
      // F7: the notices with personal data are read by owner, admin and reception.
      // Short label on purpose (three columns at 390 px); the page is titled
      // «Lista de espera».
      { to: '/panel/lista-de-espera', label: 'Espera', access: 'waitlist' },
    ],
  },
  {
    title: 'Clientes',
    entries: [
      { to: '/panel/clientes', label: 'Clientes', access: 'everyone' },
      // F9: short label on purpose; the page is titled «Programa de fidelidad».
      { to: '/panel/fidelidad', label: 'Fidelidad', access: 'loyalty' },
      // F13: what clients wrote about the salon.
      { to: '/panel/resenas', label: 'Reseñas', access: 'reviews' },
    ],
  },
  {
    title: 'Ventas',
    entries: [
      { to: '/panel/pos', label: 'Ventas', access: 'sell' },
      // F11: short label on purpose; the page is titled «Señas».
      { to: '/panel/senas', label: 'Señas', access: 'deposits' },
      // F8: short label on purpose; the page is titled «Paquetes prepagos».
      { to: '/panel/paquetes', label: 'Paquetes', access: 'packages' },
    ],
  },
  {
    title: 'Catálogo',
    entries: [
      // S3: reception and a professional read the catalog; writing it is owner
      // and admin, and the page hides the form for everybody else.
      { to: '/panel/servicios', label: 'Servicios', access: 'everyone' },
      { to: '/panel/inventario', label: 'Inventario', access: 'inventory' },
      // The page is titled «Equipamiento del salón»; the short label keeps the
      // three columns of a phone without clipping.
      { to: '/panel/equipamiento', label: 'Puestos', access: 'manager' },
    ],
  },
  {
    title: 'Equipo',
    entries: [
      { to: '/panel/equipo', label: 'Equipo', access: 'manager' },
      { to: '/panel/nomina', label: 'Nómina', access: 'manager' },
      // F3: the page is titled «Mis comisiones».
      { to: '/panel/mis-comisiones', label: 'Comisiones', access: 'commissions' },
    ],
  },
  {
    title: 'Finanzas',
    entries: [
      // F3b: expenses and net profit are money, so only owner/admin see them.
      { to: '/panel/gastos', label: 'Gastos', access: 'manager' },
      { to: '/panel/ganancias', label: 'Ganancias', access: 'manager' },
      // F4: the CSV exports include money and personal data.
      { to: '/panel/exportar', label: 'Exportar', access: 'manager' },
    ],
  },
  {
    title: 'Salón',
    entries: [
      // F16: profile and gallery of the public page.
      { to: '/panel/mi-salon', label: 'Mi salón', access: 'salonProfile' },
      { to: '/panel/ajustes', label: 'Ajustes', access: 'manager' },
      // F10: the audit log says who did what, so only owner/admin see it.
      { to: '/panel/actividad', label: 'Actividad', access: 'manager' },
    ],
  },
  {
    title: 'Cuenta',
    entries: [
      { to: '/panel/avisos', label: 'Avisos', access: 'everyone' },
      // The two-step verification belongs to the person: every role sees it.
      { to: '/panel/seguridad', label: 'Seguridad', access: 'everyone' },
    ],
  },
]

/** Whether the menu offers this entry to this person (S1). */
export function isPanelNavEntryVisible(entry: PanelNavEntry, input: PanelNavInput): boolean {
  return VISIBLE[entry.access](input)
}

/** Sections with their visible entries; a section left empty is dropped (S2). */
export function visiblePanelNav(input: PanelNavInput): PanelNavSection[] {
  const sections: PanelNavSection[] = []
  for (const section of PANEL_NAV) {
    const entries = section.entries.filter((entry) => isPanelNavEntryVisible(entry, input))
    if (entries.length > 0) {
      sections.push({ title: section.title, entries })
    }
  }
  return sections
}

/**
 * Id of the heading that labels a list (S2: each list is labelled by its heading).
 * Accent-free and lowercase so `aria-labelledby` is stable across builds.
 */
export function panelNavHeadingId(title: string): string {
  const slug = title
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  return `panel-nav-${slug}`
}
