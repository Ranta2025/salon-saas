# panel-role-nav — Role-based, grouped admin panel navigation

## Specs
- S1: Visibility matrix (verified against backend). owner, admin: every entry; "Mi agenda" only when `canOpenMyAgenda` is true. reception: Panel, Calendario, Lista de espera (label "Espera"), Clientes, Fidelidad, Reseñas, Ventas, Señas, Paquetes, Servicios (read only), Inventario, Mi salón, Avisos, Seguridad. professional: Mi agenda, Calendario, Clientes, Servicios (read only), Comisiones, Avisos, Seguridad; NOT Panel, NOT Ventas (backend `PuedeVender`/`PuedeVerPlata` 403). role unknown (null, `/me` loading/failed): show only entries every role has (Calendario, Clientes, Servicios, Avisos, Seguridad) plus Mi agenda when `canOpenMyAgenda` true; replaces "show everything while unknown". Pages keep own guards.
- S2: Sections in order with visible heading; empty section not rendered. Agenda: Panel, Mi agenda, Calendario, Espera. Clientes: Clientes, Fidelidad, Reseñas. Ventas: Ventas, Señas, Paquetes. Catálogo: Servicios, Inventario, Puestos. Equipo: Equipo, Nómina, Comisiones. Finanzas: Gastos, Ganancias, Exportar. Salón: Mi salón, Ajustes, Actividad. Cuenta: Avisos, Seguridad. Keep routes/labels unchanged. Headings accessible (each list labelled by its heading), desktop sidebar + mobile disclosure below 900px (390px: no overflow, labels not truncated), light/dark. Sidebar scrolls so every entry and "Cerrar sesión" stay reachable.
- S3: Direct URL access must match menu. `/panel/pos` for professional: existing notice pattern (`ManagerOnlyNotice`, Inventory/Reviews pages), fitting copy; do not render POS or fire 403 requests; while role unknown do not flash notice. `/panel/servicios`: create/edit/activate only owner/admin (ServiceService writes require CanManage); reception+professional read-only list; no manager-only endpoint calls showing errors. Audit remaining pages reachable by reception/professional (Calendario, Clientes, ficha cliente, Mi agenda, Avisos, Dashboard, notification center, links/cards to hidden sections): hide any control/link leading to 403; confirm each rule under `backend/internal/*`.

## Tasks
- T1 (S1,S2): panelNav pure module + tests — route: writer — commit: this commit
- T2 (S1,S2): AppShell grouped nav + CSS — route: writer — commit: this commit
- T3 (S3): POS + Servicios guards — route: writer — commit: this commit
- T4 (S3): audit pages for 403 controls (incl. client photo gating) — route: writer — commit: this commit
- T5 (S1,S2,S3): full verification + report — route: orchestrator — commit: this commit

## Log
- L1: [bridge panel-role-nav] Lee y ejecuta las instrucciones de /home/ranta/Trabajo/Tesis-worktrees/.bridge/inbox/panel-role-nav.md. Al terminar (o si te bloqueas) escribe tu reporte final en /home/ranta/Trabajo/Tesis-worktrees/.bridge/outbox/panel-role-nav.md; ese archivo es la señal de fin para Claude Code. Mantén tu lista de TODO visible (herramienta todowrite): crea al empezar una tarea por unidad de trabajo, marca la actual como in_progress y las terminadas como completed a medida que avanzas.
- L2: Explorer map done (POS unguarded, Servicios writes 403, photo upload gap, calendar cover-absences silent). Writer launch refused (no ODD doc); human chose "Crear ODD y delegar".
