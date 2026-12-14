// Package httpapi expone los endpoints de sincronización offline (Cauce) del salón.
//
// El protocolo no vive acá: syncapi resuelve push, pull, cursores e idempotencia. Lo
// que sí vive acá es el borde del salón, que es lo único que este backend sabe y la
// librería no puede saber: quién puede entrar y a qué salón pertenece el request.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Ranta2025/cauce/syncapi"
	"github.com/gin-gonic/gin"

	"salon-saas/internal/ports"
)

// salonKey es la clave con la que el salón viaja del handler al TenantFunc de
// syncapi. El salón NO se lee del cuerpo ni de la query: sale del token y de la
// membresía, o el cliente podría nombrar el salón de otro.
type salonKey struct{}

// SyncHandler atiende push y pull de la sincronización offline.
type SyncHandler struct {
	// Protocol es el handler de Cauce. Nil = la sincronización está apagada y las
	// rutas no se registran (ver registerSyncRoutes).
	Protocol *syncapi.Handler
	// Memberships es la misma comprobación que usan las demás rutas de salón.
	Memberships ports.MembershipRepository
}

// Push sirve POST /api/v1/salons/:id/sync/push.
func (h SyncHandler) Push(c *gin.Context) { h.serve(c, h.Protocol.Push()) }

// Pull sirve GET /api/v1/salons/:id/sync/pull.
func (h SyncHandler) Pull(c *gin.Context) { h.serve(c, h.Protocol.Pull()) }

// serve comprueba la membresía y delega. Se comprueba ANTES de tocar el log: un
// token de otro salón no llega a leer ni a escribir una sola operación.
func (h SyncHandler) serve(c *gin.Context, next http.Handler) {
	salonID := c.Param("id")

	uid, ok := c.Get("userID")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "sin sesión"})
		return
	}
	if _, err := h.Memberships.Find(uid.(string), salonID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "sin acceso al salón"})
		return
	}

	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), salonKey{}, salonID))
	next.ServeHTTP(c.Writer, c.Request)
}

// Tenant devuelve el salón que el handler dejó en el request, para el TenantFunc
// de syncapi. Vacío es un error y no un salón: sin salón no hay log que leer.
func Tenant(r *http.Request) (string, error) {
	salon, _ := r.Context().Value(salonKey{}).(string)
	if salon == "" {
		return "", errors.New("offlinesync: el request no trae salón")
	}
	return salon, nil
}
