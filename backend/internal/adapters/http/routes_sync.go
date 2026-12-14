package httpapi

import "github.com/gin-gonic/gin"

// registerSyncRoutes monta la sincronización offline del teléfono (Cauce).
//
// CAUCE_SYNC vacío = NO se registra nada: las rutas no existen y responden 404,
// igual que las del banco simulado sin secreto. Tener este código desplegado no
// enciende la sincronización; se enciende a propósito en el entorno que
// corresponde, y apagarla es dejar la variable vacía.
func registerSyncRoutes(authed *gin.RouterGroup, d Deps) {
	if d.Sync.Protocol == nil {
		return
	}

	sync := authed.Group("/salons/:id/sync")
	// El teléfono tiene que poder mandar y traer en el MISMO salón, así que las dos
	// rutas pasan por la misma comprobación de membresía que las demás.
	sync.POST("/push", d.Sync.Push)
	sync.GET("/pull", d.Sync.Pull)
}
