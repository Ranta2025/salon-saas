package main

import (
	"github.com/Ranta2025/cauce/syncapi"

	offlinesynchttpapi "salon-saas/internal/offlinesync/httpapi"
	offlinesyncpostgres "salon-saas/internal/offlinesync/postgres"
)

// wireSync arma la sincronización offline del teléfono.
//
// Con CAUCE_SYNC vacía no se construye nada y el handler queda cero: es lo que
// hace que las rutas no existan. Se arma DESPUÉS de la migración (main la corre
// al arrancar), porque el handler no crea las tablas: las tablas ya están.
func wireSync(w *wiring) {
	if w.cfg.CauceSync == "" {
		return
	}
	w.syncHandler = offlinesynchttpapi.SyncHandler{
		Protocol:    syncapi.New(offlinesyncpostgres.New(w.pool), offlinesynchttpapi.Tenant),
		Memberships: w.mems,
	}
}
