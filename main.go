package main

import (
	"context"
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tiendita/internal/app"
	"tiendita/internal/store"
)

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

	a := app.Nueva(tienda, rutaDB, elegirArchivo)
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
