package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Turno es el periodo entre un corte de caja y el siguiente.
type Turno struct {
	ID                  int64  `json:"id"`
	AbiertoEn           string `json:"abiertoEn"`
	CerradoEn           string `json:"cerradoEn"`
	Fondo               int64  `json:"fondo"`
	NumVentas           int64  `json:"numVentas"`
	VentasEfectivo      int64  `json:"ventasEfectivo"`
	VentasTarjeta       int64  `json:"ventasTarjeta"`
	VentasTransferencia int64  `json:"ventasTransferencia"`
	Entradas            int64  `json:"entradas"`
	Salidas             int64  `json:"salidas"`
	Esperado            int64  `json:"esperado"`   // efectivo que debería haber en la caja
	Contado             int64  `json:"contado"`    // solo en turnos cerrados
	Diferencia          int64  `json:"diferencia"` // contado - esperado
	Notas               string `json:"notas"`
}

type Movimiento struct {
	ID       int64  `json:"id"`
	Fecha    string `json:"fecha"`
	Tipo     string `json:"tipo"` // entrada | salida
	Monto    int64  `json:"monto"`
	Concepto string `json:"concepto"`
}

type ejecutor interface {
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}

// turnoAbierto regresa el id del turno abierto, creando uno con fondo 0 si no hay.
func turnoAbierto(db ejecutor, ahora string) (int64, error) {
	var id int64
	err := db.QueryRow(`SELECT id FROM turnos WHERE cerrado_en IS NULL ORDER BY id DESC LIMIT 1`).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := db.Exec(`INSERT INTO turnos (abierto_en, fondo) VALUES (?, 0)`, ahora)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) TurnoActual() (Turno, error) {
	id, err := turnoAbierto(s.db, s.fechaAhora())
	if err != nil {
		return Turno{}, err
	}
	return s.turno(id)
}

func (s *Store) turno(id int64) (Turno, error) {
	var t Turno
	var cerrado sql.NullString
	var esperado, contado sql.NullInt64
	err := s.db.QueryRow(`SELECT id, abierto_en, cerrado_en, fondo, esperado, contado, notas FROM turnos WHERE id = ?`, id).
		Scan(&t.ID, &t.AbiertoEn, &cerrado, &t.Fondo, &esperado, &contado, &t.Notas)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoEncontrado
	} else if err != nil {
		return t, err
	}

	err = s.db.QueryRow(`SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN metodo = 'efectivo' THEN total END), 0),
			COALESCE(SUM(CASE WHEN metodo = 'tarjeta' THEN total END), 0),
			COALESCE(SUM(CASE WHEN metodo = 'transferencia' THEN total END), 0)
		FROM ventas WHERE turno_id = ? AND cancelada = 0`, id).
		Scan(&t.NumVentas, &t.VentasEfectivo, &t.VentasTarjeta, &t.VentasTransferencia)
	if err != nil {
		return t, err
	}
	err = s.db.QueryRow(`SELECT
			COALESCE(SUM(CASE WHEN tipo = 'entrada' THEN monto END), 0),
			COALESCE(SUM(CASE WHEN tipo = 'salida' THEN monto END), 0)
		FROM movimientos WHERE turno_id = ?`, id).Scan(&t.Entradas, &t.Salidas)
	if err != nil {
		return t, err
	}

	t.Esperado = t.Fondo + t.VentasEfectivo + t.Entradas - t.Salidas
	if cerrado.Valid {
		t.CerradoEn = cerrado.String
		// Para turnos cerrados se respeta lo que se guardó al momento del corte.
		t.Esperado = esperado.Int64
		t.Contado = contado.Int64
		t.Diferencia = t.Contado - t.Esperado
	}
	return t, nil
}

// RegistrarMovimiento anota dinero que entra o sale de la caja sin ser venta:
// pago a un proveedor, cambio que se agregó, un retiro, etc.
func (s *Store) RegistrarMovimiento(tipo string, monto int64, concepto string) (Movimiento, error) {
	concepto = strings.TrimSpace(concepto)
	switch {
	case tipo != "entrada" && tipo != "salida":
		return Movimiento{}, errors.New("el movimiento debe ser entrada o salida")
	case monto <= 0:
		return Movimiento{}, errors.New("el monto debe ser mayor a cero")
	case concepto == "":
		return Movimiento{}, errors.New("escribe para qué fue el dinero")
	}
	ahora := s.fechaAhora()
	turnoID, err := turnoAbierto(s.db, ahora)
	if err != nil {
		return Movimiento{}, err
	}
	res, err := s.db.Exec(`INSERT INTO movimientos (turno_id, fecha, tipo, monto, concepto) VALUES (?, ?, ?, ?, ?)`,
		turnoID, ahora, tipo, monto, concepto)
	if err != nil {
		return Movimiento{}, err
	}
	id, _ := res.LastInsertId()
	return Movimiento{ID: id, Fecha: ahora, Tipo: tipo, Monto: monto, Concepto: concepto}, nil
}

func (s *Store) MovimientosDelTurno() ([]Movimiento, error) {
	turnoID, err := turnoAbierto(s.db, s.fechaAhora())
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, fecha, tipo, monto, concepto FROM movimientos WHERE turno_id = ? ORDER BY id DESC`, turnoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Movimiento{}
	for rows.Next() {
		var m Movimiento
		if err := rows.Scan(&m.ID, &m.Fecha, &m.Tipo, &m.Monto, &m.Concepto); err != nil {
			return nil, err
		}
		lista = append(lista, m)
	}
	return lista, rows.Err()
}

// HacerCorte cierra el turno abierto con el efectivo que se contó y abre uno
// nuevo con fondoSiguiente (el cambio que se queda en la caja).
func (s *Store) HacerCorte(contado, fondoSiguiente int64, notas string) (Turno, error) {
	if contado < 0 || fondoSiguiente < 0 {
		return Turno{}, errors.New("las cantidades no pueden ser negativas")
	}
	actual, err := s.TurnoActual()
	if err != nil {
		return Turno{}, err
	}
	if fondoSiguiente > contado {
		return Turno{}, errors.New("el fondo para el siguiente turno no puede ser mayor a lo que contaste")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return Turno{}, err
	}
	defer tx.Rollback()
	ahora := s.fechaAhora()
	if _, err := tx.Exec(`UPDATE turnos SET cerrado_en = ?, esperado = ?, contado = ?, notas = ? WHERE id = ?`,
		ahora, actual.Esperado, contado, strings.TrimSpace(notas), actual.ID); err != nil {
		return Turno{}, err
	}
	if _, err := tx.Exec(`INSERT INTO turnos (abierto_en, fondo) VALUES (?, ?)`, ahora, fondoSiguiente); err != nil {
		return Turno{}, err
	}
	if err := tx.Commit(); err != nil {
		return Turno{}, err
	}
	return s.turno(actual.ID)
}

// CambiarFondo corrige el fondo inicial del turno abierto.
func (s *Store) CambiarFondo(fondo int64) (Turno, error) {
	if fondo < 0 {
		return Turno{}, errors.New("el fondo no puede ser negativo")
	}
	actual, err := s.TurnoActual()
	if err != nil {
		return Turno{}, err
	}
	if _, err := s.db.Exec(`UPDATE turnos SET fondo = ? WHERE id = ?`, fondo, actual.ID); err != nil {
		return Turno{}, err
	}
	return s.turno(actual.ID)
}

// CortesAnteriores regresa los últimos turnos cerrados, el más reciente primero.
func (s *Store) CortesAnteriores(limite int) ([]Turno, error) {
	rows, err := s.db.Query(`SELECT id FROM turnos WHERE cerrado_en IS NOT NULL ORDER BY cerrado_en DESC, id DESC LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	cortes := []Turno{}
	for _, id := range ids {
		t, err := s.turno(id)
		if err != nil {
			return nil, err
		}
		cortes = append(cortes, t)
	}
	return cortes, nil
}
