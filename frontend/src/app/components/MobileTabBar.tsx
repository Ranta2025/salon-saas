import { NavLink, useLocation } from 'react-router-dom'
import { isMobileTab, MOBILE_TABS, type MobileTabIcon } from '../lib/mobileTabs'

const ICONS: Record<MobileTabIcon, string> = {
  panel: 'M4 11.5 12 5l8 6.5V19a1 1 0 0 1-1 1h-4.5v-5h-5v5H5a1 1 0 0 1-1-1z',
  calendar: 'M5 6.5h14a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7.5a1 1 0 0 1 1-1zM4 11h16M8.5 4v4M15.5 4v4',
  sales: 'M6 4h12v16l-3-2-3 2-3-2-3 2zM9 9h6M9 13h6',
  clients:
    'M9.5 11.5a3.25 3.25 0 1 0 0-6.5 3.25 3.25 0 0 0 0 6.5zM3.5 19.5c0-3 2.7-5 6-5s6 2 6 5M16 5.4a3.25 3.25 0 0 1 0 5.9M17.5 14.9c1.8.7 3 2.3 3 4.6',
  more: 'M4 7h16M4 12h16M4 17h16',
}

function TabIcon({ name }: { name: MobileTabIcon }) {
  return (
    <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true" focusable="false">
      <path
        d={ICONS[name]}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}

type MobileTabBarProps = {
  moreOpen: boolean
  onNavigate: () => void
  onToggleMore: () => void
}

/**
 * Bottom bar of the phone layout: the four daily sections one tap away and «Más»
 * for the rest of the navigation. From 900 px on the sidebar replaces it.
 */
export function MobileTabBar({ moreOpen, onNavigate, onToggleMore }: MobileTabBarProps) {
  const { pathname } = useLocation()
  // Inside a section that has no tab, «Más» is the one that marks where you are.
  const inMore = moreOpen || !isMobileTab(pathname)

  return (
    <nav className="tabbar" aria-label="Secciones principales">
      {MOBILE_TABS.map((tab) => (
        <NavLink
          key={tab.to}
          to={tab.to}
          end={tab.end}
          className={({ isActive }) =>
            isActive && !moreOpen ? 'tabbar__item tabbar__item--active' : 'tabbar__item'
          }
          onClick={onNavigate}
        >
          <TabIcon name={tab.icon} />
          <span>{tab.label}</span>
        </NavLink>
      ))}
      <button
        type="button"
        className={inMore ? 'tabbar__item tabbar__item--active' : 'tabbar__item'}
        aria-expanded={moreOpen}
        aria-controls="nav-panel"
        onClick={onToggleMore}
      >
        <TabIcon name="more" />
        <span>{moreOpen ? 'Cerrar' : 'Más'}</span>
      </button>
    </nav>
  )
}
