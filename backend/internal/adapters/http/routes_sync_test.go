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

	"salon-saas/internal/domain"
	offlinesynchttpapi "salon-saas/internal/offlinesync/httpapi"
	"salon-saas/internal/ports"
)

// memsFake contesta la membresía como lo haría el adaptador: solo el salón del
// usuario existe. Save no se usa en estas rutas y falla a propósito si algo las
// llama por error.
type memsFake struct{ memberOf string }

func (m memsFake) Save(domain.Membership) error { return errors.New("no se guarda acá") }

func (m memsFake) Find(userID, salonID string) (domain.Membership, error) {
	if salonID == m.memberOf && userID != "" {
		return domain.Membership{UserID: userID, SalonID: salonID}, nil
	}
	return domain.Membership{}, domain.ErrForbidden
}

var _ ports.MembershipRepository = memsFake{}

// syncRouter arma solo lo que estas rutas necesitan: el grupo autenticado (con un
// userID puesto a mano, como lo deja AuthMiddleware) y el registro de sync.
func syncRouter(deps Deps) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	authed := r.Group("/api/v1", func(c *gin.Context) {
		if uid := c.GetHeader("X-User"); uid != "" {
			c.Set("userID", uid)
		}
		c.Next()
	})
	registerSyncRoutes(authed, deps)
	return r
}

func do(r *gin.Engine, method, path, user string, body any) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-User", user)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func op(opID, salon string) cauce.Op {
	return cauce.Op{
		OpID:       opID,
		ReplicaID:  "replica-a",
		Kind:       cauce.KindSet,
		EntityType: "client",
		EntityID:   "c-1",
		Fields:     map[string]any{"phone": "11 5555-1234"},
		HLC:        hlc.Timestamp{Wall: 1765000000000, ReplicaID: "replica-a"},
	}
}

// TestSyncRoutesNoExistenConLaSincronizacionApagada es la garantía de la bandera:
// con CAUCE_SYNC vacía el backend se comporta como si la sincronización no
// existiera, igual que las rutas del banco sin secreto.
func TestSyncRoutesNoExistenConLaSincronizacionApagada(t *testing.T) {
	r := syncRouter(Deps{})

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/salons/s1/sync/push"},
		{http.MethodGet, "/api/v1/salons/s1/sync/pull"},
	} {
		if got := do(r, route.method, route.path, "u-1", nil).Code; got != http.StatusNotFound {
			t.Fatalf("%s %s respondió %d, quiere 404: la ruta no puede existir", route.method, route.path, got)
		}
	}
}

func TestSyncRoutesPushYPullDelMismoSalon(t *testing.T) {
	log := cauce.NewMemoryLog()
	r := syncRouter(Deps{Sync: offlinesynchttpapi.SyncHandler{
		Protocol:    syncapi.New(log, offlinesynchttpapi.Tenant),
		Memberships: memsFake{memberOf: "s1"},
	}})

	push := do(r, http.MethodPost, "/api/v1/salons/s1/sync/push", "u-1", map[string]any{
		"replica_id": "replica-a",
		"ops":        []cauce.Op{op("op-1", "s1")},
	})
	if push.Code != http.StatusOK {
		t.Fatalf("push respondió %d, quiere 200: %s", push.Code, push.Body.String())
	}
	var pushed struct {
		Accepted []struct {
			OpID string `json:"op_id"`
			Seq  int64  `json:"seq"`
		} `json:"accepted"`
	}
	if err := json.Unmarshal(push.Body.Bytes(), &pushed); err != nil {
		t.Fatalf("decodificar push: %v", err)
	}
	if len(pushed.Accepted) != 1 || pushed.Accepted[0].Seq != 1 {
		t.Fatalf("aceptadas = %+v, quiere una en seq 1", pushed.Accepted)
	}

	pull := do(r, http.MethodGet, "/api/v1/salons/s1/sync/pull?since=0", "u-1", nil)
	if pull.Code != http.StatusOK {
		t.Fatalf("pull respondió %d, quiere 200: %s", pull.Code, pull.Body.String())
	}
	var pulled struct {
		Ops []cauce.StoredOp `json:"ops"`
	}
	if err := json.Unmarshal(pull.Body.Bytes(), &pulled); err != nil {
		t.Fatalf("decodificar pull: %v", err)
	}
	if len(pulled.Ops) != 1 || pulled.Ops[0].OpID != "op-1" {
		t.Fatalf("trajo %+v, quiere la operación recién mandada", pulled.Ops)
	}
}

// TestSyncRoutesOtroSalonEs403YNadaLlegaAlLog es la garantía que importa: sin
// membresía la operación no se guarda, ni siquiera con un token válido.
func TestSyncRoutesOtroSalonEs403YNadaLlegaAlLog(t *testing.T) {
	log := cauce.NewMemoryLog()
	r := syncRouter(Deps{Sync: offlinesynchttpapi.SyncHandler{
		Protocol:    syncapi.New(log, offlinesynchttpapi.Tenant),
		Memberships: memsFake{memberOf: "s1"},
	}})

	// u-1 es del salón s1 y manda al salón ajeno.
	push := do(r, http.MethodPost, "/api/v1/salons/ajeno/sync/push", "u-1", map[string]any{
		"replica_id": "replica-a",
		"ops":        []cauce.Op{op("op-1", "ajeno")},
	})
	if push.Code != http.StatusForbidden {
		t.Fatalf("push a un salón ajeno respondió %d, quiere 403", push.Code)
	}

	cursor, err := log.Cursor(t.Context(), "ajeno")
	if err != nil {
		t.Fatalf("cursor: %v", err)
	}
	if cursor != 0 {
		t.Fatalf("el log del salón ajeno tiene cursor %d, quiere 0: no puede haberse guardado nada", cursor)
	}

	if got := do(r, http.MethodGet, "/api/v1/salons/ajeno/sync/pull?since=0", "u-1", nil).Code; got != http.StatusForbidden {
		t.Fatalf("pull de un salón ajeno respondió %d, quiere 403", got)
	}
}

func TestSyncRoutesSinUsuarioEs401(t *testing.T) {
	r := syncRouter(Deps{Sync: offlinesynchttpapi.SyncHandler{
		Protocol:    syncapi.New(cauce.NewMemoryLog(), offlinesynchttpapi.Tenant),
		Memberships: memsFake{memberOf: "s1"},
	}})

	if got := do(r, http.MethodGet, "/api/v1/salons/s1/sync/pull?since=0", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("sin usuario respondió %d, quiere 401", got)
	}
}
