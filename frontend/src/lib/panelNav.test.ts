import test from 'node:test'
import assert from 'node:assert/strict'
import {
  PANEL_NAV,
  panelNavHeadingId,
  visiblePanelNav,
  type PanelNavInput,
} from './panelNav.ts'

/** Routes of the visible menu, in the order the sidebar paints them. */
function paths(input: PanelNavInput): string[] {
  return visiblePanelNav(input).flatMap((section) => section.entries.map((entry) => entry.to))
}

function titles(input: PanelNavInput): string[] {
  return visiblePanelNav(input).map((section) => section.title)
}

const MOTHER: PanelNavInput = { role: 'owner', canOpenMyAgenda: true }

test('the catalog keeps every route and label of the panel (S1, S2)', () => {
  const entries = PANEL_NAV.flatMap((section) =>
    section.entries.map((entry) => [entry.to, entry.label]),
  )
  assert.deepEqual(entries, [
    ['/panel', 'Panel'],
    ['/panel/mi-agenda', 'Mi agenda'],
    ['/panel/calendario', 'Calendario'],
    ['/panel/lista-de-espera', 'Espera'],
    ['/panel/clientes', 'Clientes'],
    ['/panel/fidelidad', 'Fidelidad'],
    ['/panel/resenas', 'Reseñas'],
    ['/panel/pos', 'Ventas'],
    ['/panel/senas', 'Señas'],
    ['/panel/paquetes', 'Paquetes'],
    ['/panel/servicios', 'Servicios'],
    ['/panel/inventario', 'Inventario'],
    ['/panel/equipamiento', 'Puestos'],
    ['/panel/equipo', 'Equipo'],
    ['/panel/nomina', 'Nómina'],
    ['/panel/mis-comisiones', 'Comisiones'],
    ['/panel/gastos', 'Gastos'],
    ['/panel/ganancias', 'Ganancias'],
    ['/panel/exportar', 'Exportar'],
    ['/panel/mi-salon', 'Mi salón'],
    ['/panel/ajustes', 'Ajustes'],
    ['/panel/actividad', 'Actividad'],
    ['/panel/avisos', 'Avisos'],
    ['/panel/seguridad', 'Seguridad'],
  ])
})

test('the sections come in the documented order with their headings (S2)', () => {
  assert.deepEqual(
    PANEL_NAV.map((section) => section.title),
    ['Agenda', 'Clientes', 'Ventas', 'Catálogo', 'Equipo', 'Finanzas', 'Salón', 'Cuenta'],
  )
})

test('every entry sits in its documented section (S2)', () => {
  assert.deepEqual(
    PANEL_NAV.map((section) => [section.title, section.entries.map((entry) => entry.label)]),
    [
      ['Agenda', ['Panel', 'Mi agenda', 'Calendario', 'Espera']],
      ['Clientes', ['Clientes', 'Fidelidad', 'Reseñas']],
      ['Ventas', ['Ventas', 'Señas', 'Paquetes']],
      ['Catálogo', ['Servicios', 'Inventario', 'Puestos']],
      ['Equipo', ['Equipo', 'Nómina', 'Comisiones']],
      ['Finanzas', ['Gastos', 'Ganancias', 'Exportar']],
      ['Salón', ['Mi salón', 'Ajustes', 'Actividad']],
      ['Cuenta', ['Avisos', 'Seguridad']],
    ],
  )
})

test('owner and admin see every entry, and Mi agenda only when they attend (S1)', () => {
  assert.equal(paths(MOTHER).length, 24)
  assert.equal(paths({ role: 'admin', canOpenMyAgenda: true }).length, 24)
  const withoutAgenda = paths({ role: 'owner', canOpenMyAgenda: false })
  assert.equal(withoutAgenda.length, 23)
  assert.equal(withoutAgenda.includes('/panel/mi-agenda'), false)
})

test('reception sees the counter and never a management section (S1)', () => {
  assert.deepEqual(paths({ role: 'reception', canOpenMyAgenda: false }), [
    '/panel',
    '/panel/calendario',
    '/panel/lista-de-espera',
    '/panel/clientes',
    '/panel/fidelidad',
    '/panel/resenas',
    '/panel/pos',
    '/panel/senas',
    '/panel/paquetes',
    '/panel/servicios',
    '/panel/inventario',
    '/panel/mi-salon',
    '/panel/avisos',
    '/panel/seguridad',
  ])
  assert.deepEqual(titles({ role: 'reception', canOpenMyAgenda: false }), [
    'Agenda',
    'Clientes',
    'Ventas',
    'Catálogo',
    'Salón',
    'Cuenta',
  ])
})

test('a professional sees their agenda and the read-only catalog, never the money (S1)', () => {
  const visible = paths({ role: 'professional', canOpenMyAgenda: true })
  assert.deepEqual(visible, [
    '/panel/mi-agenda',
    '/panel/calendario',
    '/panel/clientes',
    '/panel/servicios',
    '/panel/mis-comisiones',
    '/panel/avisos',
    '/panel/seguridad',
  ])
  for (const forbidden of ['/panel', '/panel/pos', '/panel/inventario', '/panel/equipo', '/panel/gastos']) {
    assert.equal(visible.includes(forbidden), false, `${forbidden} is not for a professional`)
  }
  // Without a bookable agenda the agenda section keeps only the calendar.
  assert.deepEqual(paths({ role: 'professional', canOpenMyAgenda: false }), [
    '/panel/calendario',
    '/panel/clientes',
    '/panel/servicios',
    '/panel/mis-comisiones',
    '/panel/avisos',
    '/panel/seguridad',
  ])
})

test('an unknown role sees only what every role has, never the manager entries (S1)', () => {
  assert.deepEqual(paths({ role: null, canOpenMyAgenda: false }), [
    '/panel/calendario',
    '/panel/clientes',
    '/panel/servicios',
    '/panel/avisos',
    '/panel/seguridad',
  ])
  const withAgenda = paths({ role: null, canOpenMyAgenda: true })
  assert.equal(withAgenda[0], '/panel/mi-agenda')
  assert.equal(withAgenda.length, 6)
  for (const hidden of [
    '/panel',
    '/panel/pos',
    '/panel/equipo',
    '/panel/nomina',
    '/panel/inventario',
    '/panel/ganancias',
    '/panel/ajustes',
    '/panel/actividad',
  ]) {
    assert.equal(withAgenda.includes(hidden), false, `${hidden} waits for the role`)
  }
})

test('an empty section is not rendered at all (S2)', () => {
  assert.deepEqual(titles({ role: 'professional', canOpenMyAgenda: true }), [
    'Agenda',
    'Clientes',
    'Catálogo',
    'Equipo',
    'Cuenta',
  ])
  for (const section of visiblePanelNav({ role: null, canOpenMyAgenda: false })) {
    assert.ok(section.entries.length > 0, `${section.title} is never empty`)
  }
})

test('each list has a heading id that is stable, lowercase and accent-free (S2)', () => {
  assert.equal(panelNavHeadingId('Agenda'), 'panel-nav-agenda')
  assert.equal(panelNavHeadingId('Catálogo'), 'panel-nav-catalogo')
  assert.equal(panelNavHeadingId('Salón'), 'panel-nav-salon')
  const ids = PANEL_NAV.map((section) => panelNavHeadingId(section.title))
  assert.equal(new Set(ids).size, ids.length)
})
