// Package projector aplica los pushes a las tablas del salón.
//
// El push trae solo lo que cambió, así que para fusionarlo hace falta el estado del
// salón. Este paquete lo guarda en memoria, uno por salón, y lo construye la primera
// vez desde el log: reproducir el log entero en cada push sería cuadrático y
// convertiría a un teléfono que se reconecta en una consulta que recorre su historia.
//
// La memoria está acotada por salón y por inactividad (ver Projector.TTL). Con varias
// instancias del backend cada una proyecta lo suyo: el merge es conmutativo y el log es
// la autoridad, así que dos instancias que apliquen lo mismo convergen en vez de
// pisarse. La única consecuencia es que una ficha se escribe dos veces.
package projector

import (
	"context"
	"sync"
	"time"

	"github.com/Ranta2025/cauce"
)

// DefaultTTL es cuánto puede quedar el estado de un salón en memoria sin recibir un
// push. Un salón que no sincroniza no cuesta memoria; el siguiente push lo reconstruye.
const DefaultTTL = 30 * time.Minute

// Projector implementa syncapi.BatchApplier.
type Projector struct {
	log     cauce.Log
	applier cauce.Applier
	ttl     time.Duration
	now     func() time.Time

	mu     sync.Mutex
	states map[string]*tenant
}

type tenant struct {
	// mu serializa los pushes del salón: el merge sobre un mismo State no es
	// concurrente, y dos teléfonos mandando a la vez es el caso normal.
	mu       sync.Mutex
	state    *cauce.State
	lastUsed time.Time
}

// New devuelve un projector sobre log que escribe con applier.
func New(log cauce.Log, applier cauce.Applier) *Projector {
	return &Projector{
		log: log, applier: applier, ttl: DefaultTTL, now: time.Now,
		states: make(map[string]*tenant),
	}
}

// ApplyOps fusiona las operaciones nuevas del push y escribe las entidades que
// cambiaron. Cumple syncapi.BatchApplier.
//
// Aplica ANTES de contestar: si el salón no pudo escribir sus tablas, el push falla y el
// teléfono reintenta. Las operaciones ya quedaron en el log, así que el reintento no las
// duplica.
func (p *Projector) ApplyOps(ctx context.Context, tenantID string, ops []cauce.Op) error {
	t := p.forTenant(tenantID)
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.state == nil {
		// Primer push del salón (o volvió después del desalojo): se reconstruye una vez, y
		// SIN las operaciones de este push, que ya están guardadas en el log. Reconstruir
		// con ellas daría un estado que ya las tiene, el merge no cambiaría nada y el salón
		// no escribiría ninguna ficha. Es el estado sobre el que el lote aterriza.
		state, err := cauce.StateFromBefore(ctx, p.log, tenantID, ops)
		if err != nil {
			return err
		}
		t.state = state
	}

	changed, err := cauce.ApplyBatch(t.state, ops)
	if err != nil {
		return err
	}

	for i := range changed {
		if err := p.applier.Apply(ctx, tenantID, changed[i]); err != nil {
			return err
		}
	}

	t.lastUsed = p.now()
	p.evictIdle(tenantID)
	return nil
}

// forTenant devuelve el estado del salón, creándolo vacío la primera vez.
func (p *Projector) forTenant(tenantID string) *tenant {
	p.mu.Lock()
	defer p.mu.Unlock()

	t := p.states[tenantID]
	if t == nil {
		t = &tenant{lastUsed: p.now()}
		p.states[tenantID] = t
	}
	return t
}

// evictIdle suelta los estados de los salones que no reciben pushes, salvo el que está
// proyectando ahora. Un salón se desaloja solo si nadie lo tiene tomado (TryLock): borrar
// la entrada de un salón en uso dejaría a ese push escribiendo sobre un estado que ya
// nadie conserva, y el siguiente push lo reconstruiría sin necesidad.
func (p *Projector) evictIdle(current string) {
	if p.ttl <= 0 {
		return
	}
	cutoff := p.now().Add(-p.ttl)

	p.mu.Lock()
	defer p.mu.Unlock()
	for id, t := range p.states {
		if id == current || !t.lastUsed.Before(cutoff) {
			continue
		}
		if t.mu.TryLock() {
			delete(p.states, id)
			t.mu.Unlock()
		}
	}
}
