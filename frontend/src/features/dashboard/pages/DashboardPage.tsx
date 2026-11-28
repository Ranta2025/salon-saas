import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { describeApiError, fetchDashboard, fetchStaff, type ApiErrorNotice } from '@/lib/api'
import { formatOccupancy, type DashboardMetrics } from '@/lib/metrics'
import { canOpenMyAgenda } from '@/features/bookings/lib/myAgenda'
import { formatCents } from '@/lib/money'
import { activeRole, canViewDashboard } from '@/lib/permissions'
import type { StaffMember } from '@/lib/staff'
import { useRealtime } from '@/app/RealtimeContext'
import { useSalon } from '@/app/SalonContext'
import { ErrorNotice, LoadingState, SalonRequired } from '@/app/components/Feedback'
import { KPICard } from '@/app/components/KPICard'
import { ManagerOnlyNotice } from '@/app/components/ManagerOnlyNotice'
import { PageHeader } from '@/app/components/PageHeader'

export function DashboardPage() {
  const {
    salonId,
    salons,
    user,
    loading: meLoading,
    refresh: refreshMe,
  } = useSalon()
  // S3: the revenue of the salon is `PuedeVerPlata` (owner, admin and reception).
  // A professional never reaches this page (`panelHomePath` sends them to their
  // agenda), and while the role is unknown the page does not ask for a 403.
  const role = activeRole(salons, salonId)
  const allowed = canViewDashboard(role)
  const { subscribe } = useRealtime()
  const [data, setData] = useState<DashboardMetrics | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<ApiErrorNotice | null>(null)
  const [reloadKey, setReloadKey] = useState(0)
  const [staff, setStaff] = useState<StaffMember[]>([])
  const [staffLoaded, setStaffLoaded] = useState(false)

  const reload = useCallback(() => setReloadKey((key) => key + 1), [])

  // The owner/admin who also attends keeps the dashboard and gets a shortcut to
  // their own agenda (S-F2b-4); a manager who does not attend sees no card.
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
        // No team: no card, the calendar still works.
      })
    return () => {
      active = false
    }
  }, [salonId])

  // Live events of the salon keep the numbers current without a manual refresh.
  useEffect(() => {
    const offBooking = subscribe('booking.created', () => reload())
    const offSale = subscribe('sale.created', () => reload())
    return () => {
      offBooking()
      offSale()
    }
  }, [subscribe, reload])

  useEffect(() => {
    if (!salonId || !allowed) {
      return
    }
    let active = true
    setLoading(true)
    setError(null)
    fetchDashboard(salonId)
      .then((metrics) => {
        if (active) {
          // Keep the previous numbers on screen while refreshing.
          setData(metrics)
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setError(describeApiError(err, 'No pudimos cargar el panel.'))
        }
      })
      .finally(() => {
        if (active) {
          setLoading(false)
        }
      })
    return () => {
      active = false
    }
  }, [salonId, reloadKey, allowed])

  if (!salonId) {
    return (
      <>
        <PageHeader eyebrow="Panel" title="Resumen del día" />
        <SalonRequired />
      </>
    )
  }

  const servicesSold = data?.top_services.reduce((total, row) => total + row.count, 0) ?? 0
  const maxCount = data?.top_services.reduce((max, row) => Math.max(max, row.count), 0) ?? 0
  const bookable = canOpenMyAgenda({
    staff,
    staffLoaded,
    userId: user?.id ?? null,
    role,
  })

  if (!allowed) {
    return (
      <>
        <PageHeader eyebrow="Panel" title="Resumen del día" />
        <ManagerOnlyNotice
          role={role}
          what="los indicadores ni las ventas del salón"
          loading={meLoading}
          onRetry={refreshMe}
        />
      </>
    )
  }

  return (
    <>
      <PageHeader
        eyebrow="Panel"
        title="Resumen del día"
        description="Cifras calculadas por el servidor para el salón activo; se actualizan al recargar."
        actions={
          <button type="button" className="btn btn--quiet btn--sm" onClick={reload}>
            Actualizar
          </button>
        }
      />

      {bookable ? (
        <section className="panel-card dashboard-agenda" aria-labelledby="dashboard-agenda-title">
          <div>
            <p className="eyebrow">Tu día</p>
            <h2 id="dashboard-agenda-title">Mi agenda</h2>
            <p className="muted">
              Tus turnos de hoy y de la semana, con las mismas acciones del calendario.
            </p>
          </div>
          <Link className="btn btn--wine btn--sm" to="/panel/mi-agenda">
            Abrir Mi agenda
          </Link>
        </section>
      ) : null}

      {loading && !data ? <LoadingState label="Cargando indicadores…" /> : null}
      {loading && data ? <LoadingState label="Actualizando indicadores…" /> : null}
      {error ? <ErrorNotice error={error} onRetry={reload} /> : null}

      {data ? (
        <>
          <div className="kpi-grid">
            <KPICard
              label="Ingresos de hoy"
              value={formatCents(data.revenue_today)}
              hint="Ventas registradas en el POS"
              accent="wine"
            />
            <KPICard
              label="Citas de hoy"
              value={String(data.appointments_today)}
              hint="Reservas que bloquean agenda"
              accent="gold"
            />
            <KPICard
              label="Ocupación"
              value={formatOccupancy(data.occupancy_rate)}
              hint="Sobre la jornada de referencia"
              accent="plum"
            />
            <KPICard
              label="Servicios vendidos"
              value={String(servicesSold)}
              hint="Suma del ranking de hoy"
              accent="wine"
            />
          </div>

          <section className="panel-card" aria-labelledby="top-services-title">
            <div className="panel-card__head">
              <h2 id="top-services-title">Servicios más vendidos hoy</h2>
              <span className="panel-card__meta">Montos en dólares</span>
            </div>
            {data.top_services.length === 0 ? (
              <p className="muted">
                Todavía no hay ventas registradas hoy. Registra una en el punto de venta.
              </p>
            ) : (
              <ul className="rank">
                {data.top_services.map((row) => (
                  <li key={row.name} className="rank__row">
                    <div className="rank__label">
                      <span>{row.name}</span>
                      <span className="muted">{row.count} vendidos</span>
                    </div>
                    <div className="rank__bar" aria-hidden="true">
                      <span
                        style={{ width: `${maxCount > 0 ? (row.count / maxCount) * 100 : 0}%` }}
                      />
                    </div>
                    <span className="rank__amount">
                      {row.revenue_cents === null ? '—' : formatCents(row.revenue_cents)}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </>
      ) : null}
    </>
  )
}
