package store

import (
	"errors"
	"time"
)

type VentaDia struct {
	Dia       string `json:"dia"` // 2006-01-02
	Total     int64  `json:"total"`
	NumVentas int64  `json:"numVentas"`
}

type MasVendido struct {
	Nombre   string  `json:"nombre"`
	Cantidad float64 `json:"cantidad"`
	Total    int64   `json:"total"`
	Ganancia int64   `json:"ganancia"`
}

type Reporte struct {
	Desde          string       `json:"desde"`
	Hasta          string       `json:"hasta"`
	Total          int64        `json:"total"`
	Costo          int64        `json:"costo"`
	Ganancia       int64        `json:"ganancia"` // ventas - costo de lo vendido
	NumVentas      int64        `json:"numVentas"`
	TicketPromedio int64        `json:"ticketPromedio"`
	Gastos         int64        `json:"gastos"`   // salidas de caja
	SinCosto       int64        `json:"sinCosto"` // ventas de artículos sin costo registrado
	PorDia         []VentaDia   `json:"porDia"`
	MasVendidos    []MasVendido `json:"masVendidos"`
}

// GenerarReporte resume las ventas entre desde y hasta (YYYY-MM-DD, ambos incluidos).
func (s *Store) GenerarReporte(desde, hasta string) (Reporte, error) {
	d, err1 := time.Parse("2006-01-02", desde)
	h, err2 := time.Parse("2006-01-02", hasta)
	if err1 != nil || err2 != nil {
		return Reporte{}, errors.New("fechas inválidas")
	}
	if h.Before(d) {
		d, h = h, d
	}
	r := Reporte{Desde: d.Format("2006-01-02"), Hasta: h.Format("2006-01-02")}
	ini := r.Desde + " 00:00:00"
	fin := h.AddDate(0, 0, 1).Format("2006-01-02") + " 00:00:00"

	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(total), 0) FROM ventas
		WHERE cancelada = 0 AND fecha >= ? AND fecha < ?`, ini, fin).Scan(&r.NumVentas, &r.Total)
	if err != nil {
		return r, err
	}
	err = s.db.QueryRow(`SELECT COALESCE(SUM(i.costo), 0),
			COALESCE(SUM(CASE WHEN i.costo = 0 THEN i.subtotal END), 0)
		FROM venta_items i JOIN ventas v ON v.id = i.venta_id
		WHERE v.cancelada = 0 AND v.fecha >= ? AND v.fecha < ?`, ini, fin).Scan(&r.Costo, &r.SinCosto)
	if err != nil {
		return r, err
	}
	err = s.db.QueryRow(`SELECT COALESCE(SUM(monto), 0) FROM movimientos
		WHERE tipo = 'salida' AND fecha >= ? AND fecha < ?`, ini, fin).Scan(&r.Gastos)
	if err != nil {
		return r, err
	}
	r.Ganancia = r.Total - r.Costo
	if r.NumVentas > 0 {
		r.TicketPromedio = r.Total / r.NumVentas
	}

	// Un registro por cada día del rango, aunque no haya ventas, para que la gráfica no tenga huecos.
	porDia := map[string]VentaDia{}
	rows, err := s.db.Query(`SELECT substr(fecha, 1, 10), COALESCE(SUM(total), 0), COUNT(*) FROM ventas
		WHERE cancelada = 0 AND fecha >= ? AND fecha < ? GROUP BY 1`, ini, fin)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var vd VentaDia
		if err := rows.Scan(&vd.Dia, &vd.Total, &vd.NumVentas); err != nil {
			rows.Close()
			return r, err
		}
		porDia[vd.Dia] = vd
	}
	rows.Close()
	for dia := d; !dia.After(h); dia = dia.AddDate(0, 0, 1) {
		clave := dia.Format("2006-01-02")
		vd, ok := porDia[clave]
		if !ok {
			vd = VentaDia{Dia: clave}
		}
		r.PorDia = append(r.PorDia, vd)
	}

	rows, err = s.db.Query(`SELECT i.nombre, SUM(i.cantidad), SUM(i.subtotal), SUM(i.subtotal - i.costo)
		FROM venta_items i JOIN ventas v ON v.id = i.venta_id
		WHERE v.cancelada = 0 AND v.fecha >= ? AND v.fecha < ?
		GROUP BY COALESCE(i.producto_id, -1), i.nombre
		ORDER BY 3 DESC LIMIT 10`, ini, fin)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.MasVendidos = []MasVendido{}
	for rows.Next() {
		var m MasVendido
		if err := rows.Scan(&m.Nombre, &m.Cantidad, &m.Total, &m.Ganancia); err != nil {
			return r, err
		}
		r.MasVendidos = append(r.MasVendidos, m)
	}
	return r, rows.Err()
}

// Ajustes son los datos de la tienda que salen en el ticket.
type Ajustes struct {
	NombreTienda  string `json:"nombreTienda"`
	Direccion     string `json:"direccion"`
	Telefono      string `json:"telefono"`
	MensajeTicket string `json:"mensajeTicket"`
}

func (s *Store) LeerAjustes() (Ajustes, error) {
	a := Ajustes{NombreTienda: "Mi tiendita", MensajeTicket: "¡Gracias por su compra!"}
	campos := map[string]*string{
		"nombre_tienda":  &a.NombreTienda,
		"direccion":      &a.Direccion,
		"telefono":       &a.Telefono,
		"mensaje_ticket": &a.MensajeTicket,
	}
	rows, err := s.db.Query(`SELECT clave, valor FROM ajustes`)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var clave, valor string
		if err := rows.Scan(&clave, &valor); err != nil {
			return a, err
		}
		if p, ok := campos[clave]; ok {
			*p = valor
		}
	}
	return a, rows.Err()
}

func (s *Store) GuardarAjustes(a Ajustes) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for clave, valor := range map[string]string{
		"nombre_tienda":  a.NombreTienda,
		"direccion":      a.Direccion,
		"telefono":       a.Telefono,
		"mensaje_ticket": a.MensajeTicket,
	} {
		if _, err := tx.Exec(`INSERT INTO ajustes (clave, valor) VALUES (?, ?)
			ON CONFLICT(clave) DO UPDATE SET valor = excluded.valor`, clave, valor); err != nil {
			return err
		}
	}
	return tx.Commit()
}
