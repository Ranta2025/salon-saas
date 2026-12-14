package main

import (
	"github.com/Ranta2025/cauce/syncapi"

	offlinesyncclients "salon-saas/internal/offlinesync/clients"
	offlinesynchttpapi "salon-saas/internal/offlinesync/httpapi"
	offlinesyncpostgres "salon-saas/internal/offlinesync/postgres"
	"salon-saas/internal/offlinesync/projector"
)

// wireSync arma la sincronización offline del teléfono.
//
// Con CAUCE_SYNC vacía no se construye nada y el handler queda cero: es lo que hace que
// las rutas no existan. Se arma DESPUÉS de la migración (main la corre al arrancar),
// porque el handler no crea las tablas: las tablas ya están.
//
// El projector se arma UNA sola vez a propósito: guarda el estado resuelto de cada salón
// entre pushes, y uno por push reconstruiría el log entero cada vez. Comparte el mismo
// log y el mismo repositorio de clientas que el resto del backend, así que una ficha
// escrita por la sincronización es la misma que lee la agenda.
func wireSync(w *wiring) {
	if w.cfg.CauceSync == "" {
		return
	}

	log := offlinesyncpostgres.New(w.pool)
	applier := &offlinesyncclients.Applier{Clients: w.clientsRepo, Deleted: w.clientsRepo}

	w.syncHandler = offlinesynchttpapi.SyncHandler{
		Protocol: syncapi.New(log, offlinesynchttpapi.Tenant,
			syncapi.WithApplier(projector.New(log, applier))),
		Memberships: w.mems,
	}
}
