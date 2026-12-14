// Package clients escribe en la tabla de clientas lo que Cauce resolvió.
//
// El motor de merge no sabe nada de este esquema: entrega entidades resueltas
// (`cauce.Entity`) y acá se traducen a `domain.Client` y se guardan con el
// repositorio de siempre. Por eso el teléfono puede sincronizar sin que el backend
// cambie su modelo: Cauce calcula el resultado, el salón lo escribe con su esquema.
package clients

import (
	"context"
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

// Saver es lo único que este applier necesita del almacenamiento: guardar una ficha.
// Se declara acá y no se usa el repositorio entero porque el applier no lee, no
// borra y no toca fotos.
type Saver interface {
	Save(c domain.Client) error
}

// Applier traduce entidades de clienta a fichas y las guarda.
type Applier struct {
	Clients Saver
	// Skipped acumula los ids de las fichas que NO se escribieron por estar
	// borradas. No es un detalle interno: quién llama tiene que poder decir cuántas
	// quedaron sin aplicar, porque una baja todavía no tiene forma decidida en esta
	// tabla (ver Apply).
	Skipped []string
}

// Apply escribe una ficha. Cumple cauce.Applier.
//
// Las bajas NO se aplican todavía, y es a propósito: borrar la fila rompería los
// turnos y las ventas que la referencian, y el borrado lógico de una clienta es una
// decisión de producto que este paquete no puede tomar solo. La entidad borrada se
// deja anotada en Skipped para que el llamador la vea; no se descarta en silencio.
// Lo que la ficha sí resuelve desde ahora: dos teléfonos editando campos distintos
// de la misma clienta terminan en una sola fila con los dos cambios.
func (a *Applier) Apply(_ context.Context, tenant string, e cauce.Entity) error {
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
		a.Skipped = append(a.Skipped, e.ID)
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
