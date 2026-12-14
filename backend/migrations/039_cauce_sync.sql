-- 039_cauce_sync: log de operaciones para la sincronización offline (Cauce).
--
-- Las dos tablas las posee la librería (github.com/Ranta2025/cauce) y nadie más las
-- escribe: el salón conserva sus tablas de negocio, y Cauce solo guarda las
-- operaciones que llevaron a ellas.
--
--   * sync_tenants: UNA fila por salón con el próximo `seq` a repartir. El cursor que
--     un dispositivo guarda es `next_seq - 1`. Es la única columna que dice hasta
--     dónde llega el log de ese salón, y por eso la secuencia y el insert de la
--     operación van en la MISMA transacción: una secuencia consumida sin operación
--     dejaría un hueco en el cursor, y un dispositivo que saltea una secuencia saltea
--     una operación que nadie va a volver a mandar.
--   * sync_ops: una fila por operación, en orden de `seq` dentro del salón. El índice
--     único (tenant_id, op_id) es la garantía de idempotencia: dos pushes simultáneos
--     de la misma operación no pueden entrar los dos, y el que pierde devuelve el
--     `seq` del que ganó en vez de un error.
--
-- Re-ejecutable a propósito: el arnés de integración aplica cada archivo dos veces
-- para probar que se puede repetir (ver internal/testutil/itdb).

create table if not exists sync_tenants (
  tenant_id text   primary key,
  next_seq  bigint not null default 1
);

create table if not exists sync_ops (
  tenant_id   text        not null,
  seq         bigint      not null,
  op_id       text        not null,
  replica_id  text        not null,
  kind        text        not null,
  entity_type text        not null,
  entity_id   text        not null,
  hlc_wall    bigint      not null,
  hlc_counter integer     not null,
  fields      jsonb       not null default '{}'::jsonb,
  received_at timestamptz not null default now(),
  primary key (tenant_id, seq),
  unique (tenant_id, op_id)
);

-- El pull lee el log de un salón en orden de seq a partir de un cursor: ese es este índice.
create index if not exists sync_ops_tenant_seq on sync_ops (tenant_id, seq);
