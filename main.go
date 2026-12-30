package main

import (
	"context"
	"embed"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tiendita/internal/app"
	"tiendita/internal/store"
)

// mantenerRespaldo es cuántos respaldos automáticos se conservan antes de
// borrar los más viejos.
const mantenerRespaldo = 7

// version se rellena al compilar con -ldflags "-X main.version=1.0.1".
// Las versiones oficiales la ponen solas desde la etiqueta de git.
var version = "dev"

// tiendaHolder guarda la conexión vigente a la base de datos. La app la puede
// reabrir al restaurar un respaldo, y los respaldos automáticos usan siempre la
// actual.
type tiendaHolder struct {
	mu sync.Mutex
	s  *store.Store
}

func (h *tiendaHolder) actual() *store.Store {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.s
}

func (h *tiendaHolder) reemplazar(s *store.Store) {
	h.mu.Lock()
	h.s = s
	h.mu.Unlock()
}

//go:embed all:frontend/dist
var pantalla embed.FS

func main() {
	rutaDB, err := rutaBaseDeDatos()
	if err != nil {
		log.Fatal(err)
	}
	tienda, err := store.Abrir(rutaDB)
	if err != nil {
		log.Fatal(err)
	}
	defer tienda.Cerrar()

	dirDatos := filepath.Dir(rutaDB)
	holder := &tiendaHolder{s: tienda}
	pararRespaldo := make(chan struct{})
	go respaldarCadaDia(holder, dirDatos, pararRespaldo)

	a := app.Nueva(tienda, rutaDB, elegirArchivo, elegirAbrirArchivo)
	app.EnlazarRestaurar(a, holder.reemplazar)
	app.FijarVersion(a, version)
	var ctxVentana context.Context

	err = wails.Run(&options.App{
		Title:            "Tiendita",
		Width:            1280,
		Height:           800,
		MinWidth:         1024,
		MinHeight:        640,
		WindowStartState: options.Maximised,
		BackgroundColour: &options.RGBA{R: 232, G: 239, B: 234, A: 255},
		AssetServer:      &assetserver.Options{Assets: pantalla},
		OnStartup: func(ctx context.Context) {
			ctxVentana = ctx
			app.Iniciar(a, ctx)
		},
		OnShutdown: func(ctx context.Context) {
			// Respaldo automático al cerrar, en segundo plano y sin preguntar.
			close(pararRespaldo)
			if _, err := holder.actual().RespaldarAutomatico(dirDatos, mantenerRespaldo); err != nil {
				log.Printf("respaldo al cerrar: %v", err)
			}
		},
		// Si alguien abre el programa dos veces, se muestra la ventana que ya
		// estaba abierta en lugar de abrir otra sobre la misma base de datos.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "mx.tiendita.app",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if ctxVentana != nil {
					runtime.WindowUnminimise(ctxVentana)
					runtime.WindowShow(ctxVentana)
				}
			},
		},
		Bind: []any{a},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// rutaBaseDeDatos regresa dónde se guardan los datos:
// Windows: %AppData%\Tiendita\tiendita.db   Linux: ~/.config/Tiendita/tiendita.db
// Se puede cambiar con la variable de entorno TIENDITA_DB.
func rutaBaseDeDatos() (string, error) {
	if r := os.Getenv("TIENDITA_DB"); r != "" {
		return r, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "Tiendita")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, "tiendita.db"), nil
}

func elegirArchivo(ctx context.Context, sugerido string) (string, error) {
	return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
		Title:           "Guardar respaldo",
		DefaultFilename: sugerido,
		Filters:         []runtime.FileFilter{{DisplayName: "Respaldo de Tiendita (*.db)", Pattern: "*.db"}},
	})
}

func elegirAbrirArchivo(ctx context.Context) (string, error) {
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{
		Title:   "Elegir respaldo para restaurar",
		Filters: []runtime.FileFilter{{DisplayName: "Respaldo de Tiendita (*.db)", Pattern: "*.db"}},
	})
}

// respaldarCadaDia guarda una copia automática cada 24 horas, para que una
// tienda que se queda abierta muchos días también tenga respaldo reciente.
func respaldarCadaDia(holder *tiendaHolder, dir string, parar <-chan struct{}) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := holder.actual().RespaldarAutomatico(dir, mantenerRespaldo); err != nil {
				log.Printf("respaldo diario: %v", err)
			}
		case <-parar:
			return
		}
	}
}
