// Package store guarda todos los datos de la tienda en un archivo SQLite.
//
// Reglas de la casa:
//   - El dinero siempre va en centavos (int64). Nunca float para dinero.
//   - Las cantidades son float64 porque hay productos a granel (kg).
//   - Las fechas se guardan como texto "2006-01-02 15:04:05" en hora local,
//     así los reportes por día funcionan con comparaciones de texto simples.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	_ "modernc.org/sqlite" // driver SQLite en Go puro: no necesita CGO
)

const formatoFecha = "2006-01-02 15:04:05"

// ErrNoEncontrado se regresa cuando un registro no existe.
var ErrNoEncontrado = errors.New("no se encontró el registro")

type Store struct {
	db    *sql.DB
	ahora func() time.Time // reemplazable en pruebas
}

// Abrir abre (o crea) la base de datos en ruta y aplica las migraciones.
func Abrir(ruta string) (*Store, error) {
	dsn := "file:" + ruta + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir base de datos: %w", err)
	}
	// Una sola conexión: la app la usa una persona a la vez y así
	// evitamos por completo los bloqueos de SQLite.
	db.SetMaxOpenConns(1)

	s := &Store{db: db, ahora: time.Now}
	if err := s.migrar(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Cerrar() error { return s.db.Close() }

func (s *Store) fechaAhora() string { return s.ahora().Format(formatoFecha) }

// Respaldar escribe una copia completa y consistente de la base en destino.
func (s *Store) Respaldar(destino string) error {
	if _, err := s.db.Exec(`VACUUM INTO ?`, destino); err != nil {
		return fmt.Errorf("crear respaldo: %w", err)
	}
	return nil
}

var migraciones = []string{
	// v1: esquema inicial
	`
	CREATE TABLE productos (
		id          INTEGER PRIMARY KEY,
		codigo      TEXT UNIQUE,              -- código de barras, NULL si no tiene
		nombre      TEXT NOT NULL,
		busqueda    TEXT NOT NULL DEFAULT '', -- nombre en minúsculas y sin acentos
		precio      INTEGER NOT NULL,          -- centavos
		costo       INTEGER NOT NULL DEFAULT 0, -- centavos
		existencia  REAL NOT NULL DEFAULT 0,
		minimo      REAL NOT NULL DEFAULT 0,   -- avisar cuando existencia <= minimo
		granel      INTEGER NOT NULL DEFAULT 0, -- 1 = se vende por kg
		activo      INTEGER NOT NULL DEFAULT 1
	);
	CREATE INDEX productos_nombre ON productos(nombre COLLATE NOCASE);


	CREATE TABLE turnos (
		id          INTEGER PRIMARY KEY,
		abierto_en  TEXT NOT NULL,
		cerrado_en  TEXT,
		fondo       INTEGER NOT NULL DEFAULT 0, -- efectivo con el que inicia la caja
		esperado    INTEGER,                    -- se llenan al hacer el corte
		contado     INTEGER,
		notas       TEXT NOT NULL DEFAULT ''
	);

	CREATE TABLE ventas (
		id         INTEGER PRIMARY KEY,
		turno_id   INTEGER NOT NULL REFERENCES turnos(id),
		fecha      TEXT NOT NULL,
		total      INTEGER NOT NULL,
		pago       INTEGER NOT NULL,
		metodo     TEXT NOT NULL CHECK (metodo IN ('efectivo','tarjeta','transferencia')),
		cancelada  INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX ventas_fecha ON ventas(fecha);
	CREATE INDEX ventas_turno ON ventas(turno_id);

	CREATE TABLE venta_items (
		id           INTEGER PRIMARY KEY,
		venta_id     INTEGER NOT NULL REFERENCES ventas(id),
		producto_id  INTEGER REFERENCES productos(id), -- NULL para "varios"
		nombre       TEXT NOT NULL,                   -- copia del nombre al momento de vender
		cantidad     REAL NOT NULL,
		precio       INTEGER NOT NULL,
		costo        INTEGER NOT NULL,
		subtotal     INTEGER NOT NULL
	);
	CREATE INDEX venta_items_venta ON venta_items(venta_id);

	CREATE TABLE movimientos (
		id        INTEGER PRIMARY KEY,
		turno_id  INTEGER NOT NULL REFERENCES turnos(id),
		fecha     TEXT NOT NULL,
		tipo      TEXT NOT NULL CHECK (tipo IN ('entrada','salida')),
		monto     INTEGER NOT NULL CHECK (monto > 0),
		concepto  TEXT NOT NULL
	);
	CREATE INDEX movimientos_fecha ON movimientos(fecha);

	CREATE TABLE ajustes (
		clave  TEXT PRIMARY KEY,
		valor  TEXT NOT NULL
	);
	`,
}

func (s *Store) migrar() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("leer versión de la base: %w", err)
	}
	for i := version; i < len(migraciones); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migraciones[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migración %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// importe calcula precio × cantidad redondeado al centavo.
func importe(precio int64, cantidad float64) int64 {
	return int64(math.Round(float64(precio) * cantidad))
}
