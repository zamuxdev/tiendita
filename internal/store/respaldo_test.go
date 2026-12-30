package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRespaldarAutomaticoRotacion(t *testing.T) {
	s := nuevaTienda(t)
	debe(s.GuardarProducto(Producto{Nombre: "Leche", Precio: 2800}))

	base := time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local)
	dir := t.TempDir()
	s.ahora = func() time.Time { return base }

	for i := 0; i < 5; i++ {
		base = base.Add(time.Minute)
		if _, err := s.RespaldarAutomatico(dir, 3); err != nil {
			t.Fatal(err)
		}
	}

	archivos := archivosDB(t, filepath.Join(dir, "respaldo"))
	if len(archivos) != 3 {
		t.Fatalf("debían quedar 3 respaldos, hay %d: %v", len(archivos), archivos)
	}
	// El más viejo (09:01) ya no debe existir; el más nuevo (09:05) sí.
	for _, a := range archivos {
		if filepath.Base(a) == "tiendita-2026-12-28-090100.db" {
			t.Fatalf("el respaldo más viejo debió borrarse: %v", archivos)
		}
	}
	encontrado := false
	for _, a := range archivos {
		if filepath.Base(a) == "tiendita-2026-12-28-090500.db" {
			encontrado = true
		}
	}
	if !encontrado {
		t.Fatalf("falta el respaldo más reciente: %v", archivos)
	}
}

func TestValidarRespaldo(t *testing.T) {
	s := nuevaTienda(t)
	debe(s.GuardarProducto(Producto{Nombre: "Pan", Precio: 1000}))

	bueno := filepath.Join(t.TempDir(), "bueno.db")
	if err := s.Respaldar(bueno); err != nil {
		t.Fatal(err)
	}
	if err := ValidarRespaldo(bueno); err != nil {
		t.Fatalf("un respaldo válido se rechazó: %v", err)
	}

	// Un archivo que no es SQLite debe rechazarse con mensaje claro.
	basura := filepath.Join(t.TempDir(), "basura.db")
	if err := os.WriteFile(basura, []byte("esto no es una base"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidarRespaldo(basura); err == nil {
		t.Fatal("un archivo que no es SQLite debió rechazarse")
	}

	// Un archivo que no existe debe rechazarse.
	if err := ValidarRespaldo(filepath.Join(t.TempDir(), "no-existe.db")); err == nil {
		t.Fatal("un archivo inexistente debió rechazarse")
	}
}

func archivosDB(t *testing.T, dir string) []string {
	t.Helper()
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var res []string
	for _, e := range entradas {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".db" {
			res = append(res, filepath.Join(dir, e.Name()))
		}
	}
	return res
}
