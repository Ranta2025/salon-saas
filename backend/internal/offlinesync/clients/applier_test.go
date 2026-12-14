package clients

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Ranta2025/cauce"
	"github.com/Ranta2025/cauce/hlc"

	"salon-saas/internal/domain"
)

// saverFake guarda en memoria. Es el único método que el applier usa del
// almacenamiento, así que el test prueba exactamente lo que el applier toca.
type saverFake struct {
	saved []domain.Client
	// bajas son los pares "salón/id/true|false" que el applier pidió, en orden.
	bajas []string
	fail  error
}

func (s *saverFake) Save(c domain.Client) error {
	if s.fail != nil {
		return s.fail
	}
	s.saved = append(s.saved, c)
	return nil
}

func (s *saverFake) SetDeleted(salonID, clientID string, deleted bool) error {
	if s.fail != nil {
		return s.fail
	}
	s.bajas = append(s.bajas, fmt.Sprintf("%s/%s/%v", salonID, clientID, deleted))
	return nil
}

func entity(id string, deleted bool, fields map[string]any) cauce.Entity {
	e := cauce.Entity{Type: "client", ID: id, Deleted: deleted, Fields: map[string]cauce.FieldValue{}}
	for name, value := range fields {
		e.Fields[name] = cauce.FieldValue{Value: value}
	}
	return e
}

func TestApplyEscribeLaFichaConElIdDelTelefono(t *testing.T) {
	saved := &saverFake{}
	a := Applier{Clients: saved, Deleted: saved}

	err := a.Apply(context.Background(), "s-1", entity("c-9", false, map[string]any{
		"name": "Lía", "phone": "11 5555-1234", "email": "lia@mail.com",
		"notes": "prefiere la mañana", "allergies": "penicilina",
	}))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(saved.saved) != 1 {
		t.Fatalf("guardó %d fichas, quiere 1", len(saved.saved))
	}

	c := saved.saved[0]
	if c.ID != "c-9" {
		t.Fatalf("id = %q, quiere el del teléfono c-9", c.ID)
	}
	if c.SalonID != "s-1" {
		t.Fatalf("salón = %q, quiere s-1", c.SalonID)
	}
	if c.Name != "Lía" || c.Phone != "11 5555-1234" || c.Email != "lia@mail.com" ||
		c.Notes != "prefiere la mañana" || c.Allergies != "penicilina" {
		t.Fatalf("la ficha salió incompleta: %+v", c)
	}
	if c.CreatedAt.IsZero() {
		t.Fatal("la fecha de alta tiene que quedar sellada, como en cualquier otra vía")
	}
	// Una ficha viva se guarda y se le levanta la baja: si venía dada de baja, vuelve.
	if len(saved.bajas) != 1 || saved.bajas[0] != "s-1/c-9/false" {
		t.Fatalf("bajas = %v, quiere levantar la baja de s-1/c-9", saved.bajas)
	}
}

// TestApplyDaDeBajaSinBorrarLaFicha es la decisión del usuario hecha código: la
// clienta borrada en un teléfono se da de BAJA. La fila queda (turnos y ventas la
// referencian), desaparece de las lecturas, y el id queda anotado en Bajas.
func TestApplyDaDeBajaSinBorrarLaFicha(t *testing.T) {
	saved := &saverFake{}
	a := Applier{Clients: saved, Deleted: saved}

	if err := a.Apply(context.Background(), "s-1", entity("c-9", true, map[string]any{"name": "Lía"})); err != nil {
		t.Fatalf("apply de una baja: %v", err)
	}
	if len(saved.saved) != 0 {
		t.Fatalf("escribió %d fichas de una baja, quiere 0: una baja no reescribe", len(saved.saved))
	}
	if len(saved.bajas) != 1 || saved.bajas[0] != "s-1/c-9/true" {
		t.Fatalf("bajas = %v, quiere dar de baja s-1/c-9", saved.bajas)
	}
	if len(a.Bajas) != 1 || a.Bajas[0] != "c-9" {
		t.Fatalf("Bajas = %v, quiere la ficha c-9 anotada", a.Bajas)
	}
}

func TestApplyRechazaLoQueNoEntiende(t *testing.T) {
	casos := map[string]cauce.Entity{
		"otro tipo de entidad": {Type: "appointment", ID: "x", Fields: map[string]cauce.FieldValue{}},
		"campo inexistente": entity("c-1", false, map[string]any{
			"name": "Lía", "apodo": "Lita",
		}),
		"valor que no es texto": entity("c-1", false, map[string]any{
			"name": 42,
		}),
		"sin nombre": entity("c-1", false, map[string]any{"phone": "11 5555-1234"}),
	}
	for nombre, e := range casos {
		t.Run(nombre, func(t *testing.T) {
			saved := &saverFake{}
			a := Applier{Clients: saved, Deleted: saved}
			if err := a.Apply(context.Background(), "s-1", e); err == nil {
				t.Fatal("tenía que rechazarlo")
			}
			if len(saved.saved) != 0 {
				t.Fatalf("escribió %d fichas de una entidad inválida", len(saved.saved))
			}
		})
	}
}

// TestApplySinAlmacenamientoFallaClaro: un puerto sin cablear es un error de armado.
// Devolver un error lo dice; un panic en el camino del push tira el request entero.
func TestApplySinAlmacenamientoFallaClaro(t *testing.T) {
	a := Applier{}
	if err := a.Apply(context.Background(), "s-1", entity("c-1", false, map[string]any{"name": "Lía"})); err == nil {
		t.Fatal("un applier sin almacenamiento tiene que decirlo")
	}
}

func TestApplyPropagaElErrorDelAlmacenamiento(t *testing.T) {
	saved := &saverFake{fail: domain.ErrValidation}
	a := Applier{Clients: saved, Deleted: saved}

	if err := a.Apply(context.Background(), "s-1", entity("c-1", false, map[string]any{"name": "Lía"})); err == nil {
		t.Fatal("un fallo al guardar tiene que propagarse, no tragarse")
	}
}

// TestProjectAplicaElLogResueltoAlmacen es la prueba de punta a punta del puerto:
// el log real se reproduce por el motor de merge y la ficha que se escribe es la
// que resulta de TODAS las operaciones, no la última que llegó.
func TestProjectAplicaElLogResueltoAlmacen(t *testing.T) {
	log := cauce.NewMemoryLog()
	ctx := context.Background()

	ops := []cauce.Op{
		{OpID: "op-1", ReplicaID: "replica-a", Kind: cauce.KindCreate, EntityType: "client",
			EntityID: "c-1", Fields: map[string]any{"name": "María"}, HLC: hlc.Timestamp{Wall: 1000, ReplicaID: "replica-a"}},
		{OpID: "op-2", ReplicaID: "replica-b", Kind: cauce.KindSet, EntityType: "client",
			EntityID: "c-1", Fields: map[string]any{"phone": "11 5555-9999"}, HLC: hlc.Timestamp{Wall: 2000, ReplicaID: "replica-b"}},
	}
	for _, op := range ops {
		if _, _, err := log.Append(ctx, "s-1", op); err != nil {
			t.Fatalf("append %s: %v", op.OpID, err)
		}
	}

	saved := &saverFake{}
	a := Applier{Clients: saved, Deleted: saved}
	n, err := cauce.Project(ctx, log, "s-1", &a)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if n != 1 || len(saved.saved) != 1 {
		t.Fatalf("proyectó %d entidades y guardó %d fichas, quiere 1 y 1", n, len(saved.saved))
	}

	c := saved.saved[0]
	if c.Name != "María" || c.Phone != "11 5555-9999" {
		t.Fatalf("la ficha no tiene los dos cambios: %+v", c)
	}
	if !strings.HasPrefix(c.ID, "c-1") {
		t.Fatalf("id = %q, quiere el de la entidad", c.ID)
	}
}
