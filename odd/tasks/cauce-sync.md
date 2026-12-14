# Cauce — sincronización offline del salón (backend)

Trae a este backend el núcleo de sincronización offline `github.com/Ranta2025/cauce`: el teléfono
manda lo que editó sin red y recibe lo que le falta, sin perder el trabajo de nadie. Rama
`feat/cauce-sync`, salida de `origin/main`. Nada de esto cambia el comportamiento de hoy mientras
`CAUCE_SYNC` esté vacía.

## Specs

- S1 (usuario, verbatim): «Sí: backend primero, con bandera». La sincronización entra en el backend
  apagada por defecto: con `CAUCE_SYNC` vacía las rutas no existen y responden 404, igual que las del
  banco sin `PAYMENT_SIM_SECRET`. Se enciende a propósito en un entorno, no por desplegar el código.
- S2: el salón sale del token y de la membresía, nunca de un campo del request. Un token de un salón
  no puede leer ni escribir el log de otro, y la comprobación ocurre ANTES de tocar el log.
- S3: la librería posee `sync_tenants` y `sync_ops` y nada más; las tablas de negocio las sigue
  escribiendo este backend con su propio esquema. La secuencia y el insert de la operación van en la
  MISMA transacción: una secuencia consumida sin operación deja un hueco en el cursor del teléfono.
- S4: una operación que el motor no entiende no se guarda ni se ignora: se rechaza con su motivo en
  la respuesta del push.
- S5 (usuario, verbatim): «lo mas profesional vamos a hacer la herramienta completa». Una clienta
  borrada en un teléfono NO se borra del servidor: se da de BAJA LÓGICA (`clients.deleted_at`). La
  fila queda, porque turnos y ventas la referencian; las lecturas de fichas la excluyen, así que para
  el salón deja de existir; y un alta más nueva que la lápida la revive con su historia intacta.

## Tasks

- [x] **T1** Log de operaciones en Postgres: migración `039_cauce_sync.sql` (re-ejecutable: el arnés
  de integración aplica cada archivo dos veces) y `internal/offlinesync/postgres` implementando
  `cauce.Log` sobre el `pgxpool` del salón — `4df174d`. Seis IT contra Postgres 16, incluida la
  carrera de ocho goroutines mandando la misma operación: gana una, los ocho reciben su `seq`, el log
  queda con una fila.
- [x] **T2** Endpoints `POST /api/v1/salons/:id/sync/push` y `GET .../sync/pull`, registrados solo si
  `CAUCE_SYNC` tiene valor: `internal/offlinesync/httpapi` (membresía primero, salón por contexto de
  request) y `registerSyncRoutes` — `9b8129d`. Cuatro tests HTTP: apagada 404, salón propio 200, salón
  ajeno 403 con el log en cursor 0, sin sesión 401.
- [x] **T3** `internal/offlinesync/clients`: traduce las entidades resueltas a `domain.Client` por el
  constructor del dominio, conserva el id del teléfono y rechaza campos que la ficha no tiene — `68d93fa`.
  Un applier sin almacenamiento devuelve un error en vez de un panic.
- [x] **T3b** Baja lógica (S5): migración `040_clients_deleted_at.sql` (columna + índice parcial), el
  `WHERE ... deleted_at IS NULL` en las cuatro lecturas de fichas (por id, por teléfono, por nombre y
  listado) y `SetDeleted` en el adaptador de clientas. El applier da de baja y levanta la baja. IT
  contra Postgres real: la fila queda, la clienta desaparece de las lecturas, el teléfono no se reusa
  en silencio y el alta la revive.
- [x] **T4** Aplicación incremental: `cauce.ApplyBatch` en la librería (`cb672ee`) aplica solo las
  operaciones entrantes a un `State` y devuelve las entidades que cambiaron, en orden. Falta el lado del
  servidor: quién mantiene el `State` por salón entre pushes (ver T5).
- [x] **T5** Aplicado en el push: `internal/offlinesync/projector` guarda el `State` por salón (se
  construye la primera vez, se desaloja por inactividad, `TryLock` para no soltar un salón en uso) y
  escribe solo las entidades que el lote movió, con el `Applier` de clientas. `syncapi.WithApplier` lo
  engancha y `CAUCE_SYNC` sigue siendo la única puerta. IT de punta a punta: un push HTTP deja la ficha
  en Postgres y un borrado la da de baja.
  Bug encontrado por ese IT y no por los tests de unidad: el estado se reconstruía DESDE el log que ya
  tenía las operaciones del push, así que re-aplicarlas no cambiaba nada y no se escribía ninguna ficha.
  `cauce.StateFromBefore` reproduce el estado sobre el que el lote aterriza (`d720f53`).

## Slices

El trabajo se publica en commits revisables, no en uno solo: T1 (log y migración), T2 (rutas y bandera),
T3 (traducción a fichas). T3 no está enchufado a nada todavía, a propósito: enchufarlo sin T4 sería
reproducir el log completo en cada push.

## Log

- L1 (usuario, verbatim): «Sí: backend primero, con bandera».
- L2: evidencia que ordenó el diseño — `Memberships.Find` es el patrón de autorización de todas las
  rutas de salón; la convención de bandera del repo es «variable vacía = subsistema apagado»; las
  migraciones se aplican en dos pasadas por el arnés de integración; `pgstore` es el adaptador de
  `pgxpool` y no hay UoW global.
- L4: la baja lógica se eligió porque es la única forma de que una clienta deje de existir para el
  salón sin romper los turnos y las ventas que la referencian. La columna no la setea nada mientras
  `CAUCE_SYNC` esté vacía, así que las lecturas filtradas no cambian ninguna respuesta hoy.
- L3: el `Applier` sobre `pgxpool` se eligió en vez de la implementación de la librería (que usa
  `database/sql`) para no abrir un segundo pool ni atar la librería a un driver: el puerto `Log` de tres
  métodos es la adopción completa.
