// devweb sirve la interfaz en un navegador normal, conectada al mismo código Go,
// para probar y desarrollar sin Wails ni librerías gráficas.
//
//	go run ./cmd/devweb -db /tmp/prueba.db
//	abrir http://localhost:8765
//
// Imita window.go.app.App: cada llamada se manda como POST /rpc/<Metodo>.
// Solo escucha en localhost. No es para usarse en la tienda.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"tiendita/internal/app"
	"tiendita/internal/store"
)

const puente = `<script>
window.go = { app: { App: new Proxy({}, { get: (_, metodo) => async (...args) => {
  const r = await fetch('/rpc/' + metodo, { method: 'POST', body: JSON.stringify(args) });
  const j = await r.json();
  if (j.error) throw j.error;
  return j.resultado;
}})}};
</script>`

func main() {
	dir := flag.String("dir", "frontend/dist", "carpeta de la interfaz")
	db := flag.String("db", filepath.Join(os.TempDir(), "tiendita-dev.db"), "archivo de base de datos")
	addr := flag.String("addr", "127.0.0.1:8765", "dirección")
	flag.Parse()

	tienda, err := store.Abrir(*db)
	if err != nil {
		log.Fatal(err)
	}
	defer tienda.Cerrar()
	a := app.Nueva(tienda, *db, nil, nil)
	v := reflect.ValueOf(a)
	errorType := reflect.TypeFor[error]()

	http.HandleFunc("POST /rpc/{metodo}", func(w http.ResponseWriter, r *http.Request) {
		responder := func(res any, err error) {
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"resultado": res})
		}
		m := v.MethodByName(r.PathValue("metodo"))
		if !m.IsValid() {
			responder(nil, fmt.Errorf("método desconocido %s", r.PathValue("metodo")))
			return
		}
		var crudos []json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&crudos); err != nil || len(crudos) != m.Type().NumIn() {
			responder(nil, fmt.Errorf("argumentos inválidos para %s", r.PathValue("metodo")))
			return
		}
		args := make([]reflect.Value, len(crudos))
		for i, c := range crudos {
			p := reflect.New(m.Type().In(i))
			if err := json.Unmarshal(c, p.Interface()); err != nil {
				responder(nil, fmt.Errorf("argumento %d: %w", i, err))
				return
			}
			args[i] = p.Elem()
		}
		out := m.Call(args)
		var res any
		for _, o := range out {
			if o.Type() == errorType {
				if !o.IsNil() {
					responder(nil, o.Interface().(error))
					return
				}
			} else {
				res = o.Interface()
			}
		}
		responder(res, nil)
	})

	archivos := http.FileServer(http.Dir(*dir))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			archivos.ServeHTTP(w, r)
			return
		}
		html, err := os.ReadFile(filepath.Join(*dir, "index.html"))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(strings.Replace(string(html), "<head>", "<head>"+puente, 1)))
	})

	log.Printf("Tiendita (modo desarrollo) en http://%s  — datos: %s", *addr, *db)
	log.Fatal(http.ListenAndServe(*addr, nil))
}
