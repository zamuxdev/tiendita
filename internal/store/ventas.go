package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ItemNuevo es una línea del ticket tal como la manda la pantalla de venta.
// Si ProductoID es 0 es un artículo "varios": se usan Nombre y Precio tal cual.
// Para productos registrados el precio y costo se toman de la base, nunca del cliente.
type ItemNuevo struct {
	ProductoID int64   `json:"productoId"`
	Cantidad   float64 `json:"cantidad"`
	Nombre     string  `json:"nombre"`
	Precio     int64   `json:"precio"`
}

type VentaNueva struct {
	Items  []ItemNuevo `json:"items"`
	Metodo string      `json:"metodo"` // efectivo | tarjeta | transferencia
	Pago   int64       `json:"pago"`   // con cuánto pagó (solo importa en efectivo)
}

type LineaVenta struct {
	ProductoID int64   `json:"productoId"`
	Nombre     string  `json:"nombre"`
	Cantidad   float64 `json:"cantidad"`
	Precio     int64   `json:"precio"`
	Subtotal   int64   `json:"subtotal"`
}

type Venta struct {
	ID        int64        `json:"id"`
	Fecha     string       `json:"fecha"`
	Total     int64        `json:"total"`
	Pago      int64        `json:"pago"`
	Cambio    int64        `json:"cambio"`
	Metodo    string       `json:"metodo"`
	Cancelada bool         `json:"cancelada"`
	Items     []LineaVenta `json:"items"`
}

var metodosValidos = map[string]bool{"efectivo": true, "tarjeta": true, "transferencia": true}

// RegistrarVenta guarda la venta, descuenta existencias y la asigna al turno abierto.
// La existencia puede quedar negativa: en una tiendita es más importante poder
// cobrar que tener el inventario perfecto. La pantalla de productos lo señala.
func (s *Store) RegistrarVenta(nv VentaNueva) (Venta, error) {
	if len(nv.Items) == 0 {
		return Venta{}, errors.New("el ticket está vacío")
	}
	if !metodosValidos[nv.Metodo] {
		return Venta{}, fmt.Errorf("forma de pago desconocida: %q", nv.Metodo)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return Venta{}, err
	}
	defer tx.Rollback()

	turnoID, err := turnoAbierto(tx, s.fechaAhora())
	if err != nil {
		return Venta{}, err
	}

	v := Venta{Fecha: s.fechaAhora(), Metodo: nv.Metodo}
	costos := make([]int64, 0, len(nv.Items))
	for _, it := range nv.Items {
		if it.Cantidad <= 0 {
			return Venta{}, errors.New("todas las cantidades deben ser mayores a cero")
		}
		linea := LineaVenta{ProductoID: it.ProductoID, Cantidad: it.Cantidad}
		var costo int64
		if it.ProductoID == 0 {
			linea.Nombre = strings.TrimSpace(it.Nombre)
			if linea.Nombre == "" {
				linea.Nombre = "Varios"
			}
			if it.Precio <= 0 {
				return Venta{}, errors.New("el precio de un artículo varios debe ser mayor a cero")
			}
			linea.Precio = it.Precio
		} else {
			err := tx.QueryRow(`SELECT nombre, precio, costo FROM productos WHERE id = ? AND activo = 1`, it.ProductoID).
				Scan(&linea.Nombre, &linea.Precio, &costo)
			if errors.Is(err, sql.ErrNoRows) {
				return Venta{}, fmt.Errorf("un producto del ticket ya no existe (id %d)", it.ProductoID)
			} else if err != nil {
				return Venta{}, err
			}
		}
		linea.Subtotal = importe(linea.Precio, linea.Cantidad)
		v.Total += linea.Subtotal
		v.Items = append(v.Items, linea)
		costos = append(costos, costo)
	}

	if v.Metodo == "efectivo" {
		if nv.Pago < v.Total {
			return Venta{}, fmt.Errorf("el pago no alcanza: faltan %s", Pesos(v.Total-nv.Pago))
		}
		v.Pago = nv.Pago
	} else {
		v.Pago = v.Total
	}
	v.Cambio = v.Pago - v.Total

	res, err := tx.Exec(`INSERT INTO ventas (turno_id, fecha, total, pago, metodo) VALUES (?, ?, ?, ?, ?)`,
		turnoID, v.Fecha, v.Total, v.Pago, v.Metodo)
	if err != nil {
		return Venta{}, fmt.Errorf("guardar venta: %w", err)
	}
	v.ID, _ = res.LastInsertId()

	for i, l := range v.Items {
		var prodID any
		if l.ProductoID != 0 {
			prodID = l.ProductoID
		}
		if _, err := tx.Exec(`INSERT INTO venta_items (venta_id, producto_id, nombre, cantidad, precio, costo, subtotal)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, v.ID, prodID, l.Nombre, l.Cantidad, l.Precio, importe(costos[i], l.Cantidad), l.Subtotal); err != nil {
			return Venta{}, err
		}
		if l.ProductoID != 0 {
			if _, err := tx.Exec(`UPDATE productos SET existencia = existencia - ? WHERE id = ?`, l.Cantidad, l.ProductoID); err != nil {
				return Venta{}, err
			}
		}
	}
	return v, tx.Commit()
}

// CancelarVenta marca la venta como cancelada y regresa la mercancía al inventario.
// Solo se pueden cancelar ventas del turno abierto, para no alterar cortes ya hechos.
func (s *Store) CancelarVenta(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var cancelada bool
	var cerrado sql.NullString
	err = tx.QueryRow(`SELECT v.cancelada, t.cerrado_en FROM ventas v JOIN turnos t ON t.id = v.turno_id WHERE v.id = ?`, id).
		Scan(&cancelada, &cerrado)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoEncontrado
	} else if err != nil {
		return err
	}
	if cancelada {
		return errors.New("esa venta ya estaba cancelada")
	}
	if cerrado.Valid {
		return errors.New("esa venta es de un corte ya cerrado y no se puede cancelar")
	}

	if _, err := tx.Exec(`UPDATE ventas SET cancelada = 1 WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE productos SET existencia = existencia + (
			SELECT SUM(cantidad) FROM venta_items WHERE venta_id = ? AND producto_id = productos.id)
		WHERE id IN (SELECT producto_id FROM venta_items WHERE venta_id = ? AND producto_id IS NOT NULL)`, id, id); err != nil {
		return err
	}
	return tx.Commit()
}

// VentasDelTurno regresa las ventas del turno abierto, la más reciente primero.
func (s *Store) VentasDelTurno() ([]Venta, error) {
	turno, err := s.TurnoActual()
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, fecha, total, pago, metodo, cancelada FROM ventas WHERE turno_id = ? ORDER BY id DESC`, turno.ID)
	if err != nil {
		return nil, err
	}
	ventas := []Venta{}
	for rows.Next() {
		var v Venta
		if err := rows.Scan(&v.ID, &v.Fecha, &v.Total, &v.Pago, &v.Metodo, &v.Cancelada); err != nil {
			rows.Close()
			return nil, err
		}
		v.Cambio = v.Pago - v.Total
		ventas = append(ventas, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range ventas {
		if ventas[i].Items, err = s.lineasDeVenta(ventas[i].ID); err != nil {
			return nil, err
		}
	}
	return ventas, nil
}

func (s *Store) lineasDeVenta(ventaID int64) ([]LineaVenta, error) {
	rows, err := s.db.Query(`SELECT COALESCE(producto_id, 0), nombre, cantidad, precio, subtotal FROM venta_items WHERE venta_id = ? ORDER BY id`, ventaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lineas := []LineaVenta{}
	for rows.Next() {
		var l LineaVenta
		if err := rows.Scan(&l.ProductoID, &l.Nombre, &l.Cantidad, &l.Precio, &l.Subtotal); err != nil {
			return nil, err
		}
		lineas = append(lineas, l)
	}
	return lineas, rows.Err()
}

// Pesos formatea centavos como "$1,234.50" para mensajes de error.
func Pesos(c int64) string {
	signo := ""
	if c < 0 {
		signo, c = "-", -c
	}
	entero := fmt.Sprintf("%d", c/100)
	var b strings.Builder
	for i, r := range entero {
		if i > 0 && (len(entero)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s$%s.%02d", signo, b.String(), c%100)
}
