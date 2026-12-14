package projector

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ranta2025/cauce"
	"github.com/Ranta2025/cauce/hlc"
)

// applierFake anota qué entidades se escribieron, con el salón y el nombre resultante.
type applierFake struct {
	escritas []string
	fail     error
}

func (a *applierFake) Apply(_ context.Context, tenant string, e cauce.Entity) error {
	if a.fail != nil {
		return a.fail
	}
	nombre, _ := e.Fields["name"].Value.(string)
	a.escritas = append(a.escritas, tenant+"/"+e.ID+"/"+nombre)
	return nil
}

func set(opID, replica, salon, entity string, wall int64, fields map[string]any) cauce.Op {
	return cauce.Op{
		OpID: opID, ReplicaID: replica, Kind: cauce.KindSet,
		EntityType: "client", EntityID: entity, Fields: fields,
		HLC: hlc.Timestamp{Wall: wall, ReplicaID: replica},
	}
}

// TestApplyOpsEscribeSoloLoQueCambio es el punto del projector: un push aplica las
// entidades que movió, no todas las del salón.
func TestApplyOpsEscribeSoloLoQueCambio(t *testing.T) {
	log := cauce.NewMemoryLog()
	applier := &applierFake{}
	p := New(log, applier)
	ctx := context.Background()

	if err := p.ApplyOps(ctx, "s-1", []cauce.Op{set("op-1", "a", "s-1", "c-1", 1000, map[string]any{"name": "María"})}); err != nil {
		t.Fatalf("primer push: %v", err)
	}
	if len(applier.escritas) != 1 || applier.escritas[0] != "s-1/c-1/María" {
		t.Fatalf("escribió %v, quiere la ficha c-1", applier.escritas)
	}

	// Otro push, otra clienta: la primera no se vuelve a escribir.
	if err := p.ApplyOps(ctx, "s-1", []cauce.Op{set("op-2", "b", "s-1", "c-2", 2000, map[string]any{"name": "Ana"})}); err != nil {
		t.Fatalf("segundo push: %v", err)
	}
	if len(applier.escritas) != 2 || applier.escritas[1] != "s-1/c-2/Ana" {
		t.Fatalf("escribió %v, quiere solo la segunda ficha", applier.escritas)
	}
}

// TestApplyOpsReconstruyeElEstadoQueYaExistia: un push después de un reinicio del
// backend tiene que fusionar contra lo que ya está en el log, no contra vacío.
func TestApplyOpsReconstruyeElEstadoQueYaExistia(t *testing.T) {
	log := cauce.NewMemoryLog()
	ctx := context.Background()
	if _, _, err := log.Append(ctx, "s-1", set("op-1", "a", "s-1", "c-1", 1000, map[string]any{"name": "María"})); err != nil {
		t.Fatalf("preparar el log: %v", err)
	}

	applier := &applierFake{}
	p := New(log, applier)
	// El merge ya había aplicado op-1; este push trae solo el teléfono.
	if err := p.ApplyOps(ctx, "s-1", []cauce.Op{set("op-2", "b", "s-1", "c-1", 2000, map[string]any{"phone": "555"})}); err != nil {
		t.Fatalf("push: %v", err)
	}
	if len(applier.escritas) != 1 || applier.escritas[0] != "s-1/c-1/María" {
		t.Fatalf("escribió %v, quiere la ficha con el nombre que ya estaba en el log", applier.escritas)
	}
}

func TestApplyOpsNoCruzaSalones(t *testing.T) {
	log := cauce.NewMemoryLog()
	applier := &applierFake{}
	p := New(log, applier)
	ctx := context.Background()

	if err := p.ApplyOps(ctx, "s-1", []cauce.Op{set("op-1", "a", "s-1", "c-1", 1000, map[string]any{"name": "María"})}); err != nil {
		t.Fatalf("push s-1: %v", err)
	}
	if err := p.ApplyOps(ctx, "s-2", []cauce.Op{set("op-2", "b", "s-2", "c-1", 1000, map[string]any{"name": "Ana"})}); err != nil {
		t.Fatalf("push s-2: %v", err)
	}
	for _, escrita := range applier.escritas {
		if escrita == "s-2/c-1/María" {
			t.Fatal("el estado de un salón se filtró al otro")
		}
	}
}

func TestApplyOpsPropagaElFalloDelSalon(t *testing.T) {
	p := New(cauce.NewMemoryLog(), &applierFake{fail: errors.New("sin base")})
	if err := p.ApplyOps(context.Background(), "s-1", []cauce.Op{set("op-1", "a", "s-1", "c-1", 1000, map[string]any{"name": "María"})}); err == nil {
		t.Fatal("un fallo al escribir las tablas del salón tiene que llegar al push")
	}
}

// TestApplyOpsDesalojaLosSalonesInactivos acota la memoria: un salón que no sincroniza
// no se queda con su estado para siempre.
func TestApplyOpsDesalojaLosSalonesInactivos(t *testing.T) {
	log := cauce.NewMemoryLog()
	ahora := time.Unix(1000, 0)
	p := New(log, &applierFake{})
	p.ttl = time.Minute
	p.now = func() time.Time { return ahora }

	ctx := context.Background()
	if err := p.ApplyOps(ctx, "s-1", []cauce.Op{set("op-1", "a", "s-1", "c-1", 1000, map[string]any{"name": "María"})}); err != nil {
		t.Fatalf("push s-1: %v", err)
	}

	ahora = ahora.Add(2 * time.Minute)
	if err := p.ApplyOps(ctx, "s-2", []cauce.Op{set("op-2", "b", "s-2", "c-1", 1000, map[string]any{"name": "Ana"})}); err != nil {
		t.Fatalf("push s-2: %v", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, sigue := p.states["s-1"]; sigue {
		t.Fatal("el salón inactivo no se desalojó")
	}
	if _, enUso := p.states["s-2"]; !enUso {
		t.Fatal("el salón que acaba de sincronizar no puede desalojarse")
	}
}
