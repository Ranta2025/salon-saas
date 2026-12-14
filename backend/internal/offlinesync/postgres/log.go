// Package postgres implementa cauce.Log sobre el pool de pgx del salón.
//
// La librería trae su propio adaptador con database/sql, y este backend usa pgxpool:
// en vez de abrir un segundo pool o atar la librería a un driver, se implementa el
// puerto acá. `cauce.Log` es una interfaz de tres métodos y el motor de merge no sabe
// nada de bases de datos, así que esto es la adopción completa, no un atajo.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Ranta2025/cauce"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Log es el cauce.Log del salón.
type Log struct {
	pool *pgxpool.Pool
}

// New devuelve el log sobre pool. El esquema lo aplica el runner de migraciones.
func New(pool *pgxpool.Pool) *Log { return &Log{pool: pool} }

// uniqueViolation es el SQLSTATE de clave duplicada.
const uniqueViolation = "23505"

// Append guarda una operación y le asigna el próximo seq del salón (cauce.Log).
//
// Todo pasa en una transacción: repartir la secuencia y escribir la operación, o
// ninguna de las dos. Un reintento de una operación ya guardada devuelve la fila que
// existe con fresh=false: eso es la idempotencia, no un error.
func (l *Log) Append(ctx context.Context, tenant string, op cauce.Op) (cauce.StoredOp, bool, error) {
	if tenant == "" {
		return cauce.StoredOp{}, false, cauce.ErrNoTenant
	}
	if err := op.Validate(); err != nil {
		return cauce.StoredOp{}, false, err
	}

	// Contestar un reintento antes de repartir nada: el camino común de reintento queda de
	// solo lectura y no quema una secuencia.
	if existing, found, err := l.get(ctx, tenant, op.OpID); err != nil || found {
		return existing, false, err
	}

	fields := op.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return cauce.StoredOp{}, false, fmt.Errorf("offlinesync: codificar campos de %s: %w", op.OpID, err)
	}

	tx, err := l.pool.Begin(ctx)
	if err != nil {
		return cauce.StoredOp{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`insert into sync_tenants (tenant_id, next_seq) values ($1, 1)
		 on conflict (tenant_id) do nothing`, tenant); err != nil {
		return cauce.StoredOp{}, false, fmt.Errorf("offlinesync: asegurar salón: %w", err)
	}

	var seq int64
	if err := tx.QueryRow(ctx,
		`update sync_tenants set next_seq = next_seq + 1
		 where tenant_id = $1
		 returning next_seq - 1`, tenant).Scan(&seq); err != nil {
		return cauce.StoredOp{}, false, fmt.Errorf("offlinesync: repartir secuencia: %w", err)
	}

	_, err = tx.Exec(ctx,
		`insert into sync_ops
		   (tenant_id, seq, op_id, replica_id, kind, entity_type, entity_id, hlc_wall, hlc_counter, fields)
		 values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		tenant, seq, op.OpID, op.ReplicaID, string(op.Kind), op.EntityType, op.EntityID,
		op.HLC.Wall, int64(op.HLC.Counter), payload)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			// Otro push de la misma operación ganó la carrera. Su secuencia es la verdad y la
			// nuestra se libera con el rollback: por eso la secuencia se reparte dentro de la
			// transacción y no antes.
			if err := tx.Rollback(ctx); err != nil {
				return cauce.StoredOp{}, false, err
			}
			existing, found, err := l.get(ctx, tenant, op.OpID)
			if err != nil {
				return cauce.StoredOp{}, false, err
			}
			if !found {
				return cauce.StoredOp{}, false, fmt.Errorf("offlinesync: %s chocó pero no está guardada", op.OpID)
			}
			return existing, false, nil
		}
		return cauce.StoredOp{}, false, fmt.Errorf("offlinesync: insertar operación: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return cauce.StoredOp{}, false, err
	}

	return cauce.StoredOp{Op: op, TenantID: tenant, Seq: seq}, true, nil
}

const sinceQuery = `
	select tenant_id, seq, op_id, replica_id, kind, entity_type, entity_id, hlc_wall, hlc_counter, fields
	  from sync_ops
	 where tenant_id = $1 and seq > $2
	 order by seq`

// Since devuelve las operaciones con seq > after, en orden, hasta limit (cauce.Log).
func (l *Log) Since(ctx context.Context, tenant string, after int64, limit int) ([]cauce.StoredOp, error) {
	if tenant == "" {
		return nil, cauce.ErrNoTenant
	}

	var (
		rows pgx.Rows
		err  error
	)
	if limit > 0 {
		rows, err = l.pool.Query(ctx, sinceQuery+` limit $3`, tenant, after, limit)
	} else {
		rows, err = l.pool.Query(ctx, sinceQuery, tenant, after)
	}
	if err != nil {
		return nil, fmt.Errorf("offlinesync: leer desde %d: %w", after, err)
	}
	defer rows.Close()

	var out []cauce.StoredOp
	for rows.Next() {
		stored, err := scanOp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, stored)
	}
	return out, rows.Err()
}

// Cursor devuelve hasta dónde llega el log del salón, o 0 si todavía no tiene (cauce.Log).
func (l *Log) Cursor(ctx context.Context, tenant string) (int64, error) {
	if tenant == "" {
		return 0, cauce.ErrNoTenant
	}

	var next int64
	err := l.pool.QueryRow(ctx,
		`select next_seq from sync_tenants where tenant_id = $1`, tenant).Scan(&next)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("offlinesync: leer cursor: %w", err)
	}
	return next - 1, nil
}

// get devuelve la operación ya guardada con ese id, si el salón la tiene.
func (l *Log) get(ctx context.Context, tenant, opID string) (cauce.StoredOp, bool, error) {
	row := l.pool.QueryRow(ctx, `
		select tenant_id, seq, op_id, replica_id, kind, entity_type, entity_id, hlc_wall, hlc_counter, fields
		  from sync_ops
		 where tenant_id = $1 and op_id = $2`, tenant, opID)

	stored, err := scanOp(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return cauce.StoredOp{}, false, nil
	}
	if err != nil {
		return cauce.StoredOp{}, false, err
	}
	return stored, true, nil
}

// scanner lo cumplen pgx.Row y pgx.Rows.
type scanner interface{ Scan(dest ...any) error }

func scanOp(s scanner) (cauce.StoredOp, error) {
	var (
		stored  cauce.StoredOp
		kind    string
		counter int64
		payload []byte
	)
	if err := s.Scan(&stored.TenantID, &stored.Seq, &stored.OpID, &stored.ReplicaID, &kind,
		&stored.EntityType, &stored.EntityID, &stored.HLC.Wall, &counter, &payload); err != nil {
		return cauce.StoredOp{}, err
	}
	stored.Kind = cauce.Kind(kind)
	stored.HLC.Counter = uint32(counter)
	// El réplica que ordena es el que produjo la operación, y viaja en la propia operación.
	stored.HLC.ReplicaID = stored.ReplicaID
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &stored.Fields); err != nil {
			return cauce.StoredOp{}, fmt.Errorf("offlinesync: decodificar campos de %s: %w", stored.OpID, err)
		}
	}
	if stored.Fields == nil {
		stored.Fields = map[string]any{}
	}
	return stored, nil
}
