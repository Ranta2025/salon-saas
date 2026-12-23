export type MobileTabIcon = 'panel' | 'calendar' | 'sales' | 'clients' | 'more'

export type MobileTab = {
  to: string
  label: string
  end: boolean
  icon: MobileTabIcon
}

/**
 * Sections of the bottom bar on phones. Only entries that EVERY role sees go here:
 * the bar has no permission filter of its own.
 */
export const MOBILE_TABS: readonly MobileTab[] = [
  { to: '/panel', label: 'Panel', end: true, icon: 'panel' },
  { to: '/panel/calendario', label: 'Calendario', end: false, icon: 'calendar' },
  { to: '/panel/pos', label: 'Ventas', end: false, icon: 'sales' },
  { to: '/panel/clientes', label: 'Clientes', end: false, icon: 'clients' },
]

/** Whether the bar has a tab for `pathname` (a detail page counts as its section). */
export function isMobileTab(pathname: string): boolean {
  const path = pathname.replace(/\/+$/, '')
  return MOBILE_TABS.some(
    (tab) => path === tab.to || (!tab.end && path.startsWith(`${tab.to}/`)),
  )
}
