# Tiendita

Punto de venta gratuito y ligero para tienditas de abarrotes en México.
Un solo programa para Windows (Windows 10 y 11) que funciona sin internet y
guarda todo en la misma computadora. Linux se usa únicamente para desarrollar.

- **Vender**: lector de códigos de barras, búsqueda sin acentos, productos a granel
  (por kilo o "$20 de jamón"), artículos sin registrar, cobro en efectivo, tarjeta o
  transferencia con cálculo de cambio, ticket impreso.
- **Productos**: precio, costo y ganancia, existencias, aviso cuando algo se acaba, surtir mercancía.
- **Caja**: fondo inicial, entradas y salidas de dinero, corte de caja con faltantes y sobrantes.
- **Reportes**: lo vendido, la ganancia, ventas por día, lo más vendido y una lista para surtir.

## Descargar

**[Descargar tiendita.exe](https://github.com/zamuxdev/tiendita/releases/latest/download/tiendita.exe)** (Windows 10 y 11)

1. Descarga el archivo y guárdalo donde quieras, por ejemplo en el Escritorio.
2. Ábrelo con doble clic. No se instala nada.
3. Si aparece "Windows protegió su PC", da clic en **Más información** y luego en
   **Ejecutar de todas formas**. Sale porque el programa es gratuito y no tiene firma
   digital de pago.

**Actualizar:** descarga el nuevo `tiendita.exe` y reemplaza el anterior. Tus productos,
ventas y cortes no se pierden, porque se guardan aparte (ver
[Datos y respaldos](#datos-y-respaldos)). Por si acaso, haz un respaldo antes.

Todas las versiones están en [Releases](https://github.com/zamuxdev/tiendita/releases).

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

Requisitos: Go 1.26 o superior y la herramienta de Wails v2:

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
```

**Para la tienda (el único producto oficial): Windows 10 y 11.**

```sh
wails build -platform windows/amd64 -trimpath -ldflags "-s -w -X main.version=0.1.0"
# resultado: build/bin/tiendita.exe
```

Se puede compilar desde Linux sin instalar nada más (no usa CGO). En la computadora
de la tienda solo se copia `tiendita.exe`. Usa WebView2, que ya viene en Windows 10 y 11.

El `-X main.version=...` es el número que aparece en **Ajustes → Acerca de**. Al publicar
con una etiqueta `v...`, el workflow lo pone solo. Si compilas a mano sin eso, aparece `dev`.

## Desarrollo

Tiendita **no tiene una versión para Linux**: no se publica ni se recomienda para
tiendas. Linux solo se usa como sistema de desarrollo para quien programa. Lo que
se compila en Linux sirve para probar, no para llevarlo a una tienda.

```sh
go test ./...                 # pruebas de la lógica (ventas, caja, reportes)
go run ./cmd/devweb           # la interfaz en http://127.0.0.1:8765 sin Wails
wails dev -tags webkit2_41    # la app de escritorio con recarga automática (Linux)
```

`cmd/devweb` sirve la misma interfaz en un navegador normal, conectada al mismo código
Go. Sirve para probar sin instalar las librerías gráficas. Es solo para desarrollo.

Para probar la app como ventana de escritorio en Linux (`wails dev`) hacen falta las
librerías gráficas:

```sh
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev
```

## Publicar una versión nueva

GitHub compila y publica el `.exe` solo (`.github/workflows/release.yml`) cuando se sube
una etiqueta que empieza con `v`:

```sh
git push                      # subir los cambios
git tag v1.0.1                # número de la versión nueva
git push origin v1.0.1        # esto inicia la compilación
```

En unos minutos aparece en [Releases](https://github.com/zamuxdev/tiendita/releases) y el
enlace de descarga ya entrega la versión nueva. El número de la etiqueta se guarda
también en las propiedades del `.exe`.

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
- Linux (solo desarrollo): `~/.config/Tiendita/tiendita.db`

Se puede usar otra ruta con la variable de entorno `TIENDITA_DB`.

Tiendita guarda un respaldo automático cada día y al cerrar el programa, en la carpeta
`respaldo` que está junto a `tiendita.db` (conserva los últimos 7). Para guardar una copia
aparte, en **Ajustes → Guardar copia en USB** se escribe un respaldo donde tú elijas.

Para volver a un respaldo, en **Ajustes → Restaurar respaldo** se elige el archivo y
Tiendita reemplaza los datos actuales por los de esa copia.

## Licencia

El código de Tiendita está bajo la licencia MIT (ver `LICENSE`).

### Tipografía

La interfaz usa Barlow y Barlow Condensed (SIL Open Font License, ver
`frontend/dist/fuentes/OFL.txt`).
