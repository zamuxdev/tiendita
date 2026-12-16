// Package app expone a la interfaz (JavaScript) las operaciones de la tienda.
// Cada método exportado de App se puede llamar desde la pantalla como
// window.go.app.App.Metodo(...) y regresa una Promise.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tiendita/internal/store"
)

// ElegirArchivo pregunta al usuario dónde guardar un archivo.
// Regresa "" si el usuario canceló.
type ElegirArchivo func(ctx context.Context, nombreSugerido string) (string, error)

type App struct {
	ctx    context.Context
	tienda *store.Store
	rutaDB string
	elegir ElegirArchivo
}

func Nueva(tienda *store.Store, rutaDB string, elegir ElegirArchivo) *App {
	return &App{ctx: context.Background(), tienda: tienda, rutaDB: rutaDB, elegir: elegir}
}

// Iniciar guarda el contexto de la ventana. Es una función y no un método
// para que la interfaz no pueda llamarla (Wails expone todos los métodos).
func Iniciar(a *App, ctx context.Context) { a.ctx = ctx }

// ---- Productos ----

func (a *App) BuscarProductos(busqueda string) ([]store.Producto, error) {
	return a.tienda.BuscarProductos(busqueda, 300)
}

func (a *App) ProductoPorCodigo(codigo string) (store.Producto, error) {
	p, err := a.tienda.ProductoPorCodigo(codigo)
	if errors.Is(err, store.ErrNoEncontrado) {
		return p, fmt.Errorf("no hay ningún producto con el código %s", codigo)
	}
	return p, err
}

func (a *App) GuardarProducto(p store.Producto) (store.Producto, error) {
	return a.tienda.GuardarProducto(p)
}

func (a *App) EliminarProducto(id int64) error { return a.tienda.EliminarProducto(id) }

func (a *App) Surtir(id int64, cantidad float64, costoNuevo int64) (store.Producto, error) {
	return a.tienda.Surtir(id, cantidad, costoNuevo)
}

func (a *App) PocaExistencia() ([]store.Producto, error) { return a.tienda.PocaExistencia() }

// ---- Ventas ----

func (a *App) RegistrarVenta(v store.VentaNueva) (store.Venta, error) {
	return a.tienda.RegistrarVenta(v)
}

func (a *App) CancelarVenta(id int64) error { return a.tienda.CancelarVenta(id) }

func (a *App) VentasDelTurno() ([]store.Venta, error) { return a.tienda.VentasDelTurno() }

// ---- Caja ----

func (a *App) TurnoActual() (store.Turno, error) { return a.tienda.TurnoActual() }

func (a *App) CambiarFondo(fondo int64) (store.Turno, error) { return a.tienda.CambiarFondo(fondo) }

func (a *App) RegistrarMovimiento(tipo string, monto int64, concepto string) (store.Movimiento, error) {
	return a.tienda.RegistrarMovimiento(tipo, monto, concepto)
}

func (a *App) MovimientosDelTurno() ([]store.Movimiento, error) {
	return a.tienda.MovimientosDelTurno()
}

func (a *App) HacerCorte(contado, fondoSiguiente int64, notas string) (store.Turno, error) {
	return a.tienda.HacerCorte(contado, fondoSiguiente, notas)
}

func (a *App) CortesAnteriores() ([]store.Turno, error) { return a.tienda.CortesAnteriores(30) }

// ---- Reportes y ajustes ----

func (a *App) GenerarReporte(desde, hasta string) (store.Reporte, error) {
	return a.tienda.GenerarReporte(desde, hasta)
}

func (a *App) LeerAjustes() (store.Ajustes, error) { return a.tienda.LeerAjustes() }

func (a *App) GuardarAjustes(aj store.Ajustes) error { return a.tienda.GuardarAjustes(aj) }

func (a *App) RutaDatos() string { return a.rutaDB }

// Respaldar pregunta dónde guardar y copia ahí toda la base de datos.
// Regresa la ruta del respaldo, o "" si el usuario canceló.
func (a *App) Respaldar() (string, error) {
	if a.elegir == nil {
		return "", errors.New("los respaldos no están disponibles en este modo")
	}
	sugerido := "tiendita-respaldo-" + time.Now().Format("2006-01-02") + ".db"
	destino, err := a.elegir(a.ctx, sugerido)
	if err != nil || destino == "" {
		return "", err
	}
	if err := a.tienda.Respaldar(destino); err != nil {
		return "", err
	}
	return destino, nil
}
