// Baja de clienta contra Postgres real (SALON_IT=1). Lo que se prueba acá no es el
// merge —eso está probado en el paquete del motor— sino que la decisión llegue a la
// tabla: la fila NO se borra, la clienta deja de existir para las lecturas del salón,
// y un alta posterior la revive con su historia enlazada.
// Corre con: SALON_IT=1 go test ./internal/offlinesync/clients/ -v
package clients

import (
	"context"
	"errors"
	"testing"

	"github.com/Ranta2025/cauce"

	clientspostgres "salon-saas/internal/clients/postgres"
	"salon-saas/internal/domain"
	"salon-saas/internal/testutil/itdb"
)

func TestApplier_baja_logica_contra_postgres(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	ctx := context.Background()

	const salon = "s-baja-1"
	itdb.SeedTenant(t, salon, "u-baja-1")
	if _, err := pool.Exec(ctx, `DELETE FROM clients WHERE salon_id=$1`, salon); err != nil {
		t.Fatalf("limpiar clientas: %v", err)
	}

	repo := clientspostgres.Clients{Pool: pool}
	applier := Applier{Clients: repo, Deleted: repo}

	viva := cauce.Entity{
		Type: "client", ID: "c-baja-1",
		Fields: map[string]cauce.FieldValue{
			"name":  {Value: "Lía Fernández"},
			"phone": {Value: "11 5555-1234"},
		},
	}
	if err := applier.Apply(ctx, salon, viva); err != nil {
		t.Fatalf("crear la ficha: %v", err)
	}

	if _, err := repo.FindByID(salon, "c-baja-1"); err != nil {
		t.Fatalf("la ficha recién creada no se lee: %v", err)
	}

	// La baja llega desde un teléfono.
	baja := viva
	baja.Deleted = true
	if err := applier.Apply(ctx, salon, baja); err != nil {
		t.Fatalf("dar de baja: %v", err)
	}

	if _, err := repo.FindByID(salon, "c-baja-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("FindByID después de la baja = %v, quiere ErrNotFound", err)
	}
	if _, err := repo.FindByPhone(salon, "11 5555-1234"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("FindByPhone después de la baja = %v, quiere ErrNotFound: el teléfono no puede reusarse en silencio", err)
	}
	lista, err := repo.List(salon)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, c := range lista {
		if c.ID == "c-baja-1" {
			t.Fatal("la clienta dada de baja sigue en el listado")
		}
	}

	// La fila sigue ahí: es baja, no borrado. Su historia (turnos, ventas) queda enlazada.
	var deletedAt *string
	if err := pool.QueryRow(ctx, `SELECT deleted_at::text FROM clients WHERE salon_id=$1 AND id=$2`, salon, "c-baja-1").Scan(&deletedAt); err != nil {
		t.Fatalf("leer deleted_at: %v", err)
	}
	if deletedAt == nil {
		t.Fatal("la fila tiene que seguir existiendo con la baja marcada, no desaparecer")
	}

	// Un alta más nueva que la lápida la revive: el merge resuelve que está viva.
	if err := applier.Apply(ctx, salon, viva); err != nil {
		t.Fatalf("revivir: %v", err)
	}
	c, err := repo.FindByID(salon, "c-baja-1")
	if err != nil {
		t.Fatalf("la ficha revivida no se lee: %v", err)
	}
	if c.Name != "Lía Fernández" {
		t.Fatalf("al revivir se perdió el dato: %+v", c)
	}
}
