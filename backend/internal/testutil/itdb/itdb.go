// Package itdb es el andamiaje de los tests de integración (SALON_IT=1) de los
// módulos por funcionalidad: el pool, las migraciones aplicadas dos veces (son
// re-ejecutables) y el TestMain que migra antes de cualquier test.
//
// Es la versión compartida de `itPool`, `applyMigrations` y `TestMain` que hoy
// viven en `internal/adapters/postgres/*_it_test.go`: los `_test.go` de un
// paquete no se pueden importar desde otro.
//
// El directorio de migraciones se resuelve relativo al directorio del paquete
// que corre el test (`go test` ejecuta con cwd = directorio del paquete), y todos
// los paquetes `postgres` de una funcionalidad están a la misma profundidad:
// `backend/internal/<feature>/postgres` -> `../../../migrations`.
package itdb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salon-saas/internal/domain"
)

// migrationsDir es backend/migrations visto desde internal/<feature>/postgres.
const migrationsDir = "../../../migrations"

// migrationLockKey es el advisory lock que serializa las migraciones: `go test`
// corre los paquetes EN PARALELO y varios paquetes IT migran la MISMA base, así
// que sin el lock dos ALTER TABLE simultáneos se pisan ("tuple concurrently
// updated"). Es de test: no toca el runner de producción.
const migrationLockKey = 4001342

// LockMigrations toma el advisory lock de las migraciones y devuelve cómo
// soltarlo. Lo usan los paquetes IT que migran con su propio runner (pgstore).
//
// La conexión se RESERVA (pool.Acquire) y no se devuelve hasta soltar el lock.
// Un advisory lock de Postgres es de SESIÓN: tomarlo con pool.Exec lo deja
// colgado de una conexión que vuelve al pool y que otro goroutine puede
// reutilizar, así que el lock no serializa nada. Sin la reserva, dos paquetes
// que migran en paralelo se matan con "deadlock detected" en 012_indexes.sql,
// que es justo el rojo intermitente que arrastraba main.
func LockMigrations(ctx context.Context, pool *pgxpool.Pool) (func(), error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		conn.Release()
		return nil, err
	}
	return func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey)
		conn.Release()
	}, nil
}

// Pool abre el pool de la base de integración. Sin SALON_IT saltea el test.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("SALON_IT") == "" {
		t.Skip("SALON_IT no definido: test de integración salteado")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://salon:salon@127.0.0.1:5432/salon?sslmode=disable"
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	return pool
}

// ApplyMigrations replica el runner de cmd/api: todos los .sql en orden léxico.
// Se corre DOS veces para probar de paso que son re-ejecutables, que es la
// condición real de cada boot.
func ApplyMigrations(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	unlock, err := LockMigrations(context.Background(), pool)
	if err != nil {
		t.Fatalf("lock de migraciones: %v", err)
	}
	defer unlock()
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		t.Fatalf("leer migraciones: %v", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
			files = append(files, filepath.Join(migrationsDir, e.Name()))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatalf("no hay migraciones en %s", migrationsDir)
	}
	for pass := 1; pass <= 2; pass++ {
		for _, f := range files {
			sql, err := os.ReadFile(f)
			if err != nil {
				t.Fatalf("leer %s: %v", f, err)
			}
			if _, err := pool.Exec(context.Background(), string(sql)); err != nil {
				t.Fatalf("aplicar %s (pasada %d): %v", f, pass, err)
			}
		}
	}
}

// Run es el TestMain del paquete: con SALON_IT deja la base migrada antes de
// cualquier test.
func Run(m *testing.M) int {
	if os.Getenv("SALON_IT") != "" {
		if err := migrate(); err != nil {
			fmt.Fprintf(os.Stderr, "migración previa a los tests IT: %v\n", err)
			return 1
		}
	}
	return m.Run()
}

func migrate() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://salon:salon@127.0.0.1:5432/salon?sslmode=disable"
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return err
	}
	defer pool.Close()
	ctx := context.Background()
	unlock, err := LockMigrations(ctx, pool)
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		return err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
			files = append(files, filepath.Join(migrationsDir, e.Name()))
		}
	}
	sort.Strings(files)
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("aplicar %s: %w", f, err)
		}
	}
	return nil
}

// Race corre n funciones a la vez, soltadas todas juntas, y espera a todas: la
// forma de probar contra Postgres real que UNIQUE y los UPDATE condicionales
// dejan ganar a uno solo.
func Race(n int, fn func(i int)) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			fn(i)
		}(i)
	}
	close(start)
	wg.Wait()
}

// CountRows ejecuta un SELECT count(*) y devuelve el número; el test falla si la
// consulta no anda. Es el helper compartido de los tests de integración.
func CountRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("contar: %v", err)
	}
	return n
}

// Round2Fixtures crea dos salones limpios (s-it-r2 y s-it-r2b) con usuarios.
func Round2Fixtures(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	pool := Pool(t)
	t.Cleanup(pool.Close)
	ctx := context.Background()
	ApplyMigrations(t, pool)

	for _, q := range []string{
		`DELETE FROM salons WHERE id IN ('s-it-r2','s-it-r2b')`,
		`DELETE FROM users WHERE id LIKE 'u-it-r2-%'`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("limpieza: %v", err)
		}
	}
	for _, q := range []string{
		`INSERT INTO users(id,name,email,pass_hash) VALUES
			('u-it-r2-owner','Ana Owner','u-it-r2-owner@test.com','x'),
			('u-it-r2-prof','Bruno Prof','u-it-r2-prof@test.com','x'),
			('u-it-r2-owner2','Eva Owner','u-it-r2-owner2@test.com','x')`,
		`INSERT INTO salons(id,slug,name) VALUES
			('s-it-r2','s-it-r2','Salón Ronda 2'),
			('s-it-r2b','s-it-r2b','Salón Ronda 2 B')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	return pool, ctx
}

// MigrationsDir devuelve el directorio de migraciones visto desde
// internal/<feature>/postgres y falla si no existe. Los IT que aplican UNA
// migración concreta (y comprueban que se puede aplicar dos veces) lo usan.
func MigrationsDir(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat(migrationsDir); err != nil {
		t.Fatalf("no encuentro las migraciones en %s: %v", migrationsDir, err)
	}
	return migrationsDir
}

// F16Fixtures deja listos los dos salones de la vidriera pública (F16) con sus
// usuarias. Es SQL puro, así que vive acá: lo usan los IT de ajustes y la
// vidriera pública.
func F16Fixtures(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := Pool(t)
	t.Cleanup(pool.Close)
	ctx := context.Background()
	ApplyMigrations(t, pool)
	for _, q := range []string{
		`DELETE FROM salons WHERE id LIKE 's-it-f16%'`,
		`DELETE FROM users WHERE id LIKE 'u-it-f16%'`,
		`INSERT INTO users(id,name,email,pass_hash) VALUES('u-it-f16-ana','Ana F16','f16ana@test.com','x')`,
		`INSERT INTO users(id,name,email,pass_hash) VALUES('u-it-f16-bea','Bea F16','f16bea@test.com','x')`,
		`INSERT INTO salons(id,slug,name) VALUES('s-it-f16','s-it-f16','Salón F16')`,
		`INSERT INTO salons(id,slug,name) VALUES('s-it-f162','s-it-f162','Salón F16 Dos')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	return pool
}

// PaySaleItem es una línea a insertar por SQL: Pct nil = fila ANTERIOR a F3.1
// (commission_pct NULL), que la nómina estima con la tarifa actual.
type PaySaleItem struct {
	ServiceID string
	Qty       int
	PriceCent int
	Pct       *int
}

// InsertPaySale inserta la venta con su created_at EXACTO y sus líneas. Es SQL
// puro y lo comparten los IT de nómina y los de paquetes.
func InsertPaySale(t *testing.T, ctx context.Context, pool *pgxpool.Pool,
	id, salonID, profID string, at time.Time, total int, items ...PaySaleItem) {
	t.Helper()
	if _, err := pool.Exec(ctx,
		`INSERT INTO sales(id,salon_id,professional_id,client_name,total_cents,method,created_at)
		 VALUES($1,$2,$3,'Clienta',$4,'cash',$5)`,
		id, salonID, profID, total, at.UTC()); err != nil {
		t.Fatalf("venta %s: %v", id, err)
	}
	for i, it := range items {
		if _, err := pool.Exec(ctx,
			`INSERT INTO sale_items(id,sale_id,service_id,qty,unit_price_cents,commission_pct)
			 VALUES($1,$2,$3,$4,$5,$6)`,
			id+"-li"+string(rune('a'+i)), id, it.ServiceID, it.Qty, it.PriceCent, it.Pct); err != nil {
			t.Fatalf("línea %s: %v", id, err)
		}
	}
}

// IntPtr devuelve el puntero a v: los IT arman con él los valores anulables.
func IntPtr(v int) *int { return &v }

// NewPhoto arma una foto de galería ya guardada en el storage: la usan los IT
// de ajustes y la vidriera pública.
func NewPhoto(t *testing.T, salon string) domain.SalonPhoto {
	t.Helper()
	p, err := domain.NewSalonPhoto(salon, domain.PhotoTypeWebP)
	if err != nil {
		t.Fatal(err)
	}
	p, err = p.StoredAt(salon + "/gallery/" + p.ID + ".webp")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// SeedTenant deja un usuario y su salón listos para un IT (los ids son fijos y
// el INSERT es idempotente). Antes vivía en los `_test.go` de pgstore, que no se
// pueden importar; los paquetes IT de cada funcionalidad lo comparten acá.
func SeedTenant(t *testing.T, salonID, userID string) {
	t.Helper()
	pool := Pool(t)
	defer pool.Close()
	ctx := context.Background()
	_, err := pool.Exec(ctx,
		`INSERT INTO users(id,name,email,pass_hash) VALUES($1,'Usuario IT',$2,'x')
		 ON CONFLICT (id) DO NOTHING`, userID, userID+"@test.com")
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO salons(id,slug,name) VALUES($1,$1,'Salón IT') ON CONFLICT (id) DO NOTHING`, salonID)
	if err != nil {
		t.Fatalf("seed salon: %v", err)
	}
}

// FixedNow es el "ahora" de los fixtures de integración: anterior a cualquier
// fecha que usen los tests (2025-01-01 en adelante). La base de integración
// guarda turnos históricos y futuros a propósito, y el reloj de los fixtures no
// tiene por qué ser el de pared: con el real, las fechas absolutas se vencen
// solas y los tests empiezan a fallar sin que nadie toque el código.
func FixedNow() time.Time { return time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC) }

// Booking arma un turno de fixture contra FixedNow: el reemplazo directo de
// domain.NewBooking en los tests de integración.
func Booking(salonID, professionalID, clientName, clientPhone string, start, end time.Time) (domain.Booking, error) {
	return domain.NewBookingAt(salonID, professionalID, clientName, clientPhone, start, end, FixedNow())
}
