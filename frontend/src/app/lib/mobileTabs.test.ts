import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isMobileTab } from './mobileTabs.ts'

test('las secciones de la barra y sus páginas de detalle tienen pestaña', () => {
  assert.equal(isMobileTab('/panel'), true)
  assert.equal(isMobileTab('/panel/'), true)
  assert.equal(isMobileTab('/panel/calendario'), true)
  assert.equal(isMobileTab('/panel/clientes/42'), true)
})

test('el resto de las secciones se marca en «Más»', () => {
  assert.equal(isMobileTab('/panel/inventario'), false)
  assert.equal(isMobileTab('/panel/posventa'), false)
})
