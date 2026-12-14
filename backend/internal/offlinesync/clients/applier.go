// Package clients escribe en la tabla de clientas lo que Cauce resolvió.
//
// El motor de merge no sabe nada de este esquema: entrega entidades resueltas
// (`cauce.Entity`) y acá se traducen a `domain.Client` y se guardan con el
// repositorio de siempre. Por eso el teléfono puede sincronizar sin que el backend
// cambie su modelo: Cauce calcula el resultado, el salón lo escribe con su esquema.
package clients

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/Ranta2025/cauce"

	"salon-saas/internal/domain"
)

// entityType es el tipo de entidad que este applier entiende. Una entidad de otro
// tipo es un error y no un silencio: si el teléfono manda algo que no se aplica,
// alguien tiene que enterarse.
const entityType = "client"

// knownFields son las columnas de la ficha que la sincronización puede escribir.
// Un campo fuera de esta lista es un error: escribirlo sería inventar una columna,
// e ignorarlo sería perder datos sin decirlo.
var knownFields = map[string]bool{
	"name": true, "phone": true, "email": true, "notes": true, "allergies": true,
}

// Saver es lo que este applier necesita del almacenamiento: guardar una ficha. Se
// declara acá y no se usa el repositorio entero porque el applier no lee ni toca
// fotos.
type Saver interface {
	Save(c domain.Client) error
}

// SoftDeleter marca y levanta la baja de una ficha. Es baja lógica y no borrado: la
// ficha desaparece de las lecturas y su historia (turnos, ventas) queda enlazada.
type SoftDeleter interface {
	SetDeleted(salonID, clientID string, deleted bool) error
}

// Applier traduce entidades de clienta a fichas y las guarda.
type Applier struct {
	Clients Saver
	Deleted SoftDeleter
	// Bajas acumula los ids de las fichas que esta proyección dio de baja. No es un
	// detalle interno: quién llama puede mostrarlo, y en los tests es la prueba de
	// que la baja se aplicó en vez de descartarse.
	Bajas []string
}

// Apply escribe una ficha. Cumple cauce.Applier.
//
// Una ficha borrada se da de BAJA, no se borra: la fila queda, desaparece de las
// lecturas y los turnos y ventas que la referencian siguen enlazados. Una ficha viva
// que ya estaba dada de baja vuelve: el merge resolvió que está viva (un alta
// explícita más nueva que la lápida), y aplicar eso es tan importante como aplicar la
// baja.
func (a *Applier) Apply(_ context.Context, tenant string, e cauce.Entity) error {
	if a.Clients == nil || a.Deleted == nil {
		return errors.New("offlinesync: al applier de clientas le falta almacenamiento")
	}
	if e.Type != entityType {
		return fmt.Errorf("offlinesync: la entidad %q no es una clienta", e.Type)
	}

	values := make(map[string]string, len(e.Fields))
	for _, name := range sortedFieldNames(e.Fields) {
		if !knownFields[name] {
			return fmt.Errorf("offlinesync: la ficha no tiene el campo %q", name)
		}
		value, ok := e.Fields[name].Value.(string)
		if !ok {
			return fmt.Errorf("offlinesync: el campo %q de la ficha tiene que ser texto, llegó %T", name, e.Fields[name].Value)
		}
		values[name] = value
	}

	if e.Deleted {
		if err := a.Deleted.SetDeleted(tenant, e.ID, true); err != nil {
			return fmt.Errorf("offlinesync: dar de baja la ficha %s: %w", e.ID, err)
		}
		a.Bajas = append(a.Bajas, e.ID)
		return nil
	}

	// Se pasa por el constructor del dominio: valida el nombre y sella la fecha de
	// alta como cualquier otra vía. Después se conserva el id que generó el
	// teléfono, que es el que da identidad entre dispositivos.
	client, err := domain.NewClientWithAllergies(tenant, values["name"], values["phone"],
		values["email"], values["notes"], values["allergies"])
	if err != nil {
		return fmt.Errorf("offlinesync: ficha %s: %w", e.ID, err)
	}
	client.ID = e.ID

	if err := a.Clients.Save(client); err != nil {
		return fmt.Errorf("offlinesync: guardar ficha %s: %w", e.ID, err)
	}
	// Si estaba dada de baja, esto la levanta. La fila ya existe: acaba de guardarse.
	if err := a.Deleted.SetDeleted(tenant, e.ID, false); err != nil {
		return fmt.Errorf("offlinesync: levantar la baja de la ficha %s: %w", e.ID, err)
	}
	return nil
}

// sortedFieldNames recorre los campos en orden: así un error dice siempre lo mismo
// ante los mismos datos, en vez de depender del orden del mapa.
func sortedFieldNames(fields map[string]cauce.FieldValue) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
