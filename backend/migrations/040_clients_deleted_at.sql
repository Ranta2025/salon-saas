-- 040_clients_deleted_at: baja lógica de clientas para la sincronización offline.
--
-- Una clienta borrada en un teléfono no puede desaparecer del servidor: los turnos y
-- las ventas la referencian, y borrar la fila los rompería. `deleted_at` marca la
-- baja, y las lecturas de fichas la excluyen: para el salón deja de existir sin que
-- su historia pierda el enlace.
--
-- Null = viva. Nada la setea hasta que la sincronización está encendida, así que
-- mientras CAUCE_SYNC esté vacía esta columna no cambia ninguna respuesta.
--
-- Re-ejecutable a propósito: el arnés de integración aplica cada archivo dos veces.

alter table clients add column if not exists deleted_at timestamptz;

-- El listado y la búsqueda por teléfono leen solo vivas: este índice parcial es su
-- camino, y no crece con las bajas.
create index if not exists clients_salon_vivas on clients (salon_id) where deleted_at is null;
