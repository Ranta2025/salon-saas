// De la petición HTTP a la fila en Postgres (SALON_IT=1). Es la prueba que cierra la
// sincronización: un teléfono manda su operación por la ruta real, el push la aplica y
// la ficha queda escrita con el repositorio de siempre; un borrado la da de baja.
// Corre con: SALON_IT=1 go test ./internal/offlinesync/httpapi/ -v
package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ranta2025/cauce"
	"github.com/Ranta2025/cauce/hlc"
	"github.com/Ranta2025/cauce/syncapi"
	"github.com/gin-gonic/gin"

	clientspostgres "salon-saas/internal/clients/postgres"
	"salon-saas/internal/domain"
	offlinesyncclients "salon-saas/internal/offlinesync/clients"
	offlinesyncpostgres "salon-saas/internal/offlinesync/postgres"
	"salon-saas/internal/offlinesync/projector"
	"salon-saas/internal/ports"
	"salon-saas/internal/testutil/itdb"
)

// memsIT deja entrar a cualquiera cuyo usuario sea el del salón sembrado.
type memsIT struct{ salon string }

func (m memsIT) Save(domain.Membership) error { return errors.New("no se guarda acá") }

func (m memsIT) Find(userID, salonID string) (domain.Membership, error) {
	if userID == "u-1" && salonID == m.salon {
		return domain.Membership{UserID: userID, SalonID: salonID}, nil
	}
	return domain.Membership{}, domain.ErrForbidden
}

var _ ports.MembershipRepository = memsIT{}

func TestPushEscribeLaFichaYElBorradoLaDaDeBaja(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pool := itdb.Pool(t)
	defer pool.Close()

	const salon = "s-e2e-1"
	itdb.SeedTenant(t, salon, "u-1")
	if _, err := pool.Exec(t.Context(), `DELETE FROM clients WHERE salon_id=$1`, salon); err != nil {
		t.Fatalf("limpiar clientas: %v", err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM sync_ops WHERE tenant_id=$1`, salon); err != nil {
		t.Fatalf("limpiar log: %v", err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM sync_tenants WHERE tenant_id=$1`, salon); err != nil {
		t.Fatalf("limpiar salón del log: %v", err)
	}

	repo := clientspostgres.Clients{Pool: pool}
	log := offlinesyncpostgres.New(pool)
	applier := &offlinesyncclients.Applier{Clients: repo, Deleted: repo}
	handler := SyncHandler{
		Protocol:    syncapi.New(log, Tenant, syncapi.WithApplier(projector.New(log, applier))),
		Memberships: memsIT{salon: salon},
	}

	r := gin.New()
	r.POST("/api/v1/salons/:id/sync/push", func(c *gin.Context) {
		c.Set("userID", "u-1")
		handler.Push(c)
	})

	push := func(op cauce.Op) (int, string) {
		body, err := json.Marshal(map[string]any{"replica_id": op.ReplicaID, "ops": []cauce.Op{op}})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/salons/"+salon+"/sync/push", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}

	alta := cauce.Op{
		OpID: "op-alta", ReplicaID: "replica-a", Kind: cauce.KindSet,
		EntityType: "client", EntityID: "c-e2e-1",
		Fields: map[string]any{"name": "Lía Fernández", "phone": "11 5555-1234"},
		HLC:    hlc.Timestamp{Wall: 1000, ReplicaID: "replica-a"},
	}
	if got, body := push(alta); got != http.StatusOK {
		t.Fatalf("push del alta = %d, quiere 200: %s", got, body)
	}

	c, err := repo.FindByID(salon, "c-e2e-1")
	if err != nil {
		t.Fatalf("la ficha no quedó escrita por el push: %v", err)
	}
	if c.Name != "Lía Fernández" || c.Phone != "11 5555-1234" {
		t.Fatalf("la ficha quedó mal: %+v", c)
	}

	baja := alta
	baja.OpID = "op-baja"
	baja.Kind = cauce.KindDelete
	baja.Fields = nil
	baja.HLC.Wall = 2000
	if got, body := push(baja); got != http.StatusOK {
		t.Fatalf("push de la baja = %d, quiere 200: %s", got, body)
	}

	if _, err := repo.FindByID(salon, "c-e2e-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("después del borrado FindByID = %v, quiere ErrNotFound", err)
	}
	var deletedAt *string
	if err := pool.QueryRow(t.Context(),
		`SELECT deleted_at::text FROM clients WHERE salon_id=$1 AND id=$2`, salon, "c-e2e-1").Scan(&deletedAt); err != nil {
		t.Fatalf("la fila tiene que seguir existiendo: %v", err)
	}
	if deletedAt == nil {
		t.Fatal("la baja tiene que dejar marca, no borrar la fila")
	}
}
