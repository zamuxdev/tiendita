package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RespaldarAutomatico guarda una copia de la base en dir/respaldo con la fecha
// y hora en el nombre, y borra las más viejas dejando solo las últimas
// mantener. Regresa la ruta del archivo creado.
//
// Se usa para los respaldos automáticos (al cerrar y cada cierto tiempo), que
// no preguntan dónde guardar: van siempre a una carpeta fija junto a los datos.
func (s *Store) RespaldarAutomatico(dir string, mantener int) (string, error) {
	carpeta := filepath.Join(dir, "respaldo")
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		return "", fmt.Errorf("crear carpeta de respaldos: %w", err)
	}
	// Nombre único aunque dos respaldos caigan en el mismo segundo.
	base := "tiendita-" + s.ahora().Format("2006-01-02-150405")
	destino := filepath.Join(carpeta, base+".db")
	for n := 2; existe(destino); n++ {
		destino = filepath.Join(carpeta, fmt.Sprintf("%s-%d.db", base, n))
	}
	if err := s.Respaldar(destino); err != nil {
		return "", err
	}
	rotar(carpeta, mantener)
	return destino, nil
}

// rotar deja en carpeta solo los mantener archivos .db más recientes (por
// nombre, que empieza con la fecha en formato ordenable).
func rotar(carpeta string, mantener int) {
	if mantener <= 0 {
		return
	}
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		return
	}
	var archivos []string
	for _, e := range entradas {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".db") {
			archivos = append(archivos, filepath.Join(carpeta, e.Name()))
		}
	}
	sort.Strings(archivos)
	for len(archivos) > mantener {
		os.Remove(archivos[0])
		archivos = archivos[1:]
	}
}

// ValidarRespaldo comprueba que el archivo sea una base de datos de Tiendita
// compatible, abriéndolo en modo solo lectura. No modifica nada.
func ValidarRespaldo(ruta string) error {
	db, err := sql.Open("sqlite", "file:"+ruta+"?mode=ro")
	if err != nil {
		return fmt.Errorf("no se pudo abrir el archivo: %w", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'productos'`).Scan(&n); err != nil {
		return fmt.Errorf("el archivo no es una base de datos de Tiendita: %w", err)
	}
	if n == 0 {
		return errors.New("el archivo no es una base de datos de Tiendita")
	}
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("leer la versión del respaldo: %w", err)
	}
	if version < 1 || version > len(migraciones) {
		return fmt.Errorf("ese respaldo es de otra versión (esquema %d) y esta Tiendita no lo puede abrir", version)
	}
	return nil
}

func existe(ruta string) bool {
	_, err := os.Stat(ruta)
	return err == nil
}
