# Tiendita

Punto de venta gratuito y ligero para tienditas de abarrotes en México.
Un solo programa para Windows (o Linux) que funciona sin internet y guarda
todo en la misma computadora.

- **Vender**: lector de códigos de barras, búsqueda sin acentos, productos a granel
  (por kilo o "$20 de jamón"), artículos sin registrar, cobro en efectivo, tarjeta o
  transferencia con cálculo de cambio, ticket impreso.
- **Productos**: precio, costo y ganancia, existencias, aviso cuando algo se acaba, surtir mercancía.
- **Caja**: fondo inicial, entradas y salidas de dinero, corte de caja con faltantes y sobrantes.
- **Reportes**: lo vendido, la ganancia, ventas por día, lo más vendido y una lista para surtir.

## Atajos de teclado

| Tecla | Acción |
|---|---|
| F1 / F2 / F3 / F4 | Vender / Productos / Caja / Reportes |
| F12 | Cobrar |
| F8 | Artículo sin registrar |
| `3*código` | Agrega 3 piezas de ese producto |
| `+` / `-` (buscador vacío) | Cambia la cantidad del último producto |
| Esc | Cierra ventanas / limpia el buscador |

## Compilar

Requisitos: Go 1.24 o superior y la herramienta de Wails v2:

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
```

**Windows** (se puede compilar desde Linux, no necesita nada más):

```sh
wails build -platform windows/amd64 -trimpath -ldflags "-s -w"
# resultado: build/bin/tiendita.exe
```

En la computadora de la tienda solo se copia `tiendita.exe`. Usa WebView2, que ya
viene en Windows 10 y 11.

**Linux** (necesita las librerías gráficas):

```sh
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev
wails build -tags webkit2_41
```

## Desarrollo

```sh
go test ./...                 # pruebas de la lógica (ventas, caja, reportes)
go run ./cmd/devweb           # la interfaz en http://127.0.0.1:8765 sin Wails
wails dev -tags webkit2_41    # la app de escritorio con recarga automática (Linux)
```

`cmd/devweb` sirve la misma interfaz en un navegador normal, conectada al mismo código
Go. Sirve para probar sin instalar las librerías gráficas. Es solo para desarrollo.

## Cómo está hecho

```
main.go                 arranque de la ventana (Wails)
internal/store/         base de datos SQLite y reglas del negocio
internal/app/           lo que la interfaz puede llamar (window.go.app.App.*)
frontend/dist/          interfaz: HTML, CSS y JavaScript sin dependencias
cmd/devweb/             servidor de desarrollo para el navegador
```

- El dinero siempre se guarda en **centavos enteros**: nunca hay errores de redondeo en el corte.
- SQLite en Go puro (`modernc.org/sqlite`): no necesita CGO, por eso se compila para
  Windows desde cualquier sistema.
- Los precios de los productos los pone siempre la base de datos, no la pantalla.

## Datos y respaldos

Los datos se guardan en:

- Windows: `%AppData%\Tiendita\tiendita.db`
- Linux: `~/.config/Tiendita/tiendita.db`

Se puede usar otra ruta con la variable de entorno `TIENDITA_DB`.

En **Ajustes → Hacer respaldo** se guarda una copia completa. Para restaurarla, cierra
Tiendita y reemplaza `tiendita.db` por el archivo de respaldo (con el mismo nombre).

## Licencia

El código de Tiendita está bajo la licencia MIT (ver `LICENSE`).

### Tipografía

La interfaz usa Barlow y Barlow Condensed (SIL Open Font License, ver
`frontend/dist/fuentes/OFL.txt`).
