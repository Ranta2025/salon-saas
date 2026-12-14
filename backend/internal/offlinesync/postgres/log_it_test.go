// Log de operaciones de Cauce contra Postgres real (SALON_IT=1). Lo que importa
// acá son las dos garantías que sostienen la sincronización: el orden por salón y
// que reintentar una operación no la guarde dos veces.
// Corre con: SALON_IT=1 go test ./internal/offlinesync/postgres/ -v
package postgres

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/Ranta2025/cauce"
	"github.com/Ranta2025/cauce/hlc"

	"salon-saas/internal/testutil/itdb"
)

// op arma una operación válida con un reloj fijo: el test no depende de la hora.
func op(opID, salon, entity string, wall int64) cauce.Op {
	return cauce.Op{
		OpID:       opID,
		ReplicaID:  "replica-a",
		Kind:       cauce.KindSet,
		EntityType: "client",
		EntityID:   entity,
		Fields:     map[string]any{"phone": "11 5555-1234"},
		HLC:        hlc.Timestamp{Wall: wall, ReplicaID: "replica-a"},
	}
}

// clean deja el log del salón vacío: la base de integración se comparte entre tests.
func clean(t *testing.T, log *Log, salon string) {
	t.Helper()
	if _, err := log.pool.Exec(context.Background(), `delete from sync_ops where tenant_id = $1`, salon); err != nil {
		t.Fatalf("limpiar sync_ops: %v", err)
	}
	if _, err := log.pool.Exec(context.Background(), `delete from sync_tenants where tenant_id = $1`, salon); err != nil {
		t.Fatalf("limpiar sync_tenants: %v", err)
	}
}

func TestLog_guarda_y_devuelve_la_operacion_completa(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const salon = "s-cauce-1"
	clean(t, log, salon)

	in := op("op-1", salon, "c-1", 1765000000000)
	stored, fresh, err := log.Append(ctx, salon, in)
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if !fresh || stored.Seq != 1 {
		t.Fatalf("stored = %+v fresh = %v, want seq 1 y fresh", stored, fresh)
	}

	page, err := log.Since(ctx, salon, 0, 0)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if len(page) != 1 {
		t.Fatalf("leyó %d operaciones, quiere 1", len(page))
	}
	if page[0].HLC != in.HLC {
		t.Fatalf("el reloj no volvió igual: %v, quiere %v", page[0].HLC, in.HLC)
	}
	if page[0].Fields["phone"] != "11 5555-1234" {
		t.Fatalf("los campos no volvieron igual: %v", page[0].Fields)
	}
}

func TestLog_secuencia_por_salon_y_cursor(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const salon = "s-cauce-2"
	clean(t, log, salon)

	if cursor, err := log.Cursor(ctx, salon); err != nil || cursor != 0 {
		t.Fatalf("cursor de un salón sin operaciones = %d, %v; quiere 0, nil", cursor, err)
	}

	for i, opID := range []string{"op-1", "op-2", "op-3"} {
		stored, _, err := log.Append(ctx, salon, op(opID, salon, "c-1", int64(1000+i)))
		if err != nil {
			t.Fatalf("append %s: %v", opID, err)
		}
		if stored.Seq != int64(i+1) {
			t.Fatalf("%s quedó en seq %d, quiere %d", opID, stored.Seq, i+1)
		}
	}

	if cursor, err := log.Cursor(ctx, salon); err != nil || cursor != 3 {
		t.Fatalf("cursor = %d, %v; quiere 3, nil", cursor, err)
	}
}

func TestLog_reintentar_la_misma_operacion_no_la_duplica(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const salon = "s-cauce-3"
	clean(t, log, salon)

	in := op("op-1", salon, "c-1", 1000)
	first, _, err := log.Append(ctx, salon, in)
	if err != nil {
		t.Fatalf("primer append: %v", err)
	}
	again, fresh, err := log.Append(ctx, salon, in)
	if err != nil {
		t.Fatalf("reintento: %v", err)
	}
	if fresh {
		t.Fatal("un reintento no puede ser fresco")
	}
	if again.Seq != first.Seq {
		t.Fatalf("el reintento quedó en seq %d, quiere el original %d", again.Seq, first.Seq)
	}

	page, err := log.Since(ctx, salon, 0, 0)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if len(page) != 1 {
		t.Fatalf("el log tiene %d filas, quiere 1", len(page))
	}
}

func TestLog_since_respeta_el_cursor_y_el_limite(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const salon = "s-cauce-4"
	clean(t, log, salon)

	for i := 0; i < 5; i++ {
		if _, _, err := log.Append(ctx, salon, op(fmt.Sprintf("op-%d", i), salon, "c-1", int64(1000+i))); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	page, err := log.Since(ctx, salon, 0, 2)
	if err != nil {
		t.Fatalf("since con límite: %v", err)
	}
	if len(page) != 2 || page[0].Seq != 1 || page[1].Seq != 2 {
		t.Fatalf("la página fue %v, quiere los seq 1 y 2", page)
	}

	rest, err := log.Since(ctx, salon, 2, 0)
	if err != nil {
		t.Fatalf("since después de la página: %v", err)
	}
	if len(rest) != 3 || rest[0].Seq != 3 {
		t.Fatalf("el resto son %d operaciones desde %d, quiere 3 desde 3", len(rest), rest[0].Seq)
	}
}

func TestLog_un_salon_no_ve_el_log_de_otro(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const uno, otro = "s-cauce-5", "s-cauce-6"
	clean(t, log, uno)
	clean(t, log, otro)

	if _, _, err := log.Append(ctx, uno, op("op-1", uno, "c-1", 1000)); err != nil {
		t.Fatalf("append del salón uno: %v", err)
	}
	if _, _, err := log.Append(ctx, otro, op("op-2", otro, "c-1", 1001)); err != nil {
		t.Fatalf("append del salón otro: %v", err)
	}

	page, err := log.Since(ctx, uno, 0, 0)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if len(page) != 1 || page[0].OpID != "op-1" {
		t.Fatalf("se filtró el log de otro salón: %v", page)
	}
}

// TestLog_dos_pushes_simultaneos_de_la_misma_operacion es la carrera que sostiene el
// índice único: dos dispositivos (o uno reintentando por una red mala) mandan lo mismo
// al mismo tiempo. Gana uno, los dos reciben el mismo seq, y el log queda con una fila.
func TestLog_dos_pushes_simultaneos_de_la_misma_operacion(t *testing.T) {
	pool := itdb.Pool(t)
	defer pool.Close()
	log := New(pool)
	ctx := context.Background()
	const salon = "s-cauce-7"
	clean(t, log, salon)

	in := op("op-dup", salon, "c-1", 1000)

	const escritores = 8
	type resultado struct {
		stored cauce.StoredOp
		fresh  bool
		err    error
	}
	resultados := make([]resultado, escritores)

	var wg sync.WaitGroup
	for i := 0; i < escritores; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stored, fresh, err := log.Append(ctx, salon, in)
			resultados[i] = resultado{stored: stored, fresh: fresh, err: err}
		}(i)
	}
	wg.Wait()

	frescos := 0
	var seq int64
	for i, r := range resultados {
		if r.err != nil {
			t.Fatalf("escritor %d: %v", i, r.err)
		}
		if r.fresh {
			frescos++
		}
		if seq == 0 {
			seq = r.stored.Seq
		}
		if r.stored.Seq != seq {
			t.Fatalf("el escritor %d quedó en seq %d y el primero en %d: tienen que coincidir", i, r.stored.Seq, seq)
		}
	}
	if frescos != 1 {
		t.Fatalf("%d escritores dijeron fresco, quiere exactamente 1", frescos)
	}

	page, err := log.Since(ctx, salon, 0, 0)
	if err != nil {
		t.Fatalf("since: %v", err)
	}
	if len(page) != 1 {
		t.Fatalf("el log tiene %d filas, quiere 1", len(page))
	}
	if cursor, err := log.Cursor(ctx, salon); err != nil || cursor != 1 {
		t.Fatalf("cursor = %d, %v; quiere 1: los perdedores no consumen secuencia", cursor, err)
	}
}
