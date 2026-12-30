// Package app expone a la interfaz (JavaScript) las operaciones de la tienda.
// Cada método exportado de App se puede llamar desde la pantalla como
// window.go.app.App.Metodo(...) y regresa una Promise.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"tiendita/internal/store"
)

// ElegirArchivo pregunta al usuario dónde guardar un archivo.
// Regresa "" si el usuario canceló.
type ElegirArchivo func(ctx context.Context, nombreSugerido string) (string, error)

// ElegirAbrir pregunta al usuario qué archivo abrir (para restaurar un respaldo).
// Regresa "" si el usuario canceló.
type ElegirAbrir func(ctx context.Context) (string, error)

type App struct {
	ctx         context.Context
	tienda      *store.Store
	rutaDB      string
	elegir      ElegirArchivo
	elegirAbrir ElegirAbrir
	alRestaurar func(*store.Store) // avisa a main que la tienda se reabrió
	version     string
}

func Nueva(tienda *store.Store, rutaDB string, elegir ElegirArchivo, elegirAbrir ElegirAbrir) *App {
	return &App{ctx: context.Background(), tienda: tienda, rutaDB: rutaDB, elegir: elegir, elegirAbrir: elegirAbrir}
}

// FijarVersion le pasa a la app la versión con la que se compiló, para que la
// interfaz la muestre en "Acerca de". Es una función y no un método para que
// la interfaz solo pueda leerla, no cambiarla.
func FijarVersion(a *App, v string) { a.version = v }

// Version regresa la versión del programa ("dev" si se compiló sin etiqueta).
func (a *App) Version() string {
	if a.version == "" {
		return "dev"
	}
	return a.version
}

// EnlazarRestaurar registra a quién avisar cuando Restaurar reabra la base de
// datos. Es una función y no un método para que la interfaz no pueda llamarla.
func EnlazarRestaurar(a *App, fn func(*store.Store)) { a.alRestaurar = fn }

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

// RutaRespaldos es la carpeta donde se guardan los respaldos automáticos.
func (a *App) RutaRespaldos() string { return filepath.Join(filepath.Dir(a.rutaDB), "respaldo") }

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

// Restaurar reemplaza la base de datos actual por un respaldo elegido por el
// usuario. Primero valida el archivo, luego cierra la conexión, copia el
// respaldo encima de los datos y vuelve a abrir. Regresa "" y nil si el
// usuario canceló.
func (a *App) Restaurar() (string, error) {
	if a.elegirAbrir == nil {
		return "", errors.New("restaurar no está disponible en este modo")
	}
	origen, err := a.elegirAbrir(a.ctx)
	if err != nil || origen == "" {
		return "", err
	}
	if err := store.ValidarRespaldo(origen); err != nil {
		return "", err
	}
	if err := a.tienda.Cerrar(); err != nil {
		return "", err
	}
	if err := reemplazarBase(a.rutaDB, origen); err != nil {
		// Si algo salió mal, intentamos dejar la tienda abierta con lo que haya.
		if t, e2 := store.Abrir(a.rutaDB); e2 == nil {
			a.tienda = t
		}
		return "", err
	}
	t, err := store.Abrir(a.rutaDB)
	if err != nil {
		return "", fmt.Errorf("abrir la base restaurada: %w", err)
	}
	a.tienda = t
	if a.alRestaurar != nil {
		a.alRestaurar(t)
	}
	return a.rutaDB, nil
}

// reemplazarBase copia el contenido de origen sobre destino de forma segura
// (a un archivo temporal y luego lo renombra) y limpia los archivos de WAL.
func reemplazarBase(destino, origen string) error {
	src, err := os.Open(origen)
	if err != nil {
		return fmt.Errorf("leer el respaldo: %w", err)
	}
	defer src.Close()

	tmp := destino + ".restaurando"
	dst, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("preparar la restauración: %w", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(tmp)
		return fmt.Errorf("copiar el respaldo: %w", err)
	}
	if err := dst.Sync(); err != nil {
		dst.Close()
		os.Remove(tmp)
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmp)
		return err
	}

	// La base ya está cerrada; quitamos los restos del modo WAL y ponemos el
	// archivo nuevo en su lugar (os.Rename reemplaza el destino si existe).
	os.Remove(destino + "-wal")
	os.Remove(destino + "-shm")
	if err := os.Rename(tmp, destino); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("reemplazar los datos: %w", err)
	}
	return nil
}
