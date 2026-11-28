import test from 'node:test'
import assert from 'node:assert/strict'
import {
  activeRole,
  canAssignRole,
  canCreateClient,
  canEditDepositPolicy,
  canEditSettings,
  canManageAbsences,
  canManageBooking,
  canManageMembers,
  canManageReviews,
  canManageServices,
  canSell,
  canViewDashboard,
  canViewDeposits,
  canViewReviews,
  canViewSales,
  isManager,
  panelHomePath,
  roleLabel,
} from './permissions.ts'

test('roleLabel names every salon role in Spanish', () => {
  assert.equal(roleLabel('owner'), 'Dueña o dueño')
  assert.equal(roleLabel('admin'), 'Administración')
  assert.equal(roleLabel('professional'), 'Profesional')
  assert.equal(roleLabel(null), 'Sin rol')
})

test('isManager is true only for owner and admin', () => {
  assert.equal(isManager('owner'), true)
  assert.equal(isManager('admin'), true)
  assert.equal(isManager('professional'), false)
  assert.equal(isManager(null), false)
})

test('members and settings are managed by owner and admin only', () => {
  assert.equal(canManageMembers('owner'), true)
  assert.equal(canManageMembers('admin'), true)
  assert.equal(canManageMembers('professional'), false)
  assert.equal(canEditSettings('owner'), true)
  assert.equal(canEditSettings('admin'), true)
  assert.equal(canEditSettings('professional'), false)
  assert.equal(canEditSettings(null), false)
})

test('a professional only acts on their own bookings', () => {
  assert.equal(canManageBooking('owner', 'u1', 'u9'), true)
  assert.equal(canManageBooking('admin', 'u1', 'u9'), true)
  assert.equal(canManageBooking('reception', 'u1', 'u9'), true)
  assert.equal(canManageBooking('professional', 'u2', 'u2'), true)
  assert.equal(canManageBooking('professional', 'u2', 'u9'), false)
  assert.equal(canManageBooking('professional', null, 'u2'), false)
  assert.equal(canManageBooking(null, 'u1', 'u1'), false)
})

test('only the owner may add another admin', () => {
  assert.deepEqual(canAssignRole('owner', 'admin'), true)
  assert.deepEqual(canAssignRole('owner', 'professional'), true)
  assert.deepEqual(canAssignRole('owner', 'owner'), true)
  assert.deepEqual(canAssignRole('admin', 'admin'), false)
  assert.deepEqual(canAssignRole('admin', 'professional'), true)
  assert.deepEqual(canAssignRole('professional', 'professional'), false)
})

test('activeRole reads the role of the active salon and never guesses another one', () => {
  const salons = [
    { id: 's1', role: 'owner' as const },
    { id: 's2', role: 'professional' as const },
  ]
  assert.equal(activeRole(salons, 's2'), 'professional')
  assert.equal(activeRole(salons, 's9'), null)
  assert.equal(activeRole(salons, null), null)
  assert.equal(activeRole([], 's1'), null)
})

test('reception is its own role and not a manager', () => {
  assert.equal(roleLabel('reception'), 'Recepción')
  assert.equal(isManager('reception'), false)
  assert.equal(canManageMembers('reception'), false)
  assert.equal(canEditSettings('reception'), false)
})

test('a professional lands on their own agenda after login (S-F2b-4)', () => {
  assert.equal(panelHomePath('professional'), '/panel/mi-agenda')
  assert.equal(panelHomePath('owner'), null)
  assert.equal(panelHomePath('admin'), null)
  assert.equal(panelHomePath('reception'), null)
  assert.equal(panelHomePath(null), null)
})

test('client files are created by owner, admin and reception only', () => {
  assert.equal(canCreateClient('owner'), true)
  assert.equal(canCreateClient('admin'), true)
  assert.equal(canCreateClient('reception'), true)
  assert.equal(canCreateClient('professional'), false)
  assert.equal(canCreateClient(null), false)
})

// ---------- F11 (D3, D10, D13): deposits (senas) ----------

test('deposits are read by owner, admin and reception; a professional never', () => {
  assert.equal(canViewDeposits('owner'), true)
  assert.equal(canViewDeposits('admin'), true)
  assert.equal(canViewDeposits('reception'), true)
  assert.equal(canViewDeposits('professional'), false)
  assert.equal(canViewDeposits(null), false)
})

test('the deposit policy is edited by owner and admin only (reception reads it)', () => {
  assert.equal(canEditDepositPolicy('owner'), true)
  assert.equal(canEditDepositPolicy('admin'), true)
  assert.equal(canEditDepositPolicy('reception'), false)
  assert.equal(canEditDepositPolicy('professional'), false)
  assert.equal(canEditDepositPolicy(null), false)
})

// ---------- F13 (D6/D8): reviews of the salon ----------

test('the reviews panel is seen by owner, admin and reception; a professional never', () => {
  assert.equal(canViewReviews('owner'), true)
  assert.equal(canViewReviews('admin'), true)
  assert.equal(canViewReviews('reception'), true)
  assert.equal(canViewReviews('professional'), false)
  assert.equal(canViewReviews(null), false)
})

test('hiding a review and the review settings belong to owner and admin only', () => {
  assert.equal(canManageReviews('owner'), true)
  assert.equal(canManageReviews('admin'), true)
  assert.equal(canManageReviews('reception'), false)
  assert.equal(canManageReviews('professional'), false)
  assert.equal(canManageReviews(null), false)
})

// ---------- S1/S3: POS, sales, dashboard, services and absences ----------

test('the POS is sold by owner, admin and reception; a professional never (PuedeVender)', () => {
  assert.equal(canSell('owner'), true)
  assert.equal(canSell('admin'), true)
  assert.equal(canSell('reception'), true)
  assert.equal(canSell('professional'), false)
  assert.equal(canSell(null), false)
})

test('the money of the salon is read by owner, admin and reception (PuedeVerPlata)', () => {
  assert.equal(canViewSales('owner'), true)
  assert.equal(canViewSales('admin'), true)
  assert.equal(canViewSales('reception'), true)
  assert.equal(canViewSales('professional'), false)
  assert.equal(canViewSales(null), false)
})

test('the panel of /panel follows the same money rule as the sales', () => {
  assert.equal(canViewDashboard('owner'), true)
  assert.equal(canViewDashboard('admin'), true)
  assert.equal(canViewDashboard('reception'), true)
  assert.equal(canViewDashboard('professional'), false)
  assert.equal(canViewDashboard(null), false)
})

test('the catalog of services is written by owner and admin only (CanManage)', () => {
  assert.equal(canManageServices('owner'), true)
  assert.equal(canManageServices('admin'), true)
  assert.equal(canManageServices('reception'), false)
  assert.equal(canManageServices('professional'), false)
  assert.equal(canManageServices(null), false)
})

test('covering an absence is administration work (CoverageService: CanManage)', () => {
  assert.equal(canManageAbsences('owner'), true)
  assert.equal(canManageAbsences('admin'), true)
  assert.equal(canManageAbsences('reception'), false)
  assert.equal(canManageAbsences('professional'), false)
  assert.equal(canManageAbsences(null), false)
})
