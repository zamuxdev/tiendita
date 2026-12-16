package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Producto struct {
	ID         int64   `json:"id"`
	Codigo     string  `json:"codigo"`
	Nombre     string  `json:"nombre"`
	Precio     int64   `json:"precio"` // centavos
	Costo      int64   `json:"costo"`  // centavos
	Existencia float64 `json:"existencia"`
	Minimo     float64 `json:"minimo"`
	Granel     bool    `json:"granel"`
}

const columnasProducto = `id, COALESCE(codigo,''), nombre, precio, costo, existencia, minimo, granel`

type escaner interface{ Scan(...any) error }

func escanearProducto(r escaner) (Producto, error) {
	var p Producto
	err := r.Scan(&p.ID, &p.Codigo, &p.Nombre, &p.Precio, &p.Costo, &p.Existencia, &p.Minimo, &p.Granel)
	return p, err
}

func (s *Store) consultarProductos(q string, args ...any) ([]Producto, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lista := []Producto{}
	for rows.Next() {
		p, err := escanearProducto(rows)
		if err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	return lista, rows.Err()
}

// BuscarProductos busca por nombre (cada palabra debe aparecer) o por código exacto.
// Con busqueda vacía regresa todos los productos en orden alfabético.
func (s *Store) BuscarProductos(busqueda string, limite int) ([]Producto, error) {
	if limite <= 0 {
		limite = 500
	}
	palabras := strings.Fields(busqueda)
	where := []string{"activo = 1"}
	args := []any{}
	if len(palabras) > 0 {
		conds := []string{}
		for _, p := range palabras {
			conds = append(conds, "busqueda LIKE ? ESCAPE '\\'")
			args = append(args, "%"+escaparLike(normalizar(p))+"%")
		}
		where = append(where, "(("+strings.Join(conds, " AND ")+") OR codigo = ?)")
		args = append(args, strings.TrimSpace(busqueda))
	}
	args = append(args, limite)
	q := `SELECT ` + columnasProducto + ` FROM productos WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY nombre COLLATE NOCASE LIMIT ?`
	return s.consultarProductos(q, args...)
}

// normalizar deja el texto en minúsculas y sin acentos para que
// "jamon" encuentre "Jamón" y "pina" encuentre "Piña".
func normalizar(s string) string {
	return sinAcentos.Replace(strings.ToLower(s))
}

var sinAcentos = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"à", "a", "è", "e", "ì", "i", "ò", "o", "ù", "u")

func escaparLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// ProductoPorCodigo busca un producto activo por su código de barras.
func (s *Store) ProductoPorCodigo(codigo string) (Producto, error) {
	row := s.db.QueryRow(`SELECT `+columnasProducto+` FROM productos WHERE codigo = ? AND activo = 1`, strings.TrimSpace(codigo))
	p, err := escanearProducto(row)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoEncontrado
	}
	return p, err
}

func (s *Store) ProductoPorID(id int64) (Producto, error) {
	row := s.db.QueryRow(`SELECT `+columnasProducto+` FROM productos WHERE id = ? AND activo = 1`, id)
	p, err := escanearProducto(row)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoEncontrado
	}
	return p, err
}

// GuardarProducto crea el producto si ID es 0, o lo actualiza.
func (s *Store) GuardarProducto(p Producto) (Producto, error) {
	p.Nombre = strings.TrimSpace(p.Nombre)
	p.Codigo = strings.TrimSpace(p.Codigo)
	switch {
	case p.Nombre == "":
		return p, errors.New("escribe el nombre del producto")
	case p.Precio <= 0:
		return p, errors.New("el precio debe ser mayor a cero")
	case p.Costo < 0:
		return p, errors.New("el costo no puede ser negativo")
	case p.Minimo < 0:
		return p, errors.New("el mínimo no puede ser negativo")
	}

	if p.Codigo != "" {
		var otro int64
		err := s.db.QueryRow(`SELECT id FROM productos WHERE codigo = ? AND id != ?`, p.Codigo, p.ID).Scan(&otro)
		if err == nil {
			return p, fmt.Errorf("el código %s ya lo tiene otro producto", p.Codigo)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
	}

	if p.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO productos (codigo, nombre, busqueda, precio, costo, existencia, minimo, granel)
			VALUES (NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?)`,
			p.Codigo, p.Nombre, normalizar(p.Nombre), p.Precio, p.Costo, p.Existencia, p.Minimo, p.Granel)
		if err != nil {
			return p, fmt.Errorf("guardar producto: %w", err)
		}
		p.ID, _ = res.LastInsertId()
		return p, nil
	}

	res, err := s.db.Exec(`UPDATE productos SET codigo = NULLIF(?, ''), nombre = ?, busqueda = ?, precio = ?, costo = ?,
		existencia = ?, minimo = ?, granel = ? WHERE id = ? AND activo = 1`,
		p.Codigo, p.Nombre, normalizar(p.Nombre), p.Precio, p.Costo, p.Existencia, p.Minimo, p.Granel, p.ID)
	if err != nil {
		return p, fmt.Errorf("guardar producto: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return p, ErrNoEncontrado
	}
	return p, nil
}

// EliminarProducto lo oculta (las ventas pasadas lo siguen mostrando)
// y libera su código de barras para que se pueda volver a usar.
func (s *Store) EliminarProducto(id int64) error {
	res, err := s.db.Exec(`UPDATE productos SET activo = 0, codigo = NULL WHERE id = ? AND activo = 1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoEncontrado
	}
	return nil
}

// Surtir suma mercancía nueva a la existencia. Si costoNuevo > 0 también
// actualiza el costo (lo que pagaste al proveedor por unidad).
func (s *Store) Surtir(id int64, cantidad float64, costoNuevo int64) (Producto, error) {
	if cantidad <= 0 {
		return Producto{}, errors.New("la cantidad a surtir debe ser mayor a cero")
	}
	res, err := s.db.Exec(`UPDATE productos SET existencia = existencia + ?,
		costo = CASE WHEN ? > 0 THEN ? ELSE costo END WHERE id = ? AND activo = 1`,
		cantidad, costoNuevo, costoNuevo, id)
	if err != nil {
		return Producto{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Producto{}, ErrNoEncontrado
	}
	return s.ProductoPorID(id)
}

// PocaExistencia lista los productos que llegaron a su mínimo.
func (s *Store) PocaExistencia() ([]Producto, error) {
	return s.consultarProductos(`SELECT ` + columnasProducto + ` FROM productos
		WHERE activo = 1 AND minimo > 0 AND existencia <= minimo
		ORDER BY existencia - minimo, nombre COLLATE NOCASE`)
}
